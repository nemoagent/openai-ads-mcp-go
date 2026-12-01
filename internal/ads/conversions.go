package ads

import (
	"context"
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
)

var conversionTools = []Tool{
	{Name: "manage_conversions", Writes: true, ReadonlyActions: []string{"get_event_settings", "get_insights"}, Handler: manageConversions},
	{Name: "send_conversions", Writes: true, Handler: sendConversions},
}

var conversionActionSources = []string{"web", "mobile_app", "offline", "physical_store", "phone_call", "email", "other"}

var conversionEventDataTypes = map[string]string{
	"app_installed":          "customer_action",
	"app_opened":             "customer_action",
	"appointment_scheduled":  "customer_action",
	"checkout_started":       "contents",
	"contents_viewed":        "contents",
	"custom":                 "custom",
	"items_added":            "contents",
	"lead_created":           "customer_action",
	"order_created":          "contents",
	"page_viewed":            "contents",
	"registration_completed": "customer_action",
	"subscription_created":   "plan_enrollment",
	"trial_started":          "plan_enrollment",
}

var conversionUserFields = []string{"email_sha256", "external_id_sha256", "country", "city", "zip_code", "ip_address", "user_agent", "obref"}

var conversionEventDataFields = map[string][]string{
	"contents":        {"type", "amount", "currency", "contents"},
	"customer_action": {"type", "amount", "currency"},
	"plan_enrollment": {"type", "plan_id", "amount", "currency", "contents"},
	"custom":          {"type", "plan_id", "amount", "currency", "contents"},
}

var conversionContentFields = []string{"id", "name", "content_type", "quantity", "amount", "currency"}

var (
	conversionHashRE        = regexp.MustCompile(`^[a-f0-9]{64}$`)
	conversionCustomNameRE  = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
	conversionEmailRE       = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	conversionCountryRE     = regexp.MustCompile(`^[A-Za-z]{2}$`)
	conversionZipRE         = regexp.MustCompile(`^[A-Za-z0-9 -]{1,32}$`)
	conversionCurrencyRE    = regexp.MustCompile(`^[A-Z]{3}$`)
	conversionEventTypeList = func() string {
		names := make([]string, 0, len(conversionEventDataTypes))
		for name := range conversionEventDataTypes {
			names = append(names, name)
		}
		sort.Strings(names)
		return strings.Join(names, ", ")
	}()
)

func conversionIsInt(v any) bool {
	switch n := v.(type) {
	case float64:
		return !math.IsInf(n, 0) && n == math.Trunc(n)
	case int, int64:
		return true
	}
	return false
}

func conversionIsString(v any, re *regexp.Regexp) bool {
	s, ok := v.(string)
	return ok && re.MatchString(s)
}

func conversionNonEmpty(v any) bool {
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) != ""
}

func conversionSortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sourceIDsPayload(value any) ([]string, error) {
	ids, err := coerceStringList(value, "source_ids")
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, UserError("source_ids must include at least one id.")
	}
	return ids, nil
}

func manageConversions(ctx context.Context, s *Server, a Args) (string, error) {
	action := a.StrOr("action", "undefined")
	if s.Config.Readonly && action != "get_event_settings" && action != "get_insights" {
		return "", UserError("OPENAI_ADS_MCP_READONLY=1 permits only get_event_settings and get_insights for manage_conversions.")
	}
	c, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	switch action {
	case "create_pixel":
		if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
			return "", err
		}
		clientType := any("web")
		if a.Has("client_type") {
			clientType = a["client_type"]
		}
		out, err := c.Post(ctx, "/conversions/pixels", map[string]any{"name": a["name"], "client_type": clientType}, "")
		if err != nil {
			return "", err
		}
		return ok(out), nil
	case "create_api_key":
		if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
			return "", err
		}
		out, err := c.Post(ctx, "/conversions/api_keys", map[string]any{"name": a["name"]}, "")
		if err != nil {
			return "", err
		}
		return ok(out), nil
	case "get_event_settings":
		limit := a.Num("limit", 20)
		if err := validateIntRange("limit", limit, 1, 500); err != nil {
			return "", err
		}
		params := optionalParams(map[string]any{
			"limit":  formatNumber(limit),
			"after":  a["after"],
			"before": a["before"],
			"order":  a.StrOr("order", "desc"),
		})
		out, err := c.Get(ctx, "/conversions/event_settings", params)
		if err != nil {
			return "", err
		}
		return ok(out), nil
	case "set_event_settings":
		return setEventSettings(ctx, c, a)
	case "get_insights":
		if err := validateNonEmpty("aggregation_level", a["aggregation_level"], 1, 100); err != nil {
			return "", err
		}
		timeRanges, err := coerceStringList(a["time_ranges"], "time_ranges")
		if err != nil {
			return "", err
		}
		entityIDs, err := coerceStringList(a["entity_ids"], "entity_ids")
		if err != nil {
			return "", err
		}
		if len(timeRanges) == 0 || len(entityIDs) == 0 {
			return "", UserError("time_ranges and entity_ids are required for get_insights.")
		}
		out, err := c.Post(ctx, "/conversions/insights", map[string]any{
			"aggregation_level": a["aggregation_level"],
			"time_ranges":       timeRanges,
			"entity_ids":        entityIDs,
		}, "")
		if err != nil {
			return "", err
		}
		return ok(out), nil
	}
	return "", errorf("Unknown action: %s", action)
}

func setEventSettings(ctx context.Context, c API, a Args) (string, error) {
	if err := validateNonEmpty("name", a["name"], 1, 1000); err != nil {
		return "", err
	}
	if err := validateNonEmpty("event_type", a["event_type"], 1, 100); err != nil {
		return "", err
	}
	eventType := a.Str("event_type")
	if _, known := conversionEventDataTypes[eventType]; !known {
		return "", errorf("event_type must be one of %s.", conversionEventTypeList)
	}
	if eventType == "custom" || a.Has("custom_event_name") {
		if err := validateCustomEventName(a["custom_event_name"], "custom_event_name"); err != nil {
			return "", err
		}
	}
	window := a.Num("attribution_window_days", math.NaN())
	if math.IsNaN(window) || math.IsInf(window, 0) || window < 1 {
		return "", UserError("attribution_window_days must be at least 1.")
	}
	sourceIDs, err := sourceIDsPayload(a["source_ids"])
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"name":                    a["name"],
		"event_type":              a["event_type"],
		"attribution_window_days": window,
		"source_ids":              sourceIDs,
	}
	if a.Truthy("custom_event_name") {
		body["custom_event_name"] = a["custom_event_name"]
	}
	out, err := c.Post(ctx, "/conversions/event_settings", body, "")
	if err != nil {
		return "", err
	}
	return ok(out), nil
}

func validateCustomEventName(value any, name string) error {
	if !conversionNonEmpty(value) {
		return errorf("%s is required when event type is custom.", name)
	}
	normalized := strings.TrimSpace(value.(string))
	if !conversionCustomNameRE.MatchString(normalized) {
		return errorf("%s must use lowercase letters, numbers, underscores, or dashes and be 1-64 characters.", name)
	}
	if _, builtIn := conversionEventDataTypes[normalized]; builtIn && normalized != "custom" {
		return errorf("%s must not reuse a built-in event name.", name)
	}
	return nil
}

func validateUserData(user any, index int) error {
	if user == nil {
		return nil
	}
	m, ok := user.(map[string]any)
	if !ok {
		return errorf("events[%d].user must be an object.", index)
	}
	for _, key := range conversionSortedKeys(m) {
		value := m[key]
		lower := strings.ToLower(key)
		if strings.Contains(lower, "phone") {
			return errorf("events[%d].user must not include phone numbers or phone hashes.", index)
		}
		if key == "email" {
			return errorf("events[%d].user must not include raw email addresses. Send email_sha256.", index)
		}
		if key != "external_id_sha256" && strings.Contains(lower, "external") {
			return errorf("events[%d].user must not include raw external IDs. Send external_id_sha256.", index)
		}
		if !insightContains(conversionUserFields, key) {
			return errorf("events[%d].user contains unsupported field '%s'.", index, key)
		}
		s, isStr := value.(string)
		switch key {
		case "email_sha256", "external_id_sha256":
			if !isStr || conversionEmailRE.MatchString(s) || !conversionHashRE.MatchString(s) {
				return errorf("events[%d].user.%s must be a lowercase 64-character SHA-256 hex hash.", index, key)
			}
		case "country":
			if !conversionIsString(value, conversionCountryRE) {
				return errorf("events[%d].user.country must be a two-letter ISO country code.", index)
			}
		case "city":
			if !isStr || strings.TrimSpace(s) == "" || len(utf16.Encode([]rune(s))) > 128 {
				return errorf("events[%d].user.city must be a non-empty string up to 128 characters.", index)
			}
		case "zip_code":
			if !conversionIsString(value, conversionZipRE) {
				return errorf("events[%d].user.zip_code must be 1-32 letters, numbers, spaces, or hyphens.", index)
			}
		case "ip_address":
			if _, err := netip.ParseAddr(s); !isStr || err != nil {
				return errorf("events[%d].user.ip_address must be a valid IPv4 or IPv6 address.", index)
			}
		case "user_agent":
			if !conversionNonEmpty(value) {
				return errorf("events[%d].user.user_agent must be a non-empty string.", index)
			}
		case "obref":
			if !conversionNonEmpty(value) {
				return errorf("events[%d].user.obref must be a non-empty opaque browser reference.", index)
			}
		}
	}
	return nil
}

func validateEventData(eventType string, value any, index int) error {
	data, ok := value.(map[string]any)
	if !ok {
		return errorf("events[%d].data is required and must be an object.", index)
	}
	expected := conversionEventDataTypes[eventType]
	if expected == "" {
		return errorf("events[%d].type must be one of %s.", index, conversionEventTypeList)
	}
	if data["type"] != any(expected) {
		return errorf("events[%d].data.type must be %s for %s.", index, expected, eventType)
	}
	for _, key := range conversionSortedKeys(data) {
		if !insightContains(conversionEventDataFields[expected], key) {
			return errorf("events[%d].data contains unsupported field '%s'.", index, key)
		}
	}
	amount, hasAmount := data["amount"]
	if hasAmount && !conversionIsInt(amount) {
		return errorf("events[%d].data.amount must be an integer minor-unit value.", index)
	}
	if hasAmount && !conversionIsString(data["currency"], conversionCurrencyRE) {
		return errorf("events[%d].data.currency is required as a 3-letter code when amount is present.", index)
	}
	rawContents, hasContents := data["contents"]
	if !hasContents {
		return nil
	}
	contents, ok := rawContents.([]any)
	if !ok {
		return errorf("events[%d].data.contents must be a list.", index)
	}
	_, hasCurrency := data["currency"]
	for i, item := range contents {
		content, ok := item.(map[string]any)
		if !ok {
			return errorf("events[%d].data.contents[%d] must be an object.", index, i)
		}
		for _, key := range conversionSortedKeys(content) {
			if !insightContains(conversionContentFields, key) {
				return errorf("events[%d].data.contents[%d] contains unsupported field '%s'.", index, i, key)
			}
		}
		if q, has := content["quantity"]; has && !conversionIsInt(q) {
			return errorf("events[%d].data.contents[%d].quantity must be an integer.", index, i)
		}
		itemAmount, hasItemAmount := content["amount"]
		if hasItemAmount && !conversionIsInt(itemAmount) {
			return errorf("events[%d].data.contents[%d].amount must be an integer minor-unit value.", index, i)
		}
		if hasItemAmount && !hasCurrency && !conversionIsString(content["currency"], conversionCurrencyRE) {
			return errorf("events[%d].data.contents[%d].currency is required when item amount has no event-level currency.", index, i)
		}
	}
	return nil
}

func validateConversionEvents(value any) ([]any, error) {
	parsed, err := coerceList(value, "events")
	if err != nil {
		return nil, err
	}
	if len(parsed) == 0 {
		return nil, UserError("events must include at least one event.")
	}
	if len(parsed) > 1000 {
		return nil, UserError("send_conversions accepts at most 1000 events per call.")
	}
	earliest, latest := conversionTimeBoundsMs()
	out := make([]any, 0, len(parsed))
	for index, item := range parsed {
		event, ok := item.(map[string]any)
		if !ok {
			return nil, errorf("events[%d] must be an object.", index)
		}
		if !conversionNonEmpty(event["id"]) {
			return nil, errorf("events[%d].id is required.", index)
		}
		if !conversionNonEmpty(event["type"]) {
			return nil, errorf("events[%d].type is required.", index)
		}
		eventType := strings.TrimSpace(event["type"].(string))
		if _, known := conversionEventDataTypes[eventType]; !known {
			return nil, errorf("events[%d].type must be one of %s.", index, conversionEventTypeList)
		}
		if eventType == "custom" {
			if err := validateCustomEventName(event["custom_event_name"], fmt.Sprintf("events[%d].custom_event_name", index)); err != nil {
				return nil, err
			}
		}
		if err := validateEventData(eventType, event["data"], index); err != nil {
			return nil, err
		}
		if err := validateUserData(event["user"], index); err != nil {
			return nil, err
		}
		if !conversionIsInt(event["timestamp_ms"]) {
			return nil, errorf("events[%d].timestamp_ms must be an integer.", index)
		}
		timestampMs := toNumber(event["timestamp_ms"])
		if timestampMs < float64(earliest) {
			return nil, UserError("events include a timestamp older than 7 days.")
		}
		if timestampMs > float64(latest) {
			return nil, UserError("events include a timestamp more than 10 minutes in the future.")
		}
		ev := Args(event)
		actionSource := ev.Str("action_source")
		if ev.Has("action_source") && !insightContains(conversionActionSources, actionSource) {
			sorted := append([]string(nil), conversionActionSources...)
			sort.Strings(sorted)
			return nil, errorf("events[%d].action_source must be one of %s.", index, strings.Join(sorted, ", "))
		}
		if ev.Has("action_source") && actionSource == "web" && !ev.Truthy("source_url") {
			return nil, UserError("source_url is required for web conversion events.")
		}
		if (eventType == "app_installed" || eventType == "app_opened") && actionSource != "mobile_app" {
			return nil, errorf("%s events require action_source='mobile_app'.", eventType)
		}
		out = append(out, event)
	}
	return out, nil
}

func sendConversions(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "pixel_id"); err != nil {
		return "", err
	}
	events, err := validateConversionEvents(a["events"])
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.PostConversions(ctx, a.Str("pixel_id"), events, a.True("validate_only"))
	})
}
