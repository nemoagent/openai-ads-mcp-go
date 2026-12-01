// Package httpserver serves the OpenAI Ads MCP server over streamable HTTP.
package httpserver

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"openai-ads-mcp-go/internal/ads"
)

const (
	maxAPIKeyLen  = 400
	maxBaseURLLen = 300
)

// Options configures the HTTP transport.
type Options struct {
	Addr           string
	Path           string
	HealthPath     string
	Token          string
	AllowWrites    bool
	BodyMaxBytes   int64
	CORSOrigin     string
	AllowedOrigins []string
}

// OptionsFromEnv reads the HTTP transport settings from the environment.
func OptionsFromEnv() Options {
	port := os.Getenv("PORT")
	host := os.Getenv("HOST")
	if host == "" {
		host = "127.0.0.1"
		if port != "" {
			host = "0.0.0.0"
		}
	}
	if port == "" {
		port = os.Getenv("OPENAI_ADS_MCP_HTTP_PORT")
	}
	if n, err := strconv.Atoi(strings.TrimSpace(port)); err != nil || n < 0 || n > 65535 {
		port = "8080"
	}
	var origins []string
	for _, o := range strings.Split(os.Getenv("OPENAI_ADS_MCP_HTTP_ALLOWED_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			origins = append(origins, o)
		}
	}
	return Options{
		Addr:           net.JoinHostPort(host, strings.TrimSpace(port)),
		Path:           envPath("OPENAI_ADS_MCP_HTTP_PATH", "/mcp"),
		HealthPath:     envPath("OPENAI_ADS_MCP_HEALTH_PATH", "/healthz"),
		Token:          strings.TrimSpace(os.Getenv("OPENAI_ADS_MCP_HTTP_TOKEN")),
		AllowWrites:    ads.Truthy(os.Getenv("OPENAI_ADS_MCP_HTTP_ALLOW_WRITES")),
		BodyMaxBytes:   int64(ads.PositiveInt(os.Getenv("OPENAI_ADS_MCP_HTTP_BODY_MAX_BYTES"), 256*1024)),
		CORSOrigin:     strings.TrimSpace(os.Getenv("OPENAI_ADS_MCP_HTTP_CORS_ORIGIN")),
		AllowedOrigins: origins,
	}
}

func envPath(name, def string) string {
	if v, ok := os.LookupEnv(name); ok {
		def = v
	}
	return normalisePath(def)
}

func normalisePath(p string) string {
	return "/" + strings.Trim(strings.TrimSpace(p), "/")
}

// Run listens on the configured address until ctx is cancelled.
func Run(ctx context.Context, cfg ads.Config) error {
	opts := OptionsFromEnv()
	h, err := New(cfg, opts)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		return err
	}
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	if host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	fmt.Fprintf(os.Stderr, "openai-ads-mcp listening on http://%s%s\n", net.JoinHostPort(host, port), opts.Path)

	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// New builds the HTTP handler. Unless opts.AllowWrites is set the server is
// forced read-only. The MCP handler is stateless so every tool call sees the
// credentials of its own HTTP request.
func New(cfg ads.Config, opts Options) (http.Handler, error) {
	if opts.AllowWrites && opts.Token == "" {
		return nil, errors.New("OPENAI_ADS_MCP_HTTP_TOKEN is required when OPENAI_ADS_MCP_HTTP_ALLOW_WRITES=1.")
	}
	if !opts.AllowWrites {
		cfg.Readonly = true
	}
	srv := ads.NewServer(cfg).MCP()
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		MaxRequestBodyBytes: opts.BodyMaxBytes,
	})
	return &server{cfg: cfg, opts: opts, mcp: mcpHandler}, nil
}

type server struct {
	cfg  ads.Config
	opts Options
	mcp  http.Handler
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.setCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == http.MethodGet && (r.URL.Path == s.opts.HealthPath || r.URL.Path == "/health" || r.URL.Path == "/ready") {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"disabled":      false,
			"name":          "openai-ads-mcp",
			"transport":     "streamable-http",
			"readonly":      s.cfg.Readonly,
			"hosted_public": false,
		})
		return
	}
	if r.URL.Path != s.opts.Path {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not_found"})
		return
	}
	if !s.originOK(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden_origin"})
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodPost, http.MethodDelete:
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method_not_allowed"})
		return
	}
	if r.ContentLength > s.opts.BodyMaxBytes {
		s.tooLarge(w)
		return
	}
	creds, status, code := s.auth(r)
	if code != "" {
		writeJSON(w, status, map[string]any{"error": code})
		return
	}
	if r.Method == http.MethodPost {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.opts.BodyMaxBytes))
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			s.tooLarge(w)
			return
		}
		if err != nil || !json.Valid(body) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_json"})
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	s.mcp.ServeHTTP(w, r.WithContext(ads.WithRequest(r.Context(), creds)))
}

func (s *server) tooLarge(w http.ResponseWriter) {
	writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": "request_too_large", "max_bytes": s.opts.BodyMaxBytes})
}

func (s *server) auth(r *http.Request) (creds ads.Request, status int, code string) {
	if s.opts.Token != "" && subtle.ConstantTimeCompare([]byte(bearerToken(r.Header.Get("Authorization"))), []byte(s.opts.Token)) != 1 {
		return creds, http.StatusUnauthorized, "unauthorized"
	}
	creds = ads.Request{
		APIKey:  strings.TrimSpace(r.Header.Get("X-OpenAI-Ads-API-Key")),
		BaseURL: strings.TrimSpace(r.Header.Get("X-OpenAI-Ads-API-Base-Url")),
		HTTP:    true,
	}
	switch {
	case creds.BaseURL != "" && !s.cfg.AllowBaseOverride:
		return creds, http.StatusBadRequest, "openai_ads_api_base_url_not_allowed"
	case len(creds.APIKey) > maxAPIKeyLen || len(creds.BaseURL) > maxBaseURLLen:
		return creds, http.StatusBadRequest, "invalid_openai_ads_credentials"
	}
	return creds, 0, ""
}

func bearerToken(h string) string {
	scheme, token, _ := strings.Cut(strings.TrimSpace(h), " ")
	if !strings.EqualFold(scheme, "bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func (s *server) setCORS(w http.ResponseWriter) {
	origin := s.opts.CORSOrigin
	if origin == "" {
		origin = "*"
	}
	headers := "Authorization,Content-Type,Mcp-Protocol-Version,Mcp-Session-Id,X-OpenAI-Ads-API-Key"
	if s.cfg.AllowBaseOverride {
		headers += ",X-OpenAI-Ads-API-Base-Url"
	}
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", origin)
	h.Set("Access-Control-Allow-Methods", "GET,POST,DELETE,OPTIONS")
	h.Set("Access-Control-Allow-Headers", headers)
	h.Set("Access-Control-Expose-Headers", "Mcp-Session-Id")
}

func (s *server) originOK(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" || origin == s.opts.CORSOrigin {
		return true
	}
	for _, o := range s.opts.AllowedOrigins {
		if o == "*" || o == origin {
			return true
		}
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	reqHost, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		reqHost = r.Host
	}
	return host == strings.ToLower(reqHost) || host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".localhost")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
