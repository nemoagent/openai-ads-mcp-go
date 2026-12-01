package ads

import (
	"context"
	"math"
	"os"
	"strings"
	"unicode/utf16"
)

var adTools = []Tool{
	{Name: "list_ads", Handler: listAds},
	{Name: "get_ad", Handler: getAd},
	{Name: "preview_ad", Handler: previewAd},
	{Name: "get_ad_landing_page_crawl", Handler: getAdLandingPageCrawl},
	{Name: "upload_creative", Writes: true, Handler: uploadCreative},
	{Name: "create_ad", Writes: true, Handler: createAd},
	{Name: "update_ad", Writes: true, Handler: updateAd},
	{Name: "set_ad_state", Writes: true, Destructive: true, Handler: setAdState},
}

// jsLen is the JavaScript string length (UTF-16 code units).
func jsLen(s string) int { return len(utf16.Encode([]rune(s))) }

func buildCreative(a Args, create bool) (map[string]any, error) {
	hasAny := false
	for _, key := range []string{"creative_type", "title", "body", "target_url", "file_id", "file_ids", "image_crop", "price"} {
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
	minTitle := 1
	if create {
		minTitle = 3
	}
	if err := validateNonEmpty("title", a["title"], minTitle, 50); err != nil {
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
	multi := a.Has("file_ids")
	if multi {
		if creativeType != "chat_card" {
			return nil, UserError("file_ids requires creative_type chat_card.")
		}
		if a.Has("file_id") || a.Has("image_crop") || a.Has("price") {
			return nil, UserError("file_ids cannot be combined with file_id, image_crop, or price.")
		}
		ids, err := coerceStringList(a["file_ids"], "file_ids")
		if err != nil {
			return nil, err
		}
		if len(ids) < 4 || len(ids) > 6 {
			return nil, UserError("file_ids must contain 4-6 file ids.")
		}
		seen := map[string]bool{}
		for _, id := range ids {
			if seen[id] {
				return nil, UserError("file_ids must be distinct.")
			}
			seen[id] = true
		}
		creative["file_ids"] = ids
	}
	// Updates may omit the destination and images to keep the saved ones.
	if creativeType == "chat_card" && (create || a.Has("target_url")) {
		if err := validateNonEmpty("target_url", a["target_url"], 1, 2048); err != nil {
			return nil, err
		}
		creative["target_url"] = a["target_url"]
	}
	if creativeType == "chat_card" && !multi && (create || a.Has("file_id")) {
		if err := requireID(a, "file_id"); err != nil {
			return nil, err
		}
		creative["file_id"] = a["file_id"]
	}
	if a.Has("image_crop") {
		crop, err := imageCrop(a["image_crop"])
		if err != nil {
			return nil, err
		}
		creative["image_crop"] = crop
	}
	if a.Has("price") {
		if jsLen(a.Str("price")) > 100 {
			return nil, UserError("price must be at most 100 characters.")
		}
		creative["price"] = a["price"]
	}
	return creative, nil
}

func imageCrop(value any) (map[string]any, error) {
	m, err := coerceMapping(value, "image_crop")
	if err != nil {
		return nil, err
	}
	crop := map[string]any{}
	for _, key := range []string{"x", "y", "width", "height"} {
		n := toNumber(m[key])
		if math.IsNaN(n) {
			return nil, errorf("image_crop.%s must be a number.", key)
		}
		crop[key] = n
	}
	return crop, nil
}

// landingPageConfiguration validates landing_page_configuration; clear sends null (update only).
func landingPageConfiguration(a Args, create bool) (value any, present bool, err error) {
	if a.True("clear_landing_page_configuration") {
		if create || a.Has("landing_page_configuration") {
			return nil, false, UserError("clear_landing_page_configuration is update-only and excludes landing_page_configuration.")
		}
		return nil, true, nil
	}
	if !a.Has("landing_page_configuration") {
		return nil, false, nil
	}
	m, err := coerceMapping(a["landing_page_configuration"], "landing_page_configuration")
	if err != nil {
		return nil, false, err
	}
	if tmpl, set := m["query_string_template"]; set {
		if s, isStr := tmpl.(string); !isStr || jsLen(s) > 2048 {
			return nil, false, UserError("landing_page_configuration.query_string_template must be a string of at most 2048 characters.")
		}
	}
	return m, true, nil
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
	if lp, present, err := landingPageConfiguration(a, create); err != nil {
		return nil, err
	} else if present {
		payload["landing_page_configuration"] = lp
	}
	if len(payload) == 0 {
		return nil, UserError("Provide at least one field to update.")
	}
	return payload, nil
}

// includeParam validates the serving_issues include list for ad reads.
func includeParam(a Args) ([]string, error) {
	items, err := coerceStringList(a["include"], "include")
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if err := validateOption("include", item, "serving_issues"); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func listAds(ctx context.Context, s *Server, a Args) (string, error) {
	params, err := listParams(a)
	if err != nil {
		return "", err
	}
	if a.Has("ad_group_id") {
		if err := requireID(a, "ad_group_id"); err != nil {
			return "", err
		}
		params["ad_group_id"] = a["ad_group_id"]
	}
	if a.Has("name") {
		if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
			return "", err
		}
		params["name"] = a["name"]
	}
	include, err := includeParam(a)
	if err != nil {
		return "", err
	}
	if include != nil {
		params["include[]"] = include
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ads", params) })
}

func getAd(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_id"); err != nil {
		return "", err
	}
	include, err := includeParam(a)
	if err != nil {
		return "", err
	}
	var params map[string]any
	if include != nil {
		params = map[string]any{"include[]": include}
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/ads/"+pathID(a, "ad_id"), params) })
}

func previewAd(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_id"); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Post(ctx, "/ads/"+pathID(a, "ad_id")+"/preview", nil, "")
	})
}

func getAdLandingPageCrawl(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "ad_id"); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Get(ctx, "/ads/"+pathID(a, "ad_id")+"/landing_page_crawl", nil)
	})
}

// checkLocalUpload rejects local file uploads over HTTP unless explicitly allowed.
func (s *Server) checkLocalUpload(ctx context.Context) error {
	if r, _ := requestFrom(ctx); r.HTTP && !s.Config.AllowFileUploads {
		return UserError("file_path uploads are disabled over HTTP. Use image_url or run the MCP server over stdio for local file uploads.")
	}
	return nil
}

func uploadCreative(ctx context.Context, s *Server, a Args) (string, error) {
	if a.Truthy("image_url") == a.Truthy("file_path") {
		return "", UserError("Provide exactly one of image_url or file_path.")
	}
	if a.Has("purpose") {
		if err := validateOption("purpose", a.Str("purpose"), "account_favicon"); err != nil {
			return "", err
		}
	}
	if a.Truthy("file_path") {
		if err := s.checkLocalUpload(ctx); err != nil {
			return "", err
		}
	}
	c, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	if a.Truthy("image_url") {
		body := map[string]any{"image_url": a["image_url"]}
		if a.Has("purpose") {
			body["purpose"] = a["purpose"]
		}
		out, err := c.Post(ctx, "/upload", body, "")
		if err != nil {
			return "", err
		}
		return ok(out), nil
	}
	filePath := a.Str("file_path")
	if _, err := os.Stat(filePath); err != nil {
		return "", UserError("file_path must point to an existing file.")
	}
	var fields map[string]string
	if a.Has("purpose") {
		fields = map[string]string{"purpose": a.Str("purpose")}
	}
	out, err := c.UploadFile(ctx, "/upload", filePath, fields)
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
