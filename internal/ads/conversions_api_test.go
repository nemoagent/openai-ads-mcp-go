package ads

import (
	"reflect"
	"strings"
	"testing"
)

func TestManageConversionsReads(t *testing.T) {
	tests := []struct {
		args   map[string]any
		path   string
		params map[string]any
	}{
		{map[string]any{"action": "list_pixels"}, "/conversions/pixels", map[string]any{"limit": "20", "order": "desc"}},
		{map[string]any{"action": "list_events", "pixel_id": "px_1", "limit": 5}, "/conversions/events", map[string]any{"pid": "px_1", "limit": "5"}},
	}
	for _, tc := range tests {
		s, f := newTestServer(Config{Readonly: true})
		if out, isErr := run(t, s, "manage_conversions", tc.args); isErr {
			t.Fatalf("%v: %v", tc.args, out)
		}
		if got := f.last(t); got.Method != "get" || got.Path != tc.path || !reflect.DeepEqual(got.Params, tc.params) {
			t.Errorf("%v: call = %+v", tc.args, got)
		}
	}
	s, _ := newTestServer(Config{})
	wantError(t, s, "manage_conversions", map[string]any{"action": "list_events"}, "pixel_id is required.")
	wantError(t, s, "manage_conversions", map[string]any{"action": "list_events", "pixel_id": "px", "limit": 51}, "limit must be between 1 and 50.")
	wantError(t, s, "manage_conversions", map[string]any{"action": "create_pixel", "name": "Site", "client_type": "ios"}, "Invalid client_type: ios. Allowed values: web.")
}

func TestConversionInsights(t *testing.T) {
	tr := map[string]any{"type": "date_range", "since": "2026-06-01", "until": "2026-06-07"}
	trJSON := `{"since":"2026-06-01","type":"date_range","until":"2026-06-07"}`
	s, f := newTestServer(Config{})
	args := map[string]any{"action": "get_insights", "aggregation_level": "ad", "time_ranges": []any{tr},
		"group_by_entity": false, "time_granularity": "daily", "breakdown": "country", "include": []any{"attributed_events"},
		"event_names": []any{"order_created"}, "include_zero_rows": false, "attribution_time_basis": "conversion_time",
		"attribution_window_days": 14, "view_through_attribution_window_days": 0}
	if out, isErr := run(t, s, "manage_conversions", args); isErr {
		t.Fatal(out)
	}
	want := map[string]any{"aggregation_level": "ad", "time_ranges": []string{trJSON}, "group_by_entity": false,
		"time_granularity": "daily", "breakdown": "country", "include": []string{"attributed_events"},
		"event_names": []string{"order_created"}, "include_zero_rows": false, "attribution_time_basis": "conversion_time",
		"attribution_window_days": 14.0, "view_through_attribution_window_days": 0.0}
	if got := f.last(t); got.Path != "/conversions/insights" || !reflect.DeepEqual(got.Body, want) {
		t.Errorf("call = %+v", got)
	}

	base := func(extra map[string]any) map[string]any {
		m := map[string]any{"action": "get_insights", "aggregation_level": "campaign", "time_ranges": []any{tr}, "entity_ids": []any{"c1"}}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	wantError(t, s, "manage_conversions", base(map[string]any{"aggregation_level": "ad_account"}), "Invalid aggregation_level: ad_account. Allowed values: ad, ad_group, campaign.")
	wantError(t, s, "manage_conversions", base(map[string]any{"entity_ids": nil}), "entity_ids is required unless group_by_entity is false.")
	wantError(t, s, "manage_conversions", base(map[string]any{"time_ranges": []any{tr, tr}}), "time_range accepts one range object.")
	wantError(t, s, "manage_conversions", base(map[string]any{"time_ranges": nil}), "time_ranges is required for get_insights: one time range object.")
	wantError(t, s, "manage_conversions", base(map[string]any{"event_names": []any{"x"}}), `event_names requires include=["attributed_events"].`)
	wantError(t, s, "manage_conversions", base(map[string]any{"attribution_window_days": 10}), "attribution_window_days must be one of [7 14 30].")
	wantError(t, s, "manage_conversions", base(map[string]any{"time_granularity": "hourly"}), "Invalid time_granularity: hourly. Allowed values: daily, none.")
	wantError(t, s, "manage_conversions", base(map[string]any{"breakdown": "city"}), "Invalid breakdown: city. Allowed values: country, device.")
}

func TestGetInsightsExtras(t *testing.T) {
	s, f := newTestServer(Config{})
	tr := map[string]any{"type": "date_range", "since": "2026-06-01"}
	args := map[string]any{"scope": "account", "aggregation_level": "campaign", "time_range": tr, "segments": []any{"platform"},
		"override_segment_group_order": []any{"campaign", "platform"}, "fields": []any{"platform"},
		"attribution_window_days": 7, "view_through_attribution_window_days": 1, "attribution_time_basis": "ad_event_time"}
	if out, isErr := run(t, s, "get_insights", args); isErr {
		t.Fatal(out)
	}
	p := f.last(t).Params
	if !reflect.DeepEqual(p["segments"], []string{"platform"}) || p["attribution_window_days"] != 7.0 ||
		p["view_through_attribution_window_days"] != 1.0 || p["attribution_time_basis"] != "ad_event_time" {
		t.Errorf("params = %v", p)
	}
	wantError(t, s, "get_insights", map[string]any{"scope": "account", "segments": []any{"hotel"}, "attribution_window_days": 7},
		"Hotel insights reject explicit attribution settings.")
	wantError(t, s, "get_insights", map[string]any{"scope": "campaign", "entity_id": "c", "segments": []any{"hotel"}},
		"The hotel segment is only available for account scope.")
	wantError(t, s, "get_insights", map[string]any{"scope": "account", "view_through_attribution_window_days": 2},
		"view_through_attribution_window_days must be one of [0 1].")
	wantError(t, s, "get_insights", map[string]any{"scope": "account", "attribution_time_basis": "x"},
		"Invalid attribution_time_basis: x. Allowed values: ad_event_time, conversion_time.")
	if out, isErr := run(t, s, "get_insights", map[string]any{"scope": "account", "segments": []any{"hotel"}}); isErr {
		t.Fatal(out)
	}
}

func TestAgentAndHotelInsights(t *testing.T) {
	s, f := newTestServer(Config{Readonly: true})
	if out, isErr := run(t, s, "get_agent_insights", map[string]any{"window_days": 14}); isErr {
		t.Fatal(out)
	}
	if got := f.last(t); got.Path != "/ad_account/agent_insights" || got.Params["window_days"] != "14" {
		t.Errorf("call = %+v", got)
	}
	wantError(t, s, "get_agent_insights", map[string]any{"window_days": 3}, "window_days must be one of 1, 7, 14, 30.")

	dates := map[string]any{"start_date": "2026-06-01", "end_date": "2026-06-07"}
	with := func(extra map[string]any) map[string]any {
		m := map[string]any{}
		for _, src := range []map[string]any{dates, extra} {
			for k, v := range src {
				m[k] = v
			}
		}
		return m
	}
	if out, isErr := run(t, s, "get_hotel_insights", with(map[string]any{
		"breakdown": "ad", "sort_field": "spend", "sort_direction": "desc", "limit": 10, "include_total_count": true,
		"campaign_ids":    []any{"c1"},
		"inventory_items": []any{map[string]any{"inventory_feed_id": "f", "inventory_item_id": "i"}},
		"filters":         []any{map[string]any{"field": "hotel_city", "operator": "IN", "value": []any{"Paris"}}},
	})); isErr {
		t.Fatal(out)
	}
	got := f.last(t)
	if got.Path != "/ad_account/hotel_insights" || got.Params["breakdown"] != "ad" || got.Params["limit"] != "10" ||
		got.Params["include_total_count"] != true || got.Params["start_date"] != "2026-06-01" ||
		!reflect.DeepEqual(got.Params["campaign_ids"], []string{"c1"}) ||
		!reflect.DeepEqual(got.Params["inventory_items"], []string{`{"inventory_feed_id":"f","inventory_item_id":"i"}`}) {
		t.Errorf("params = %+v", got)
	}
	if out, isErr := run(t, s, "get_hotel_insights", with(map[string]any{"timeseries": true})); isErr {
		t.Fatal(out)
	}
	if got := f.last(t); got.Path != "/ad_account/hotel_insights/timeseries" {
		t.Errorf("path = %s", got.Path)
	}
	wantError(t, s, "get_hotel_insights", with(map[string]any{"timeseries": true, "limit": 5}), "limit is not supported with timeseries.")
	wantError(t, s, "get_hotel_insights", map[string]any{"start_date": "2026-06-01"}, "end_date is required as YYYY-MM-DD.")
	wantError(t, s, "get_hotel_insights", with(map[string]any{"breakdown": "x"}), "Invalid breakdown: x. Allowed values: ad, ad_group, campaign.")
	wantError(t, s, "get_hotel_insights", with(map[string]any{"inventory_items": []any{`{"inventory_feed_id":"f"}`}}),
		"Each inventory_items entry must include inventory_feed_id and inventory_item_id.")
}

func TestSendConversionsUserData(t *testing.T) {
	s, f := newTestServer(Config{})
	ts := now().UnixMilli()
	h := strings.Repeat("a", 64)
	user := map[string]any{
		"emails_sha256": []any{h}, "external_ids_sha256": []any{h}, "phone_numbers_sha256": []any{h},
		"first_names_sha256": []any{h}, "last_names_sha256": []any{h},
		"regions": []any{"California"}, "cities": []any{"San Francisco"}, "postal_codes": []any{"94107"}, "countries": []any{"US"},
		"android_advertising_id": "38400000-8cf0-11bd-b23e-10b96e40000d", "obref": "ob", "ip_address": "203.0.113.1", "user_agent": "Mozilla/5.0",
		"country": "DE",
	}
	ev := validEvent(ts)
	ev["user"] = user
	ev["opt_out"] = true
	ev["data"] = map[string]any{"type": "contents", "amount": 100, "currency": "USD", "contents": []any{
		map[string]any{"id": "sku", "group_id": "grp", "variant_dict": map[string]any{"size": "m"}, "quantity": 1, "amount": 100},
	}}
	args := map[string]any{"pixel_id": "px", "events": []any{ev}, "integration_source": " Acme_Measurement "}
	if out, isErr := run(t, s, "send_conversions", args); isErr {
		t.Fatal(out)
	}
	if got := f.last(t); got.Body["integration_source"] != "acme_measurement" {
		t.Errorf("body = %+v", got.Body)
	}

	check := func(mutate func(map[string]any), msg string) {
		t.Helper()
		e := validEvent(ts)
		u := map[string]any{}
		for k, v := range user {
			u[k] = v
		}
		e["user"] = u
		mutate(u)
		wantError(t, s, "send_conversions", map[string]any{"pixel_id": "px", "events": []any{e}}, msg)
	}
	check(func(u map[string]any) { u["emails_sha256"] = []any{h, h + "", "b", "c"} }, "events[0].user.emails_sha256 must be a list of at most 3 values.")
	check(func(u map[string]any) { u["emails_sha256"] = []any{"a@b.co"} }, "events[0].user.emails_sha256 values must be a lowercase 64-character SHA-256 hex hash.")
	check(func(u map[string]any) { u["countries"] = []any{"US", "CA", "MX"} }, "events[0].user.country and countries must contain at most 3 unique values together.")
	check(func(u map[string]any) { u["phone"] = "+1415" }, "events[0].user must not include raw phone numbers. Send phone_numbers_sha256.")
	check(func(u map[string]any) { u["first_name"] = "Mary" }, "events[0].user must not include raw first names. Send first_names_sha256.")
	check(func(u map[string]any) { u["android_advertising_id"] = "nope" }, "events[0].user.android_advertising_id must be a GAID in UUID format.")
	check(func(u map[string]any) { u["idfa"] = "x" }, "events[0].user contains unsupported field 'idfa'.")

	bad := validEvent(ts)
	bad["opt_out"] = "yes"
	wantError(t, s, "send_conversions", map[string]any{"pixel_id": "px", "events": []any{bad}}, "events[0].opt_out must be a boolean.")
	bad = validEvent(ts)
	bad["data"] = map[string]any{"type": "contents", "contents": []any{map[string]any{"variant_dict": map[string]any{"size": 1}}}}
	wantError(t, s, "send_conversions", map[string]any{"pixel_id": "px", "events": []any{bad}},
		"events[0].data.contents[0].variant_dict must be an object with string keys and values.")
	wantError(t, s, "send_conversions", map[string]any{"pixel_id": "px", "events": []any{validEvent(ts)}, "integration_source": "-bad"},
		"integration_source must be 1-64 ASCII letters, numbers, periods, underscores, or hyphens, starting with a letter or number.")
}
