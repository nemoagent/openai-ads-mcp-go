package ads

import (
	"context"
	"slices"
	"strings"
)

var campaignTools = []Tool{
	{Name: "list_campaigns", Handler: listCampaigns},
	{Name: "get_campaign", Handler: getCampaign},
	{Name: "create_campaign", Writes: true, Destructive: true, Handler: createCampaign},
	{Name: "update_campaign", Writes: true, Destructive: true, Handler: updateCampaign},
	{Name: "set_campaign_state", Writes: true, Destructive: true, Handler: setCampaignState},
}

var campaignPlatforms = []string{"ios_app", "android_app", "web", "desktop_web", "ios_web", "android_web"}

// createOnlyCampaignFields cannot be sent to UpdateCampaign.
var createOnlyCampaignFields = []string{"bidding_type", "objective", "billing_event_type", "mode", "product_feed_id", "business_agent_id"}

// locationEntries turns ids or objects into TargetingGeoLocationParams.
func locationEntries(value any, name string) ([]any, error) {
	entries, err := coerceList(value, name)
	if err != nil || entries == nil {
		return nil, err
	}
	if len(entries) > 2500 {
		return nil, errorf("%s accepts at most 2500 locations.", name)
	}
	out := []any{}
	for _, entry := range entries {
		switch v := entry.(type) {
		case string:
			out = append(out, map[string]any{"id": v})
		case map[string]any:
			if !(Args(v)).Truthy("id") {
				return nil, errorf("Each %s object must include id.", name)
			}
			out = append(out, v)
		default:
			return nil, errorf("%s must contain location ids or objects.", name)
		}
	}
	return out, nil
}

// geoPayload builds a TargetingGeoLocationsParams from location entries and ISO country codes.
func geoPayload(include any, countries any, includeName, countriesName string) (map[string]any, error) {
	geo := map[string]any{}
	entries, err := locationEntries(include, includeName)
	if err != nil {
		return nil, err
	}
	if entries != nil {
		geo["include"] = entries
	}
	codes, err := coerceStringList(countries, countriesName)
	if err != nil {
		return nil, err
	}
	for i, code := range codes {
		if len(code) != 2 {
			return nil, errorf("%s must contain ISO 3166-1 alpha-2 codes such as US.", countriesName)
		}
		codes[i] = strings.ToUpper(code)
	}
	if codes != nil {
		geo["countries"] = codes
	}
	if len(geo) == 0 {
		return nil, nil
	}
	return geo, nil
}

// targetingPayload builds the campaign targeting object. set is false when no targeting field was given;
// a nil targeting with set=true clears all targeting.
func targetingPayload(a Args, create bool) (targeting any, set bool, err error) {
	if a.True("clear_targeting") {
		if create {
			return nil, false, UserError("clear_targeting is only valid on update_campaign.")
		}
		return nil, true, nil
	}
	t := map[string]any{}
	for _, g := range []struct{ key, include, countries string }{
		{"locations", "locations", "countries"},
		{"excluded_locations", "excluded_locations", "excluded_countries"},
	} {
		geo, err := geoPayload(a[g.include], a[g.countries], g.include, g.countries)
		if err != nil {
			return nil, false, err
		}
		if geo != nil {
			t[g.key] = geo
		}
	}
	audiences := map[string][]string{}
	for _, g := range []struct{ key, arg string }{
		{"custom_audiences", "custom_audience_ids"},
		{"excluded_custom_audiences", "excluded_custom_audience_ids"},
	} {
		ids, err := coerceStringList(a[g.arg], g.arg)
		if err != nil {
			return nil, false, err
		}
		if ids != nil {
			t[g.key] = map[string]any{"ids": ids}
			audiences[g.key] = ids
		}
	}
	for _, id := range audiences["custom_audiences"] {
		if slices.Contains(audiences["excluded_custom_audiences"], id) {
			return nil, false, errorf("Audience %s cannot be both included and excluded.", id)
		}
	}
	if v, present := a["platforms"]; present {
		if v == nil {
			if !create {
				t["platforms"] = nil
			}
		} else {
			platforms, err := coerceStringList(v, "platforms")
			if err != nil {
				return nil, false, err
			}
			if len(platforms) == 0 {
				return nil, false, UserError("platforms must include at least one platform. On update_campaign, pass null to clear the restriction.")
			}
			for _, p := range platforms {
				if err := validateOption("platforms", p, campaignPlatforms...); err != nil {
					return nil, false, err
				}
			}
			t["platforms"] = map[string]any{"included": platforms}
		}
	}
	return t, len(t) > 0, nil
}

// landingPagePayload validates LandingPageConfigurationParams; nil clears it on update.
func landingPagePayload(a Args, body map[string]any, create bool) error {
	v, present := a["landing_page_configuration"]
	if !present || (v == nil && create) {
		return nil
	}
	if v == nil {
		body["landing_page_configuration"] = nil
		return nil
	}
	cfg, err := coerceMapping(v, "landing_page_configuration")
	if err != nil {
		return err
	}
	for k, val := range cfg {
		if k != "query_string_template" {
			return errorf("landing_page_configuration.%s is not supported.", k)
		}
		if s, ok := val.(string); !ok || len(s) > 2048 {
			return UserError("landing_page_configuration.query_string_template must be a string of at most 2048 characters.")
		}
	}
	body["landing_page_configuration"] = cfg
	return nil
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
	budget := map[string]any{}
	for _, f := range []struct{ arg, field string }{
		{"budget_usd", "lifetime_spend_limit_micros"},
		{"daily_budget_usd", "daily_spend_limit_micros"},
	} {
		if !a.Has(f.arg) {
			continue
		}
		usd := a.Num(f.arg, 0)
		if err := budgetGuard(usd, s.Config.BudgetCeilingUSD, a.True("confirm_budget")); err != nil {
			return nil, UserError(strings.Replace(err.Error(), "budget_usd", f.arg, 1))
		}
		budget[f.field] = usdToMicros(usd)
	}
	switch {
	case len(budget) > 1:
		return nil, UserError("Provide only one of budget_usd (lifetime) or daily_budget_usd.")
	case len(budget) == 1:
		body["budget"] = budget
	case create:
		return nil, UserError("budget_usd or daily_budget_usd is required.")
	}
	if v, present := a["description"]; present && (v != nil || !create) {
		if _, isString := v.(string); v != nil && !isString {
			return nil, UserError("description must be a string.")
		}
		body["description"] = v
	}
	for _, k := range []string{"start_time", "end_time"} {
		if err := validateUnixTime(k, a[k]); err != nil {
			return nil, err
		}
		if a.Has(k) {
			body[k] = a.Num(k, 0)
		} else if _, present := a[k]; present && !create {
			body[k] = nil
		}
	}
	if a.Has("start_time") && a.Has("end_time") && a.Num("end_time", 0) <= a.Num("start_time", 0) {
		return nil, UserError("end_time must be after start_time.")
	}
	if !create {
		for _, k := range createOnlyCampaignFields {
			if a.Has(k) {
				return nil, errorf("%s cannot be changed after campaign creation.", k)
			}
		}
	}
	for _, o := range []struct {
		key     string
		allowed []string
	}{
		{"mode", []string{"product_feed", "business_agent"}},
		{"bidding_type", []string{"impressions", "clicks", "conversions"}},
		{"objective", []string{"reach", "clicks", "conversions"}},
		{"billing_event_type", []string{"impression", "click"}},
	} {
		if a.Has(o.key) {
			if err := validateOption(o.key, a.Str(o.key), o.allowed...); err != nil {
				return nil, err
			}
			body[o.key] = a.Str(o.key)
		}
	}
	for _, k := range []string{"product_feed_id", "business_agent_id"} {
		if a.Has(k) {
			if err := validateNonEmpty(k, a[k], 1, 255); err != nil {
				return nil, err
			}
			body[k] = strings.TrimSpace(a.Str(k))
		}
	}
	if a.Has("product_feed_id") && a.Str("mode") != "product_feed" {
		return nil, UserError("product_feed_id requires mode='product_feed'.")
	}
	if a.Has("business_agent_id") && a.Str("mode") != "business_agent" {
		return nil, UserError("business_agent_id requires mode='business_agent'.")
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
	if create && a.Str("bidding_type") == "conversions" {
		if ids == nil {
			return nil, UserError("bidding_type='conversions' requires exactly one conversion_event_setting_ids value.")
		}
	} else if create && ids != nil {
		return nil, UserError("conversion_event_setting_ids requires bidding_type='conversions' when creating a campaign.")
	}
	targeting, set, err := targetingPayload(a, create)
	if err != nil {
		return nil, err
	}
	if set {
		body["targeting"] = targeting
	}
	if err := landingPagePayload(a, body, create); err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, UserError("Provide at least one field to update.")
	}
	return body, nil
}

// listFilters adds the name and include filters shared by campaign and ad group lists.
func listFilters(a Args, params map[string]any) error {
	if a.Has("name") {
		if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
			return err
		}
		params["name"] = strings.TrimSpace(a.Str("name"))
	}
	include, err := getParams(a)
	for k, v := range include {
		params[k] = v
	}
	return err
}

// servingIssuesInclude validates the include list (serving_issues) of list and get calls.
func servingIssuesInclude(a Args) ([]string, error) {
	include, err := coerceStringList(a["include"], "include")
	if err != nil {
		return nil, err
	}
	for _, v := range include {
		if err := validateOption("include", v, "serving_issues"); err != nil {
			return nil, err
		}
	}
	return include, nil
}

// getParams returns the query of get calls: only include[], nil when absent.
func getParams(a Args) (map[string]any, error) {
	include, err := servingIssuesInclude(a)
	if err != nil || include == nil {
		return nil, err
	}
	return map[string]any{"include[]": include}, nil
}

func listCampaigns(ctx context.Context, s *Server, a Args) (string, error) {
	params, err := listParams(a)
	if err != nil {
		return "", err
	}
	if err := listFilters(a, params); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/campaigns", params) })
}

func getCampaign(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "campaign_id"); err != nil {
		return "", err
	}
	params, err := getParams(a)
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/campaigns/"+pathID(a, "campaign_id"), params) })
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
