package ads

import (
	"context"
	"regexp"
)

var partnerTools = []Tool{
	{Name: "get_partner_data_upload", Handler: getPartnerDataUpload},
	{Name: "create_partner_data_upload", Writes: true, Handler: createPartnerDataUpload},
}

var (
	partnerUploadIDRE = regexp.MustCompile(`^pdu_[0-9a-f]{32}$`)
	partnerFileNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.parquet$`)
	sha256HexRE       = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

const partnerMaxFileBytes = 107374182400

func getPartnerDataUpload(ctx context.Context, s *Server, a Args) (string, error) {
	if id, _ := a["upload_id"].(string); !partnerUploadIDRE.MatchString(id) {
		return "", UserError("upload_id must look like pdu_ followed by 32 lowercase hex characters.")
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) {
		return c.Get(ctx, "/partner_data/uploads/"+pathID(a, "upload_id"), nil)
	})
}

// createPartnerDataUpload registers an upload; the file itself is then sent by the caller to the returned upload_url.
func createPartnerDataUpload(ctx context.Context, s *Server, a Args) (string, error) {
	if err := validateOption("data_type", a.Str("data_type"), "identity_graph"); err != nil {
		return "", err
	}
	if err := validateDate("snapshot_date", a["snapshot_date"]); err != nil {
		return "", err
	}
	if name, _ := a["file_name"].(string); len(name) > 200 || !partnerFileNameRE.MatchString(name) {
		return "", UserError("file_name must be a .parquet file name of up to 200 letters, digits, '.', '_' or '-'.")
	}
	if err := validateInt("file_size_bytes", a["file_size_bytes"], 1, partnerMaxFileBytes); err != nil {
		return "", err
	}
	if hash, _ := a["sha256"].(string); !sha256HexRE.MatchString(hash) {
		return "", UserError("sha256 must be a lowercase 64-character hex hash.")
	}
	body := map[string]any{}
	for _, k := range []string{"data_type", "snapshot_date", "file_name", "file_size_bytes", "sha256"} {
		body[k] = a[k]
	}
	return s.apiCall(ctx, func(c API) (map[string]any, error) { return c.Post(ctx, "/partner_data/uploads", body, "") })
}
