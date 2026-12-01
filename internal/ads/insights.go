package ads

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
)

var insightTools = []Tool{
	{Name: "get_insights", Handler: getInsights},
	{Name: "get_agent_insights", Handler: getAgentInsights},
	{Name: "get_hotel_insights", Handler: getHotelInsights},
}

var (
	insightScopes          = []string{"account", "campaign", "ad_group", "ad"}
	insightGranularities   = []string{"hourly", "daily", "monthly", "none"}
	insightSegments        = []string{"product", "country", "device", "platform", "hotel"}
	insightFilterOperators = []string{"IN", "GREATER_THAN", "LESS_THAN"}
	insightAggregation     = map[string][]string{
		"account":  {"ad_account", "campaign", "ad_group", "ad"},
		"campaign": {"campaign", "ad_group", "ad"},
		"ad_group": {"ad_group", "ad"},
		"ad":       {"ad"},
	}
	insightGroupOrderValues = []string{"ad_account", "campaign", "ad_group", "ad", "product", "country", "device", "platform"}
	insightIncludes         = []string{"zero_impression_items", "zero_impression_products"}
	insightTimeRangeTypes   = []string{"unix_range", "hour_range", "date_range"}
	attributionTimeBases    = []string{"ad_event_time", "conversion_time"}
	attributionWindows      = []struct {
		key     string
		allowed []float64
	}{
		{"attribution_window_days", []float64{7, 14, 30}},
		{"view_through_attribution_window_days", []float64{0, 1}},
	}
)

// attributionOptions validates the click/view window and time basis shared by
// delivery and conversion insights; absent values are left to API defaults.
func attributionOptions(a Args) (map[string]any, error) {
	out := map[string]any{}
	for _, w := range attributionWindows {
		if !a.Has(w.key) {
			continue
		}
		n := a.Num(w.key, 0)
		if !slices.Contains(w.allowed, n) {
			return nil, errorf("%s must be one of %v.", w.key, w.allowed)
		}
		out[w.key] = n
	}
	if a.Has("attribution_time_basis") {
		if err := validateOption("attribution_time_basis", a.Str("attribution_time_basis"), attributionTimeBases...); err != nil {
			return nil, err
		}
		out["attribution_time_basis"] = a.Str("attribution_time_basis")
	}
	return out, nil
}

func insightContains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func insightUnknown(values, allowed []string) []string {
	var out []string
	for _, v := range values {
		if !insightContains(allowed, v) {
			out = append(out, v)
		}
	}
	return out
}

func insightFirst(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func insightsPath(a Args, scope string) (string, error) {
	if scope == "account" {
		return "/ad_account/insights", nil
	}
	if !a.Truthy("entity_id") {
		return "", UserError("entity_id is required for campaign, ad_group, and ad insights.")
	}
	switch scope {
	case "campaign":
		return "/campaigns/" + pathID(a, "entity_id") + "/insights", nil
	case "ad_group":
		return "/ad_groups/" + pathID(a, "entity_id") + "/insights", nil
	case "ad":
		return "/ads/" + pathID(a, "entity_id") + "/insights", nil
	}
	return "", UserError("scope must be account, campaign, ad_group, or ad.")
}

func normalizeTimeRange(value map[string]any) (map[string]any, error) {
	if t, ok := value["type"].(string); ok {
		if !insightContains(insightTimeRangeTypes, t) {
			return nil, UserError("time_range.type must be unix_range, hour_range, or date_range.")
		}
		return value, nil
	}
	var legacy []string
	for _, key := range insightTimeRangeTypes {
		if isRecord(value[key]) {
			legacy = append(legacy, key)
		}
	}
	if len(legacy) != 1 {
		return nil, UserError("time_range must include type: unix_range, hour_range, or date_range.")
	}
	out := map[string]any{"type": legacy[0]}
	for k, v := range value[legacy[0]].(map[string]any) {
		out[k] = v
	}
	return out, nil
}

func insightTimeRangeParam(value map[string]any) ([]string, error) {
	normalized, err := normalizeTimeRange(value)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(normalized)
	return []string{string(raw)}, nil
}

func oneTimeRange(value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	if _, ok := value.(string); ok {
		parsed, err := coerceJSON(value, "time_range")
		if err != nil {
			return nil, err
		}
		value = parsed
	}
	switch v := value.(type) {
	case map[string]any:
		return insightTimeRangeParam(v)
	case []any:
		if len(v) != 1 {
			return nil, UserError("time_range accepts one range object.")
		}
		item := v[0]
		if _, ok := item.(string); ok {
			parsed, err := coerceJSON(item, "time_range")
			if err != nil {
				return nil, err
			}
			item = parsed
		}
		m, ok := item.(map[string]any)
		if !ok {
			return nil, UserError("time_range must contain an object.")
		}
		return insightTimeRangeParam(m)
	}
	return nil, UserError("time_range must be an object or JSON object string.")
}

func insightParseItem(item string) (map[string]any, error) {
	var parsed any
	if err := json.Unmarshal([]byte(item), &parsed); err != nil {
		return nil, UserError(err.Error())
	}
	m, _ := parsed.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func validateFilters(value any) ([]string, error) {
	encoded, err := jsonQueryList(value, "filters")
	if err != nil || encoded == nil {
		return nil, err
	}
	for _, item := range encoded {
		parsed, err := insightParseItem(item)
		if err != nil {
			return nil, err
		}
		if op, _ := parsed["operator"].(string); !insightContains(insightFilterOperators, op) {
			return nil, UserError("filter operator must be IN, GREATER_THAN, or LESS_THAN.")
		}
		_, hasField := parsed["field"]
		_, hasValue := parsed["value"]
		if !hasField || !hasValue {
			return nil, UserError("Each filter must include field, operator, and value.")
		}
	}
	return encoded, nil
}

func validateSort(value any) ([]string, error) {
	encoded, err := jsonQueryList(value, "sort")
	if err != nil || encoded == nil {
		return nil, err
	}
	for _, item := range encoded {
		parsed, err := insightParseItem(item)
		if err != nil {
			return nil, err
		}
		if dir, _ := parsed["direction"].(string); dir != "asc" && dir != "desc" {
			return nil, UserError("sort direction must be asc or desc.")
		}
		if _, hasField := parsed["field"]; !hasField {
			return nil, UserError("Each sort entry must include field and direction.")
		}
	}
	return encoded, nil
}

func getInsights(ctx context.Context, s *Server, a Args) (string, error) {
	scope := a.StrOr("scope", "undefined")
	if err := validateOption("scope", scope, insightScopes...); err != nil {
		return "", err
	}
	timeGranularity := a.StrOr("time_granularity", "daily")
	if err := validateOption("time_granularity", timeGranularity, insightGranularities...); err != nil {
		return "", err
	}
	aggregationLevel := a.Str("aggregation_level")
	if aggregationLevel != "" {
		if err := validateOption("aggregation_level", aggregationLevel, insightAggregation[scope]...); err != nil {
			return "", err
		}
	}
	limit := a.Num("limit", 20)
	if err := validateIntRange("limit", limit, 1, 2000); err != nil {
		return "", err
	}
	path, err := insightsPath(a, scope)
	if err != nil {
		return "", err
	}
	timeRanges, err := oneTimeRange(a["time_range"])
	if err != nil {
		return "", err
	}
	segments, err := coerceStringList(a["segments"], "segments")
	if err != nil {
		return "", err
	}
	if len(segments) > 1 {
		return "", UserError("segments supports at most one value.")
	}
	attribution, err := attributionOptions(a)
	if err != nil {
		return "", err
	}
	if insightFirst(segments) == "hotel" {
		if scope != "account" {
			return "", UserError("The hotel segment is only available for account scope.")
		}
		if len(attribution) > 0 {
			return "", UserError("Hotel insights reject explicit attribution settings.")
		}
	}
	if len(segments) > 0 {
		if unknown := insightUnknown(segments, insightSegments); len(unknown) > 0 {
			return "", errorf("Invalid segments: %s.", strings.Join(unknown, ", "))
		}
		if timeGranularity == "hourly" {
			return "", UserError("Segmented insights support time_granularity of none, daily, or monthly.")
		}
	}
	fields, err := coerceStringList(a["fields"], "fields")
	if err != nil {
		return "", err
	}
	if insightFirst(segments) == "product" && !(insightContains(fields, "product.feed_id") || insightContains(fields, "product.item_id")) {
		return "", UserError("product segments require fields to include product.feed_id or product.item_id.")
	}
	override, err := coerceStringList(a["override_segment_group_order"], "override_segment_group_order")
	if err != nil {
		return "", err
	}
	if len(override) > 0 {
		if unknown := insightUnknown(override, insightGroupOrderValues); len(unknown) > 0 {
			return "", errorf("Invalid override_segment_group_order values: %s.", strings.Join(unknown, ", "))
		}
		if aggregationLevel == "" {
			return "", UserError("aggregation_level is required when override_segment_group_order is provided.")
		}
		if len(segments) == 0 {
			return "", UserError("segments is required when override_segment_group_order is provided.")
		}
		count := func(want string) int {
			n := 0
			for _, item := range override {
				if item == want {
					n++
				}
			}
			return n
		}
		if len(override) != 2 || count(aggregationLevel) != 1 || count(segments[0]) != 1 {
			return "", UserError("override_segment_group_order must include the aggregation_level and requested segment exactly once.")
		}
	}
	includes, err := coerceStringList(a["includes"], "includes")
	if err != nil {
		return "", err
	}
	if len(includes) > 0 {
		if len(includes) > 1 {
			return "", UserError("includes supports at most one value.")
		}
		if unknown := insightUnknown(includes, insightIncludes); len(unknown) > 0 {
			return "", errorf("Invalid includes: %s.", strings.Join(unknown, ", "))
		}
		if insightContains(includes, "zero_impression_items") && len(segments) > 0 {
			return "", UserError("zero_impression_items cannot be used with segments.")
		}
		if insightContains(includes, "zero_impression_products") && (insightFirst(segments) != "product" || insightFirst(override) != "product") {
			return "", UserError("zero_impression_products requires segments=product and product first in override_segment_group_order.")
		}
	}
	filters, err := validateFilters(a["filters"])
	if err != nil {
		return "", err
	}
	sortBy, err := validateSort(a["sort"])
	if err != nil {
		return "", err
	}
	c, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	params := map[string]any{
		"time_granularity": timeGranularity,
		"limit":            formatNumber(limit),
		"after":            a["after"],
		"before":           a["before"],
	}
	if a.Has("aggregation_level") {
		params["aggregation_level"] = aggregationLevel
	}
	maps.Copy(params, attribution)
	for key, list := range map[string][]string{
		"time_ranges":                  timeRanges,
		"segments":                     segments,
		"override_segment_group_order": override,
		"includes":                     includes,
		"fields":                       fields,
		"filters":                      filters,
		"sort":                         sortBy,
	} {
		if list != nil {
			params[key] = list
		}
	}
	out, err := c.Get(ctx, path, optionalParams(params))
	if err != nil {
		return "", err
	}
	return okSized(out, a.StrOr("response_format", "concise"), "Use after or before cursors, narrow time_range, or request fewer fields."), nil
}

func getAgentInsights(ctx context.Context, s *Server, a Args) (string, error) {
	windowDays := a.Num("window_days", 7)
	if !slices.Contains([]float64{1, 7, 14, 30}, windowDays) {
		return "", UserError("window_days must be one of 1, 7, 14, 30.")
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Get(ctx, "/ad_account/agent_insights", map[string]any{"window_days": formatNumber(windowDays)})
	})
}

var (
	hotelGranularities = []string{"none", "daily", "monthly"}
	hotelBreakdowns    = []string{"campaign", "ad_group", "ad"}
	hotelSortFields    = []string{"impressions", "clicks", "spend", "ctr", "cpc", "cpm"}
	hotelPagingKeys    = []string{"time_granularity", "breakdown", "include_zero_activity", "sort_field", "sort_direction", "limit", "after", "include_total_count"}
	hotelIDLists       = []string{"campaign_ids", "ad_group_ids", "ad_ids"}
	hotelDateRE        = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

func hotelInventoryItems(value any) ([]string, error) {
	encoded, err := jsonQueryList(value, "inventory_items")
	if err != nil {
		return nil, err
	}
	for _, item := range encoded {
		parsed, err := insightParseItem(item)
		if err != nil {
			return nil, err
		}
		if !isNonEmptyString(parsed["inventory_feed_id"]) || !isNonEmptyString(parsed["inventory_item_id"]) {
			return nil, UserError("Each inventory_items entry must include inventory_feed_id and inventory_item_id.")
		}
	}
	return encoded, nil
}

func isNonEmptyString(v any) bool {
	s, ok := v.(string)
	return ok && s != ""
}

// getHotelInsights reads Hotel-property insights (enrolled accounts only), or
// the daily timeseries of the same selection when timeseries is true.
func getHotelInsights(ctx context.Context, s *Server, a Args) (string, error) {
	timeseries := a.True("timeseries")
	path := "/ad_account/hotel_insights"
	if timeseries {
		path += "/timeseries"
		for _, key := range hotelPagingKeys {
			if a.Has(key) {
				return "", errorf("%s is not supported with timeseries.", key)
			}
		}
	}
	for _, key := range []string{"start_date", "end_date"} {
		if !hotelDateRE.MatchString(a.Str(key)) {
			return "", errorf("%s is required as YYYY-MM-DD.", key)
		}
	}
	params := map[string]any{"start_date": a.Str("start_date"), "end_date": a.Str("end_date")}
	for _, key := range hotelIDLists {
		ids, err := coerceStringList(a[key], key)
		if err != nil {
			return "", err
		}
		if len(ids) > 2000 {
			return "", errorf("%s accepts at most 2000 ids.", key)
		}
		if ids != nil {
			params[key] = ids
		}
	}
	items, err := hotelInventoryItems(a["inventory_items"])
	if err != nil {
		return "", err
	}
	if len(items) > 2000 {
		return "", UserError("inventory_items accepts at most 2000 entries.")
	}
	if items != nil {
		params["inventory_items"] = items
	}
	filters, err := validateFilters(a["filters"])
	if err != nil {
		return "", err
	}
	if filters != nil {
		params["filters"] = filters
	}
	if !timeseries {
		for key, allowed := range map[string][]string{
			"time_granularity": hotelGranularities,
			"breakdown":        hotelBreakdowns,
			"sort_field":       hotelSortFields,
			"sort_direction":   {"asc", "desc"},
		} {
			if !a.Has(key) {
				continue
			}
			if err := validateOption(key, a.Str(key), allowed...); err != nil {
				return "", err
			}
			params[key] = a.Str(key)
		}
		if a.Has("limit") {
			if err := validateIntRange("limit", a.Num("limit", 0), 1, 2000); err != nil {
				return "", err
			}
			params["limit"] = formatNumber(a.Num("limit", 0))
		}
		if len([]rune(a.Str("after"))) > 8192 {
			return "", UserError("after must be at most 8192 characters.")
		}
		for _, key := range []string{"after", "include_zero_activity", "include_total_count"} {
			if a.Has(key) {
				params[key] = a[key]
			}
		}
	}
	c, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	out, err := c.Get(ctx, path, params)
	if err != nil {
		return "", err
	}
	return okSized(out, "detailed", "Use after cursors, a narrower date range, or filters."), nil
}
