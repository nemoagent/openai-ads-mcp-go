package ads

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connect(t *testing.T, s *Server) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.MCP().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func listTools(t *testing.T, cs *mcp.ClientSession) []*mcp.Tool {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return res.Tools
}

func TestToolsListOrderAndCount(t *testing.T) {
	s, _ := newTestServer(Config{})
	tools := listTools(t, connect(t, s))
	var got, want []string
	for _, tool := range tools {
		got = append(got, tool.Name)
	}
	for _, tool := range AllTools() {
		want = append(want, tool.Name)
	}
	if len(want) != 45 || !reflect.DeepEqual(got, want) {
		t.Fatalf("tools = %v (%d), want upstream order %v", got, len(got), want)
	}
}

func TestReadonlyMode(t *testing.T) {
	s, f := newTestServer(Config{Readonly: true})
	cs := connect(t, s)
	byName := map[string]*mcp.Tool{}
	for _, tool := range listTools(t, cs) {
		byName[tool.Name] = tool
	}
	want := map[string]bool{}
	for _, tool := range AllTools() {
		if !tool.Writes || len(tool.ReadonlyActions) > 0 {
			want[tool.Name] = true
		}
	}
	if len(want) != 27 {
		t.Fatalf("expected readonly set has %d tools, want 27", len(want))
	}
	for name := range byName {
		if !want[name] {
			t.Errorf("%s must be hidden in readonly mode", name)
		}
	}
	for name := range want {
		if byName[name] == nil {
			t.Errorf("%s must be registered in readonly mode", name)
		}
	}
	mc := byName["manage_conversions"]
	if mc == nil {
		t.Fatal("manage_conversions must stay registered")
	}
	a := mc.Annotations
	if !a.ReadOnlyHint || !a.IdempotentHint || *a.DestructiveHint || !*a.OpenWorldHint {
		t.Errorf("manage_conversions annotations = %+v", a)
	}

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "manage_conversions", Arguments: map[string]any{"action": "create_pixel", "name": "Website pixel"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, "OPENAI_ADS_MCP_READONLY=1 permits only get_event_settings, get_insights, list_pixels, list_events") {
		t.Fatalf("create_pixel not rejected: %+v", res)
	}
	if len(f.calls) != 0 {
		t.Fatalf("upstream called in readonly mode: %v", f.calls)
	}
	if _, isErr := run(t, s, "manage_conversions", map[string]any{"action": "get_event_settings"}); isErr {
		t.Fatal("get_event_settings must be allowed")
	}
}

func TestAnnotations(t *testing.T) {
	tests := []struct {
		tool                              string
		readonly                          bool
		readOnly, destructive, idem, open bool
	}{
		{"get_account", false, true, false, true, true},
		{"create_campaign", false, false, true, false, true},
		{"send_conversions", false, false, false, false, true},
		{"bulk_ab_test_hints", false, false, false, false, true},
		{"draft_context_hints", false, true, false, true, false},
		{"manage_conversions", false, false, false, false, true},
		{"manage_conversions", true, true, false, true, true},
	}
	for _, tc := range tests {
		s, _ := newTestServer(Config{Readonly: tc.readonly})
		a := s.annotations(toolByName(t, tc.tool))
		if a.ReadOnlyHint != tc.readOnly || *a.DestructiveHint != tc.destructive || a.IdempotentHint != tc.idem || *a.OpenWorldHint != tc.open {
			t.Errorf("%s readonly=%v: %+v", tc.tool, tc.readonly, a)
		}
	}
}

func TestCreateCampaign(t *testing.T) {
	s, f := newTestServer(Config{BudgetCeilingUSD: 10})
	if _, isErr := run(t, s, "create_campaign", map[string]any{"name": "Launch test", "budget_usd": 5.5, "idempotency_key": " camp-1 "}); isErr {
		t.Fatal("create failed")
	}
	want := call{Method: "post", Path: "/campaigns", Key: "camp-1", Body: map[string]any{
		"name": "Launch test", "status": "paused", "budget": map[string]any{"lifetime_spend_limit_micros": int64(5_500_000)},
	}}
	if got := f.last(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("call = %#v, want %#v", got, want)
	}

	f.calls = nil
	wantError(t, s, "create_campaign", map[string]any{"name": "Big test", "budget_usd": 50},
		"budget_usd is 50, above the configured ceiling of 10 USD. Pass confirm_budget=True to confirm this spend limit.")
	if _, isErr := run(t, s, "create_campaign", map[string]any{"name": "Big test", "budget_usd": 50, "confirm_budget": true}); isErr {
		t.Fatal("confirm_budget should lift the ceiling")
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls = %d, want 1 (guarded call must not reach upstream)", len(f.calls))
	}

	wantError(t, s, "create_campaign", map[string]any{"name": "Launch test", "budget_usd": 5, "status": "active"},
		"create_campaign does not accept status='active'. Use the matching set_*_state tool to activate explicitly after review.")
	wantError(t, s, "create_campaign", map[string]any{"name": "Launch test", "budget_usd": 0.5},
		"budget_usd must be at least 1.00 USD.")
	wantError(t, s, "create_campaign", map[string]any{"name": "Launch test", "budget_usd": 5, "idempotency_key": "  "},
		"idempotency_key must contain at least one non-whitespace character.")
}

func TestDefaultCeilingIs100(t *testing.T) {
	s, _ := newTestServer(Config{})
	if _, isErr := run(t, s, "create_campaign", map[string]any{"name": "Edge", "budget_usd": 100}); isErr {
		t.Fatal("100 is at the ceiling and must pass")
	}
	wantError(t, s, "create_campaign", map[string]any{"name": "Edge", "budget_usd": 100.01},
		"budget_usd is 100.01, above the configured ceiling of 100 USD. Pass confirm_budget=True to confirm this spend limit.")
}

func TestSetStateInvalid(t *testing.T) {
	s, f := newTestServer(Config{})
	allowed := "Allowed values: activate, archive, pause."
	for _, name := range []string{"set_campaign_state", "set_ad_group_state", "set_ad_state"} {
		id := map[string]string{"set_campaign_state": "campaign_id", "set_ad_group_state": "ad_group_id", "set_ad_state": "ad_id"}[name]
		wantError(t, s, name, map[string]any{id: "x"}, "Invalid state: undefined. "+allowed)
		wantError(t, s, name, map[string]any{id: "x", "state": "delete"}, "Invalid state: delete. "+allowed)
	}
	if len(f.calls) != 0 {
		t.Fatalf("unexpected upstream calls: %v", f.calls)
	}
	if _, isErr := run(t, s, "set_campaign_state", map[string]any{"campaign_id": "camp 1", "state": "pause"}); isErr {
		t.Fatal("pause failed")
	}
	if got := f.last(t); got.Path != "/campaigns/camp%201/pause" || got.Method != "post" {
		t.Fatalf("call = %+v", got)
	}
}

func TestListPagination(t *testing.T) {
	s, f := newTestServer(Config{})
	for _, limit := range []float64{0, 501, -1} {
		wantError(t, s, "list_campaigns", map[string]any{"limit": limit}, "limit must be between 1 and 500.")
	}
	if len(f.calls) != 0 {
		t.Fatal("invalid limit must not reach upstream")
	}
	tests := []struct {
		tool string
		args map[string]any
		path string
		want map[string]any
	}{
		{"list_campaigns", nil, "/campaigns", map[string]any{"limit": "20", "order": "desc"}},
		{"list_campaigns", map[string]any{"limit": 500, "order": "asc", "after": "c1"}, "/campaigns", map[string]any{"limit": "500", "order": "asc", "after": "c1"}},
		{"list_ad_groups", map[string]any{"campaign_id": "camp_1", "limit": 1, "before": "b"}, "/ad_groups", map[string]any{"campaign_id": "camp_1", "limit": "1", "order": "desc", "before": "b"}},
		{"list_ads", map[string]any{"ad_group_id": "ag_1"}, "/ads", map[string]any{"ad_group_id": "ag_1", "limit": "20", "order": "desc"}},
	}
	for _, tc := range tests {
		if _, isErr := run(t, s, tc.tool, tc.args); isErr {
			t.Fatalf("%s failed", tc.tool)
		}
		if got := f.last(t); got.Method != "get" || got.Path != tc.path || !reflect.DeepEqual(got.Params, tc.want) {
			t.Errorf("%s: call = %+v, want path %s params %v", tc.tool, got, tc.path, tc.want)
		}
	}
}

var chatCard = func(name string) map[string]any {
	return map[string]any{"name": name, "creative_type": "chat_card", "title": "Find your AI gaps",
		"body": "Track your brand in AI answers.", "target_url": "https://trakkr.ai", "file_id": "file_1"}
}

func TestBuildCampaign(t *testing.T) {
	s, f := newTestServer(Config{}, map[string]any{"id": "camp_1"}, map[string]any{"id": "ag_1"}, map[string]any{"id": "ad_1"}, map[string]any{"id": "ad_2"})
	out, isErr := run(t, s, "build_campaign", map[string]any{
		"name": "Category test", "budget_usd": 50, "idempotency_key": "tree-1",
		"ad_group": map[string]any{"name": "Buyers", "billing_event": "click", "max_bid_usd": 1.5},
		"ads":      []any{chatCard("Variant A"), chatCard("Variant B")},
	})
	if isErr || out["error"] != nil {
		t.Fatalf("build failed: %v", out)
	}
	var paths, keys []string
	for _, c := range f.calls {
		paths = append(paths, c.Path)
		keys = append(keys, c.Key)
		if c.Body["status"] != "paused" {
			t.Errorf("%s created with status %v", c.Path, c.Body["status"])
		}
	}
	if !reflect.DeepEqual(paths, []string{"/campaigns", "/ad_groups", "/ads", "/ads"}) {
		t.Errorf("paths = %v", paths)
	}
	if !reflect.DeepEqual(keys, []string{"tree-1:campaign", "tree-1:ad_group", "tree-1:ad_0", "tree-1:ad_1"}) {
		t.Errorf("keys = %v", keys)
	}
	if f.calls[1].Body["campaign_id"] != "camp_1" || f.calls[2].Body["ad_group_id"] != "ag_1" {
		t.Errorf("ids not chained: %v / %v", f.calls[1].Body, f.calls[2].Body)
	}
	if sub(t, out, "created", "campaign", "id") != "camp_1" || len(sub(t, out, "created", "ads").([]any)) != 2 {
		t.Errorf("created = %v", out["created"])
	}
	if !strings.HasPrefix(out["note"].(string), "Created paused.") {
		t.Errorf("note = %v", out["note"])
	}
}

func TestBuildCampaignPartialFailure(t *testing.T) {
	forbidden := &APIError{StatusCode: 403, Detail: "Access denied."}
	tests := []struct {
		name      string
		responses []any
		wantAds   int
		wantMsg   string
	}{
		{"ad group fails", []any{map[string]any{"id": "camp_1"}, forbidden}, 0, "Access denied."},
		{"second ad fails", []any{map[string]any{"id": "camp_1"}, map[string]any{"id": "ag_1"}, map[string]any{"id": "ad_1"}, forbidden}, 1, "Access denied."},
		{"no campaign id", []any{map[string]any{}}, 0, "Campaign was created but no id was returned."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newTestServer(Config{}, tc.responses...)
			out, isErr := run(t, s, "build_campaign", map[string]any{
				"name": "Category test", "budget_usd": 50,
				"ad_group": map[string]any{"name": "Buyers", "billing_event": "click", "max_bid_usd": 1.5},
				"ads":      []any{chatCard("Variant A"), chatCard("Variant B")},
			})
			if isErr {
				t.Fatal("partial failure must be reported as data, not isError")
			}
			if sub(t, out, "created", "campaign") == nil || sub(t, out, "error", "message") != tc.wantMsg {
				t.Fatalf("out = %v", out)
			}
			if n := len(sub(t, out, "created", "ads").([]any)); n != tc.wantAds {
				t.Errorf("ads created = %d, want %d", n, tc.wantAds)
			}
		})
	}

	t.Run("campaign fails", func(t *testing.T) {
		s, _ := newTestServer(Config{}, forbidden)
		wantError(t, s, "build_campaign", map[string]any{
			"name": "Category test", "budget_usd": 50,
			"ad_group": map[string]any{"name": "Buyers", "billing_event": "click", "max_bid_usd": 1.5},
			"ads":      []any{chatCard("A")},
		}, "Access denied.")
	})
}

func TestBuildCampaignValidation(t *testing.T) {
	s, f := newTestServer(Config{})
	group := map[string]any{"name": "Buyers", "billing_event": "impression", "max_bid_usd": 1.5}
	wantError(t, s, "build_campaign", map[string]any{"name": "Conv", "budget_usd": 50, "bidding_type": "conversions",
		"conversion_event_setting_id": "e1", "ad_group": group, "ads": []any{chatCard("A")}},
		"Conversion-optimized campaign ad groups must use billing_event='click'. The bid is your CPA input even though billing remains per click.")
	wantError(t, s, "build_campaign", map[string]any{"name": "Conv", "budget_usd": 50, "ad_group": group, "ads": []any{}},
		"ads must include at least one ad.")
	if len(f.calls) != 0 {
		t.Fatalf("unexpected upstream calls: %v", f.calls)
	}
}

func validEvent(ts int64) map[string]any {
	return map[string]any{"id": "evt_1", "type": "order_created", "timestamp_ms": ts,
		"action_source": "web", "source_url": "https://example.com",
		"data": map[string]any{"type": "contents", "amount": 1999, "currency": "USD"}}
}

func TestSendConversions(t *testing.T) {
	s, f := newTestServer(Config{})
	ts := now().UnixMilli()
	bad := validEvent(ts)
	bad["user"] = map[string]any{"email": "a@b.co"}

	wantError(t, s, "send_conversions", map[string]any{"pixel_id": "px_1", "events": []any{validEvent(ts), bad}},
		"events[1].user must not include raw email addresses. Send email_sha256.")
	wantError(t, s, "send_conversions", map[string]any{"pixel_id": "px_1", "events": []any{validEvent(1000)}},
		"events include a timestamp older than 7 days.")
	wantError(t, s, "send_conversions", map[string]any{"pixel_id": "px_1", "events": []any{}},
		"events must include at least one event.")
	if len(f.calls) != 0 {
		t.Fatalf("invalid batches must not reach upstream: %v", f.calls)
	}

	for _, validateOnly := range []bool{false, true} {
		args := map[string]any{"pixel_id": "px_1", "events": []any{validEvent(ts)}}
		if validateOnly {
			args["validate_only"] = true
		}
		if out, isErr := run(t, s, "send_conversions", args); isErr {
			t.Fatalf("send failed: %v", out)
		}
		got := f.last(t)
		if got.Method != "conversions" || got.Params["pid"] != "px_1" || got.Body["validate_only"] != validateOnly || len(got.Body["events"].([]any)) != 1 {
			t.Errorf("validate_only=%v: call = %+v", validateOnly, got)
		}
	}
}

func TestGetInsights(t *testing.T) {
	s, f := newTestServer(Config{}, map[string]any{"data": []any{}})
	tr := map[string]any{"type": "unix_range", "start": 1764547200, "end": 1765152000}
	if _, isErr := run(t, s, "get_insights", map[string]any{"scope": "campaign", "entity_id": "camp_1", "aggregation_level": "campaign", "time_range": tr, "limit": 100}); isErr {
		t.Fatal("get_insights failed")
	}
	got := f.last(t)
	if got.Method != "get" || got.Path != "/campaigns/camp_1/insights" {
		t.Fatalf("call = %+v", got)
	}
	if got.Params["time_granularity"] != "daily" || got.Params["aggregation_level"] != "campaign" || got.Params["limit"] != "100" {
		t.Errorf("params = %v", got.Params)
	}
	if tr := got.Params["time_ranges"].([]string); len(tr) != 1 || !strings.Contains(tr[0], `"unix_range"`) {
		t.Errorf("time_ranges = %v", got.Params["time_ranges"])
	}
	wantError(t, s, "get_insights", map[string]any{"scope": "galaxy"}, "Invalid scope: galaxy. Allowed values: account, ad, ad_group, campaign.")
	wantError(t, s, "get_insights", map[string]any{"scope": "account", "limit": 2001}, "limit must be between 1 and 2000.")
}

func TestAPIErrorRendering(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{&APIError{StatusCode: 404, Detail: friendlyErrors[404]}, "Resource not found. Check the id and try again."},
		{&APIError{StatusCode: 401, Detail: friendlyErrors[401]}, "Invalid or expired OPENAI_ADS_API_KEY."},
		{errors.New("boom"), "boom"},
	}
	for _, tc := range tests {
		s, _ := newTestServer(Config{}, tc.err)
		wantError(t, s, "get_campaign", map[string]any{"campaign_id": "missing"}, tc.want)
	}
}

func TestIsErrorFlag(t *testing.T) {
	s, _ := newTestServer(Config{}, map[string]any{"id": "camp_1"}, map[string]any{"error": true, "message": "from upstream"})
	if out, isErr := run(t, s, "get_campaign", map[string]any{"campaign_id": "camp_1"}); isErr || out["id"] != "camp_1" {
		t.Errorf("success: isErr=%v %v", isErr, out)
	}
	// A payload that itself carries error:true is flagged too.
	if _, isErr := run(t, s, "get_campaign", map[string]any{"campaign_id": "camp_1"}); !isErr {
		t.Error("error:true payload must set isError")
	}
	wantError(t, s, "get_campaign", map[string]any{}, "campaign_id is required.")
}

func TestClientInitFailure(t *testing.T) {
	s := NewServer(Config{})
	s.NewClient = func(string, string) (API, error) { return nil, errors.New("OPENAI_ADS_API_KEY is required.") }
	wantError(t, s, "get_account", nil, "OpenAI Ads MCP client is not initialized. OPENAI_ADS_API_KEY is required.")
}

func TestHTTPBaseURLOverrideBlocked(t *testing.T) {
	s, _ := newTestServer(Config{})
	ctx := WithRequest(context.Background(), Request{APIKey: "k", BaseURL: "https://evil.example/v1", HTTP: true})
	if _, err := s.client(ctx); err == nil || err.Error() != "X-OpenAI-Ads-API-Base-Url is disabled for HTTP requests." {
		t.Fatalf("err = %v", err)
	}
	s.Config.AllowBaseOverride = true
	if _, err := s.client(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSchemasMatchTools(t *testing.T) {
	files, err := toolSchemas.ReadDir("schemas")
	if err != nil {
		t.Fatal(err)
	}
	schemas := map[string]schemaEntry{}
	for _, f := range files {
		raw, err := toolSchemas.ReadFile("schemas/" + f.Name())
		if err != nil {
			t.Fatal(err)
		}
		var entries []schemaEntry
		if err := json.Unmarshal(raw, &entries); err != nil {
			t.Fatalf("%s: %v", f.Name(), err)
		}
		for _, e := range entries {
			if _, dup := schemas[e.Name]; dup {
				t.Errorf("duplicate schema for %s", e.Name)
			}
			schemas[e.Name] = e
		}
	}
	for _, tool := range AllTools() {
		e, ok := schemas[tool.Name]
		if !ok {
			t.Errorf("tool %s has no schema", tool.Name)
			continue
		}
		delete(schemas, tool.Name)
		var sch struct {
			Type string `json:"type"`
		}
		if strings.TrimSpace(e.Description) == "" || json.Unmarshal(e.InputSchema, &sch) != nil || sch.Type != "object" {
			t.Errorf("tool %s: empty description or non-object input schema", tool.Name)
		}
	}
	for name := range schemas {
		t.Errorf("schema %s has no tool", name)
	}
}
