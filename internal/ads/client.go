package ads

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	APIBaseURL         = "https://api.ads.openai.com/v1"
	ConversionsBaseURL = "https://bzr.openai.com/v1"
	Version            = "0.1.7"
	userAgent          = "openai-ads-mcp-go/" + Version
)

var friendlyErrors = map[int]string{
	401: "Invalid or expired OPENAI_ADS_API_KEY.",
	403: "Access denied. Check whether this Ads account is eligible and has permission for this endpoint.",
	404: "Resource not found. Check the id and try again.",
	429: "Rate limited by the OpenAI Ads API. Wait a moment and retry.",
}

// APIError is an upstream failure. StatusCode 0 means a network error.
type APIError struct {
	StatusCode int
	Detail     string
}

func (e *APIError) Error() string { return e.Detail }

// API is the subset of the client used by tools; tests replace it with a fake.
type API interface {
	Get(ctx context.Context, path string, params map[string]any) (map[string]any, error)
	Post(ctx context.Context, path string, body map[string]any, idempotencyKey string) (map[string]any, error)
	Patch(ctx context.Context, path string, body map[string]any) (map[string]any, error)
	Delete(ctx context.Context, path string) (map[string]any, error)
	UploadFile(ctx context.Context, path, filePath string, fields map[string]string) (map[string]any, error)
	PostConversions(ctx context.Context, pixelID string, body map[string]any) (map[string]any, error)
}

type Client struct {
	apiKey  string
	baseURL string
	http    *http.Client
	maxBody int64
}

func NewClient(apiKey, baseURL string, cfg Config) (*Client, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("OPENAI_ADS_API_KEY is required.")
	}
	if baseURL == "" {
		baseURL = APIBaseURL
	}
	base, err := validateBaseURL(baseURL, "OPENAI_ADS_API_BASE_URL")
	if err != nil {
		return nil, err
	}
	return &Client{
		apiKey:  apiKey,
		baseURL: base,
		http: &http.Client{
			Timeout:       cfg.UpstreamTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		maxBody: cfg.UpstreamMaxBytes,
	}, nil
}

func (c *Client) Get(ctx context.Context, path string, params map[string]any) (map[string]any, error) {
	return c.do(ctx, c.baseURL, http.MethodGet, path, params, nil, "", "", false)
}

func (c *Client) Post(ctx context.Context, path string, body map[string]any, idempotencyKey string) (map[string]any, error) {
	if body == nil {
		body = map[string]any{}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return c.do(ctx, c.baseURL, http.MethodPost, path, nil, raw, "application/json", idempotencyKey, false)
}

func (c *Client) Patch(ctx context.Context, path string, body map[string]any) (map[string]any, error) {
	if body == nil {
		body = map[string]any{}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return c.do(ctx, c.baseURL, http.MethodPatch, path, nil, raw, "application/json", "", false)
}

func (c *Client) Delete(ctx context.Context, path string) (map[string]any, error) {
	return c.do(ctx, c.baseURL, http.MethodDelete, path, nil, nil, "", "", false)
}

// UploadFile posts a multipart form; fields are written before the file part.
func (c *Client) UploadFile(ctx context.Context, path, filePath string, fields map[string]string) (map[string]any, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := w.WriteField(k, fields[k]); err != nil {
			return nil, err
		}
	}
	part, err := w.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return c.do(ctx, c.baseURL, http.MethodPost, path, nil, buf.Bytes(), w.FormDataContentType(), "", false)
}

func (c *Client) PostConversions(ctx context.Context, pixelID string, body map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return c.do(ctx, ConversionsBaseURL, http.MethodPost, "/events", map[string]any{"pid": pixelID}, raw, "application/json", "", true)
}

func (c *Client) do(ctx context.Context, base, method, path string, params map[string]any, body []byte, contentType, idemKey string, redact bool) (map[string]any, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, buildURL(base, path, params), reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("User-Agent", userAgent)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &APIError{0, "Network error contacting OpenAI Ads API: " + errorName(err)}
	}
	defer resp.Body.Close()
	text, err := c.readLimited(resp.Body)
	if err != nil {
		return nil, &APIError{0, "Network error contacting OpenAI Ads API: " + errorName(err)}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, toAPIError(resp, text, redact)
	}
	if len(text) == 0 {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := json.Unmarshal(text, &out); err != nil {
		return nil, &APIError{0, "Network error contacting OpenAI Ads API: SyntaxError"}
	}
	return out, nil
}

func (c *Client) readLimited(r io.Reader) ([]byte, error) {
	if c.maxBody <= 0 {
		return io.ReadAll(r)
	}
	data, err := io.ReadAll(io.LimitReader(r, c.maxBody+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > c.maxBody {
		return nil, errors.New("ResponseTooLarge")
	}
	return data, nil
}

func toAPIError(resp *http.Response, text []byte, redact bool) *APIError {
	if msg, ok := friendlyErrors[resp.StatusCode]; ok {
		return &APIError{resp.StatusCode, msg}
	}
	if resp.StatusCode >= 500 {
		msg := "OpenAI Ads API is temporarily unavailable. Please try again shortly."
		if id := resp.Header.Get("x-request-id"); id != "" {
			msg += " Request ID: " + id
		}
		return &APIError{resp.StatusCode, msg}
	}
	detail := fmt.Sprintf("HTTP %d", resp.StatusCode)
	if !redact {
		var parsed map[string]any
		if json.Unmarshal(text, &parsed) == nil {
			switch {
			case parsed["detail"] != nil:
				detail = fmt.Sprint(parsed["detail"])
			case parsed["message"] != nil:
				detail = fmt.Sprint(parsed["message"])
			default:
				detail = string(text)
			}
		} else if len(text) > 0 {
			detail = string(text)
		}
	}
	return &APIError{resp.StatusCode, fmt.Sprintf("API error (%d): %s", resp.StatusCode, detail)}
}

func errorName(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Timeout() {
		return "TimeoutError"
	}
	if errors.Is(err, context.Canceled) {
		return "AbortError"
	}
	if err.Error() == "ResponseTooLarge" {
		return "ResponseTooLarge"
	}
	return "Error"
}

func buildURL(base, path string, params map[string]any) string {
	u := base + "/" + strings.TrimLeft(path, "/")
	q := url.Values{}
	for k, v := range params {
		switch val := v.(type) {
		case nil:
		case []string:
			for _, item := range val {
				q.Add(k, item)
			}
		case []any:
			for _, item := range val {
				if item != nil {
					q.Add(k, stringify(item))
				}
			}
		default:
			q.Set(k, stringify(val))
		}
	}
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func validateBaseURL(raw, env string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%s is not a valid URL.", env)
	}
	switch {
	case u.Scheme != "https":
		return "", fmt.Errorf("%s must use https.", env)
	case u.Hostname() == "":
		return "", fmt.Errorf("%s must include a hostname.", env)
	case u.User != nil:
		return "", fmt.Errorf("%s must not include credentials.", env)
	case u.RawQuery != "" || u.Fragment != "":
		return "", fmt.Errorf("%s must not include query or fragment.", env)
	}
	return strings.TrimRight(raw, "/"), nil
}
