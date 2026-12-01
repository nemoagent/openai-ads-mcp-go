package ads

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildURL(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		params map[string]any
		want   string
	}{
		{"no params", "/campaigns", nil, "https://x/v1/campaigns"},
		{"slashes", "campaigns/", nil, "https://x/v1/campaigns/"},
		{"repeated", "/insights", map[string]any{"fields": []string{"a", "b c"}}, "https://x/v1/insights?fields=a&fields=b+c"},
		{"any list skips nil", "/i", map[string]any{"k": []any{"a", nil, 2.0}}, "https://x/v1/i?k=a&k=2"},
		{"scalars and nil", "/i", map[string]any{"limit": "20", "n": 1.5, "skip": nil}, "https://x/v1/i?limit=20&n=1.5"},
		{"json value escaped", "/i", map[string]any{"f": []string{`{"a":1}`}}, "https://x/v1/i?f=%7B%22a%22%3A1%7D"},
	}
	for _, tc := range tests {
		if got := buildURL("https://x/v1", tc.path, tc.params); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestToAPIError(t *testing.T) {
	resp := func(code int, hdr ...string) *http.Response {
		r := &http.Response{StatusCode: code, Header: http.Header{}}
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		return r
	}
	tests := []struct {
		name   string
		resp   *http.Response
		body   string
		redact bool
		want   string
	}{
		{"401", resp(401), "", false, "Invalid or expired OPENAI_ADS_API_KEY."},
		{"403", resp(403), "", false, friendlyErrors[403]},
		{"404", resp(404), `{"detail":"x"}`, false, "Resource not found. Check the id and try again."},
		{"429", resp(429), "", false, friendlyErrors[429]},
		{"500 with request id", resp(500, "X-Request-Id", "req_9"), "oops", false, "OpenAI Ads API is temporarily unavailable. Please try again shortly. Request ID: req_9"},
		{"503", resp(503), "", false, "OpenAI Ads API is temporarily unavailable. Please try again shortly."},
		{"detail", resp(400), `{"detail":"bad thing","message":"m"}`, false, "API error (400): bad thing"},
		{"message", resp(422), `{"message":"nope"}`, false, "API error (422): nope"},
		{"json no detail", resp(400), `{"a":1}`, false, `API error (400): {"a":1}`},
		{"plain text", resp(400), "plain", false, "API error (400): plain"},
		{"empty", resp(400), "", false, "API error (400): HTTP 400"},
		{"redacted", resp(400), `{"detail":"user@example.com"}`, true, "API error (400): HTTP 400"},
	}
	for _, tc := range tests {
		got := toAPIError(tc.resp, []byte(tc.body), tc.redact)
		if got.Detail != tc.want || got.StatusCode != tc.resp.StatusCode || got.Error() != tc.want {
			t.Errorf("%s: got %d %q, want %q", tc.name, got.StatusCode, got.Detail, tc.want)
		}
	}
}

func testClient(srv *httptest.Server, maxBody int64) *Client {
	return &Client{apiKey: "secret", baseURL: srv.URL + "/v1", http: srv.Client(), maxBody: maxBody}
}

func TestClientRequestHeaders(t *testing.T) {
	var got *http.Request
	var body string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		_, _ = w.Write([]byte(`{"id":"camp_1"}`))
	}))
	defer srv.Close()
	c := testClient(srv, 0)

	out, err := c.Post(t.Context(), "/campaigns", map[string]any{"name": "n"}, "idem-1")
	if err != nil || out["id"] != "camp_1" {
		t.Fatalf("post: %v %v", out, err)
	}
	h := got.Header
	if got.Method != "POST" || got.URL.Path != "/v1/campaigns" || body != `{"name":"n"}` {
		t.Errorf("request = %s %s %s", got.Method, got.URL.Path, body)
	}
	for k, want := range map[string]string{
		"Authorization": "Bearer secret", "Idempotency-Key": "idem-1", "User-Agent": userAgent,
		"Content-Type": "application/json", "Accept": "application/json",
	} {
		if h.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, h.Get(k), want)
		}
	}

	if _, err := c.Get(t.Context(), "/campaigns", map[string]any{"limit": "5", "ids": []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	if got.Method != "GET" || got.Header.Get("Idempotency-Key") != "" || got.Header.Get("Content-Type") != "" {
		t.Errorf("GET headers: %v", got.Header)
	}
	if q := got.URL.Query(); q.Get("limit") != "5" || strings.Join(q["ids"], ",") != "a,b" {
		t.Errorf("query = %v", q)
	}
}

func TestClientErrorMapping(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
		code   int
	}{
		{"404", 404, `{"detail":"no"}`, "Resource not found. Check the id and try again.", 404},
		{"400 detail", 400, `{"detail":"bad"}`, "API error (400): bad", 400},
		{"502", 502, "", "OpenAI Ads API is temporarily unavailable. Please try again shortly.", 502},
		{"bad json", 200, "<html>", "Network error contacting OpenAI Ads API: SyntaxError", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			_, err := testClient(srv, 0).Get(t.Context(), "/x", nil)
			apiErr, ok := err.(*APIError)
			if !ok || apiErr.Detail != tc.want || apiErr.StatusCode != tc.code {
				t.Fatalf("err = %#v, want %d %q", err, tc.code, tc.want)
			}
		})
	}
}

func TestClientEmptyBodyAndRedirects(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/redirect" {
			http.Redirect(w, r, "/v1/other", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := testClient(srv, 0)
	c.http = &http.Client{Transport: srv.Client().Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if out, err := c.Post(t.Context(), "/activate", nil, ""); err != nil || len(out) != 0 {
		t.Errorf("empty body: %v %v", out, err)
	}
	if _, err := c.Get(t.Context(), "/redirect", nil); err == nil || err.(*APIError).StatusCode != 302 {
		t.Errorf("redirect must surface as an error, got %v", err)
	}
}

func TestClientResponseSizeLimit(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"pad":"` + strings.Repeat("x", 100) + `"}`))
	}))
	defer srv.Close()
	_, err := testClient(srv, 50).Get(t.Context(), "/x", nil)
	if err == nil || err.Error() != "Network error contacting OpenAI Ads API: ResponseTooLarge" {
		t.Fatalf("err = %v", err)
	}
	if out, err := testClient(srv, 200).Get(t.Context(), "/x", nil); err != nil || out["pad"] == nil {
		t.Fatalf("under the limit: %v %v", out, err)
	}
}

func TestClientNetworkError(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	c := testClient(srv, 0)
	srv.Close()
	_, err := c.Get(t.Context(), "/x", nil)
	if apiErr, ok := err.(*APIError); !ok || apiErr.StatusCode != 0 || !strings.HasPrefix(apiErr.Detail, "Network error contacting OpenAI Ads API: ") {
		t.Fatalf("err = %#v", err)
	}
}

// rewriteTransport sends every request to the test server regardless of host.
type rewriteTransport struct {
	rt   http.RoundTripper
	host string
}

func (r rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Host = r.host
	return r.rt.RoundTrip(req)
}

func TestPostConversions(t *testing.T) {
	var gotURL *url.URL
	var gotHost, body string
	status := 200
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL, gotHost = r.URL, r.Host
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"detail":"user@example.com is invalid"}`))
	}))
	defer srv.Close()
	srvURL, _ := url.Parse(srv.URL)
	c := &Client{apiKey: "k", baseURL: APIBaseURL, maxBody: 0,
		http: &http.Client{Transport: rewriteTransport{srv.Client().Transport, srvURL.Host}}}

	status = 200
	if _, err := c.PostConversions(t.Context(), "px 1", map[string]any{"validate_only": true, "events": []any{map[string]any{"id": "e"}}}); err != nil {
		t.Fatal(err)
	}
	if gotURL.Path != "/v1/events" || gotURL.Query().Get("pid") != "px 1" || body != `{"events":[{"id":"e"}],"validate_only":true}` {
		t.Errorf("request = %s %s", gotURL, body)
	}
	if !strings.HasPrefix(gotHost, "bzr.openai.com") {
		t.Errorf("host = %s, want conversions host", gotHost)
	}

	status = 400
	_, err := c.PostConversions(t.Context(), "px_1", map[string]any{"validate_only": false, "events": nil})
	if err == nil || err.Error() != "API error (400): HTTP 400" {
		t.Fatalf("conversion error details must be redacted, got %v", err)
	}
}

func TestNewClientValidation(t *testing.T) {
	tests := []struct{ key, base, want string }{
		{"", "", "OPENAI_ADS_API_KEY is required."},
		{"k", "http://x/v1", "OPENAI_ADS_API_BASE_URL must use https."},
		{"k", "https://u:p@x/v1", "OPENAI_ADS_API_BASE_URL must not include credentials."},
		{"k", "https://x/v1?a=1", "OPENAI_ADS_API_BASE_URL must not include query or fragment."},
	}
	for _, tc := range tests {
		if _, err := NewClient(tc.key, tc.base, Config{}); err == nil || err.Error() != tc.want {
			t.Errorf("NewClient(%q,%q) err = %v, want %q", tc.key, tc.base, err, tc.want)
		}
	}
	c, err := NewClient("k", "https://x/v1/", Config{})
	if err != nil || c.baseURL != "https://x/v1" {
		t.Errorf("trailing slash: %v %v", c, err)
	}
}

func TestClientPatchDeleteUpload(t *testing.T) {
	var method, path, ctype, body string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		method, path, ctype, body = r.Method, r.URL.Path, r.Header.Get("Content-Type"), string(raw)
		_, _ = w.Write([]byte(`{"id":"x"}`))
	}))
	defer srv.Close()
	c := testClient(srv, 0)

	if _, err := c.Patch(t.Context(), "/ads/a1", map[string]any{"name": "n"}); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPatch || path != "/v1/ads/a1" || body != `{"name":"n"}` || ctype != "application/json" {
		t.Errorf("patch: %s %s %s %s", method, path, ctype, body)
	}
	if _, err := c.Delete(t.Context(), "/ads/a1"); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodDelete || path != "/v1/ads/a1" || body != "" {
		t.Errorf("delete: %s %s %q", method, path, body)
	}

	file := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(file, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UploadFile(t.Context(), "/upload", file, map[string]string{"b": "2", "a": "1"}); err != nil {
		t.Fatal(err)
	}
	ia, ib, ifile := strings.Index(body, `name="a"`), strings.Index(body, `name="b"`), strings.Index(body, `name="file"`)
	if !(ia >= 0 && ia < ib && ib < ifile) {
		t.Errorf("fields must precede the file in sorted order: %s", body)
	}
}
