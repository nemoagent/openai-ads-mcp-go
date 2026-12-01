package ads

import (
	"context"
	"math"
	"net/url"
	"regexp"
)

var accountTools = []Tool{
	{Name: "get_account", Handler: getAccount},
	{Name: "list_ad_accounts", Handler: listAdAccounts},
	{Name: "manage_account", Writes: true, Destructive: true, Handler: manageAccount},
	{Name: "manage_spend_limits", Writes: true, Destructive: true, ReadonlyActions: []string{"list"}, Handler: manageSpendLimits},
	{Name: "list_audit_logs", Handler: listAuditLogs},
	{Name: "create_api_key", Writes: true, Handler: createAPIKey},
}

var dateRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func getAccount(ctx context.Context, s *Server, a Args) (string, error) {
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ad_account", nil) })
}

func listAdAccounts(ctx context.Context, s *Server, a Args) (string, error) {
	limit := a.Num("limit", 20)
	if err := validateIntRange("limit", limit, 1, 500); err != nil {
		return "", err
	}
	params := optionalParams(map[string]any{"limit": formatNumber(limit), "after": a["after"], "before": a["before"]})
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ad_accounts", params) })
}

func manageAccount(ctx context.Context, s *Server, a Args) (string, error) {
	action := a.StrOr("action", "undefined")
	var body map[string]any
	path := "/ad_account/" + action
	switch action {
	case "activate", "pause":
	case "update_brand":
		var err error
		if body, err = brandBody(a); err != nil {
			return "", err
		}
		path = "/ad_account/brand"
	default:
		return "", errorf("Unknown action: %s", action)
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Post(ctx, path, body, "") })
}

func brandBody(a Args) (map[string]any, error) {
	body := map[string]any{}
	for _, k := range []string{"name", "legal_name", "account_name", "brand_name"} {
		if a.Has(k) {
			if _, isString := a[k].(string); !isString {
				return nil, errorf("%s must be a string.", k)
			}
			body[k] = a[k]
		}
	}
	if a.Has("name") && len(body) > 1 {
		return nil, UserError("name cannot be combined with legal_name, account_name or brand_name.")
	}
	if a.Has("url") {
		if err := validateNonEmpty("url", a["url"], 1, 2048); err != nil {
			return nil, err
		}
		body["url"] = a["url"]
	}
	if a.Has("favicon_file_id") {
		if err := requireID(a, "favicon_file_id"); err != nil {
			return nil, err
		}
		body["favicon_file_id"] = a["favicon_file_id"]
	}
	if len(body) == 0 {
		return nil, UserError("update_brand needs at least one of name, legal_name, account_name, brand_name, url, favicon_file_id.")
	}
	return body, nil
}

func manageSpendLimits(ctx context.Context, s *Server, a Args) (string, error) {
	action := a.StrOr("action", "undefined")
	if s.Config.Readonly && action != "list" {
		return "", UserError("OPENAI_ADS_MCP_READONLY=1 permits only list for manage_spend_limits.")
	}
	const base = "/ad_account/spend_limit_windows"
	var (
		get  bool
		path = base
		body map[string]any
		err  error
	)
	switch action {
	case "list":
		get = true
	case "create_window":
		body, err = windowBody(s, a, true)
	case "update_window", "delete_window":
		if err = requireID(a, "window_id"); err != nil {
			return "", err
		}
		path = base + "/" + pathID(a, "window_id")
		if action == "delete_window" {
			path += "/delete"
		} else {
			body, err = windowBody(s, a, false)
		}
	case "set_daily":
		path = "/ad_account/daily_spend_limit"
		body, err = dailyBody(s, a)
	case "delete_daily":
		path = "/ad_account/daily_spend_limit/delete"
		body, err = dailyDeleteBody(a)
	default:
		return "", errorf("Unknown action: %s", action)
	}
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		if get {
			return c.Get(ctx, path, nil)
		}
		return c.Post(ctx, path, body, "")
	})
}

func validateDate(name string, v any) error {
	if str, isString := v.(string); !isString || !dateRE.MatchString(str) {
		return errorf("%s must be a date as YYYY-MM-DD.", name)
	}
	return nil
}

func validateInt(name string, v any, minimum, maximum float64) error {
	n := toNumber(v)
	if err := validateIntRange(name, n, minimum, maximum); err != nil {
		return err
	}
	if n != math.Trunc(n) {
		return errorf("%s must be an integer.", name)
	}
	return nil
}

// limitMicros converts budget_usd to micros. Unlike campaign budgets a limit may be below 1 USD (the API minimum is 0).
func limitMicros(s *Server, a Args) (int64, error) {
	v := a.Num("budget_usd", math.NaN())
	if math.IsNaN(v) || v < 0 {
		return 0, UserError("budget_usd must be 0 or more.")
	}
	if v >= 1 {
		if err := budgetGuard(v, s.Config.BudgetCeilingUSD, a.True("confirm_budget")); err != nil {
			return 0, err
		}
	}
	return usdToMicros(v), nil
}

// windowBody builds the create (all dates and amount required) or update (any subset) body.
func windowBody(s *Server, a Args, create bool) (map[string]any, error) {
	body := map[string]any{}
	for _, k := range []string{"start_date", "end_date"} {
		if a.Has(k) {
			if err := validateDate(k, a[k]); err != nil {
				return nil, err
			}
			body[k] = a[k]
		} else if create {
			return nil, errorf("%s is required.", k)
		}
	}
	if a.Has("budget_usd") || create {
		micros, err := limitMicros(s, a)
		if err != nil {
			return nil, err
		}
		body["amount_micros"] = micros
	}
	for _, k := range []string{"name", "io_id"} {
		v, present := a[k]
		if !present || (v == nil && create) {
			continue
		}
		if v != nil {
			if err := validateNonEmpty(k, v, 0, 256); err != nil {
				return nil, err
			}
		}
		body[k] = v // null clears the value on update
	}
	if len(body) == 0 {
		return nil, UserError("update_window needs at least one of start_date, end_date, budget_usd, name, io_id.")
	}
	return body, nil
}

func dailyBody(s *Server, a Args) (map[string]any, error) {
	if err := validateInt("expected_revision", a["expected_revision"], 0, math.MaxInt32); err != nil {
		return nil, err
	}
	micros, err := limitMicros(s, a)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"amount_micros": micros, "expected_revision": a["expected_revision"]}
	// An explicit null window_id creates a new rule; omitting it is the legacy singleton upsert.
	if v, present := a["window_id"]; present {
		if v != nil {
			if err := requireID(a, "window_id"); err != nil {
				return nil, err
			}
		}
		body["window_id"] = v
	}
	if a.Has("start_date") {
		if err := validateDate("start_date", a["start_date"]); err != nil {
			return nil, err
		}
		body["start_date"] = a["start_date"]
	}
	// An explicit null end_date removes the end; omitting it keeps the existing one.
	if v, present := a["end_date"]; present {
		if v != nil {
			if err := validateDate("end_date", v); err != nil {
				return nil, err
			}
		}
		body["end_date"] = v
	}
	return body, nil
}

func dailyDeleteBody(a Args) (map[string]any, error) {
	if err := validateInt("expected_revision", a["expected_revision"], 0, math.MaxInt32); err != nil {
		return nil, err
	}
	body := map[string]any{"expected_revision": a["expected_revision"]}
	if a.Has("window_id") {
		if err := requireID(a, "window_id"); err != nil {
			return nil, err
		}
		body["window_id"] = a["window_id"]
	}
	return body, nil
}

func listAuditLogs(ctx context.Context, s *Server, a Args) (string, error) {
	limit := a.Num("limit", 20)
	if err := validateIntRange("limit", limit, 1, 100); err != nil {
		return "", err
	}
	order := a.StrOr("order", "desc")
	if err := validateOption("order", order, "asc", "desc"); err != nil {
		return "", err
	}
	for _, k := range []string{"start_time", "end_time"} {
		if a.Has(k) {
			if err := validateInt(k, a[k], 946684800, 4102444800); err != nil {
				return "", err
			}
		}
	}
	params := optionalParams(map[string]any{
		"limit": formatNumber(limit), "order": order,
		"after": a["after"], "before": a["before"],
		"campaign_id": a["campaign_id"], "ad_group_id": a["ad_group_id"], "ad_id": a["ad_id"], "actor_id": a["actor_id"],
	})
	for _, k := range []string{"start_time", "end_time"} {
		if a.Has(k) {
			params[k] = formatNumber(toNumber(a[k]))
		}
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/audit_logs", params) })
}

func createAPIKey(ctx context.Context, s *Server, a Args) (string, error) {
	body := map[string]any{}
	if a.Has("key_name") {
		if name, _ := a["key_name"].(string); name == "" {
			return "", UserError("key_name must be a non-empty string.")
		}
		body["key_name"] = a["key_name"]
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Post(ctx, "/api_keys", body, "") })
}

// pathID escapes an id for use as a URL path segment.
func pathID(a Args, key string) string { return url.PathEscape(a.Str(key)) }

// listParams validates limit and returns the common cursor pagination params.
func listParams(a Args) (map[string]any, error) {
	limit := a.Num("limit", 20)
	if err := validateIntRange("limit", limit, 1, 500); err != nil {
		return nil, err
	}
	return optionalParams(map[string]any{
		"limit":  formatNumber(limit),
		"after":  a["after"],
		"before": a["before"],
		"order":  a.StrOr("order", "desc"),
	}), nil
}
