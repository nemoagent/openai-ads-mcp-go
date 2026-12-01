package httpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"openai-ads-mcp-go/internal/ads"
)

func newTestServer(t *testing.T, cfg ads.Config, opts Options) *httptest.Server {
	t.Helper()
	if opts.Path == "" {
		opts.Path = "/mcp"
	}
	if opts.HealthPath == "" {
		opts.HealthPath = "/healthz"
	}
	if opts.BodyMaxBytes == 0 {
		opts.BodyMaxBytes = 1024
	}
	h, err := New(cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

func do(t *testing.T, method, url, body string, headers map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(b))
}

func TestNew_WritesRequireToken(t *testing.T) {
	if _, err := New(ads.Config{}, Options{AllowWrites: true}); err == nil {
		t.Fatal("expected error")
	}
}

func TestHTTPErrors(t *testing.T) {
	ts := newTestServer(t, ads.Config{}, Options{Token: "secret", AllowedOrigins: []string{"https://ok.example"}})
	auth := map[string]string{"Authorization": "Bearer secret"}
	tests := []struct {
		name    string
		method  string
		path    string
		body    string
		headers map[string]string
		status  int
		want    string
	}{
		{"health", "GET", "/healthz", "", nil, 200, `{"disabled":false,"hosted_public":false,"name":"openai-ads-mcp","ok":true,"readonly":true,"transport":"streamable-http"}`},
		{"ready", "GET", "/ready", "", nil, 200, `"ok":true`},
		{"options", "OPTIONS", "/anything", "", nil, 204, ""},
		{"not found", "GET", "/nope", "", nil, 404, `{"error":"not_found"}`},
		{"method", "PUT", "/mcp", "", auth, 405, `{"error":"method_not_allowed"}`},
		{"unauthorized", "POST", "/mcp", "{}", nil, 401, `{"error":"unauthorized"}`},
		{"wrong token", "POST", "/mcp", "{}", map[string]string{"Authorization": "Bearer nope"}, 401, `{"error":"unauthorized"}`},
		{"origin", "POST", "/mcp", "{}", map[string]string{"Authorization": "Bearer secret", "Origin": "https://evil.example"}, 403, `{"error":"forbidden_origin"}`},
		{"too large", "POST", "/mcp", strings.Repeat("x", 2000), auth, 413, `{"error":"request_too_large","max_bytes":1024}`},
		{"invalid json", "POST", "/mcp", "nope", auth, 400, `{"error":"invalid_json"}`},
		{"base url", "POST", "/mcp", "{}", map[string]string{"Authorization": "Bearer secret", "X-OpenAI-Ads-API-Base-Url": "https://x.example"}, 400, `{"error":"openai_ads_api_base_url_not_allowed"}`},
		{"long key", "POST", "/mcp", "{}", map[string]string{"Authorization": "Bearer secret", "X-OpenAI-Ads-API-Key": strings.Repeat("k", 401)}, 400, `{"error":"invalid_openai_ads_credentials"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := do(t, tt.method, ts.URL+tt.path, tt.body, tt.headers)
			if status != tt.status || !strings.Contains(body, tt.want) {
				t.Fatalf("got %d %q, want %d %q", status, body, tt.status, tt.want)
			}
		})
	}
}

func TestHealthReadonlyFlag(t *testing.T) {
	ts := newTestServer(t, ads.Config{}, Options{Token: "t", AllowWrites: true})
	_, body := do(t, "GET", ts.URL+"/healthz", "", nil)
	if !strings.Contains(body, `"readonly":false`) {
		t.Fatalf("body = %s", body)
	}
}

type headerTransport map[string]string

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for k, v := range h {
		r.Header.Set(k, v)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func connect(t *testing.T, url string, headers map[string]string) *mcp.ClientSession {
	t.Helper()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint:   url + "/mcp",
		HTTPClient: &http.Client{Transport: headerTransport(headers)},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func callAccount(t *testing.T, cs *mcp.ClientSession) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_account"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res.Content)
	return string(b)
}

func TestMCPToolsAndPerRequestCredentials(t *testing.T) {
	ts := newTestServer(t, ads.Config{AllowBaseOverride: true}, Options{Token: "secret"})

	tools, err := connect(t, ts.URL, map[string]string{"Authorization": "Bearer secret", "X-OpenAI-Ads-API-Key": "k"}).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	if !slices.Contains(names, "get_account") {
		t.Fatalf("tools = %v", names)
	}
	if slices.Contains(names, "create_campaign") {
		t.Fatal("write tool listed in read-only HTTP mode")
	}

	// A key from the header reaches the tool (the unreachable upstream gives a
	// network error); without it the client is not initialised.
	withKey := connect(t, ts.URL, map[string]string{"Authorization": "Bearer secret", "X-OpenAI-Ads-API-Key": "k", "X-OpenAI-Ads-API-Base-Url": "https://127.0.0.1:1"})
	if got := callAccount(t, withKey); !strings.Contains(got, "Network error") {
		t.Fatalf("with key: %s", got)
	}
	noKey := connect(t, ts.URL, map[string]string{"Authorization": "Bearer secret"})
	if got := callAccount(t, noKey); !strings.Contains(got, "OPENAI_ADS_API_KEY is required") {
		t.Fatalf("without key: %s", got)
	}
}
