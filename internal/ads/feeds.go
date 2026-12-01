package ads

import (
	"context"
	"math"
)

var feedTools = []Tool{
	{Name: "list_feeds", Handler: listFeeds},
	{Name: "get_feed", Handler: getFeed},
	{Name: "list_feed_uploads", Handler: listFeedUploads},
	{Name: "query_feed_items", Handler: queryFeedItems},
	{Name: "manage_feeds", Writes: true, Destructive: true, Handler: manageFeeds},
}

var (
	feedViews       = []string{"settings", "sftp_access", "review_status"}
	feedQueryModes  = []string{"products", "items"}
	feedFilterOps   = []string{"in", "not_in", "gt", "gte", "lt", "lte", "contains", "not_contains", "starts_with"}
	feedSftpMethods = []string{"password", "ssh_key"}
)

// pageParams validates and renders limit/after/before when present.
func pageParams(a Args, maxLimit float64) (map[string]any, error) {
	params := optionalParams(map[string]any{"after": a["after"], "before": a["before"]})
	if a.Has("limit") {
		limit := a.Num("limit", 0)
		if err := validateIntRange("limit", limit, 1, maxLimit); err != nil {
			return nil, err
		}
		params["limit"] = formatNumber(limit)
	}
	return params, nil
}

func feedPath(a Args, suffix string) (string, error) {
	if err := requireID(a, "feed_id"); err != nil {
		return "", err
	}
	return "/feeds/" + pathID(a, "feed_id") + suffix, nil
}

func listFeeds(ctx context.Context, s *Server, a Args) (string, error) {
	params, err := pageParams(a, 500)
	if err != nil {
		return "", err
	}
	if a.Has("inventory_type") {
		params["inventory_type"] = a["inventory_type"]
	}
	if a.True("include_product_count") {
		params["include"] = []string{"product_count"}
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/feeds", params) })
}

func listFeedUploads(ctx context.Context, s *Server, a Args) (string, error) {
	params, err := pageParams(a, 100)
	if err != nil {
		return "", err
	}
	for _, k := range []string{"inventory_type", "feed_id"} {
		if a.Has(k) {
			params[k] = a[k]
		}
	}
	if a.Has("paginate") {
		params["paginate"] = a.True("paginate")
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/feeds/uploads", params) })
}

func getFeed(ctx context.Context, s *Server, a Args) (string, error) {
	view := a.StrOr("view", "settings")
	if err := validateOption("view", view, feedViews...); err != nil {
		return "", err
	}
	var params map[string]any
	suffix := "/" + view
	if view == "review_status" {
		var err error
		if params, err = pageParams(a, 500); err != nil {
			return "", err
		}
		if !a.Has("is_approved") {
			return "", UserError("is_approved is required for view=review_status.")
		}
		params["is_approved"] = a.True("is_approved")
		if a.Has("include_rejection_reasons") {
			params["include_rejection_reasons"] = a.True("include_rejection_reasons")
		}
		suffix = "/products"
	}
	path, err := feedPath(a, suffix)
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, path, params) })
}

func queryFeedItems(ctx context.Context, s *Server, a Args) (string, error) {
	mode := a.StrOr("mode", "products")
	if err := validateOption("mode", mode, feedQueryModes...); err != nil {
		return "", err
	}
	path, err := feedPath(a, "/"+mode+"/query")
	if err != nil {
		return "", err
	}
	body, err := feedQueryBody(a)
	if err != nil {
		return "", err
	}
	if a.Has("include_rejection_reasons") {
		if mode != "items" {
			return "", UserError("include_rejection_reasons requires mode=items.")
		}
		body["include_rejection_reasons"] = a.True("include_rejection_reasons")
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Post(ctx, path, body, "") })
}

func feedQueryBody(a Args) (map[string]any, error) {
	body := optionalParams(map[string]any{"after": a["after"]})
	if a.Has("limit") {
		limit := a.Num("limit", 0)
		if err := validateIntRange("limit", limit, 1, 500); err != nil {
			return nil, err
		}
		body["limit"] = limit
	}
	if a.Has("filters") {
		filters, err := feedFilters(a["filters"])
		if err != nil {
			return nil, err
		}
		body["filters"] = filters
	}
	return body, nil
}

func feedFilters(v any) ([]any, error) {
	list, err := coerceList(v, "filters")
	if err != nil {
		return nil, err
	}
	for i, item := range list {
		f, err := coerceMapping(item, "filters")
		if err != nil {
			return nil, err
		}
		if err := validateNonEmpty("filters.field", f["field"], 1, 500); err != nil {
			return nil, err
		}
		op, _ := f["operator"].(string)
		if err := validateOption("filters.operator", op, feedFilterOps...); err != nil {
			return nil, err
		}
		values, err := coerceStringList(f["values"], "filters.values")
		if err != nil || values == nil {
			return nil, errorf("filters.values must be a list of strings.")
		}
		list[i] = map[string]any{"field": f["field"], "operator": op, "values": values}
	}
	return list, nil
}

func manageFeeds(ctx context.Context, s *Server, a Args) (string, error) {
	action := a.StrOr("action", "undefined")
	var (
		path, key string
		method    = "post"
		body      map[string]any
		err       error
	)
	switch action {
	case "create":
		path = "/feeds"
		if body, err = createFeedBody(a); err == nil {
			key, err = validateIdempotencyKey(a["idempotency_key"])
		}
	case "update_settings":
		method = "patch"
		if path, err = feedPath(a, "/settings"); err == nil {
			body, err = feedSettingsBody(a)
		}
	case "archive", "activate_sftp", "pause_sftp":
		suffix := map[string]string{"archive": "/archive", "activate_sftp": "/sftp_access/activate", "pause_sftp": "/sftp_access/pause"}[action]
		path, err = feedPath(a, suffix)
	case "set_sftp_access":
		if path, err = feedPath(a, "/sftp_access"); err == nil {
			body, err = sftpBody(a)
		}
	case "update_products":
		method = "patch"
		if path, err = feedPath(a, "/products"); err == nil {
			body, err = deltaBody(a)
		}
	default:
		return "", errorf("Unknown action: %s", action)
	}
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		if method == "patch" {
			return c.Patch(ctx, path, body)
		}
		return c.Post(ctx, path, body, key)
	})
}

func createFeedBody(a Args) (map[string]any, error) {
	if err := validateNonEmpty("name", a["name"], 1, 255); err != nil {
		return nil, err
	}
	body := map[string]any{"name": a["name"]}
	if a.Has("countries") {
		countries, err := coerceStringList(a["countries"], "countries")
		if err != nil {
			return nil, err
		}
		body["countries"] = countries
	}
	for _, k := range []string{"inventory_type", "schema_profile"} {
		if a.Has(k) {
			if err := requireID(a, k); err != nil {
				return nil, err
			}
			body[k] = a[k]
		}
	}
	return body, nil
}

func feedSettingsBody(a Args) (map[string]any, error) {
	body := map[string]any{}
	if a.Has("name") {
		if err := validateNonEmpty("name", a["name"], 1, 255); err != nil {
			return nil, err
		}
		body["name"] = a["name"]
	}
	for _, k := range []string{"is_search_eligible_respected", "is_full_refresh"} {
		if a.Has(k) {
			body[k] = a.True(k)
		}
	}
	if len(body) == 0 {
		return nil, UserError("update_settings needs at least one of name, is_search_eligible_respected, is_full_refresh.")
	}
	return body, nil
}

func sftpBody(a Args) (map[string]any, error) {
	method := a.Str("authentication_method")
	if err := validateOption("authentication_method", method, feedSftpMethods...); err != nil {
		return nil, err
	}
	body := map[string]any{"authentication_method": method}
	if a.Has("ssh_public_key") {
		if method != "ssh_key" {
			return nil, UserError("ssh_public_key requires authentication_method=ssh_key.")
		}
		body["ssh_public_key"] = a["ssh_public_key"]
	} else if method == "ssh_key" {
		return nil, UserError("ssh_public_key is required for authentication_method=ssh_key.")
	}
	return body, nil
}

func deltaBody(a Args) (map[string]any, error) {
	products, err := coerceList(a["products"], "products")
	if err != nil {
		return nil, err
	}
	if len(products) == 0 {
		return nil, UserError("products must contain at least one product.")
	}
	for i, item := range products {
		p, err := coerceMapping(item, "products")
		if err != nil {
			return nil, err
		}
		if err := requireID(Args(p), "id"); err != nil {
			return nil, errorf("products[%d].id is required.", i)
		}
		variants, err := coerceList(p["variants"], "products.variants")
		if err != nil {
			return nil, err
		}
		if len(variants) == 0 {
			return nil, errorf("products[%d].variants must contain at least one variant.", i)
		}
		for j, vi := range variants {
			v, err := coerceMapping(vi, "variants")
			if err != nil {
				return nil, err
			}
			if err := requireID(Args(v), "id"); err != nil {
				return nil, errorf("products[%d].variants[%d].id is required.", i, j)
			}
			if price, has := v["price"]; has {
				if err := validatePrice(price); err != nil {
					return nil, err
				}
			}
			variants[j] = v
		}
		p["variants"] = variants
		products[i] = p
	}
	return map[string]any{"products": products}, nil
}

func validatePrice(v any) error {
	m, isMap := v.(map[string]any)
	if !isMap {
		return UserError("price must be an object with amount and currency.")
	}
	if n, isNum := m["amount"].(float64); !isNum || n < 0 || n != math.Trunc(n) {
		return UserError("price.amount must be a nonnegative integer in minor units.")
	}
	return validateNonEmpty("price.currency", m["currency"], 3, 3)
}
