package ads

import (
	"reflect"
	"testing"
)

func TestAccountReadTools(t *testing.T) {
	s, f := newTestServer(Config{})
	run(t, s, "list_ad_accounts", map[string]any{"limit": 500, "after": "a1"})
	if c := f.last(t); c.Method != "get" || c.Path != "/ad_accounts" || !reflect.DeepEqual(c.Params, map[string]any{"limit": "500", "after": "a1"}) {
		t.Fatalf("list_ad_accounts: %+v", c)
	}
	wantError(t, s, "list_ad_accounts", map[string]any{"limit": 501}, "limit must be between 1 and 500.")

	run(t, s, "list_audit_logs", map[string]any{
		"limit": 100, "order": "asc", "campaign_id": "c", "ad_group_id": "g", "ad_id": "a", "actor_id": "u",
		"start_time": 946684800, "end_time": 4102444800, "before": "b",
	})
	want := map[string]any{
		"limit": "100", "order": "asc", "campaign_id": "c", "ad_group_id": "g", "ad_id": "a", "actor_id": "u",
		"start_time": "946684800", "end_time": "4102444800", "before": "b",
	}
	if c := f.last(t); c.Path != "/audit_logs" || !reflect.DeepEqual(c.Params, want) {
		t.Fatalf("list_audit_logs: %+v", c)
	}
	run(t, s, "list_audit_logs", nil)
	if c := f.last(t); !reflect.DeepEqual(c.Params, map[string]any{"limit": "20", "order": "desc"}) {
		t.Fatalf("defaults: %+v", c)
	}
	wantError(t, s, "list_audit_logs", map[string]any{"limit": 101}, "limit must be between 1 and 100.")
	wantError(t, s, "list_audit_logs", map[string]any{"order": "up"}, "Invalid order: up. Allowed values: asc, desc.")
	wantError(t, s, "list_audit_logs", map[string]any{"start_time": 5}, "start_time must be between 946684800 and 4102444800.")
	wantError(t, s, "list_audit_logs", map[string]any{"end_time": 1700000000.5}, "end_time must be an integer.")
}

func TestManageAccount(t *testing.T) {
	s, f := newTestServer(Config{})
	for _, action := range []string{"activate", "pause"} {
		run(t, s, "manage_account", map[string]any{"action": action})
		if c := f.last(t); c.Method != "post" || c.Path != "/ad_account/"+action || len(c.Body) != 0 {
			t.Fatalf("%s: %+v", action, c)
		}
	}
	run(t, s, "manage_account", map[string]any{"action": "update_brand", "legal_name": "L", "brand_name": "B", "url": "https://x.test", "favicon_file_id": "file_1"})
	want := map[string]any{"legal_name": "L", "brand_name": "B", "url": "https://x.test", "favicon_file_id": "file_1"}
	if c := f.last(t); c.Path != "/ad_account/brand" || !reflect.DeepEqual(c.Body, want) {
		t.Fatalf("update_brand: %+v", c)
	}
	n := len(f.calls)
	wantError(t, s, "manage_account", map[string]any{"action": "update_brand", "name": "N", "brand_name": "B"}, "name cannot be combined with legal_name, account_name or brand_name.")
	wantError(t, s, "manage_account", map[string]any{"action": "update_brand"}, "update_brand needs at least one of name, legal_name, account_name, brand_name, url, favicon_file_id.")
	wantError(t, s, "manage_account", map[string]any{"action": "update_brand", "url": ""}, "url must be 1-2048 characters.")
	wantError(t, s, "manage_account", map[string]any{"action": "delete"}, "Unknown action: delete")
	if len(f.calls) != n {
		t.Fatal("invalid calls must not reach the API")
	}
}

func TestManageSpendLimits(t *testing.T) {
	s, f := newTestServer(Config{})
	run(t, s, "manage_spend_limits", map[string]any{"action": "list"})
	if c := f.last(t); c.Method != "get" || c.Path != "/ad_account/spend_limit_windows" {
		t.Fatalf("list: %+v", c)
	}

	run(t, s, "manage_spend_limits", map[string]any{"action": "create_window", "start_date": "2026-01-01", "end_date": "2026-02-01", "budget_usd": 50.5, "name": "Q1", "io_id": "io"})
	want := map[string]any{"start_date": "2026-01-01", "end_date": "2026-02-01", "amount_micros": int64(50500000), "name": "Q1", "io_id": "io"}
	if c := f.last(t); c.Method != "post" || c.Path != "/ad_account/spend_limit_windows" || !reflect.DeepEqual(c.Body, want) {
		t.Fatalf("create_window: %+v", c)
	}
	run(t, s, "manage_spend_limits", map[string]any{"action": "create_window", "start_date": "2026-01-01", "end_date": "2026-02-01", "budget_usd": 0})
	if c := f.last(t); c.Body["amount_micros"] != int64(0) {
		t.Fatalf("zero limit: %+v", c)
	}

	// update: partial body, null clears name, id is path-escaped
	run(t, s, "manage_spend_limits", map[string]any{"action": "update_window", "window_id": "w/1", "budget_usd": 2, "name": nil})
	if c := f.last(t); c.Path != "/ad_account/spend_limit_windows/w%2F1" || !reflect.DeepEqual(c.Body, map[string]any{"amount_micros": int64(2000000), "name": nil}) {
		t.Fatalf("update_window: %+v", c)
	}
	run(t, s, "manage_spend_limits", map[string]any{"action": "delete_window", "window_id": "w1"})
	if c := f.last(t); c.Method != "post" || c.Path != "/ad_account/spend_limit_windows/w1/delete" || len(c.Body) != 0 {
		t.Fatalf("delete_window: %+v", c)
	}

	// daily: omitted window_id is not sent; explicit null is
	run(t, s, "manage_spend_limits", map[string]any{"action": "set_daily", "budget_usd": 10, "expected_revision": 3})
	if c := f.last(t); c.Path != "/ad_account/daily_spend_limit" || !reflect.DeepEqual(c.Body, map[string]any{"amount_micros": int64(10000000), "expected_revision": float64(3)}) {
		t.Fatalf("set_daily: %+v", c)
	}
	run(t, s, "manage_spend_limits", map[string]any{"action": "set_daily", "budget_usd": 10, "expected_revision": 0, "window_id": nil, "start_date": "2026-03-01", "end_date": nil})
	want = map[string]any{"amount_micros": int64(10000000), "expected_revision": float64(0), "window_id": nil, "start_date": "2026-03-01", "end_date": nil}
	if c := f.last(t); !reflect.DeepEqual(c.Body, want) {
		t.Fatalf("set_daily null: %+v", c)
	}
	run(t, s, "manage_spend_limits", map[string]any{"action": "delete_daily", "expected_revision": 4, "window_id": "d1"})
	if c := f.last(t); c.Path != "/ad_account/daily_spend_limit/delete" || !reflect.DeepEqual(c.Body, map[string]any{"expected_revision": float64(4), "window_id": "d1"}) {
		t.Fatalf("delete_daily: %+v", c)
	}
	run(t, s, "manage_spend_limits", map[string]any{"action": "delete_daily", "expected_revision": 4})
	if c := f.last(t); len(c.Body) != 1 {
		t.Fatalf("delete_daily without id: %+v", c)
	}
}

func TestManageSpendLimitsValidation(t *testing.T) {
	s, f := newTestServer(Config{BudgetCeilingUSD: 100})
	win := map[string]any{"action": "create_window", "start_date": "2026-01-01", "end_date": "2026-02-01", "budget_usd": 5}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for key, val := range win {
			m[key] = val
		}
		m[k] = v
		return m
	}
	wantError(t, s, "manage_spend_limits", with("start_date", "01/01/2026"), "start_date must be a date as YYYY-MM-DD.")
	wantError(t, s, "manage_spend_limits", with("end_date", nil), "end_date is required.")
	wantError(t, s, "manage_spend_limits", with("budget_usd", -1), "budget_usd must be 0 or more.")
	wantError(t, s, "manage_spend_limits", with("budget_usd", nil), "budget_usd must be 0 or more.")
	wantError(t, s, "manage_spend_limits", with("budget_usd", 101), "budget_usd is 101, above the configured ceiling of 100 USD. Pass confirm_budget=True to confirm this spend limit.")
	wantError(t, s, "manage_spend_limits", with("name", string(make([]byte, 257))), "name must be 0-256 characters.")
	wantError(t, s, "manage_spend_limits", map[string]any{"action": "update_window"}, "window_id is required.")
	wantError(t, s, "manage_spend_limits", map[string]any{"action": "update_window", "window_id": "w"}, "update_window needs at least one of start_date, end_date, budget_usd, name, io_id.")
	wantError(t, s, "manage_spend_limits", map[string]any{"action": "delete_window"}, "window_id is required.")
	wantError(t, s, "manage_spend_limits", map[string]any{"action": "set_daily", "budget_usd": 5}, "expected_revision must be between 0 and 2147483647.")
	wantError(t, s, "manage_spend_limits", map[string]any{"action": "set_daily", "budget_usd": 5, "expected_revision": 1.5}, "expected_revision must be an integer.")
	wantError(t, s, "manage_spend_limits", map[string]any{"action": "delete_daily", "expected_revision": -1}, "expected_revision must be between 0 and 2147483647.")
	wantError(t, s, "manage_spend_limits", map[string]any{"action": "set_daily", "budget_usd": 5, "expected_revision": 0, "end_date": "x"}, "end_date must be a date as YYYY-MM-DD.")
	wantError(t, s, "manage_spend_limits", map[string]any{"action": "nope"}, "Unknown action: nope")
	if len(f.calls) != 0 {
		t.Fatalf("invalid calls reached the API: %v", f.calls)
	}
	// above the ceiling is allowed once confirmed
	run(t, s, "manage_spend_limits", with("budget_usd", 101))
	if len(f.calls) != 0 {
		t.Fatal("unconfirmed")
	}
	run(t, s, "manage_spend_limits", with("confirm_budget", true))
	run(t, s, "manage_spend_limits", map[string]any{"action": "create_window", "start_date": "2026-01-01", "end_date": "2026-02-01", "budget_usd": 101, "confirm_budget": true})
	if c := f.last(t); c.Body["amount_micros"] != int64(101000000) {
		t.Fatalf("confirmed: %+v", c)
	}
}

func TestManageSpendLimitsReadonly(t *testing.T) {
	s, f := newTestServer(Config{Readonly: true})
	run(t, s, "manage_spend_limits", map[string]any{"action": "list"})
	if len(f.calls) != 1 {
		t.Fatal("list must work in readonly mode")
	}
	for _, action := range []string{"create_window", "update_window", "delete_window", "set_daily", "delete_daily"} {
		wantError(t, s, "manage_spend_limits", map[string]any{"action": action}, "OPENAI_ADS_MCP_READONLY=1 permits only list for manage_spend_limits.")
	}
	if len(f.calls) != 1 {
		t.Fatal("readonly writes reached the API")
	}
	if !s.registered(toolByName(t, "manage_spend_limits")) || s.registered(toolByName(t, "manage_account")) || s.registered(toolByName(t, "create_api_key")) {
		t.Fatal("readonly registration wrong")
	}
}

func TestCreateAPIKey(t *testing.T) {
	s, f := newTestServer(Config{})
	run(t, s, "create_api_key", map[string]any{"key_name": "ci"})
	if c := f.last(t); c.Method != "post" || c.Path != "/api_keys" || !reflect.DeepEqual(c.Body, map[string]any{"key_name": "ci"}) {
		t.Fatalf("create_api_key: %+v", c)
	}
	run(t, s, "create_api_key", nil)
	if c := f.last(t); len(c.Body) != 0 {
		t.Fatalf("no name: %+v", c)
	}
	wantError(t, s, "create_api_key", map[string]any{"key_name": ""}, "key_name must be a non-empty string.")
}
