package ads

import (
	"reflect"
	"strings"
	"testing"
)

func TestFeedReadTools(t *testing.T) {
	s, f := newTestServer(Config{})
	run(t, s, "list_feeds", map[string]any{"limit": 500, "after": "a", "include_product_count": true, "inventory_type": "hotel"})
	want := map[string]any{"limit": "500", "after": "a", "include": []string{"product_count"}, "inventory_type": "hotel"}
	if c := f.last(t); c.Method != "get" || c.Path != "/feeds" || !reflect.DeepEqual(c.Params, want) {
		t.Fatalf("list_feeds: %+v", c)
	}
	wantError(t, s, "list_feeds", map[string]any{"limit": 501}, "limit must be between 1 and 500.")

	run(t, s, "list_feed_uploads", map[string]any{"limit": 100, "paginate": true, "feed_id": "fd_1", "before": "b"})
	want = map[string]any{"limit": "100", "paginate": true, "feed_id": "fd_1", "before": "b"}
	if c := f.last(t); c.Path != "/feeds/uploads" || !reflect.DeepEqual(c.Params, want) {
		t.Fatalf("list_feed_uploads: %+v", c)
	}
	wantError(t, s, "list_feed_uploads", map[string]any{"limit": 101}, "limit must be between 1 and 100.")

	run(t, s, "get_feed", map[string]any{"feed_id": "fd/1"})
	if c := f.last(t); c.Path != "/feeds/fd%2F1/settings" || len(c.Params) != 0 {
		t.Fatalf("settings: %+v", c)
	}
	run(t, s, "get_feed", map[string]any{"feed_id": "fd_1", "view": "sftp_access"})
	if c := f.last(t); c.Path != "/feeds/fd_1/sftp_access" {
		t.Fatalf("sftp: %+v", c)
	}
	run(t, s, "get_feed", map[string]any{"feed_id": "fd_1", "view": "review_status", "is_approved": false, "include_rejection_reasons": true, "limit": 2})
	want = map[string]any{"is_approved": false, "include_rejection_reasons": true, "limit": "2"}
	if c := f.last(t); c.Path != "/feeds/fd_1/products" || !reflect.DeepEqual(c.Params, want) {
		t.Fatalf("review: %+v", c)
	}
	wantError(t, s, "get_feed", map[string]any{"feed_id": "fd_1", "view": "review_status"}, "is_approved is required for view=review_status.")
	wantError(t, s, "get_feed", map[string]any{"feed_id": "fd_1", "view": "x"}, "Invalid view: x. Allowed values: review_status, settings, sftp_access.")
	wantError(t, s, "get_feed", nil, "feed_id is required.")
}

func TestQueryFeedItems(t *testing.T) {
	s, f := newTestServer(Config{})
	filters := []any{map[string]any{"field": "brand", "operator": "in", "values": []any{"Acme"}}}
	run(t, s, "query_feed_items", map[string]any{"feed_id": "fd_1", "filters": filters, "limit": 20, "after": "p"})
	want := map[string]any{"filters": []any{map[string]any{"field": "brand", "operator": "in", "values": []string{"Acme"}}}, "limit": float64(20), "after": "p"}
	if c := f.last(t); c.Method != "post" || c.Path != "/feeds/fd_1/products/query" || !reflect.DeepEqual(c.Body, want) {
		t.Fatalf("products: %+v", c)
	}
	run(t, s, "query_feed_items", map[string]any{"feed_id": "fd_1", "mode": "items", "filters": []any{}, "include_rejection_reasons": true})
	if c := f.last(t); c.Path != "/feeds/fd_1/items/query" || c.Body["include_rejection_reasons"] != true {
		t.Fatalf("items: %+v", c)
	}
	n := len(f.calls)
	wantError(t, s, "query_feed_items", map[string]any{"feed_id": "fd_1", "include_rejection_reasons": true}, "include_rejection_reasons requires mode=items.")
	wantError(t, s, "query_feed_items", map[string]any{"feed_id": "fd_1", "limit": 0}, "limit must be between 1 and 500.")
	wantError(t, s, "query_feed_items", map[string]any{"feed_id": "fd_1", "filters": []any{map[string]any{"field": "brand", "operator": "eq", "values": []any{"a"}}}},
		"Invalid filters.operator: eq. Allowed values: contains, gt, gte, in, lt, lte, not_contains, not_in, starts_with.")
	wantError(t, s, "query_feed_items", map[string]any{"feed_id": "fd_1", "filters": []any{map[string]any{"field": "brand", "operator": "in"}}}, "filters.values must be a list of strings.")
	if len(f.calls) != n {
		t.Fatal("invalid calls must not reach the API")
	}
}

func TestManageFeeds(t *testing.T) {
	s, f := newTestServer(Config{})
	run(t, s, "manage_feeds", map[string]any{"action": "create", "name": "Spring", "countries": []any{"US"}, "inventory_type": "hotel", "schema_profile": "hotel_property_v1", "idempotency_key": "k1"})
	want := map[string]any{"name": "Spring", "countries": []string{"US"}, "inventory_type": "hotel", "schema_profile": "hotel_property_v1"}
	if c := f.last(t); c.Method != "post" || c.Path != "/feeds" || c.Key != "k1" || !reflect.DeepEqual(c.Body, want) {
		t.Fatalf("create: %+v", c)
	}
	run(t, s, "manage_feeds", map[string]any{"action": "update_settings", "feed_id": "fd_1", "name": "N", "is_search_eligible_respected": false})
	if c := f.last(t); c.Method != "PATCH" || c.Path != "/feeds/fd_1/settings" || !reflect.DeepEqual(c.Body, map[string]any{"name": "N", "is_search_eligible_respected": false}) {
		t.Fatalf("update_settings: %+v", c)
	}
	for action, suffix := range map[string]string{"archive": "/archive", "activate_sftp": "/sftp_access/activate", "pause_sftp": "/sftp_access/pause"} {
		run(t, s, "manage_feeds", map[string]any{"action": action, "feed_id": "fd_1"})
		if c := f.last(t); c.Method != "post" || c.Path != "/feeds/fd_1"+suffix || len(c.Body) != 0 {
			t.Fatalf("%s: %+v", action, c)
		}
	}
	run(t, s, "manage_feeds", map[string]any{"action": "set_sftp_access", "feed_id": "fd_1", "authentication_method": "ssh_key", "ssh_public_key": "ssh-ed25519 AAA"})
	if c := f.last(t); c.Path != "/feeds/fd_1/sftp_access" || !reflect.DeepEqual(c.Body, map[string]any{"authentication_method": "ssh_key", "ssh_public_key": "ssh-ed25519 AAA"}) {
		t.Fatalf("set_sftp_access: %+v", c)
	}

	products := []any{map[string]any{"id": "p1", "variants": []any{
		map[string]any{"id": "v1", "availability": map[string]any{"available": false}},
		map[string]any{"id": "v2", "title": "T", "price": map[string]any{"amount": float64(8999), "currency": "USD"}},
	}}}
	run(t, s, "manage_feeds", map[string]any{"action": "update_products", "feed_id": "fd_1", "products": products})
	if c := f.last(t); c.Method != "PATCH" || c.Path != "/feeds/fd_1/products" || !reflect.DeepEqual(c.Body["products"], products) {
		t.Fatalf("update_products: %+v", c)
	}

	n := len(f.calls)
	bad := func(args map[string]any, msg string) {
		t.Helper()
		wantError(t, s, "manage_feeds", args, msg)
	}
	bad(map[string]any{"action": "create"}, "name is required.")
	bad(map[string]any{"action": "create", "name": strings.Repeat("x", 256)}, "name must be 1-255 characters.")
	bad(map[string]any{"action": "create", "name": "N", "idempotency_key": " "}, "idempotency_key must contain at least one non-whitespace character.")
	bad(map[string]any{"action": "update_settings", "feed_id": "fd_1"}, "update_settings needs at least one of name, is_search_eligible_respected, is_full_refresh.")
	bad(map[string]any{"action": "archive"}, "feed_id is required.")
	bad(map[string]any{"action": "set_sftp_access", "feed_id": "fd_1", "authentication_method": "key"}, "Invalid authentication_method: key. Allowed values: password, ssh_key.")
	bad(map[string]any{"action": "set_sftp_access", "feed_id": "fd_1", "authentication_method": "ssh_key"}, "ssh_public_key is required for authentication_method=ssh_key.")
	bad(map[string]any{"action": "set_sftp_access", "feed_id": "fd_1", "authentication_method": "password", "ssh_public_key": "k"}, "ssh_public_key requires authentication_method=ssh_key.")
	bad(map[string]any{"action": "update_products", "feed_id": "fd_1", "products": []any{}}, "products must contain at least one product.")
	bad(map[string]any{"action": "update_products", "feed_id": "fd_1", "products": []any{map[string]any{"id": "p", "variants": []any{}}}}, "products[0].variants must contain at least one variant.")
	bad(map[string]any{"action": "update_products", "feed_id": "fd_1", "products": []any{map[string]any{"id": "p", "variants": []any{map[string]any{}}}}}, "products[0].variants[0].id is required.")
	bad(map[string]any{"action": "update_products", "feed_id": "fd_1", "products": []any{map[string]any{"id": "p", "variants": []any{map[string]any{"id": "v", "price": map[string]any{"amount": 1.5, "currency": "USD"}}}}}}, "price.amount must be a nonnegative integer in minor units.")
	bad(map[string]any{"action": "update_products", "feed_id": "fd_1", "products": []any{map[string]any{"id": "p", "variants": []any{map[string]any{"id": "v", "price": map[string]any{"amount": 1, "currency": "US"}}}}}}, "price.currency must be 3-3 characters.")
	bad(map[string]any{"action": "nope"}, "Unknown action: nope")
	if len(f.calls) != n {
		t.Fatal("invalid calls must not reach the API")
	}
}

func TestLeadSyncSubscriptions(t *testing.T) {
	s, f := newTestServer(Config{})
	run(t, s, "list_lead_sync_subscriptions", map[string]any{"ad_account_id": "acc"})
	if c := f.last(t); c.Method != "get" || c.Path != "/lead_sync_subscriptions" || !reflect.DeepEqual(c.Params, map[string]any{"ad_account_id": "acc"}) {
		t.Fatalf("list: %+v", c)
	}
	run(t, s, "list_lead_sync_subscriptions", map[string]any{"subscription_id": "ls/1"})
	if c := f.last(t); c.Path != "/lead_sync_subscriptions/ls%2F1" || len(c.Params) != 0 {
		t.Fatalf("get: %+v", c)
	}
	wantError(t, s, "list_lead_sync_subscriptions", nil, "Provide exactly one of ad_account_id (list) or subscription_id (get).")

	secret := "whsec_" + strings.Repeat("A", 42) + "A="
	run(t, s, "manage_lead_sync_subscriptions", map[string]any{"action": "create", "ad_account_id": "acc", "destination_url": "https://x.test/h", "signing_secret": secret, "idempotency_key": "k"})
	want := map[string]any{"ad_account_id": "acc", "destination_url": "https://x.test/h", "signing_secret": secret}
	if c := f.last(t); c.Method != "post" || c.Path != "/lead_sync_subscriptions" || c.Key != "k" || !reflect.DeepEqual(c.Body, want) {
		t.Fatalf("create: %+v", c)
	}
	out, _ := run(t, s, "manage_lead_sync_subscriptions", map[string]any{"action": "create", "ad_account_id": "acc", "destination_url": "https://x.test/h"})
	if key, _ := out["idempotency_key"].(string); key == "" || key != f.last(t).Key {
		t.Fatalf("generated key not echoed: %v vs %q", out["idempotency_key"], f.last(t).Key)
	}
	if c := f.last(t); c.Key == "" || c.Body["signing_secret"] != nil {
		t.Fatalf("generated key: %+v", c)
	}
	run(t, s, "manage_lead_sync_subscriptions", map[string]any{"action": "delete", "subscription_id": "ls_1"})
	if c := f.last(t); c.Method != "DELETE" || c.Path != "/lead_sync_subscriptions/ls_1" {
		t.Fatalf("delete: %+v", c)
	}

	n := len(f.calls)
	wantError(t, s, "manage_lead_sync_subscriptions", map[string]any{"action": "create", "ad_account_id": "acc", "destination_url": "http://x.test"}, "destination_url must be an https:// URL up to 2048 characters.")
	wantError(t, s, "manage_lead_sync_subscriptions", map[string]any{"action": "create", "destination_url": "https://x.test"}, "ad_account_id is required.")
	wantError(t, s, "manage_lead_sync_subscriptions", map[string]any{"action": "create", "ad_account_id": "acc", "destination_url": "https://x.test", "signing_secret": "whsec_x"},
		"signing_secret must be a 50-character whsec_ Standard Webhooks secret; omit it to have one generated.")
	wantError(t, s, "manage_lead_sync_subscriptions", map[string]any{"action": "delete"}, "subscription_id is required.")
	wantError(t, s, "manage_lead_sync_subscriptions", map[string]any{"action": "x"}, "Unknown action: x")
	if len(f.calls) != n {
		t.Fatal("invalid calls must not reach the API")
	}
}

func TestPartnerDataUploads(t *testing.T) {
	s, f := newTestServer(Config{})
	id := "pdu_" + strings.Repeat("a", 32)
	run(t, s, "get_partner_data_upload", map[string]any{"upload_id": id})
	if c := f.last(t); c.Method != "get" || c.Path != "/partner_data/uploads/"+id {
		t.Fatalf("get: %+v", c)
	}
	wantError(t, s, "get_partner_data_upload", map[string]any{"upload_id": "pdu_x"}, "upload_id must look like pdu_ followed by 32 lowercase hex characters.")

	args := map[string]any{"data_type": "identity_graph", "snapshot_date": "2026-01-31", "file_name": "ids-1.parquet", "file_size_bytes": float64(1024), "sha256": strings.Repeat("0", 64)}
	run(t, s, "create_partner_data_upload", args)
	if c := f.last(t); c.Method != "post" || c.Path != "/partner_data/uploads" || !reflect.DeepEqual(c.Body, args) {
		t.Fatalf("create: %+v", c)
	}
	n := len(f.calls)
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for kk, vv := range args {
			m[kk] = vv
		}
		m[k] = v
		return m
	}
	wantError(t, s, "create_partner_data_upload", with("data_type", "x"), "Invalid data_type: x. Allowed values: identity_graph.")
	wantError(t, s, "create_partner_data_upload", with("snapshot_date", "2026-1-1"), "snapshot_date must be a date as YYYY-MM-DD.")
	wantError(t, s, "create_partner_data_upload", with("file_name", "a.csv"), "file_name must be a .parquet file name of up to 200 letters, digits, '.', '_' or '-'.")
	wantError(t, s, "create_partner_data_upload", with("file_size_bytes", 0), "file_size_bytes must be between 1 and 107374182400.")
	wantError(t, s, "create_partner_data_upload", with("sha256", "ABC"), "sha256 must be a lowercase 64-character hex hash.")
	if len(f.calls) != n {
		t.Fatal("invalid calls must not reach the API")
	}
}

func TestFeedToolsReadonly(t *testing.T) {
	s, _ := newTestServer(Config{Readonly: true})
	for _, name := range []string{"manage_feeds", "manage_lead_sync_subscriptions", "create_partner_data_upload"} {
		if s.registered(toolByName(t, name)) {
			t.Fatalf("%s must be hidden in readonly mode", name)
		}
	}
	for _, name := range []string{"list_feeds", "get_feed", "list_feed_uploads", "query_feed_items", "list_lead_sync_subscriptions", "get_partner_data_upload"} {
		if !s.registered(toolByName(t, name)) {
			t.Fatalf("%s must stay available in readonly mode", name)
		}
	}
}
