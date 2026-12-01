package ads

import (
	"context"
	"encoding/json"
	"strings"
)

var insightTools = []Tool{
	{Name: "get_insights", Handler: getInsights},
}

var (
	insightScopes          = []string{"account", "campaign", "ad_group", "ad"}
	insightGranularities   = []string{"hourly", "daily", "monthly", "none"}
	insightSegments        = []string{"product", "country", "device"}
	insightFilterOperators = []string{"IN", "GREATER_THAN", "LESS_THAN"}
	insightAggregation     = map[string][]string{
		"account":  {"ad_account", "campaign", "ad_group", "ad"},
		"campaign": {"campaign", "ad_group", "ad"},
		"ad_group": {"ad_group", "ad"},
		"ad":       {"ad"},
	}
	insightGroupOrderValues = []string{"ad_account", "campaign", "ad_group", "ad", "product", "country", "device"}
	insightIncludes         = []string{"zero_impression_items", "zero_impression_products"}
	insightTimeRangeTypes   = []string{"unix_range", "hour_range", "date_range"}
)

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
