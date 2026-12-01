package ads

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// call is one recorded upstream request.
type call struct {
	Method, Path string
	Params, Body map[string]any
	Key          string
	File         string
	Fields       map[string]string
}

// fakeAPI records calls and replays canned responses (map[string]any or error)
// in order; once exhausted it returns {"id":"ok"}.
type fakeAPI struct {
	calls     []call
	responses []any
}

func (f *fakeAPI) next(c call) (map[string]any, error) {
	f.calls = append(f.calls, c)
	if len(f.responses) == 0 {
		return map[string]any{"id": "ok"}, nil
	}
	r := f.responses[0]
	f.responses = f.responses[1:]
	if err, isErr := r.(error); isErr {
		return nil, err
	}
	return r.(map[string]any), nil
}

func (f *fakeAPI) Get(_ context.Context, path string, params map[string]any) (map[string]any, error) {
	return f.next(call{Method: "get", Path: path, Params: params})
}

func (f *fakeAPI) Post(_ context.Context, path string, body map[string]any, key string) (map[string]any, error) {
	return f.next(call{Method: "post", Path: path, Body: body, Key: key})
}

func (f *fakeAPI) Patch(_ context.Context, path string, body map[string]any) (map[string]any, error) {
	return f.next(call{Method: "PATCH", Path: path, Body: body})
}

func (f *fakeAPI) Delete(_ context.Context, path string) (map[string]any, error) {
	return f.next(call{Method: "DELETE", Path: path})
}

func (f *fakeAPI) UploadFile(_ context.Context, path, file string, fields map[string]string) (map[string]any, error) {
	return f.next(call{Method: "upload", Path: path, File: file, Fields: fields})
}

func (f *fakeAPI) PostConversions(_ context.Context, pixelID string, body map[string]any) (map[string]any, error) {
	return f.next(call{Method: "conversions", Path: "/events", Params: map[string]any{"pid": pixelID}, Body: body})
}

func (f *fakeAPI) last(t *testing.T) call {
	t.Helper()
	if len(f.calls) == 0 {
		t.Fatal("no upstream calls recorded")
	}
	return f.calls[len(f.calls)-1]
}

func newTestServer(cfg Config, responses ...any) (*Server, *fakeAPI) {
	if cfg.BudgetCeilingUSD == 0 {
		cfg.BudgetCeilingUSD = 100
	}
	f := &fakeAPI{responses: responses}
	s := NewServer(cfg)
	s.NewClient = func(string, string) (API, error) { return f, nil }
	return s, f
}

func toolByName(t *testing.T, name string) Tool {
	t.Helper()
	for _, tool := range AllTools() {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("unknown tool %s", name)
	return Tool{}
}

// run invokes a tool through the real MCP wrapper and returns the decoded
// JSON payload plus the isError flag.
func run(t *testing.T, s *Server, name string, args map[string]any) (map[string]any, bool) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: name, Arguments: raw}}
	res, err := s.wrap(toolByName(t, name))(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out); err != nil {
		t.Fatalf("tool output is not JSON: %v", err)
	}
	return out, res.IsError
}

// wantError asserts the tool failed with the given message.
func wantError(t *testing.T, s *Server, name string, args map[string]any, message string) {
	t.Helper()
	out, isErr := run(t, s, name, args)
	if !isErr || out["error"] != true || out["message"] != message {
		t.Fatalf("%s(%v): got isError=%v %v, want message %q", name, args, isErr, out, message)
	}
}

func sub(t *testing.T, m map[string]any, keys ...string) any {
	t.Helper()
	var cur any = m
	for _, k := range keys {
		mm, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("path %v: %v is not an object", keys, cur)
		}
		cur = mm[k]
	}
	return cur
}

func mustJSON(t *testing.T, s string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		t.Fatalf("not JSON: %v: %.200s", err, s)
	}
	return out
}

func mustMarshal(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
