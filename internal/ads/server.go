package ads

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const instructions = "Typed MCP tools for OpenAI's Advertiser API. Use get_account first to " +
	"confirm the API key works, then read insights before changing spend. " +
	"The safest workflow is: check the account, inspect campaigns and " +
	"insights, build new campaigns paused, review the created campaign, ad " +
	"group, and ads, then activate each layer explicitly when the user asks.\n\n" +
	"Safety model:\n" +
	"  1. Create tools default to paused. build_campaign creates every object paused.\n" +
	"  2. Budget-setting tools enforce OPENAI_ADS_BUDGET_CEILING_USD, default 100 USD, unless confirm_budget=True.\n" +
	"  3. Set OPENAI_ADS_MCP_READONLY=1 for first connection. In readonly mode write actions are hidden, while conversion read actions remain available.\n" +
	"  4. Conversion event ingestion never logs user data. Validate batches before sending them."

// toolSchemas holds names, descriptions and input schemas of every tool,
// one JSON file per tool group.
//
//go:embed schemas/*.json
var toolSchemas embed.FS

type schemaEntry struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// Handler runs a tool. A returned error becomes {"error":true,...} with isError.
type Handler func(ctx context.Context, s *Server, a Args) (string, error)

// Tool describes the safety properties of one tool.
type Tool struct {
	Name            string
	Writes          bool
	Destructive     bool
	ClosedWorld     bool
	ReadonlyActions []string
	Handler         Handler
}

// Request carries per-request credentials from HTTP headers.
type Request struct {
	APIKey  string
	BaseURL string
	HTTP    bool
}

type requestKey struct{}

func WithRequest(ctx context.Context, r Request) context.Context {
	return context.WithValue(ctx, requestKey{}, r)
}

func requestFrom(ctx context.Context) (Request, bool) {
	r, ok := ctx.Value(requestKey{}).(Request)
	return r, ok
}

// Server binds the tool set to a configuration.
type Server struct {
	Config Config
	// NewClient builds the upstream client; tests override it.
	NewClient func(apiKey, baseURL string) (API, error)
}

func NewServer(cfg Config) *Server {
	s := &Server{Config: cfg}
	s.NewClient = func(apiKey, baseURL string) (API, error) { return NewClient(apiKey, baseURL, s.Config) }
	return s
}

func (s *Server) client(ctx context.Context) (API, error) {
	r, _ := requestFrom(ctx)
	if r.HTTP && r.BaseURL != "" && !s.Config.AllowBaseOverride {
		return nil, UserError("X-OpenAI-Ads-API-Base-Url is disabled for HTTP requests.")
	}
	apiKey, baseURL := s.Config.APIKey, s.Config.APIBaseURL
	if r.APIKey != "" {
		apiKey = r.APIKey
		if r.BaseURL != "" {
			baseURL = r.BaseURL
		}
	}
	c, err := s.NewClient(apiKey, baseURL)
	if err != nil {
		return nil, errorf("OpenAI Ads MCP client is not initialized. %s", err.Error())
	}
	return c, nil
}

func (s *Server) registered(t Tool) bool {
	return !(t.Writes && s.Config.Readonly && len(t.ReadonlyActions) == 0)
}

func (s *Server) annotations(t Tool) *mcp.ToolAnnotations {
	readonlyVariant := t.Writes && s.Config.Readonly && len(t.ReadonlyActions) > 0
	destructive := t.Destructive && !readonlyVariant
	openWorld := !t.ClosedWorld
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    readonlyVariant || !t.Writes,
		DestructiveHint: &destructive,
		IdempotentHint:  readonlyVariant || !t.Writes,
		OpenWorldHint:   &openWorld,
	}
}

// MCP builds an MCP server with every tool allowed by the configuration.
func (s *Server) MCP() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "OpenAI Ads", Version: Version}, &mcp.ServerOptions{Instructions: instructions})
	schemas := map[string]schemaEntry{}
	files, _ := toolSchemas.ReadDir("schemas")
	for _, f := range files {
		raw, err := toolSchemas.ReadFile("schemas/" + f.Name())
		if err != nil {
			panic(err)
		}
		var entries []schemaEntry
		if err := json.Unmarshal(raw, &entries); err != nil {
			panic(f.Name() + ": " + err.Error())
		}
		for _, e := range entries {
			schemas[e.Name] = e
		}
	}
	for _, t := range AllTools() {
		if !s.registered(t) {
			continue
		}
		schema, ok := schemas[t.Name]
		if !ok {
			panic("missing schema for tool " + t.Name)
		}
		server.AddTool(&mcp.Tool{
			Name:        t.Name,
			Description: schema.Description,
			InputSchema: schema.InputSchema,
			Annotations: s.annotations(t),
		}, s.wrap(t))
	}
	addResources(server)
	server.AddReceivingMiddleware(toolOrder(AllTools()))
	return server
}

// toolOrder restores the upstream registration order in tools/list; the SDK
// sorts tools by name.
func toolOrder(tools []Tool) mcp.Middleware {
	rank := map[string]int{}
	for i, t := range tools {
		rank[t.Name] = i
	}
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			if lr, ok := res.(*mcp.ListToolsResult); ok && err == nil {
				sort.SliceStable(lr.Tools, func(i, j int) bool { return rank[lr.Tools[i].Name] < rank[lr.Tools[j].Name] })
			}
			return res, err
		}
	}
}

func (s *Server) wrap(t Tool) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := Args{}
		if len(req.Params.Arguments) > 0 {
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return textResult(badRequest("Tool arguments must be a JSON object."), true), nil
			}
		}
		text, err := s.call(ctx, t, args)
		if err != nil {
			return textResult(ErrorText(err), true), nil
		}
		return textResult(text, isErrorText(text)), nil
	}
}

func (s *Server) call(ctx context.Context, t Tool, args Args) (text string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("Tool call failed: %v", p)
		}
	}()
	return t.Handler(ctx, s, args)
}

func textResult(text string, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: isError}
}

func isErrorText(text string) bool {
	var parsed struct {
		Error any `json:"error"`
	}
	return json.Unmarshal([]byte(text), &parsed) == nil && parsed.Error == true
}

// AllTools lists every tool in the upstream order.
func AllTools() []Tool {
	var out []Tool
	for _, group := range [][]Tool{accountTools, campaignTools, adGroupTools, adTools, insightTools, audienceTools, conversionTools, feedTools, leadTools, partnerTools, helperTools} {
		out = append(out, group...)
	}
	return out
}

// apiCall wraps a client call and returns its JSON result.
func (s *Server) apiCall(ctx context.Context, fn func(API) (map[string]any, error)) (string, error) {
	c, err := s.client(ctx)
	if err != nil {
		return "", err
	}
	out, err := fn(c)
	if err != nil {
		return "", err
	}
	return ok(out), nil
}
