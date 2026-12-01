package ads

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"strings"
)

var audienceTools = []Tool{
	{Name: "list_audiences", Handler: listAudiences},
	{Name: "get_audience", Handler: getAudience},
	{Name: "search_geo", Handler: searchGeo},
	{Name: "manage_audience", Writes: true, Destructive: true, ReadonlyActions: []string{"list_operations", "get_operation"}, Handler: manageAudience},
}

const maxAudienceFileSize = 500_000_000

var identifierTypes = []string{"email", "phone", "email_sha256", "phone_number_sha256", "gaid"}

func validateGranularity(a Args) error {
	if a.Has("matched_count_granularity") {
		return validateOption("matched_count_granularity", a.Str("matched_count_granularity"), "granular")
	}
	return nil
}

func listAudiences(ctx context.Context, s *Server, a Args) (string, error) {
	params, err := listParams(a)
	if err != nil {
		return "", err
	}
	if err := validateGranularity(a); err != nil {
		return "", err
	}
	if a.Has("intended_use") {
		if err := validateOption("intended_use", a.Str("intended_use"), "inclusion", "exclusion", "bid_multiplier"); err != nil {
			return "", err
		}
	}
	ids, err := coerceStringList(a["custom_audience_ids"], "custom_audience_ids")
	if err != nil {
		return "", err
	}
	if len(ids) > 500 {
		return "", UserError("custom_audience_ids must contain at most 500 ids.")
	}
	if a.Has("policy_revision") && len(a.Str("policy_revision")) != 64 {
		return "", UserError("policy_revision must be 64 characters.")
	}
	for k, v := range optionalParams(map[string]any{
		"intended_use":              a["intended_use"],
		"policy_revision":           a["policy_revision"],
		"matched_count_granularity": a["matched_count_granularity"],
	}) {
		params[k] = v
	}
	if len(ids) > 0 {
		params["custom_audience_ids[]"] = ids
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Get(ctx, "/custom_audiences", params) })
}

func getAudience(ctx context.Context, s *Server, a Args) (string, error) {
	if err := requireID(a, "audience_id"); err != nil {
		return "", err
	}
	if err := validateGranularity(a); err != nil {
		return "", err
	}
	var params map[string]any
	if a.Has("matched_count_granularity") {
		params = map[string]any{"matched_count_granularity": a["matched_count_granularity"]}
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Get(ctx, "/custom_audiences/"+pathID(a, "audience_id"), params)
	})
}

func searchGeo(ctx context.Context, s *Server, a Args) (string, error) {
	if err := validateNonEmpty("query", a["query"], 1, 200); err != nil {
		return "", err
	}
	limit := a.Num("limit", 20)
	if err := validateIntRange("limit", limit, 1, 100); err != nil {
		return "", err
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Get(ctx, "/geo_lookup/search", map[string]any{"q": a["query"], "limit": int(limit)})
	})
}

// identifierOptions copies the optional identifier_type / identifier_resolution fields.
func identifierOptions(a Args, body map[string]any) error {
	if a.Has("identifier_type") {
		if err := validateOption("identifier_type", a.Str("identifier_type"), identifierTypes...); err != nil {
			return err
		}
		body["identifier_type"] = a["identifier_type"]
	}
	if a.Has("identifier_resolution") {
		if err := validateOption("identifier_resolution", a.Str("identifier_resolution"), "auto"); err != nil {
			return err
		}
		body["identifier_resolution"] = a["identifier_resolution"]
	}
	return nil
}

// fileMetadata copies filename, mimetype and file_size, which are sent together.
func fileMetadata(a Args, body map[string]any, required bool) error {
	if !required && !a.Has("filename") && !a.Has("mimetype") && !a.Has("file_size") {
		return nil
	}
	for _, field := range []string{"filename", "mimetype"} {
		if err := validateNonEmpty(field, a[field], 1, 255); err != nil {
			return err
		}
		body[field] = a[field]
	}
	size := a.Num("file_size", math.NaN())
	if math.IsNaN(size) || size < 1 || size > maxAudienceFileSize || size != math.Trunc(size) {
		return UserError("file_size must be an integer between 1 and 500000000.")
	}
	body["file_size"] = int64(size)
	return nil
}

func expectedRevision(a Args, body map[string]any, required bool) error {
	if !a.Has("expected_revision") {
		if required {
			return UserError("expected_revision is required (read membership_revision from get_audience).")
		}
		return nil
	}
	rev := a.Num("expected_revision", 0)
	if math.IsNaN(rev) || rev < 0 || rev != math.Trunc(rev) {
		return UserError("expected_revision must be a non-negative integer.")
	}
	body["expected_revision"] = int64(rev)
	return nil
}

// mutationKey returns the supplied Idempotency-Key, or a random one: the API
// requires it. generated reports a random key, which the tool echoes back as
// idempotency_key so the caller can retry safely.
func mutationKey(a Args) (key string, generated bool, err error) {
	key, err = validateIdempotencyKey(a["idempotency_key"])
	if err != nil || key != "" {
		return key, false, err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", false, err
	}
	return "mcp-" + hex.EncodeToString(raw), true, nil
}

// apiCallKeyed is apiCall that adds a generated idempotency key to the result.
func (s *Server) apiCallKeyed(ctx context.Context, key string, generated bool, fn func(API) (map[string]any, error)) (string, error) {
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		out, err := fn(c)
		if err == nil && generated {
			if out == nil {
				out = map[string]any{}
			}
			out["idempotency_key"] = key
		}
		return out, err
	})
}

func inlineIdentifiers(a Args) ([]any, error) {
	list, err := coerceList(a["identifiers"], "identifiers")
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, UserError("identifiers must not be empty.")
	}
	defaultType := a.Str("identifier_type")
	out := make([]any, 0, len(list))
	for _, item := range list {
		var idType, id any
		switch v := item.(type) {
		case string:
			idType, id = defaultType, v
		case map[string]any:
			idType, id = v["identifier_type"], v["identifier"]
		default:
			return nil, UserError("Each identifier must be a string or {identifier_type, identifier}.")
		}
		t, _ := idType.(string)
		if t == "" {
			return nil, UserError("Each identifier needs an identifier_type (or pass a top-level identifier_type for plain strings).")
		}
		if err := validateOption("identifier_type", t, identifierTypes...); err != nil {
			return nil, err
		}
		if v, isStr := id.(string); !isStr || strings.TrimSpace(v) == "" {
			return nil, UserError("Each identifier must be a non-empty string.")
		}
		out = append(out, map[string]any{"identifier_type": t, "identifier": id})
	}
	return out, nil
}

// membershipBody builds the add/remove body: exactly one of file_id or identifiers.
func membershipBody(a Args) (map[string]any, error) {
	if a.Has("file_id") == a.Has("identifiers") {
		return nil, UserError("Provide exactly one of file_id or identifiers.")
	}
	body := map[string]any{}
	if a.Has("file_id") {
		if err := requireID(a, "file_id"); err != nil {
			return nil, err
		}
		body["file_id"] = a["file_id"]
		if err := identifierOptions(a, body); err != nil {
			return nil, err
		}
	} else {
		ids, err := inlineIdentifiers(a)
		if err != nil {
			return nil, err
		}
		body["identifiers"] = ids
	}
	if err := expectedRevision(a, body, false); err != nil {
		return nil, err
	}
	return body, nil
}

func createAudienceBody(a Args) (map[string]any, error) {
	if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
		return nil, err
	}
	body := map[string]any{"name": a["name"]}
	if a.Truthy("description") {
		body["description"] = a["description"]
	}
	if !a.Has("file_id") {
		for _, field := range []string{"filename", "mimetype", "file_size", "identifier_resolution"} {
			if a.Has(field) {
				return nil, errorf("%s requires file_id (omit it to create an empty audience).", field)
			}
		}
		return body, nil
	}
	if err := requireID(a, "file_id"); err != nil {
		return nil, err
	}
	body["file_id"] = a["file_id"]
	if err := fileMetadata(a, body, true); err != nil {
		return nil, err
	}
	if err := identifierOptions(a, body); err != nil {
		return nil, err
	}
	return body, nil
}

func replaceBody(a Args) (map[string]any, error) {
	if err := requireID(a, "file_id"); err != nil {
		return nil, err
	}
	body := map[string]any{"file_id": a["file_id"]}
	if err := expectedRevision(a, body, true); err != nil {
		return nil, err
	}
	if err := fileMetadata(a, body, false); err != nil {
		return nil, err
	}
	if err := identifierOptions(a, body); err != nil {
		return nil, err
	}
	return body, nil
}

func mergeBody(a Args) (map[string]any, error) {
	if err := validateNonEmpty("name", a["name"], 3, 1000); err != nil {
		return nil, err
	}
	ids, err := coerceStringList(a["custom_audience_ids"], "custom_audience_ids")
	if err != nil {
		return nil, err
	}
	if len(ids) < 2 || len(ids) > 64 {
		return nil, UserError("custom_audience_ids must contain 2-64 audience ids.")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return nil, UserError("custom_audience_ids must be distinct.")
		}
		seen[id] = true
	}
	return map[string]any{"name": a["name"], "custom_audience_ids": ids}, nil
}

func operationListParams(a Args) (map[string]any, error) {
	params := map[string]any{}
	if a.Has("limit") {
		limit := a.Num("limit", 0)
		if err := validateIntRange("limit", limit, 1, 100); err != nil {
			return nil, err
		}
		params["limit"] = formatNumber(limit)
	}
	if a.Has("cursor") {
		if err := validateNonEmpty("cursor", a["cursor"], 1, 1000); err != nil {
			return nil, err
		}
		params["cursor"] = a["cursor"]
	}
	return params, nil
}

// uploadAudienceFile uploads a local CSV/TXT through POST /uploads and returns what create needs.
func (s *Server) uploadAudienceFile(ctx context.Context, a Args) (string, error) {
	if !a.Truthy("file_path") {
		return "", UserError("file_path is required for action='upload_file'.")
	}
	if err := s.checkLocalUpload(ctx); err != nil {
		return "", err
	}
	path := a.Str("file_path")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", UserError("file_path must point to an existing file.")
	}
	var mimetype string
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		mimetype = "text/csv"
	case ".txt":
		mimetype = "text/plain"
	default:
		return "", UserError("file_path must be a .csv or .txt file.")
	}
	if info.Size() < 1 || info.Size() > maxAudienceFileSize {
		return "", UserError("Audience file must be 1-500000000 bytes.")
	}
	c, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	out, err := c.UploadFile(ctx, "/uploads", path, map[string]string{"purpose": "custom_audience"})
	if err != nil {
		return "", err
	}
	out["filename"], out["mimetype"], out["file_size"] = filepath.Base(path), mimetype, info.Size()
	return ok(out), nil
}

func manageAudience(ctx context.Context, s *Server, a Args) (string, error) {
	action := a.StrOr("action", "undefined")
	if s.Config.Readonly && action != "list_operations" && action != "get_operation" {
		return "", UserError("OPENAI_ADS_MCP_READONLY=1 permits only list_operations and get_operation for manage_audience.")
	}
	if err := validateOption("action", action, "upload_file", "create", "add", "remove", "replace", "merge", "archive",
		"list_operations", "get_operation", "cancel_operation", "resume_operation"); err != nil {
		return "", err
	}
	switch action {
	case "upload_file":
		return s.uploadAudienceFile(ctx, a)
	case "create", "merge":
	default:
		if err := requireID(a, "audience_id"); err != nil {
			return "", err
		}
	}
	var (
		path, key string
		body      map[string]any
		params    map[string]any
		get       bool
		generated bool
		err       error
	)
	base := "/custom_audiences/" + pathID(a, "audience_id")
	switch action {
	case "create":
		path = "/custom_audiences"
		body, err = createAudienceBody(a)
	case "archive":
		path = base + "/archive"
	case "add", "remove":
		path = base + "/" + action
		if body, err = membershipBody(a); err == nil {
			key, generated, err = mutationKey(a)
		}
	case "replace":
		path = base + "/replace"
		if body, err = replaceBody(a); err == nil {
			key, generated, err = mutationKey(a)
		}
	case "merge":
		path = "/custom_audiences/merge"
		if body, err = mergeBody(a); err == nil {
			key, generated, err = mutationKey(a)
		}
	case "list_operations":
		path, get = base+"/operations", true
		params, err = operationListParams(a)
	default: // get_operation, cancel_operation, resume_operation
		if err = validateNonEmpty("operation_id", a["operation_id"], 1, 128); err == nil {
			path = base + "/operations/" + pathID(a, "operation_id")
			switch action {
			case "get_operation":
				get = true
			case "cancel_operation":
				path += "/cancel"
			default:
				path += "/resume"
			}
		}
	}
	if err != nil {
		return "", err
	}
	return s.apiCallKeyed(ctx, key, generated, func(c API) (map[string]any, error) {
		if get {
			return c.Get(ctx, path, params)
		}
		return c.Post(ctx, path, body, key)
	})
}
