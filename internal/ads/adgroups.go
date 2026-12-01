package ads

import (
	"context"
	"fmt"
	"math"
	"strings"
)

var adGroupTools = []Tool{
	{Name: "list_ad_groups", Handler: listAdGroups},
	{Name: "get_ad_group", Handler: getAdGroup},
	{Name: "create_ad_group", Writes: true, Handler: createAdGroup},
	{Name: "update_ad_group", Writes: true, Handler: updateAdGroup},
	{Name: "set_ad_group_state", Writes: true, Destructive: true, Handler: setAdGroupState},
}

var productSetFilterFields = map[string]bool{
	"title": true, "body": true, "item_id": true, "offer_id": true, "price": true, "target_url": true,
	"image_url": true, "product_category": true, "brand": true, "seller_name": true,
	"external_seller_id": true, "star_rating": true, "condition": true, "age_group": true,
}

func productSetPayload(value any) (map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	productSet, err := coerceMapping(value, "product_set")
	if err != nil {
		return nil, err
	}
	if err := validateNonEmpty("product_set.product_feed_id", productSet["product_feed_id"], 1, 255); err != nil {
		return nil, err
	}
	payload := map[string]any{"product_feed_id": strings.TrimSpace(stringify(productSet["product_feed_id"]))}
	if productSet["filters"] == nil {
		return payload, nil
	}
	filters, err := coerceList(productSet["filters"], "product_set.filters")
	if err != nil {
		return nil, err
	}
	fields := map[string]bool{}
	out := []any{}
	for i, item := range filters {
		filter, isMap := item.(map[string]any)
		if !isMap {
			return nil, errorf("product_set.filters[%d] must be an object.", i)
		}
		field, _ := filter["field"].(string)
		field = strings.TrimSpace(field)
		if !productSetFilterFields[field] {
			return nil, errorf("product_set.filters[%d].field is not supported.", i)
		}
		if fields[field] {
			return nil, UserError("product_set.filters must not repeat the same field.")
		}
		fields[field] = true
		operator, _ := filter["operator"].(string)
		operator = strings.TrimSpace(operator)
		switch operator {
		case "in", "gt", "gte", "lt", "lte":
		default:
			return nil, UserError("product_set filter operator must be in, gt, gte, lt, or lte.")
		}
		if operator != "in" && field != "price" && field != "star_rating" {
			return nil, UserError("product_set comparison filters may only use price or star_rating.")
		}
		values, err := coerceStringList(filter["values"], fmt.Sprintf("product_set.filters[%d].values", i))
		if err != nil {
			return nil, err
		}
		if len(values) == 0 {
			return nil, errorf("product_set.filters[%d].values must include at least one value.", i)
		}
		out = append(out, map[string]any{"field": field, "operator": operator, "values": values})
	}
	payload["filters"] = out
	return payload, nil
}

func adGroupFloatRange(name string, value, minimum, maximum float64) error {
	if math.IsNaN(value) || value < minimum || value > maximum {
		return errorf("%s must be between %s and %s.", name, formatNumber(minimum), formatNumber(maximum))
	}
	return nil
}

// buildAdGroupBody validates ad group fields; create enables create-only rules.
func (s *Server) buildAdGroupBody(a Args, create bool) (map[string]any, error) {
	body := map[string]any{}
	if create {
		if err := requireID(a, "campaign_id"); err != nil {
			return nil, err
		}
		body["campaign_id"] = a["campaign_id"]
	}
	if a.Has("name") {
		if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
			return nil, err
		}
		body["name"] = strings.TrimSpace(a.Str("name"))
	} else if create {
		return nil, UserError("name is required.")
	}
	status, hasStatus := a.Str("status"), a.Has("status")
	if !hasStatus && create {
		status, hasStatus = "paused", true
	}
	if hasStatus {
		if status != "active" && status != "paused" && status != "archived" {
			return nil, UserError("status must be active, paused, or archived.")
		}
		context := "update_ad_group"
		if create {
			context = "create_ad_group"
		}
		if err := rejectActivationStatus(status, context); err != nil {
			return nil, err
		}
		if create && status != "paused" {
			return nil, UserError("Create tools only create paused ad groups. Use set_ad_group_state after review.")
		}
		body["status"] = status
	}
	_, hasBilling := a["billing_event"]
	_, hasBid := a["max_bid_usd"]
	if hasBilling || hasBid {
		if !hasBilling || !hasBid {
			return nil, UserError("billing_event and max_bid_usd must be provided together.")
		}
		billing := a["billing_event"]
		if billing != "impression" && billing != "click" {
			return nil, UserError("billing_event must be impression or click.")
		}
		bid := a.Num("max_bid_usd", 0)
		if err := adGroupFloatRange("max_bid_usd", bid, 0.000001, 100); err != nil {
			return nil, err
		}
		body["bidding_config"] = map[string]any{"billing_event_type": billing, "max_bid_micros": usdToMicros(bid)}
	} else if create {
		return nil, UserError("billing_event and max_bid_usd are required.")
	}
	if _, present := a["context_hints"]; present {
		hints, err := coerceStringList(a["context_hints"], "context_hints")
		if err != nil {
			return nil, err
		}
		body["context_hints"] = hints
	}
	productSet, err := productSetPayload(a["product_set"])
	if err != nil {
		return nil, err
	}
	if productSet != nil {
		body["product_set"] = productSet
	}
	if len(body) == 0 {
		return nil, UserError("Provide at least one field to update.")
	}
	return body, nil
}

func listAdGroups(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "campaign_id"); err != nil {
		return "", err
	}
	params, err := listParams(a)
	if err != nil {
		return "", err
	}
	params["campaign_id"] = a["campaign_id"]
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ad_groups", params) })
}

func getAdGroup(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_group_id"); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ad_groups/"+pathID(a, "ad_group_id"), nil) })
}

func createAdGroup(ctx context.Context, s *Server, a Args) (string, error) {
	body, err := s.buildAdGroupBody(a, true)
	if err != nil {
		return "", err
	}
	key, err := validateIdempotencyKey(a["idempotency_key"])
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Post(ctx, "/ad_groups", body, key) })
}

func updateAdGroup(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_group_id"); err != nil {
		return "", err
	}
	body, err := s.buildAdGroupBody(a, false)
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Post(ctx, "/ad_groups/"+pathID(a, "ad_group_id"), body, "")
	})
}

func setAdGroupState(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_group_id"); err != nil {
		return "", err
	}
	state := a.StrOr("state", "undefined")
	if err := validateOption("state", state, "activate", "pause", "archive"); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Post(ctx, "/ad_groups/"+pathID(a, "ad_group_id")+"/"+state, nil, "")
	})
}
