package ads

import (
	"context"
	"fmt"
	"math"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"
)

var conversionTools = []Tool{
	{Name: "manage_conversions", Writes: true, ReadonlyActions: conversionReadonlyActions, Handler: manageConversions},
	{Name: "send_conversions", Writes: true, Handler: sendConversions},
}

var (
	conversionReadonlyActions = []string{"get_event_settings", "get_insights", "list_pixels", "list_events"}
	conversionClientTypes     = []string{"web"}
	conversionInsightLevels   = []string{"campaign", "ad_group", "ad"}
	conversionGranularities   = []string{"none", "daily"}
	conversionBreakdowns      = []string{"country", "device"}
)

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

type conversionUserRule struct {
	valid func(string) bool
	msg   string
}

var (
	conversionHashRule = conversionUserRule{conversionHashRE.MatchString, "a lowercase 64-character SHA-256 hex hash"}
	conversionTextRule = conversionUserRule{func(s string) bool { return strings.TrimSpace(s) != "" && len(utf16.Encode([]rune(s))) <= 128 }, "a non-empty string up to 128 characters"}
	conversionZipRule  = conversionUserRule{conversionZipRE.MatchString, "1-32 letters, numbers, spaces, or hyphens"}
	conversionGeoRule  = conversionUserRule{conversionCountryRE.MatchString, "a two-letter ISO country code"}
)

// conversionUserLists maps each plural user list field to its singular form
// ("" when none) and the rule its values follow.
var conversionUserLists = map[string]struct {
	singular string
	rule     conversionUserRule
}{
	"emails_sha256":        {"email_sha256", conversionHashRule},
	"external_ids_sha256":  {"external_id_sha256", conversionHashRule},
	"phone_numbers_sha256": {"", conversionHashRule},
	"first_names_sha256":   {"", conversionHashRule},
	"last_names_sha256":    {"", conversionHashRule},
	"regions":              {"", conversionTextRule},
	"cities":               {"city", conversionTextRule},
	"postal_codes":         {"zip_code", conversionZipRule},
	"countries":            {"country", conversionGeoRule},
}

const conversionMaxUserListValues = 3

// conversionRawPII lists key fragments that signal unhashed personal data.
var conversionRawPII = []struct{ fragment, label, hint string }{
	{"email", "email addresses", "email_sha256"},
	{"phone", "phone numbers", "phone_numbers_sha256"},
	{"external", "external IDs", "external_id_sha256"},
	{"first_name", "first names", "first_names_sha256"},
	{"last_name", "last names", "last_names_sha256"},
}

var conversionEventDataFields = map[string][]string{
	"contents":        {"type", "amount", "currency", "contents"},
	"customer_action": {"type", "amount", "currency"},
	"plan_enrollment": {"type", "plan_id", "amount", "currency", "contents"},
	"custom":          {"type", "plan_id", "amount", "currency", "contents"},
}

var conversionContentFields = []string{"id", "group_id", "name", "content_type", "quantity", "amount", "currency", "variant_dict"}

var (
	conversionHashRE        = regexp.MustCompile(`^[a-f0-9]{64}$`)
	conversionCustomNameRE  = regexp.MustCompile(`^[a-z0-9]([a-z0-9_-]{0,62}[a-z0-9])?$`)
	conversionEmailRE       = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	conversionCountryRE     = regexp.MustCompile(`^[A-Za-z]{2}$`)
	conversionZipRE         = regexp.MustCompile(`^[A-Za-z0-9 -]{1,32}$`)
	conversionCurrencyRE    = regexp.MustCompile(`^[A-Z]{3}$`)
	conversionGAIDRE        = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	conversionSourceRE      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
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

func conversionIsStringMap(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for _, item := range m {
		if _, isStr := item.(string); !isStr {
			return false
		}
	}
	return true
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
	if s.Config.Readonly && !slices.Contains(conversionReadonlyActions, action) {
		return "", errorf("OPENAI_ADS_MCP_READONLY=1 permits only %s for manage_conversions.", strings.Join(conversionReadonlyActions, ", "))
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
		clientType := a.StrOr("client_type", "web")
		if err := validateOption("client_type", clientType, conversionClientTypes...); err != nil {
			return "", err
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
	case "get_event_settings", "list_pixels":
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
		path := "/conversions/event_settings"
		if action == "list_pixels" {
			path = "/conversions/pixels"
		}
		out, err := c.Get(ctx, path, params)
		if err != nil {
			return "", err
		}
		return ok(out), nil
	case "list_events":
		if err := requireID(a, "pixel_id"); err != nil {
			return "", err
		}
		params := map[string]any{"pid": a.Str("pixel_id")}
		if a.Has("limit") {
			if err := validateIntRange("limit", a.Num("limit", 0), 1, 50); err != nil {
				return "", err
			}
			params["limit"] = formatNumber(a.Num("limit", 0))
		}
		out, err := c.Get(ctx, "/conversions/events", params)
		if err != nil {
			return "", err
		}
		return ok(out), nil
	case "set_event_settings":
		return setEventSettings(ctx, c, a)
	case "get_insights":
		body, err := conversionInsightsBody(a)
		if err != nil {
			return "", err
		}
		out, err := c.Post(ctx, "/conversions/insights", body, "")
		if err != nil {
			return "", err
		}
		return ok(out), nil
	}
	return "", errorf("Unknown action: %s", action)
}

func conversionInsightsBody(a Args) (map[string]any, error) {
	level := a.Str("aggregation_level")
	if err := validateOption("aggregation_level", level, conversionInsightLevels...); err != nil {
		return nil, err
	}
	timeRanges, err := oneTimeRange(a["time_ranges"])
	if err != nil {
		return nil, err
	}
	if timeRanges == nil {
		return nil, UserError("time_ranges is required for get_insights: one time range object.")
	}
	body, err := attributionOptions(a)
	if err != nil {
		return nil, err
	}
	body["aggregation_level"] = level
	body["time_ranges"] = timeRanges
	entityIDs, err := coerceStringList(a["entity_ids"], "entity_ids")
	if err != nil {
		return nil, err
	}
	if a.Has("group_by_entity") {
		if _, isBool := a["group_by_entity"].(bool); !isBool {
			return nil, UserError("group_by_entity must be a boolean.")
		}
		body["group_by_entity"] = a["group_by_entity"]
	}
	if len(entityIDs) == 0 && a["group_by_entity"] != false {
		return nil, UserError("entity_ids is required unless group_by_entity is false.")
	}
	if len(entityIDs) > 0 {
		body["entity_ids"] = entityIDs
	}
	for key, allowed := range map[string][]string{"time_granularity": conversionGranularities, "breakdown": conversionBreakdowns} {
		if a.Has(key) {
			if err := validateOption(key, a.Str(key), allowed...); err != nil {
				return nil, err
			}
			body[key] = a.Str(key)
		}
	}
	if a.Has("include_zero_rows") {
		if _, isBool := a["include_zero_rows"].(bool); !isBool {
			return nil, UserError("include_zero_rows must be a boolean.")
		}
		body["include_zero_rows"] = a["include_zero_rows"]
	}
	include, err := coerceStringList(a["include"], "include")
	if err != nil {
		return nil, err
	}
	if unknown := insightUnknown(include, []string{"attributed_events"}); len(unknown) > 0 {
		return nil, errorf("Invalid include: %s. Allowed values: attributed_events.", strings.Join(unknown, ", "))
	}
	if include != nil {
		body["include"] = include
	}
	if a.Has("event_names") {
		names, err := coerceStringList(a["event_names"], "event_names")
		if err != nil {
			return nil, err
		}
		if len(names) < 1 || len(names) > 500 {
			return nil, UserError("event_names must contain 1-500 names.")
		}
		for _, name := range names {
			if len(utf16.Encode([]rune(name))) > 256 {
				return nil, UserError("event_names entries must be at most 256 characters.")
			}
		}
		if !slices.Contains(include, "attributed_events") {
			return nil, UserError(`event_names requires include=["attributed_events"].`)
		}
		body["event_names"] = names
	}
	return body, nil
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
		return errorf("%s must use lowercase letters, numbers, underscores, or dashes, start and end with a letter or number, and be 1-64 characters.", name)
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
	singles := map[string]conversionUserRule{}
	for _, list := range conversionUserLists {
		if list.singular != "" {
			singles[list.singular] = list.rule
		}
	}
	for _, key := range conversionSortedKeys(m) {
		value := m[key]
		s, isStr := value.(string)
		if rule, single := singles[key]; single {
			if !isStr || !rule.valid(s) {
				return errorf("events[%d].user.%s must be %s.", index, key, rule.msg)
			}
			continue
		}
		if list, plural := conversionUserLists[key]; plural {
			items, isList := value.([]any)
			if !isList || len(items) > conversionMaxUserListValues {
				return errorf("events[%d].user.%s must be a list of at most %d values.", index, key, conversionMaxUserListValues)
			}
			for _, item := range items {
				if str, isStr := item.(string); !isStr || !list.rule.valid(str) {
					return errorf("events[%d].user.%s values must be %s.", index, key, list.rule.msg)
				}
			}
			continue
		}
		switch key {
		case "android_advertising_id":
			if !conversionIsString(value, conversionGAIDRE) {
				return errorf("events[%d].user.android_advertising_id must be a GAID in UUID format.", index)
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
		default:
			lower := strings.ToLower(key)
			for _, pii := range conversionRawPII {
				if strings.Contains(lower, pii.fragment) {
					return errorf("events[%d].user must not include raw %s. Send %s.", index, pii.label, pii.hint)
				}
			}
			return errorf("events[%d].user contains unsupported field '%s'.", index, key)
		}
	}
	for key, list := range conversionUserLists {
		if list.singular == "" || m[list.singular] == nil {
			continue
		}
		merged := map[any]bool{m[list.singular]: true}
		items, _ := m[key].([]any)
		for _, item := range items {
			merged[item] = true
		}
		if len(merged) > conversionMaxUserListValues {
			return errorf("events[%d].user.%s and %s must contain at most %d unique values together.", index, list.singular, key, conversionMaxUserListValues)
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
		for _, key := range []string{"id", "group_id", "name", "content_type"} {
			if v, has := content[key]; has && !conversionNonEmpty(v) {
				return errorf("events[%d].data.contents[%d].%s must be a non-empty string.", index, i, key)
			}
		}
		if v, has := content["variant_dict"]; has && !conversionIsStringMap(v) {
			return errorf("events[%d].data.contents[%d].variant_dict must be an object with string keys and values.", index, i)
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
		if _, isBool := event["opt_out"].(bool); ev.Has("opt_out") && !isBool {
			return nil, errorf("events[%d].opt_out must be a boolean.", index)
		}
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
	body := map[string]any{"validate_only": a.True("validate_only"), "events": events}
	if a.Has("integration_source") {
		source := strings.ToLower(strings.TrimSpace(a.Str("integration_source")))
		if !conversionSourceRE.MatchString(source) {
			return "", UserError("integration_source must be 1-64 ASCII letters, numbers, periods, underscores, or hyphens, starting with a letter or number.")
		}
		body["integration_source"] = source
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.PostConversions(ctx, a.Str("pixel_id"), body)
	})
}
