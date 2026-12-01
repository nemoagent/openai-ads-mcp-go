package ads

import (
	"reflect"
	"testing"
)

func TestCreateCampaignFullSpec(t *testing.T) {
	s, f := newTestServer(Config{})
	args := map[string]any{
		"name": "Spring launch", "daily_budget_usd": 50, "bidding_type": "clicks", "objective": "clicks",
		"billing_event_type": "click", "mode": "product_feed", "product_feed_id": "fd_1",
		"description": "d", "start_time": 1735689600, "end_time": 1738368000,
		"countries": []any{"us"}, "locations": []any{"2000043", map[string]any{"id": "3000194", "name": "SF"}},
		"excluded_locations": []any{"2000044"}, "excluded_countries": []any{"CA"},
		"custom_audience_ids": []any{"caud_1"}, "excluded_custom_audience_ids": []any{"caud_2"},
		"platforms": []any{"ios_web", "android_web"}, "landing_page_configuration": map[string]any{"query_string_template": "utm=x"},
	}
	if out, isErr := run(t, s, "create_campaign", args); isErr {
		t.Fatalf("create failed: %v", out)
	}
	want := map[string]any{
		"name": "Spring launch", "status": "paused", "budget": map[string]any{"daily_spend_limit_micros": int64(50_000_000)},
		"bidding_type": "clicks", "objective": "clicks", "billing_event_type": "click", "mode": "product_feed", "product_feed_id": "fd_1",
		"description": "d", "start_time": 1735689600.0, "end_time": 1738368000.0,
		"targeting": map[string]any{
			"locations": map[string]any{
				"include":   []any{map[string]any{"id": "2000043"}, map[string]any{"id": "3000194", "name": "SF"}},
				"countries": []string{"US"},
			},
			"excluded_locations":        map[string]any{"include": []any{map[string]any{"id": "2000044"}}, "countries": []string{"CA"}},
			"custom_audiences":          map[string]any{"ids": []string{"caud_1"}},
			"excluded_custom_audiences": map[string]any{"ids": []string{"caud_2"}},
			"platforms":                 map[string]any{"included": []string{"ios_web", "android_web"}},
		},
		"landing_page_configuration": map[string]any{"query_string_template": "utm=x"},
	}
	if got := f.last(t).Body; !reflect.DeepEqual(got, want) {
		t.Errorf("body = %#v\nwant   %#v", got, want)
	}
}

func TestCampaignBudgetValidation(t *testing.T) {
	s, _ := newTestServer(Config{BudgetCeilingUSD: 10})
	base := func(extra map[string]any) map[string]any {
		a := map[string]any{"name": "Launch test"}
		for k, v := range extra {
			a[k] = v
		}
		return a
	}
	wantError(t, s, "create_campaign", base(nil), "budget_usd or daily_budget_usd is required.")
	wantError(t, s, "create_campaign", base(map[string]any{"budget_usd": 5, "daily_budget_usd": 5}), "Provide only one of budget_usd (lifetime) or daily_budget_usd.")
	wantError(t, s, "create_campaign", base(map[string]any{"daily_budget_usd": 0.5}), "daily_budget_usd must be at least 1.00 USD.")
	wantError(t, s, "create_campaign", base(map[string]any{"daily_budget_usd": 50}),
		"daily_budget_usd is 50, above the configured ceiling of 10 USD. Pass confirm_budget=True to confirm this spend limit.")
	wantError(t, s, "update_campaign", map[string]any{"campaign_id": "c1", "daily_budget_usd": 50},
		"daily_budget_usd is 50, above the configured ceiling of 10 USD. Pass confirm_budget=True to confirm this spend limit.")
	wantError(t, s, "build_campaign", map[string]any{"name": "Tree test", "daily_budget_usd": 50,
		"ad_group": map[string]any{"name": "Group", "billing_event": "click", "max_bid_usd": 1}, "ads": []any{map[string]any{}}},
		"daily_budget_usd is 50, above the configured ceiling of 10 USD. Pass confirm_budget=True to confirm this spend limit.")
}

func TestCampaignValidation(t *testing.T) {
	s, f := newTestServer(Config{})
	ok := map[string]any{"name": "Launch test", "budget_usd": 5}
	with := func(k string, v any) map[string]any {
		a := map[string]any{}
		for key, val := range ok {
			a[key] = val
		}
		a[k] = v
		return a
	}
	wantError(t, s, "create_campaign", with("mode", "feed"), "Invalid mode: feed. Allowed values: business_agent, product_feed.")
	wantError(t, s, "create_campaign", with("product_feed_id", "fd_1"), "product_feed_id requires mode='product_feed'.")
	wantError(t, s, "create_campaign", with("business_agent_id", "ba_1"), "business_agent_id requires mode='business_agent'.")
	wantError(t, s, "create_campaign", with("platforms", []any{"tv"}), "Invalid platforms: tv. Allowed values: android_app, android_web, desktop_web, ios_app, ios_web, web.")
	wantError(t, s, "create_campaign", with("platforms", []any{}), "platforms must include at least one platform. On update_campaign, pass null to clear the restriction.")
	wantError(t, s, "create_campaign", with("countries", []any{"USA"}), "countries must contain ISO 3166-1 alpha-2 codes such as US.")
	wantError(t, s, "create_campaign", with("landing_page_configuration", map[string]any{"x": "y"}), "landing_page_configuration.x is not supported.")
	wantError(t, s, "create_campaign", map[string]any{"name": "Launch test", "budget_usd": 5, "custom_audience_ids": []any{"a"}, "excluded_custom_audience_ids": []any{"a"}},
		"Audience a cannot be both included and excluded.")
	wantError(t, s, "update_campaign", map[string]any{"campaign_id": "c1", "objective": "reach"}, "objective cannot be changed after campaign creation.")
	wantError(t, s, "update_campaign", map[string]any{"campaign_id": "c1", "mode": "product_feed"}, "mode cannot be changed after campaign creation.")
	if len(f.calls) != 0 {
		t.Fatalf("invalid requests reached upstream: %v", f.calls)
	}
}

func TestUpdateCampaignClears(t *testing.T) {
	s, f := newTestServer(Config{})
	args := map[string]any{"campaign_id": "c1", "description": nil, "start_time": nil, "end_time": nil,
		"platforms": nil, "landing_page_configuration": nil, "daily_budget_usd": 75}
	if out, isErr := run(t, s, "update_campaign", args); isErr {
		t.Fatalf("update failed: %v", out)
	}
	got := f.last(t)
	want := map[string]any{"description": nil, "start_time": nil, "end_time": nil, "landing_page_configuration": nil,
		"targeting": map[string]any{"platforms": nil}, "budget": map[string]any{"daily_spend_limit_micros": int64(75_000_000)}}
	if got.Path != "/campaigns/c1" || !reflect.DeepEqual(got.Body, want) {
		t.Errorf("call = %#v", got)
	}
	if _, isErr := run(t, s, "update_campaign", map[string]any{"campaign_id": "c1", "clear_targeting": true}); isErr {
		t.Fatal("clear_targeting failed")
	}
	if b := f.last(t).Body; !reflect.DeepEqual(b, map[string]any{"targeting": nil}) {
		t.Errorf("body = %#v", b)
	}
}

func TestCampaignListAndGetParams(t *testing.T) {
	s, f := newTestServer(Config{})
	run(t, s, "list_campaigns", map[string]any{"name": " Spring ", "include": []any{"serving_issues"}})
	want := map[string]any{"limit": "20", "order": "desc", "name": "Spring", "include[]": []string{"serving_issues"}}
	if got := f.last(t); got.Path != "/campaigns" || !reflect.DeepEqual(got.Params, want) {
		t.Errorf("list call = %#v", got)
	}
	run(t, s, "get_campaign", map[string]any{"campaign_id": "c1", "include": "serving_issues"})
	if got := f.last(t); got.Path != "/campaigns/c1" || !reflect.DeepEqual(got.Params, map[string]any{"include[]": []string{"serving_issues"}}) {
		t.Errorf("get call = %#v", got)
	}
	wantError(t, s, "list_campaigns", map[string]any{"include": []any{"other"}}, "Invalid include: other. Allowed values: serving_issues.")
	wantError(t, s, "list_campaigns", map[string]any{"name": "ab"}, "name must be 3-1000 characters.")
}

func TestAdGroupBidding(t *testing.T) {
	s, f := newTestServer(Config{})
	create := func(extra map[string]any) map[string]any {
		a := map[string]any{"campaign_id": "c1", "name": "Group one"}
		for k, v := range extra {
			a[k] = v
		}
		out, isErr := run(t, s, "create_ad_group", a)
		if isErr {
			return out
		}
		return nil
	}
	tests := []struct {
		name string
		args map[string]any
		want map[string]any
	}{
		{"fixed", map[string]any{"billing_event": "click", "strategy": "fixed_bid", "max_bid_usd": 150.5,
			"custom_audience_bid_multipliers": []any{map[string]any{"custom_audience_id": "caud_1", "bid_multiplier": 1.5}}},
			map[string]any{"billing_event_type": "click", "strategy": "fixed_bid", "max_bid_micros": int64(150_500_000),
				"custom_audience_bid_multipliers": []any{map[string]any{"custom_audience_id": "caud_1", "bid_multiplier_micros": int64(1_500_000)}}}},
		{"autobid", map[string]any{"billing_event": "impression"}, map[string]any{"billing_event_type": "impression"}},
		{"maximize", map[string]any{"billing_event": "click", "strategy": "maximize_clicks", "custom_audience_bid_multipliers": []any{}},
			map[string]any{"billing_event_type": "click", "strategy": "maximize_clicks", "custom_audience_bid_multipliers": []any{}}},
		{"target", map[string]any{"billing_event": "click", "strategy": "target_cpa", "target_usd": 100},
			map[string]any{"billing_event_type": "click", "strategy": "target_cpa", "target_micros": int64(100_000_000)}},
	}
	for _, tc := range tests {
		if out := create(tc.args); out != nil {
			t.Fatalf("%s: %v", tc.name, out)
		}
		if got := f.last(t).Body["bidding_config"]; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: bidding_config = %#v", tc.name, got)
		}
	}
	bad := []struct {
		args map[string]any
		msg  string
	}{
		{map[string]any{"billing_event": "click", "strategy": "maximize_clicks", "max_bid_usd": 1}, "max_bid_usd must be omitted for strategy maximize_clicks."},
		{map[string]any{"billing_event": "impression", "strategy": "maximize_conversions"}, "strategy maximize_conversions requires billing_event='click'."},
		{map[string]any{"billing_event": "click", "strategy": "fixed_bid"}, "strategy fixed_bid requires max_bid_usd."},
		{map[string]any{"billing_event": "click", "strategy": "target_cpc"}, "strategy target_cpc requires target_usd."},
		{map[string]any{"billing_event": "click", "target_usd": 1}, "target_usd is only valid with strategy target_cpc or target_cpa."},
		{map[string]any{"billing_event": "click", "strategy": "bogus"}, "Invalid strategy: bogus. Allowed values: fixed_bid, maximize_clicks, maximize_conversions, target_cpa, target_cpc."},
		{map[string]any{"billing_event": "click", "max_bid_usd": 30_400_001}, "max_bid_usd must be between 0.000001 and 30400000."},
		{map[string]any{"max_bid_usd": 1}, "billing_event (impression or click) is required with any bidding field."},
		{map[string]any{"billing_event": "click", "strategy": "maximize_clicks", "custom_audience_bid_multipliers": []any{map[string]any{"custom_audience_id": "a", "bid_multiplier": 2}}},
			"custom_audience_bid_multipliers can only be used with fixed bids."},
		{map[string]any{"billing_event": "click", "custom_audience_bid_multipliers": []any{map[string]any{"custom_audience_id": "a", "bid_multiplier": 11}}},
			"custom_audience_bid_multipliers.bid_multiplier must be between 0.1 and 10."},
	}
	n := len(f.calls)
	for _, tc := range bad {
		a := map[string]any{"campaign_id": "c1", "name": "Group one"}
		for k, v := range tc.args {
			a[k] = v
		}
		wantError(t, s, "create_ad_group", a, tc.msg)
	}
	wantError(t, s, "create_ad_group", map[string]any{"campaign_id": "c1", "name": "Group one"}, "billing_event is required.")
	if len(f.calls) != n {
		t.Fatalf("invalid requests reached upstream")
	}
	// A 1000 USD bid used to be rejected by the invented 100 USD cap.
	if out := create(map[string]any{"billing_event": "click", "max_bid_usd": 1000}); out != nil {
		t.Fatalf("large bid rejected: %v", out)
	}
}

func TestAdGroupUpdateFields(t *testing.T) {
	s, f := newTestServer(Config{})
	args := map[string]any{"ad_group_id": "ag1", "description": nil, "context_hints": []any{}, "product_set": nil,
		"landing_page_configuration": nil, "billing_event": "click", "max_bid_usd": 3}
	if out, isErr := run(t, s, "update_ad_group", args); isErr {
		t.Fatalf("update failed: %v", out)
	}
	want := map[string]any{"description": nil, "context_hints": []string{}, "product_set": nil, "landing_page_configuration": nil,
		"bidding_config": map[string]any{"billing_event_type": "click", "max_bid_micros": int64(3_000_000)}}
	if got := f.last(t); got.Path != "/ad_groups/ag1" || !reflect.DeepEqual(got.Body, want) {
		t.Errorf("call = %#v", got)
	}
	hints := make([]any, 2001)
	for i := range hints {
		hints[i] = "h"
	}
	wantError(t, s, "update_ad_group", map[string]any{"ad_group_id": "ag1", "context_hints": hints}, "context_hints accepts at most 2000 hints.")
	wantError(t, s, "update_ad_group", map[string]any{"ad_group_id": "ag1"}, "Provide at least one field to update.")
}

func TestProductSetFilters(t *testing.T) {
	s, f := newTestServer(Config{})
	ps := func(field, op string) map[string]any {
		return map[string]any{"ad_group_id": "ag1", "product_set": map[string]any{"product_feed_id": "fd_1",
			"filters": []any{map[string]any{"field": field, "operator": op, "values": []any{"Acme"}}}}}
	}
	for _, c := range [][2]string{{"brand", "not_in"}, {"title", "contains"}, {"title", "starts_with"}, {"ads_metadata.custom_label_0", "in"}, {"price", "lte"}} {
		if out, isErr := run(t, s, "update_ad_group", ps(c[0], c[1])); isErr {
			t.Errorf("%v rejected: %v", c, out)
		}
	}
	if got := sub(t, map[string]any{"b": f.last(t).Body}, "b", "product_set", "filters"); got == nil {
		t.Error("filters missing")
	}
	wantError(t, s, "update_ad_group", ps("brand", "gt"), "product_set comparison filters (gt, gte, lt, lte) may only use price or star_rating.")
	wantError(t, s, "update_ad_group", ps("brand", "like"), "Invalid product_set filter operator: like. Allowed values: contains, gt, gte, in, lt, lte, not_contains, not_in, starts_with.")
	wantError(t, s, "update_ad_group", ps("color", "in"), "product_set.filters[0].field is not supported.")
	wantError(t, s, "update_ad_group", map[string]any{"ad_group_id": "ag1", "product_set": map[string]any{"product_feed_id": "fd_1",
		"filters": []any{map[string]any{"field": "brand", "operator": "in"}}}}, "product_set.filters[0].values is required.")
}

func TestAdGroupListParams(t *testing.T) {
	s, f := newTestServer(Config{})
	run(t, s, "list_ad_groups", map[string]any{"name": "Trail", "include": []any{"serving_issues"}})
	want := map[string]any{"limit": "20", "order": "desc", "name": "Trail", "include[]": []string{"serving_issues"}}
	if got := f.last(t); got.Path != "/ad_groups" || !reflect.DeepEqual(got.Params, want) {
		t.Errorf("call = %#v", got)
	}
	run(t, s, "get_ad_group", map[string]any{"ad_group_id": "ag1"})
	if got := f.last(t); got.Params != nil {
		t.Errorf("get params = %#v", got.Params)
	}
}

func TestBuildCampaignFullFields(t *testing.T) {
	s, f := newTestServer(Config{}, map[string]any{"id": "camp_1"}, map[string]any{"id": "ag_1"}, map[string]any{"id": "ad_1"})
	out, isErr := run(t, s, "build_campaign", map[string]any{
		"name": "Feed tree", "daily_budget_usd": 20, "bidding_type": "clicks", "countries": []any{"US"},
		"ad_group": map[string]any{"name": "Group", "billing_event": "click", "strategy": "maximize_clicks",
			"product_set": map[string]any{"product_feed_id": "fd_1"}},
		"ads": []any{chatCard("Variant A")},
	})
	if isErr || out["error"] != nil {
		t.Fatalf("build failed: %v", out)
	}
	camp := f.calls[0].Body
	if camp["mode"] != "product_feed" || camp["product_feed_id"] != "fd_1" || !reflect.DeepEqual(camp["budget"], map[string]any{"daily_spend_limit_micros": int64(20_000_000)}) {
		t.Errorf("campaign body = %#v", camp)
	}
	if got := f.calls[1].Body["bidding_config"]; !reflect.DeepEqual(got, map[string]any{"billing_event_type": "click", "strategy": "maximize_clicks"}) {
		t.Errorf("ad group bidding = %#v", got)
	}
	// A bad ad group is rejected before the campaign is created.
	n := len(f.calls)
	wantError(t, s, "build_campaign", map[string]any{"name": "Feed tree", "budget_usd": 20,
		"ad_group": map[string]any{"name": "Group", "billing_event": "click", "strategy": "fixed_bid"}, "ads": []any{chatCard("Variant A")}},
		"strategy fixed_bid requires max_bid_usd.")
	if len(f.calls) != n {
		t.Error("campaign created despite invalid ad group")
	}
}
