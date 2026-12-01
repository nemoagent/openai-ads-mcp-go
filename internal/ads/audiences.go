package ads

import (
	"context"
	"math"
)

var audienceTools = []Tool{
	{Name: "list_audiences", Handler: listAudiences},
	{Name: "get_audience", Handler: getAudience},
	{Name: "search_geo", Handler: searchGeo},
	{Name: "manage_audience", Writes: true, Destructive: true, Handler: manageAudience},
}

func listAudiences(ctx context.Context, s *Server, a Args) (string, error) {
	params, err := listParams(a)
	if err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/custom_audiences", params) })
}

func getAudience(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "audience_id"); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Get(ctx, "/custom_audiences/"+pathID(a, "audience_id"), nil)
	})
}

func searchGeo(ctx context.Context, s *Server, a Args) (string, error) {
	if err := validateNonEmpty("query", a["query"], 1, 200); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Get(ctx, "/geo_lookup/search", map[string]any{"q": a["query"], "limit": 20})
	})
}

func membersPayload(members any) ([]any, error) {
	list, err := coerceList(members, "members")
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, UserError("members is required for action='create'.")
	}
	out := make([]any, 0, len(list))
	for _, item := range list {
		member, isMap := item.(map[string]any)
		if !isMap {
			return nil, UserError("Each audience member must be an object.")
		}
		switch Args(member).Str("identifier_type") {
		case "email", "phone", "email_sha256", "phone_number_sha256":
		default:
			return nil, UserError("member identifier_type must be email, phone, email_sha256, or phone_number_sha256.")
		}
		if v, isStr := member["value"].(string); !isStr || v == "" {
			return nil, UserError("Each audience member must include a non-empty value.")
		}
		out = append(out, map[string]any{"identifier_type": member["identifier_type"], "value": member["value"]})
	}
	return out, nil
}

func manageAudience(ctx context.Context, s *Server, a Args) (string, error) {
	c, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	var out map[string]any
	switch a["action"] {
	case "create":
		if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
			return "", err
		}
		members, err := membersPayload(a["members"])
		if err != nil {
			return "", err
		}
		body := map[string]any{"name": a["name"], "members": members}
		if a.Truthy("description") {
			body["description"] = a["description"]
		}
		out, err = c.Post(ctx, "/custom_audiences", body, "")
		if err != nil {
			return "", err
		}
	case "upload":
		if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
			return "", err
		}
		for _, field := range []string{"file_id", "filename", "mimetype"} {
			if err := requireID(a, field); err != nil {
				return "", err
			}
		}
		fileSize := a.Num("file_size", 0)
		if math.IsNaN(fileSize) || fileSize < 1 {
			return "", UserError("file_size must be at least 1.")
		}
		body := map[string]any{
			"name":      a["name"],
			"file_id":   a["file_id"],
			"filename":  a["filename"],
			"mimetype":  a["mimetype"],
			"file_size": fileSize,
		}
		if a.Truthy("description") {
			body["description"] = a["description"]
		}
		if a.Truthy("identifier_type") {
			body["identifier_type"] = a["identifier_type"]
		}
		out, err = c.Post(ctx, "/custom_audiences/upload", body, "")
		if err != nil {
			return "", err
		}
	case "archive":
		if err := requireID(a, "audience_id"); err != nil {
			return "", err
		}
		out, err = c.Post(ctx, "/custom_audiences/"+pathID(a, "audience_id")+"/archive", nil, "")
		if err != nil {
			return "", err
		}
	default:
		return "", errorf("Unknown action: %s", a.StrOr("action", "undefined"))
	}
	return ok(out), nil
}
