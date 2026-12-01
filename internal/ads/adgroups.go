package ads

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
)

var adGroupTools = []Tool{
	{Name: "list_ad_groups", Handler: listAdGroups},
	{Name: "get_ad_group", Handler: getAdGroup},
	{Name: "create_ad_group", Writes: true, Handler: createAdGroup},
	{Name: "update_ad_group", Writes: true, Handler: updateAdGroup},
	{Name: "set_ad_group_state", Writes: true, Destructive: true, Handler: setAdGroupState},
}

var productSetFilterFields = map[string]bool{
	"title": true, "body": true, "item_id": true, "offer_id": true, "price": true, "target_url": true,
	"image_url": true, "product_category": true, "brand": true, "seller_name": true,
	"external_seller_id": true, "star_rating": true, "condition": true, "age_group": true,
}

var productSetOperators = []string{"in", "not_in", "gt", "gte", "lt", "lte", "contains", "not_contains", "starts_with"}

func productSetPayload(value any) (map[string]any, error) {
	productSet, err := coerceMapping(value, "product_set")
	if err != nil {
		return nil, err
	}
	if err := validateNonEmpty("product_set.product_feed_id", productSet["product_feed_id"], 1, 255); err != nil {
		return nil, err
	}
	payload := map[string]any{"product_feed_id": strings.TrimSpace(stringify(productSet["product_feed_id"]))}
	if productSet["filters"] == nil {
		return payload, nil
	}
	filters, err := coerceList(productSet["filters"], "product_set.filters")
	if err != nil {
		return nil, err
	}
	fields := map[string]bool{}
	out := []any{}
	for i, item := range filters {
		filter, isMap := item.(map[string]any)
		if !isMap {
			return nil, errorf("product_set.filters[%d] must be an object.", i)
		}
		field, _ := filter["field"].(string)
		field = strings.TrimSpace(field)
		if !productSetFilterFields[field] && !strings.HasPrefix(field, "ads_metadata.") {
			return nil, errorf("product_set.filters[%d].field is not supported.", i)
		}
		if fields[field] {
			return nil, UserError("product_set.filters must not repeat the same field.")
		}
		fields[field] = true
		operator, _ := filter["operator"].(string)
		operator = strings.TrimSpace(operator)
		if err := validateOption("product_set filter operator", operator, productSetOperators...); err != nil {
			return nil, err
		}
		if slices.Contains([]string{"gt", "gte", "lt", "lte"}, operator) && field != "price" && field != "star_rating" {
			return nil, UserError("product_set comparison filters (gt, gte, lt, lte) may only use price or star_rating.")
		}
		if filter["values"] == nil {
			return nil, errorf("product_set.filters[%d].values is required.", i)
		}
		values, err := coerceStringList(filter["values"], fmt.Sprintf("product_set.filters[%d].values", i))
		if err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"field": field, "operator": operator, "values": values})
	}
	payload["filters"] = out
	return payload, nil
}

func adGroupFloatRange(name string, value, minimum, maximum float64) error {
	if math.IsNaN(value) || value < minimum || value > maximum {
		return errorf("%s must be between %s and %s.", name, formatNumber(minimum), formatNumber(maximum))
	}
	return nil
}

// Bid limits of BiddingConfigParams.max_bid_micros (1 to 30400000000000 micros).
const maxBidUSD = 30_400_000

var biddingStrategies = []string{"fixed_bid", "maximize_clicks", "maximize_conversions", "target_cpc", "target_cpa"}

// biddingConfigPayload validates the bidding fields; ok is false when none were given.
func biddingConfigPayload(a Args) (cfg map[string]any, ok bool, err error) {
	keys := []string{"billing_event", "strategy", "max_bid_usd", "target_usd", "custom_audience_bid_multipliers"}
	if !slices.ContainsFunc(keys, a.Has) {
		return nil, false, nil
	}
	billing := a.Str("billing_event")
	if billing != "impression" && billing != "click" {
		return nil, false, UserError("billing_event (impression or click) is required with any bidding field.")
	}
	cfg = map[string]any{"billing_event_type": billing}
	strategy := a.Str("strategy")
	if a.Has("strategy") {
		if err := validateOption("strategy", strategy, biddingStrategies...); err != nil {
			return nil, false, err
		}
		cfg["strategy"] = strategy
	}
	maximize := strings.HasPrefix(strategy, "maximize_")
	target := strings.HasPrefix(strategy, "target_")
	if (maximize || target) && billing != "click" {
		return nil, false, errorf("strategy %s requires billing_event='click'.", strategy)
	}
	if a.Has("max_bid_usd") {
		if maximize || target {
			return nil, false, errorf("max_bid_usd must be omitted for strategy %s.", strategy)
		}
		bid := a.Num("max_bid_usd", 0)
		if err := adGroupFloatRange("max_bid_usd", bid, 0.000001, maxBidUSD); err != nil {
			return nil, false, err
		}
		cfg["max_bid_micros"] = usdToMicros(bid)
	} else if strategy == "fixed_bid" {
		return nil, false, UserError("strategy fixed_bid requires max_bid_usd.")
	}
	if a.Has("target_usd") {
		if !target {
			return nil, false, UserError("target_usd is only valid with strategy target_cpc or target_cpa.")
		}
		amount := a.Num("target_usd", 0)
		if err := adGroupFloatRange("target_usd", amount, 0.000001, maxBidUSD); err != nil {
			return nil, false, err
		}
		cfg["target_micros"] = usdToMicros(amount)
	} else if target {
		return nil, false, errorf("strategy %s requires target_usd.", strategy)
	}
	if a.Has("custom_audience_bid_multipliers") {
		multipliers, err := bidMultipliers(a["custom_audience_bid_multipliers"])
		if err != nil {
			return nil, false, err
		}
		if len(multipliers) > 0 && (maximize || target) {
			return nil, false, UserError("custom_audience_bid_multipliers can only be used with fixed bids.")
		}
		cfg["custom_audience_bid_multipliers"] = multipliers
	}
	return cfg, true, nil
}

// bidMultipliers converts {custom_audience_id, bid_multiplier} items (0.1 to 10) to micros; [] clears.
func bidMultipliers(value any) ([]any, error) {
	items, err := coerceList(value, "custom_audience_bid_multipliers")
	if err != nil {
		return nil, err
	}
	out := []any{}
	for i, item := range items {
		m, isMap := item.(map[string]any)
		if !isMap {
			return nil, errorf("custom_audience_bid_multipliers[%d] must be an object.", i)
		}
		if err := validateNonEmpty("custom_audience_bid_multipliers.custom_audience_id", m["custom_audience_id"], 1, 255); err != nil {
			return nil, err
		}
		multiplier := toNumber(m["bid_multiplier"])
		if err := adGroupFloatRange("custom_audience_bid_multipliers.bid_multiplier", multiplier, 0.1, 10); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"custom_audience_id":    strings.TrimSpace(stringify(m["custom_audience_id"])),
			"bid_multiplier_micros": usdToMicros(multiplier),
		})
	}
	return out, nil
}

// buildAdGroupBody validates ad group fields; create enables create-only rules.
func (s *Server) buildAdGroupBody(a Args, create bool) (map[string]any, error) {
	body := map[string]any{}
	if create {
		if err := requireID(a, "campaign_id"); err != nil {
			return nil, err
		}
		body["campaign_id"] = a["campaign_id"]
	}
	if a.Has("name") {
		if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
			return nil, err
		}
		body["name"] = strings.TrimSpace(a.Str("name"))
	} else if create {
		return nil, UserError("name is required.")
	}
	if v, present := a["description"]; present && (v != nil || !create) {
		if _, isString := v.(string); v != nil && !isString {
			return nil, UserError("description must be a string.")
		}
		body["description"] = v
	}
	status, hasStatus := a.Str("status"), a.Has("status")
	if !hasStatus && create {
		status, hasStatus = "paused", true
	}
	if hasStatus {
		if status != "active" && status != "paused" && status != "archived" {
			return nil, UserError("status must be active, paused, or archived.")
		}
		context := "update_ad_group"
		if create {
			context = "create_ad_group"
		}
		if err := rejectActivationStatus(status, context); err != nil {
			return nil, err
		}
		if create && status != "paused" {
			return nil, UserError("Create tools only create paused ad groups. Use set_ad_group_state after review.")
		}
		body["status"] = status
	}
	bidding, hasBidding, err := biddingConfigPayload(a)
	if err != nil {
		return nil, err
	}
	if hasBidding {
		body["bidding_config"] = bidding
	} else if create {
		return nil, UserError("billing_event is required.")
	}
	if a.Has("context_hints") {
		hints, err := coerceStringList(a["context_hints"], "context_hints")
		if err != nil {
			return nil, err
		}
		if len(hints) > 2000 {
			return nil, UserError("context_hints accepts at most 2000 hints.")
		}
		if hints == nil {
			hints = []string{}
		}
		body["context_hints"] = hints
	}
	if v, present := a["product_set"]; present && (v != nil || !create) {
		if v == nil {
			body["product_set"] = nil
		} else {
			productSet, err := productSetPayload(v)
			if err != nil {
				return nil, err
			}
			body["product_set"] = productSet
		}
	}
	if err := landingPagePayload(a, body, create); err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, UserError("Provide at least one field to update.")
	}
	return body, nil
}

func listAdGroups(ctx context.Context, s *Server, a Args) (string, error) {
	params, err := listParams(a)
	if err != nil {
		return "", err
	}
	if a.Has("campaign_id") {
		if err := requireID(a, "campaign_id"); err != nil {
			return "", err
		}
		params["campaign_id"] = a["campaign_id"]
	}
	if err := listFilters(a, params); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ad_groups", params) })
}

func getAdGroup(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_group_id"); err != nil {
		return "", err
	}
	params, err := getParams(a)
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ad_groups/"+pathID(a, "ad_group_id"), params) })
}

func createAdGroup(ctx context.Context, s *Server, a Args) (string, error) {
	body, err := s.buildAdGroupBody(a, true)
	if err != nil {
		return "", err
	}
	key, err := validateIdempotencyKey(a["idempotency_key"])
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Post(ctx, "/ad_groups", body, key) })
}

func updateAdGroup(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_group_id"); err != nil {
		return "", err
	}
	body, err := s.buildAdGroupBody(a, false)
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Post(ctx, "/ad_groups/"+pathID(a, "ad_group_id"), body, "")
	})
}

func setAdGroupState(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_group_id"); err != nil {
		return "", err
	}
	state := a.StrOr("state", "undefined")
	if err := validateOption("state", state, "activate", "pause", "archive"); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Post(ctx, "/ad_groups/"+pathID(a, "ad_group_id")+"/"+state, nil, "")
	})
}
