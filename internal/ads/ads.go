package ads

import (
	"context"
	"os"
	"strings"
	"unicode/utf16"
)

var adTools = []Tool{
	{Name: "list_ads", Handler: listAds},
	{Name: "get_ad", Handler: getAd},
	{Name: "upload_creative", Writes: true, Handler: uploadCreative},
	{Name: "create_ad", Writes: true, Handler: createAd},
	{Name: "update_ad", Writes: true, Handler: updateAd},
	{Name: "set_ad_state", Writes: true, Destructive: true, Handler: setAdState},
}

// jsLen is the JavaScript string length (UTF-16 code units).
func jsLen(s string) int { return len(utf16.Encode([]rune(s))) }

func buildCreative(a Args, create bool) (map[string]any, error) {
	hasAny := false
	for _, key := range []string{"creative_type", "title", "body", "target_url", "file_id", "price"} {
		if _, present := a[key]; present {
			hasAny = true
		}
	}
	if !hasAny {
		if create {
			return nil, UserError("creative_type, title, and body are required.")
		}
		return nil, nil
	}
	creativeType := a.StrOr("creative_type", "undefined")
	if creativeType != "chat_card" && creativeType != "product_ad_template" {
		return nil, UserError("creative_type must be chat_card or product_ad_template.")
	}
	if err := validateNonEmpty("title", a["title"], 3, 50); err != nil {
		return nil, err
	}
	body, isStr := a["body"].(string)
	if !isStr {
		return nil, UserError("body is required.")
	}
	if jsLen(body) > 100 {
		return nil, UserError("body must be at most 100 characters.")
	}
	creative := map[string]any{"type": creativeType, "title": a["title"], "body": body}
	if creativeType == "chat_card" {
		if err := validateNonEmpty("target_url", a["target_url"], 1, 2048); err != nil {
			return nil, err
		}
		if err := requireID(a, "file_id"); err != nil {
			return nil, err
		}
		creative["target_url"] = a["target_url"]
		creative["file_id"] = a["file_id"]
	}
	if a.Has("price") {
		if jsLen(a.Str("price")) > 100 {
			return nil, UserError("price must be at most 100 characters.")
		}
		creative["price"] = a["price"]
	}
	return creative, nil
}

// buildAdBody validates ad fields; create enables create-only rules.
func (s *Server) buildAdBody(a Args, create bool) (map[string]any, error) {
	payload := map[string]any{}
	if create {
		if err := requireID(a, "ad_group_id"); err != nil {
			return nil, err
		}
		payload["ad_group_id"] = a["ad_group_id"]
	}
	if a.Has("name") {
		if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
			return nil, err
		}
		payload["name"] = strings.TrimSpace(a.Str("name"))
	} else if create {
		return nil, UserError("name is required.")
	}
	creative, err := buildCreative(a, create)
	if err != nil {
		return nil, err
	}
	if creative != nil {
		payload["creative"] = creative
	}
	status, hasStatus := a.Str("status"), a.Has("status")
	if !hasStatus && create {
		status, hasStatus = "paused", true
	}
	if hasStatus {
		if status != "active" && status != "paused" && status != "archived" {
			return nil, UserError("status must be active, paused, or archived.")
		}
		context := "update_ad"
		if create {
			context = "create_ad"
		}
		if err := rejectActivationStatus(status, context); err != nil {
			return nil, err
		}
		if create && status != "paused" {
			return nil, UserError("Create tools only create paused ads. Use set_ad_state after review.")
		}
		payload["status"] = status
	}
	if len(payload) == 0 {
		return nil, UserError("Provide at least one field to update.")
	}
	return payload, nil
}

func listAds(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_group_id"); err != nil {
		return "", err
	}
	params, err := listParams(a)
	if err != nil {
		return "", err
	}
	params["ad_group_id"] = a["ad_group_id"]
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ads", params) })
}

func getAd(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_id"); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ads/"+pathID(a, "ad_id"), nil) })
}

func uploadCreative(ctx context.Context, s *Server, a Args) (string, error) {
	if a.Truthy("image_url") == a.Truthy("file_path") {
		return "", UserError("Provide exactly one of image_url or file_path.")
	}
	if r, _ := requestFrom(ctx); a.Truthy("file_path") && r.HTTP && !s.Config.AllowFileUploads {
		return "", UserError("file_path uploads are disabled over HTTP. Use image_url or run the MCP server over stdio for local file uploads.")
	}
	c, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	if a.Truthy("image_url") {
		out, err := c.Post(ctx, "/upload", map[string]any{"image_url": a["image_url"]}, "")
		if err != nil {
			return "", err
		}
		return ok(out), nil
	}
	filePath := a.Str("file_path")
	if _, err := os.Stat(filePath); err != nil {
		return "", UserError("file_path must point to an existing file.")
	}
	out, err := c.UploadFile(ctx, "/upload", filePath)
	if err != nil {
		return "", err
	}
	return ok(out), nil
}

func createAd(ctx context.Context, s *Server, a Args) (string, error) {
	payload, err := s.buildAdBody(a, true)
	if err != nil {
		return "", err
	}
	key, err := validateIdempotencyKey(a["idempotency_key"])
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Post(ctx, "/ads", payload, key) })
}

func updateAd(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_id"); err != nil {
		return "", err
	}
	payload, err := s.buildAdBody(a, false)
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Post(ctx, "/ads/"+pathID(a, "ad_id"), payload, "")
	})
}

func setAdState(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_id"); err != nil {
		return "", err
	}
	state := a.StrOr("state", "undefined")
	if err := validateOption("state", state, "activate", "pause", "archive"); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Post(ctx, "/ads/"+pathID(a, "ad_id")+"/"+state, nil, "")
	})
}
