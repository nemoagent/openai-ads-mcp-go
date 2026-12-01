package ads

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReadEndpoints(t *testing.T) {
	tests := []struct {
		tool   string
		args   map[string]any
		path   string
		params map[string]any
	}{
		{"get_account", nil, "/ad_account", nil},
		{"get_campaign", map[string]any{"campaign_id": "camp_1"}, "/campaigns/camp_1", nil},
		{"get_ad_group", map[string]any{"ad_group_id": "ag_1"}, "/ad_groups/ag_1", nil},
		{"get_ad", map[string]any{"ad_id": "ad_1"}, "/ads/ad_1", nil},
		{"list_audiences", map[string]any{"limit": 10}, "/custom_audiences", map[string]any{"limit": "10", "order": "desc"}},
		{"get_audience", map[string]any{"audience_id": "aud_1"}, "/custom_audiences/aud_1", nil},
		{"search_geo", map[string]any{"query": "London"}, "/geo_lookup/search", map[string]any{"q": "London", "limit": 20}},
		{"manage_conversions", map[string]any{"action": "get_event_settings"}, "/conversions/event_settings", map[string]any{"limit": "20", "order": "desc"}},
	}
	for _, tc := range tests {
		s, f := newTestServer(Config{})
		if out, isErr := run(t, s, tc.tool, tc.args); isErr {
			t.Fatalf("%s: %v", tc.tool, out)
		}
		if got := f.last(t); got.Method != "get" || got.Path != tc.path || !reflect.DeepEqual(got.Params, tc.params) {
			t.Errorf("%s: call = %+v, want %s %v", tc.tool, got, tc.path, tc.params)
		}
	}
}

func TestWriteEndpoints(t *testing.T) {
	hints := []any{"Product: AI visibility"}
	tests := []struct {
		tool string
		args map[string]any
		path string
		key  string
		body map[string]any
	}{
		{"create_ad_group", map[string]any{"campaign_id": "camp_1", "name": "Searchers", "billing_event": "click", "max_bid_usd": 1.25, "context_hints": hints, "idempotency_key": "ag-1"},
			"/ad_groups", "ag-1", map[string]any{"campaign_id": "camp_1", "name": "Searchers", "status": "paused",
				"bidding_config": map[string]any{"billing_event_type": "click", "max_bid_micros": int64(1_250_000)}, "context_hints": []string{"Product: AI visibility"}}},
		{"create_ad", map[string]any{"ad_group_id": "ag_1", "idempotency_key": "ad-1", "name": "Card A", "creative_type": "chat_card", "title": "Track AI visibility",
			"body": "See where your brand appears in AI answers.", "target_url": "https://trakkr.ai", "file_id": "file_1"},
			"/ads", "ad-1", nil},
		{"upload_creative", map[string]any{"image_url": "https://example.com/image.png"}, "/upload", "", map[string]any{"image_url": "https://example.com/image.png"}},
		{"set_ad_group_state", map[string]any{"ad_group_id": "ag_1", "state": "archive"}, "/ad_groups/ag_1/archive", "", nil},
		{"set_ad_state", map[string]any{"ad_id": "ad_1", "state": "activate"}, "/ads/ad_1/activate", "", nil},
		{"manage_conversions", map[string]any{"action": "create_pixel", "name": "Website pixel"}, "/conversions/pixels", "", map[string]any{"name": "Website pixel", "client_type": "web"}},
		{"manage_conversions", map[string]any{"action": "create_api_key", "name": "Server key"}, "/conversions/api_keys", "", map[string]any{"name": "Server key"}},
		{"manage_conversions", map[string]any{"action": "set_event_settings", "name": "Purchase", "event_type": "order_created", "attribution_window_days": 7, "source_ids": []any{"src_1"}},
			"/conversions/event_settings", "", map[string]any{"name": "Purchase", "event_type": "order_created", "attribution_window_days": 7.0, "source_ids": []string{"src_1"}}},
		{"manage_conversions", map[string]any{"action": "get_insights", "aggregation_level": "campaign", "time_ranges": []any{map[string]any{"type": "date_range", "since": "2026-06-01", "until": "2026-06-07"}}, "entity_ids": []any{"camp_1"}},
			"/conversions/insights", "", map[string]any{"aggregation_level": "campaign", "time_ranges": []string{`{"since":"2026-06-01","type":"date_range","until":"2026-06-07"}`}, "entity_ids": []string{"camp_1"}}},
	}
	for _, tc := range tests {
		s, f := newTestServer(Config{})
		if out, isErr := run(t, s, tc.tool, tc.args); isErr {
			t.Fatalf("%s: %v", tc.tool, out)
		}
		got := f.last(t)
		if got.Method != "post" || got.Path != tc.path || got.Key != tc.key {
			t.Errorf("%s: call = %+v, want %s key %q", tc.tool, got, tc.path, tc.key)
		}
		if tc.body != nil && !reflect.DeepEqual(got.Body, tc.body) {
			t.Errorf("%s: body = %#v, want %#v", tc.tool, got.Body, tc.body)
		}
		if tc.tool == "create_ad" && (got.Body["status"] != "paused" || sub(t, got.Body, "creative", "target_url") != "https://trakkr.ai") {
			t.Errorf("create_ad body = %v", got.Body)
		}
	}
}

func TestActiveStatusRejectedOnUpdate(t *testing.T) {
	s, f := newTestServer(Config{})
	for tool, args := range map[string]map[string]any{
		"update_campaign": {"campaign_id": "c"},
		"update_ad_group": {"ad_group_id": "g"},
		"update_ad":       {"ad_id": "a"},
	} {
		args["status"] = "active"
		out, isErr := run(t, s, tool, args)
		if !isErr || !strings.Contains(out["message"].(string), "set_*_state") {
			t.Errorf("%s: %v", tool, out)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("unexpected calls: %v", f.calls)
	}
}

func TestUploadCreativeFilePath(t *testing.T) {
	s, f := newTestServer(Config{})
	file := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(file, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, isErr := run(t, s, "upload_creative", map[string]any{"file_path": file}); isErr {
		t.Fatal("upload failed")
	}
	if got := f.last(t); got.Method != "upload" || got.Path != "/upload" || got.File != file {
		t.Errorf("call = %+v", got)
	}
	wantError(t, s, "upload_creative", map[string]any{"file_path": file + ".missing"}, "file_path must point to an existing file.")
	wantError(t, s, "upload_creative", map[string]any{}, "Provide exactly one of image_url or file_path.")
	wantError(t, s, "upload_creative", map[string]any{"file_path": file, "image_url": "https://x"}, "Provide exactly one of image_url or file_path.")
}

func TestBulkABTestAndDraftHints(t *testing.T) {
	s, f := newTestServer(Config{}, map[string]any{"id": "ad_1"}, map[string]any{"id": "ad_2"})
	variant := func(title string) any { m := chatCard(""); delete(m, "name"); m["title"] = title; return m }
	out, isErr := run(t, s, "bulk_ab_test_hints", map[string]any{"ad_group_id": "ag_1", "idempotency_key": "bulk-1", "variants": []any{variant("One"), variant("Two")}})
	if isErr || out["error"] != nil {
		t.Fatalf("bulk failed: %v", out)
	}
	var keys []string
	for _, c := range f.calls {
		keys = append(keys, c.Key)
		if c.Body["status"] != "paused" {
			t.Errorf("status = %v", c.Body["status"])
		}
	}
	if !reflect.DeepEqual(keys, []string{"bulk-1:ad_0", "bulk-1:ad_1"}) || f.calls[0].Body["name"] != "AB test: One" {
		t.Errorf("keys = %v, first body = %v", keys, f.calls[0].Body)
	}
	wantError(t, s, "bulk_ab_test_hints", map[string]any{"ad_group_id": "ag_1", "variants": make([]any, 21)}, "Create at most 20 variants per A/B test batch.")

	args := map[string]any{"product": "AI visibility monitoring", "audience": "growth teams", "keywords": "ChatGPT,Perplexity"}
	a, _ := run(t, s, "draft_context_hints", args)
	b, _ := run(t, s, "draft_context_hints", args)
	if !reflect.DeepEqual(a, b) || len(a["context_hints"].([]any)) != 3 || !strings.Contains(a["context_hints"].([]any)[0].(string), "Keywords: ChatGPT, Perplexity") {
		t.Errorf("hints = %v", a)
	}
	if len(f.calls) != 2 {
		t.Errorf("draft_context_hints must not call upstream")
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("OPENAI_ADS_API_KEY", "k")
	t.Setenv("OPENAI_ADS_MCP_READONLY", "Yes")
	t.Setenv("OPENAI_ADS_BUDGET_CEILING_USD", "12.5")
	t.Setenv("OPENAI_ADS_MCP_UPSTREAM_TIMEOUT_MS", "1500")
	t.Setenv("OPENAI_ADS_MCP_UPSTREAM_RESPONSE_MAX_BYTES", "1024")
	cfg := ConfigFromEnv()
	if cfg.APIKey != "k" || !cfg.Readonly || cfg.BudgetCeilingUSD != 12.5 || cfg.UpstreamTimeout.Milliseconds() != 1500 || cfg.UpstreamMaxBytes != 1024 {
		t.Errorf("cfg = %+v", cfg)
	}
	t.Setenv("OPENAI_ADS_BUDGET_CEILING_USD", "-3")
	t.Setenv("OPENAI_ADS_MCP_READONLY", "0")
	if cfg := ConfigFromEnv(); cfg.BudgetCeilingUSD != 100 || cfg.Readonly {
		t.Errorf("defaults: %+v", cfg)
	}
}
