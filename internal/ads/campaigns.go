package ads

import (
	"context"
	"strings"
)

var campaignTools = []Tool{
	{Name: "list_campaigns", Handler: listCampaigns},
	{Name: "get_campaign", Handler: getCampaign},
	{Name: "create_campaign", Writes: true, Destructive: true, Handler: createCampaign},
	{Name: "update_campaign", Writes: true, Destructive: true, Handler: updateCampaign},
	{Name: "set_campaign_state", Writes: true, Destructive: true, Handler: setCampaignState},
}

func locationsPayload(locations any) (map[string]any, error) {
	if locations == nil {
		return nil, nil
	}
	entries, err := coerceList(locations, "locations")
	if err != nil {
		return nil, err
	}
	include := []any{}
	for _, entry := range entries {
		switch v := entry.(type) {
		case string:
			include = append(include, map[string]any{"id": v})
		case map[string]any:
			if !(Args(v)).Truthy("id") {
				return nil, UserError("Each location object must include id.")
			}
			include = append(include, v)
		default:
			return nil, UserError("locations must contain location ids or objects.")
		}
	}
	return map[string]any{"locations": map[string]any{"include": include}}, nil
}

// buildCampaignBody validates campaign fields; create enables create-only rules.
func (s *Server) buildCampaignBody(a Args, create bool) (map[string]any, error) {
	body := map[string]any{}
	if a.Has("name") {
		if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
			return nil, err
		}
		body["name"] = strings.TrimSpace(a.Str("name"))
	} else if create {
		return nil, UserError("name is required.")
	}
	status := a.Str("status")
	if create && status == "" {
		status = "paused"
	}
	if status != "" {
		if status != "active" && status != "paused" && status != "archived" {
			return nil, UserError("status must be active, paused, or archived.")
		}
		context := "update_campaign"
		if create {
			context = "create_campaign"
		}
		if err := rejectActivationStatus(status, context); err != nil {
			return nil, err
		}
		if create && status != "paused" {
			return nil, UserError("Create tools only create paused campaigns. Use set_campaign_state after review.")
		}
		body["status"] = status
	}
	if a.Has("budget_usd") {
		budget := a.Num("budget_usd", 0)
		if err := budgetGuard(budget, s.Config.BudgetCeilingUSD, a.True("confirm_budget")); err != nil {
			return nil, err
		}
		body["budget"] = map[string]any{"lifetime_spend_limit_micros": usdToMicros(budget)}
	} else if create {
		return nil, UserError("budget_usd is required.")
	}
	if _, present := a["description"]; present {
		body["description"] = a["description"]
	}
	if err := validateUnixTime("start_time", a["start_time"]); err != nil {
		return nil, err
	}
	if err := validateUnixTime("end_time", a["end_time"]); err != nil {
		return nil, err
	}
	if a.Has("start_time") {
		body["start_time"] = a.Num("start_time", 0)
	}
	if a.Has("end_time") {
		body["end_time"] = a.Num("end_time", 0)
	}
	if a.Has("start_time") && a.Has("end_time") && a.Num("end_time", 0) <= a.Num("start_time", 0) {
		return nil, UserError("end_time must be after start_time.")
	}
	mode := a.Str("mode")
	if a.Has("mode") {
		if !create {
			return nil, UserError("mode cannot be changed after campaign creation.")
		}
		if mode != "product_feed" {
			return nil, UserError("mode must be product_feed when provided.")
		}
		body["mode"] = mode
	}
	bidding := a.Str("bidding_type")
	if a.Has("bidding_type") {
		if !create {
			return nil, UserError("bidding_type cannot be changed after campaign creation.")
		}
		if bidding != "impressions" && bidding != "clicks" && bidding != "conversions" {
			return nil, UserError("bidding_type must be impressions, clicks, or conversions.")
		}
		body["bidding_type"] = bidding
	}
	ids, err := coerceStringList(a["conversion_event_setting_ids"], "conversion_event_setting_ids")
	if err != nil {
		return nil, err
	}
	if ids != nil {
		if len(ids) != 1 {
			return nil, UserError("conversion_event_setting_ids must contain exactly one event setting id.")
		}
		body["conversion_event_setting_ids"] = ids
	}
	if create && bidding == "conversions" {
		if mode == "product_feed" {
			return nil, UserError("Conversion-optimized campaigns cannot use product_feed mode.")
		}
		if ids == nil {
			return nil, UserError("bidding_type='conversions' requires exactly one conversion_event_setting_ids value.")
		}
	} else if create && ids != nil {
		return nil, UserError("conversion_event_setting_ids requires bidding_type='conversions' when creating a campaign.")
	}
	targeting, err := locationsPayload(a["locations"])
	if err != nil {
		return nil, err
	}
	if targeting != nil {
		body["targeting"] = targeting
	}
	if len(body) == 0 {
		return nil, UserError("Provide at least one field to update.")
	}
	return body, nil
}

func listCampaigns(ctx context.Context, s *Server, a Args) (string, error) {
	params, err := listParams(a)
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/campaigns", params) })
}

func getCampaign(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "campaign_id"); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/campaigns/"+pathID(a, "campaign_id"), nil) })
}

func createCampaign(ctx context.Context, s *Server, a Args) (string, error) {
	body, err := s.buildCampaignBody(a, true)
	if err != nil {
		return "", err
	}
	key, err := validateIdempotencyKey(a["idempotency_key"])
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Post(ctx, "/campaigns", body, key) })
}

func updateCampaign(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "campaign_id"); err != nil {
		return "", err
	}
	body, err := s.buildCampaignBody(a, false)
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Post(ctx, "/campaigns/"+pathID(a, "campaign_id"), body, "")
	})
}

func setCampaignState(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "campaign_id"); err != nil {
		return "", err
	}
	state := a.StrOr("state", "undefined")
	if err := validateOption("state", state, "activate", "pause", "archive"); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Post(ctx, "/campaigns/"+pathID(a, "campaign_id")+"/"+state, nil, "")
	})
}
