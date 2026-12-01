package ads

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func multiImageArgs() map[string]any {
	return map[string]any{"ad_group_id": "ag_1", "name": "Multi", "creative_type": "chat_card", "title": "Track AI visibility",
		"body": "See where your brand appears.", "target_url": "https://trakkr.ai", "file_ids": []any{"f1", "f2", "f3", "f4"}}
}

func TestCreateAdMultiImageAndLandingPage(t *testing.T) {
	s, f := newTestServer(Config{})
	args := multiImageArgs()
	args["landing_page_configuration"] = map[string]any{"query_string_template": "utm_source=chatgpt"}
	if out, isErr := run(t, s, "create_ad", args); isErr {
		t.Fatal(out)
	}
	got := f.last(t)
	want := map[string]any{"type": "chat_card", "title": "Track AI visibility", "body": "See where your brand appears.",
		"target_url": "https://trakkr.ai", "file_ids": []string{"f1", "f2", "f3", "f4"}}
	if !reflect.DeepEqual(got.Body["creative"], want) || got.Body["status"] != "paused" ||
		!reflect.DeepEqual(got.Body["landing_page_configuration"], map[string]any{"query_string_template": "utm_source=chatgpt"}) {
		t.Errorf("body = %v", got.Body)
	}
}

func TestCreateAdCreativeValidation(t *testing.T) {
	s, _ := newTestServer(Config{})
	with := func(k string, v any) map[string]any {
		a := multiImageArgs()
		a[k] = v
		return a
	}
	wantError(t, s, "create_ad", with("file_ids", []any{"a", "b", "c"}), "file_ids must contain 4-6 file ids.")
	wantError(t, s, "create_ad", with("file_ids", []any{"a", "a", "b", "c"}), "file_ids must be distinct.")
	wantError(t, s, "create_ad", with("file_id", "f1"), "file_ids cannot be combined with file_id, image_crop, or price.")
	wantError(t, s, "create_ad", with("creative_type", "product_ad_template"), "file_ids requires creative_type chat_card.")
	single := multiImageArgs()
	delete(single, "file_ids")
	single["file_id"] = "f1"
	single["image_crop"] = map[string]any{"x": 0, "y": 0, "width": 10}
	wantError(t, s, "create_ad", single, "image_crop.height must be a number.")
	wantError(t, s, "create_ad", with("landing_page_configuration", map[string]any{"query_string_template": 5}),
		"landing_page_configuration.query_string_template must be a string of at most 2048 characters.")
}

func TestCreateAdImageCrop(t *testing.T) {
	s, f := newTestServer(Config{})
	a := multiImageArgs()
	delete(a, "file_ids")
	a["file_id"] = "f1"
	a["image_crop"] = map[string]any{"x": 1, "y": 2, "width": 3, "height": 4}
	if out, isErr := run(t, s, "create_ad", a); isErr {
		t.Fatal(out)
	}
	if got := sub(t, f.last(t).Body, "creative", "image_crop"); !reflect.DeepEqual(got, map[string]any{"x": 1.0, "y": 2.0, "width": 3.0, "height": 4.0}) {
		t.Errorf("image_crop = %v", got)
	}
}

func TestUpdateAdLandingPage(t *testing.T) {
	s, f := newTestServer(Config{})
	if out, isErr := run(t, s, "update_ad", map[string]any{"ad_id": "ad_1", "clear_landing_page_configuration": true}); isErr {
		t.Fatal(out)
	}
	if v, present := f.last(t).Body["landing_page_configuration"]; !present || v != nil {
		t.Errorf("body = %v", f.last(t).Body)
	}
	// Multi-image update keeps images and destination when they are omitted.
	if out, isErr := run(t, s, "update_ad", map[string]any{"ad_id": "ad_1", "creative_type": "chat_card", "title": "New", "body": "b"}); isErr {
		t.Fatal(out)
	}
	if got := sub(t, f.last(t).Body, "creative"); !reflect.DeepEqual(got, map[string]any{"type": "chat_card", "title": "New", "body": "b"}) {
		t.Errorf("creative = %v", got)
	}
	wantError(t, s, "update_ad", map[string]any{"ad_id": "ad_1", "clear_landing_page_configuration": true, "landing_page_configuration": map[string]any{}},
		"clear_landing_page_configuration is update-only and excludes landing_page_configuration.")
}

func TestAdReadTools(t *testing.T) {
	s, f := newTestServer(Config{Readonly: true})
	if out, isErr := run(t, s, "list_ads", map[string]any{"name": "Card", "include": []any{"serving_issues"}}); isErr {
		t.Fatal(out)
	}
	want := map[string]any{"limit": "20", "order": "desc", "name": "Card", "include[]": []string{"serving_issues"}}
	if got := f.last(t); got.Path != "/ads" || !reflect.DeepEqual(got.Params, want) {
		t.Errorf("list_ads = %+v", got)
	}
	wantError(t, s, "get_ad", map[string]any{"ad_id": "a", "include": []any{"bogus"}}, "Invalid include: bogus. Allowed values: serving_issues.")
	for tool, call := range map[string]call{
		"preview_ad":                {Method: "post", Path: "/ads/ad_1/preview"},
		"get_ad_landing_page_crawl": {Method: "get", Path: "/ads/ad_1/landing_page_crawl"},
	} {
		if out, isErr := run(t, s, tool, map[string]any{"ad_id": "ad_1"}); isErr {
			t.Fatal(out)
		}
		if got := f.last(t); got.Method != call.Method || got.Path != call.Path {
			t.Errorf("%s = %+v", tool, got)
		}
	}
}

func TestUploadCreativePurpose(t *testing.T) {
	s, f := newTestServer(Config{})
	if _, isErr := run(t, s, "upload_creative", map[string]any{"image_url": "https://acme.example", "purpose": "account_favicon"}); isErr {
		t.Fatal("upload failed")
	}
	if got := f.last(t); !reflect.DeepEqual(got.Body, map[string]any{"image_url": "https://acme.example", "purpose": "account_favicon"}) {
		t.Errorf("body = %v", got.Body)
	}
	file := filepath.Join(t.TempDir(), "icon.png")
	if err := os.WriteFile(file, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, isErr := run(t, s, "upload_creative", map[string]any{"file_path": file, "purpose": "account_favicon"}); isErr {
		t.Fatal("upload failed")
	}
	if got := f.last(t); !reflect.DeepEqual(got.Fields, map[string]string{"purpose": "account_favicon"}) {
		t.Errorf("fields = %v", got.Fields)
	}
	wantError(t, s, "upload_creative", map[string]any{"image_url": "https://x", "purpose": "other"}, "Invalid purpose: other. Allowed values: account_favicon.")
}

func TestAudienceUploadFile(t *testing.T) {
	s, f := newTestServer(Config{}, map[string]any{"file_id": "oaisdmntci_1"})
	file := filepath.Join(t.TempDir(), "aud.csv")
	if err := os.WriteFile(file, []byte("email\na@b.co\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, isErr := run(t, s, "manage_audience", map[string]any{"action": "upload_file", "file_path": file})
	if isErr {
		t.Fatal(out)
	}
	got := f.last(t)
	if got.Method != "upload" || got.Path != "/uploads" || got.File != file || !reflect.DeepEqual(got.Fields, map[string]string{"purpose": "custom_audience"}) {
		t.Errorf("call = %+v", got)
	}
	if out["file_id"] != "oaisdmntci_1" || out["filename"] != "aud.csv" || out["mimetype"] != "text/csv" || out["file_size"] != 13.0 {
		t.Errorf("out = %v", out)
	}
	bad := filepath.Join(t.TempDir(), "aud.xlsx")
	if err := os.WriteFile(bad, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantError(t, s, "manage_audience", map[string]any{"action": "upload_file", "file_path": bad}, "file_path must be a .csv or .txt file.")
	wantError(t, s, "manage_audience", map[string]any{"action": "upload_file", "file_path": file + ".missing"}, "file_path must point to an existing file.")
}

func TestAudienceCreate(t *testing.T) {
	s, f := newTestServer(Config{})
	if out, isErr := run(t, s, "manage_audience", map[string]any{"action": "create", "name": "Recent buyers", "description": "d"}); isErr {
		t.Fatal(out)
	}
	if got := f.last(t); got.Path != "/custom_audiences" || !reflect.DeepEqual(got.Body, map[string]any{"name": "Recent buyers", "description": "d"}) || got.Key != "" {
		t.Errorf("empty create = %+v", got)
	}
	args := map[string]any{"action": "create", "name": "Buyers", "file_id": "f1", "filename": "a.csv", "mimetype": "text/csv", "file_size": 12, "identifier_type": "gaid", "identifier_resolution": "auto"}
	if out, isErr := run(t, s, "manage_audience", args); isErr {
		t.Fatal(out)
	}
	want := map[string]any{"name": "Buyers", "file_id": "f1", "filename": "a.csv", "mimetype": "text/csv", "file_size": int64(12), "identifier_type": "gaid", "identifier_resolution": "auto"}
	if got := f.last(t); !reflect.DeepEqual(got.Body, want) {
		t.Errorf("file create body = %v", got.Body)
	}
	wantError(t, s, "manage_audience", map[string]any{"action": "create", "name": "Buyers", "members": []any{}, "filename": "a.csv"}, "filename requires file_id (omit it to create an empty audience).")
	wantError(t, s, "manage_audience", map[string]any{"action": "create", "name": "Buyers", "file_id": "f1", "filename": "a.csv", "mimetype": "text/csv"}, "file_size must be an integer between 1 and 500000000.")
	wantError(t, s, "manage_audience", map[string]any{"action": "create", "name": "Buyers", "file_id": "f1", "filename": "a.csv", "mimetype": "text/csv", "file_size": 1, "identifier_type": "ssn"},
		"Invalid identifier_type: ssn. Allowed values: email, email_sha256, gaid, phone, phone_number_sha256.")
}

func TestAudienceMembership(t *testing.T) {
	s, f := newTestServer(Config{})
	args := map[string]any{"action": "add", "audience_id": "caud_1", "expected_revision": 2, "idempotency_key": "k1",
		"identifiers": []any{map[string]any{"identifier_type": "email", "identifier": "a@b.co"}, "38400000-8cf0-11bd-b23e-10b96e40000d"}, "identifier_type": "gaid"}
	if out, isErr := run(t, s, "manage_audience", args); isErr {
		t.Fatal(out)
	}
	got := f.last(t)
	want := map[string]any{"expected_revision": int64(2), "identifiers": []any{
		map[string]any{"identifier_type": "email", "identifier": "a@b.co"},
		map[string]any{"identifier_type": "gaid", "identifier": "38400000-8cf0-11bd-b23e-10b96e40000d"}}}
	if got.Path != "/custom_audiences/caud_1/add" || got.Key != "k1" || !reflect.DeepEqual(got.Body, want) {
		t.Errorf("add = %+v", got)
	}

	if out, isErr := run(t, s, "manage_audience", args); isErr || out["idempotency_key"] != nil {
		t.Fatalf("caller-supplied key must not be echoed: %v", out)
	}
	out, isErr := run(t, s, "manage_audience", map[string]any{"action": "remove", "audience_id": "caud_1", "file_id": "f9", "identifier_resolution": "auto"})
	if isErr {
		t.Fatal(out)
	}
	if key, _ := out["idempotency_key"].(string); key == "" || key != f.last(t).Key {
		t.Errorf("generated key not echoed: response %v, sent %q", out["idempotency_key"], f.last(t).Key)
	}
	if got := f.last(t); got.Path != "/custom_audiences/caud_1/remove" || got.Key == "" || !reflect.DeepEqual(got.Body, map[string]any{"file_id": "f9", "identifier_resolution": "auto"}) {
		t.Errorf("remove = %+v", got)
	}
	wantError(t, s, "manage_audience", map[string]any{"action": "add", "audience_id": "c", "file_id": "f", "identifiers": []any{"x"}}, "Provide exactly one of file_id or identifiers.")
	wantError(t, s, "manage_audience", map[string]any{"action": "add", "audience_id": "c"}, "Provide exactly one of file_id or identifiers.")
	wantError(t, s, "manage_audience", map[string]any{"action": "add", "audience_id": "c", "identifiers": []any{"x"}},
		"Each identifier needs an identifier_type (or pass a top-level identifier_type for plain strings).")
	wantError(t, s, "manage_audience", map[string]any{"action": "add", "audience_id": "c", "file_id": "f", "expected_revision": -1}, "expected_revision must be a non-negative integer.")
}

func TestAudienceReplaceMerge(t *testing.T) {
	s, f := newTestServer(Config{})
	if out, isErr := run(t, s, "manage_audience", map[string]any{"action": "replace", "audience_id": "caud_1", "file_id": "f2", "expected_revision": 3, "identifier_resolution": "auto"}); isErr {
		t.Fatal(out)
	}
	if got := f.last(t); got.Path != "/custom_audiences/caud_1/replace" || got.Key == "" ||
		!reflect.DeepEqual(got.Body, map[string]any{"file_id": "f2", "expected_revision": int64(3), "identifier_resolution": "auto"}) {
		t.Errorf("replace = %+v", got)
	}
	wantError(t, s, "manage_audience", map[string]any{"action": "replace", "audience_id": "caud_1", "file_id": "f2"}, "expected_revision is required (read membership_revision from get_audience).")

	if out, isErr := run(t, s, "manage_audience", map[string]any{"action": "merge", "name": "All buyers", "custom_audience_ids": []any{"a", "b"}, "idempotency_key": "m1"}); isErr {
		t.Fatal(out)
	}
	if got := f.last(t); got.Path != "/custom_audiences/merge" || got.Key != "m1" ||
		!reflect.DeepEqual(got.Body, map[string]any{"name": "All buyers", "custom_audience_ids": []string{"a", "b"}}) {
		t.Errorf("merge = %+v", got)
	}
	wantError(t, s, "manage_audience", map[string]any{"action": "merge", "name": "All buyers", "custom_audience_ids": []any{"a"}}, "custom_audience_ids must contain 2-64 audience ids.")
	wantError(t, s, "manage_audience", map[string]any{"action": "merge", "name": "All buyers", "custom_audience_ids": []any{"a", "a"}}, "custom_audience_ids must be distinct.")
}

func TestAudienceOperations(t *testing.T) {
	s, f := newTestServer(Config{})
	cases := []struct {
		args         map[string]any
		method, path string
	}{
		{map[string]any{"action": "list_operations", "audience_id": "c1", "limit": 5, "cursor": "x"}, "get", "/custom_audiences/c1/operations"},
		{map[string]any{"action": "get_operation", "audience_id": "c1", "operation_id": "op1"}, "get", "/custom_audiences/c1/operations/op1"},
		{map[string]any{"action": "cancel_operation", "audience_id": "c1", "operation_id": "op1"}, "post", "/custom_audiences/c1/operations/op1/cancel"},
		{map[string]any{"action": "resume_operation", "audience_id": "c1", "operation_id": "op1"}, "post", "/custom_audiences/c1/operations/op1/resume"},
		{map[string]any{"action": "archive", "audience_id": "c1"}, "post", "/custom_audiences/c1/archive"},
	}
	for _, tc := range cases {
		if out, isErr := run(t, s, "manage_audience", tc.args); isErr {
			t.Fatal(out)
		}
		if got := f.last(t); got.Method != tc.method || got.Path != tc.path || got.Key != "" {
			t.Errorf("%v = %+v", tc.args["action"], got)
		}
	}
	if got := f.calls[0]; !reflect.DeepEqual(got.Params, map[string]any{"limit": "5", "cursor": "x"}) {
		t.Errorf("list_operations params = %v", got.Params)
	}
	wantError(t, s, "manage_audience", map[string]any{"action": "get_operation", "audience_id": "c1"}, "operation_id is required.")
	wantError(t, s, "manage_audience", map[string]any{"action": "list_operations", "audience_id": "c1", "limit": 101}, "limit must be between 1 and 100.")
}

func TestAudienceReadonly(t *testing.T) {
	s, f := newTestServer(Config{Readonly: true})
	if out, isErr := run(t, s, "manage_audience", map[string]any{"action": "get_operation", "audience_id": "c1", "operation_id": "op1"}); isErr {
		t.Fatal(out)
	}
	wantError(t, s, "manage_audience", map[string]any{"action": "archive", "audience_id": "c1"}, "OPENAI_ADS_MCP_READONLY=1 permits only list_operations and get_operation for manage_audience.")
	if len(f.calls) != 1 {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestAudienceListAndGeoFilters(t *testing.T) {
	s, f := newTestServer(Config{})
	args := map[string]any{"intended_use": "exclusion", "custom_audience_ids": []any{"a", "b"}, "matched_count_granularity": "granular"}
	if out, isErr := run(t, s, "list_audiences", args); isErr {
		t.Fatal(out)
	}
	want := map[string]any{"limit": "20", "order": "desc", "intended_use": "exclusion", "matched_count_granularity": "granular", "custom_audience_ids[]": []string{"a", "b"}}
	if got := f.last(t); !reflect.DeepEqual(got.Params, want) {
		t.Errorf("params = %v", got.Params)
	}
	wantError(t, s, "list_audiences", map[string]any{"intended_use": "x"}, "Invalid intended_use: x. Allowed values: bid_multiplier, exclusion, inclusion.")
	if out, isErr := run(t, s, "get_audience", map[string]any{"audience_id": "a", "matched_count_granularity": "granular"}); isErr {
		t.Fatal(out)
	}
	if got := f.last(t); !reflect.DeepEqual(got.Params, map[string]any{"matched_count_granularity": "granular"}) {
		t.Errorf("get params = %v", got.Params)
	}
	if out, isErr := run(t, s, "search_geo", map[string]any{"query": "Paris", "limit": 100}); isErr {
		t.Fatal(out)
	}
	if got := f.last(t); !reflect.DeepEqual(got.Params, map[string]any{"q": "Paris", "limit": 100}) {
		t.Errorf("geo params = %v", got.Params)
	}
	wantError(t, s, "search_geo", map[string]any{"query": "Paris", "limit": 101}, "limit must be between 1 and 100.")
}
