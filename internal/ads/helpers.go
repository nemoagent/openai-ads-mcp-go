package ads

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

var helperTools = []Tool{
	{Name: "build_campaign", Writes: true, Destructive: true, Handler: buildCampaign},
	{Name: "draft_context_hints", ClosedWorld: true, Handler: draftContextHints},
	{Name: "bulk_ab_test_hints", Writes: true, Handler: bulkAbTestHints},
}

func toolErrorBody(err error) map[string]any {
	return map[string]any{"error": true, "message": err.Error()}
}

func copyKeys(dst, src map[string]any, keys ...string) {
	for _, k := range keys {
		if v, present := src[k]; present {
			dst[k] = v
		}
	}
}

func nullishOr(v, def any) any {
	if v == nil {
		return def
	}
	return v
}

func adVariantArgs(adGroupID any, src map[string]any, name any) Args {
	a := Args{"ad_group_id": adGroupID, "status": "paused", "creative_type": nullishOr(src["creative_type"], "chat_card")}
	if name != nil {
		a["name"] = name
	}
	copyKeys(a, src, "title", "body", "target_url", "file_id", "price")
	return a
}

func apiFailure(err error) (int, string, bool) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode, apiErr.Detail, true
	}
	return 0, "", false
}

func buildCampaign(ctx context.Context, s *Server, a Args) (string, error) {
	groupPayload, err := coerceMapping(a["ad_group"], "ad_group")
	if err != nil {
		return "", err
	}
	adPayloads, err := coerceList(a["ads"], "ads")
	if err != nil {
		return "", err
	}
	if len(adPayloads) == 0 {
		return "", UserError("ads must include at least one ad.")
	}
	idempotencyKey, err := validateIdempotencyKey(a["idempotency_key"])
	if err != nil {
		return "", err
	}
	conversionOptimized := a["bidding_type"] == "conversions"
	if conversionOptimized && groupPayload["billing_event"] != "click" {
		return "", UserError("Conversion-optimized campaign ad groups must use billing_event='click'. The bid is your CPA input even though billing remains per click.")
	}
	campaignArgs := Args{"status": "paused", "confirm_budget": a["confirm_budget"]}
	copyKeys(campaignArgs, a, "name", "description", "start_time", "end_time", "budget_usd", "daily_budget_usd",
		"bidding_type", "objective", "billing_event_type", "mode", "product_feed_id", "business_agent_id",
		"locations", "countries", "excluded_locations", "excluded_countries", "custom_audience_ids",
		"excluded_custom_audience_ids", "platforms", "landing_page_configuration")
	if groupPayload["product_set"] != nil {
		productSet, err := coerceMapping(groupPayload["product_set"], "ad_group.product_set")
		if err != nil {
			return "", err
		}
		if !a.Has("mode") {
			campaignArgs["mode"] = "product_feed"
		}
		if campaignArgs["mode"] == "product_feed" && !a.Has("product_feed_id") {
			campaignArgs["product_feed_id"] = productSet["product_feed_id"]
		}
	}
	if a.Truthy("conversion_event_setting_id") {
		campaignArgs["conversion_event_setting_ids"] = []any{a["conversion_event_setting_id"]}
	}
	campaignBody, err := s.buildCampaignBody(campaignArgs, true)
	if err != nil {
		return "", err
	}
	groupArgs := Args{"campaign_id": "pending", "status": "paused"}
	copyKeys(groupArgs, groupPayload, "name", "description", "billing_event", "max_bid_usd", "strategy", "target_usd",
		"custom_audience_bid_multipliers", "context_hints", "product_set", "landing_page_configuration")
	adGroupBody, err := s.buildAdGroupBody(groupArgs, true)
	if err != nil {
		return "", err
	}
	c, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	adsCreated := []any{}
	created := map[string]any{"campaign": nil, "ad_group": nil, "ads": adsCreated}
	fail := func(err error) (string, error) {
		if status, detail, isAPI := apiFailure(err); isAPI && (created["campaign"] != nil || created["ad_group"] != nil || len(adsCreated) > 0) {
			return ok(map[string]any{"created": created, "error": map[string]any{"status_code": status, "message": detail}}), nil
		}
		return "", err
	}
	campaign, err := c.Post(ctx, "/campaigns", campaignBody, childIdempotencyKey(idempotencyKey, "campaign"))
	if err != nil {
		return fail(err)
	}
	created["campaign"] = campaign
	campaignID := extractID(campaign, "id", "campaign_id")
	if campaignID == "" {
		return ok(map[string]any{"created": created, "error": map[string]any{"message": "Campaign was created but no id was returned."}}), nil
	}
	adGroupBody["campaign_id"] = campaignID
	adGroup, err := c.Post(ctx, "/ad_groups", adGroupBody, childIdempotencyKey(idempotencyKey, "ad_group"))
	if err != nil {
		return fail(err)
	}
	created["ad_group"] = adGroup
	adGroupID := extractID(adGroup, "id", "ad_group_id")
	if adGroupID == "" {
		return ok(map[string]any{"created": created, "error": map[string]any{"message": "Ad group was created but no id was returned."}}), nil
	}
	for i, item := range adPayloads {
		ad, isMap := item.(map[string]any)
		if !isMap {
			return ok(map[string]any{"created": created, "error": map[string]any{"message": "ads[" + strconv.Itoa(i) + "] must be an object."}}), nil
		}
		name := ad["name"]
		if name == nil {
			name = ad["title"]
		}
		adBody, err := s.buildAdBody(adVariantArgs(adGroupID, ad, name), true)
		if err != nil {
			return ok(map[string]any{"created": created, "error": toolErrorBody(err)}), nil
		}
		res, err := c.Post(ctx, "/ads", adBody, childIdempotencyKey(idempotencyKey, "ad_"+strconv.Itoa(i)))
		if err != nil {
			return fail(err)
		}
		adsCreated = append(adsCreated, res)
		created["ads"] = adsCreated
	}
	return ok(map[string]any{
		"created": created,
		"note":    "Created paused. To go live, call set_campaign_state/set_ad_group_state/set_ad_state with state='activate'.",
	}), nil
}

func draftContextHints(ctx context.Context, s *Server, a Args) (string, error) {
	if err := validateNonEmpty("product", a["product"], 2, 200); err != nil {
		return "", err
	}
	keywords, err := coerceStringList(a["keywords"], "keywords")
	if err != nil {
		return "", err
	}
	product := strings.TrimSpace(a.Str("product"))
	audience, _ := a["audience"].(string)
	audience = strings.TrimSpace(audience)
	intent, _ := a["intent"].(string)
	intent = strings.TrimSpace(intent)
	bits := []string{"Product: " + product}
	if audience != "" {
		bits = append(bits, "Audience: "+audience)
	}
	if intent != "" {
		bits = append(bits, "Intent: "+intent)
	}
	if len(keywords) > 0 {
		bits = append(bits, "Keywords: "+strings.Join(keywords[:min(len(keywords), 12)], ", "))
	}
	base := strings.Join(bits, " | ")
	drafts := []any{
		map[string]any{
			"context_hint": base,
			"rationale":    "Broad enough to capture the category, narrow enough to avoid unrelated prompts.",
		},
		map[string]any{
			"context_hint": base + " | Moment: comparing options, reading recommendations, or asking what to buy",
			"rationale":    "Targets high-intent discovery moments where paid placement can shape a shortlist.",
		},
	}
	if audience != "" {
		drafts = append(drafts, map[string]any{
			"context_hint": "Product: " + product + " | Audience problem: " + audience + " needs a credible solution",
			"rationale":    "Frames the ad around the buyer and use case rather than only the product name.",
		})
	}
	hints := make([]any, len(drafts))
	for i, d := range drafts {
		hints[i] = d.(map[string]any)["context_hint"]
	}
	return ok(map[string]any{"context_hints": hints, "drafts": drafts}), nil
}

func bulkAbTestHints(ctx context.Context, s *Server, a Args) (string, error) {
	if err := validateNonEmpty("ad_group_id", a["ad_group_id"], 1, 500); err != nil {
		return "", err
	}
	variants, err := coerceList(a["variants"], "variants")
	if err != nil {
		return "", err
	}
	if len(variants) == 0 {
		return "", UserError("variants must include at least one variant.")
	}
	if len(variants) > 20 {
		return "", UserError("Create at most 20 variants per A/B test batch.")
	}
	idempotencyKey, err := validateIdempotencyKey(a["idempotency_key"])
	if err != nil {
		return "", err
	}
	c, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	created := []any{}
	for i, item := range variants {
		variant, isMap := item.(map[string]any)
		if !isMap {
			return ok(map[string]any{"created": created, "error": map[string]any{"message": "variants[" + strconv.Itoa(i) + "] must be an object."}}), nil
		}
		name := variant["name"]
		if name == nil {
			label := strconv.Itoa(i + 1)
			if variant["title"] != nil {
				label = stringify(variant["title"])
			}
			name = "AB test: " + label
		}
		adBody, err := s.buildAdBody(adVariantArgs(a["ad_group_id"], variant, name), true)
		if err != nil {
			return ok(map[string]any{"created": created, "error": toolErrorBody(err)}), nil
		}
		res, err := c.Post(ctx, "/ads", adBody, childIdempotencyKey(idempotencyKey, "ad_"+strconv.Itoa(i)))
		if err != nil {
			if status, detail, isAPI := apiFailure(err); isAPI {
				return ok(map[string]any{"created": created, "error": map[string]any{"status_code": status, "message": detail}}), nil
			}
			return "", err
		}
		created = append(created, res)
	}
	ids := make([]any, len(created))
	for i, item := range created {
		if id := extractID(item.(map[string]any), "id", "ad_id"); id != "" {
			ids[i] = id
		}
	}
	return ok(map[string]any{
		"created_ads": created,
		"ad_ids":      ids,
		"note":        "Created paused. Activate only the variants you are ready to test.",
	}), nil
}
