# Development

[Русский](../ru/development.md) | [README](../../README.md)

Go 1.25, module `openai-ads-mcp-go`, one dependency: `github.com/modelcontextprotocol/go-sdk` v1.9.0.

```bash
go build ./...
go build -o openai-ads-mcp ./cmd/openai-ads-mcp
go test ./...
go install ./cmd/openai-ads-mcp
```

## Layout

| Path | Contents |
| --- | --- |
| `cmd/openai-ads-mcp/main.go` | Entrypoint: `--version`, transport selection, signal handling. |
| `internal/ads/server.go` | Server instructions, `Tool` and `Handler` types, tool registration, readonly filtering, annotations. |
| `internal/ads/config.go` | `Config` and `ConfigFromEnv`. |
| `internal/ads/client.go` | Upstream HTTP client, base URLs, version, base URL validation, upload. |
| `internal/ads/core.go`, `helpers.go`, `response.go` | Argument helpers, budget guard, response and error formatting. |
| `internal/ads/account.go`, `campaigns.go`, `adgroups.go`, `ads.go`, `insights.go`, `audiences.go`, `conversions.go` | Tool handlers, one file per area. |
| `internal/ads/resource.go` | The `openai-ads://trakkr-visibility` resource. |
| `internal/ads/tools.json` | Embedded tool names, descriptions and input schemas. |
| `internal/httpserver/` | Streamable HTTP wrapper: auth, CORS, origin check, limits, health. Tests in `server_test.go`. |

## Tool schemas

`internal/ads/tools.json` is embedded with `//go:embed` and is the single source of tool names, descriptions and input schemas, so they stay identical to the TypeScript server. It is an array of `{name, description, inputSchema, annotations}`. At startup `Server.MCP()` registers every tool from `AllTools()` that the configuration allows, takes the description and schema from the JSON, and computes annotations in Go from the `Tool` flags (the `annotations` field in the JSON is not used). A tool without a schema entry panics at startup.

Regenerate it from the TypeScript server's `tools/list` (build `typescript/` first), dropping the `$schema` key, then review the diff and copy it to `internal/ads/tools.json`:

```bash
(printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"gen","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'; sleep 2) \
  | OPENAI_ADS_API_KEY=x node ../openai-ads-mcp/typescript/dist/index.js 2>/dev/null \
  | jq 'select(.id==2).result.tools | map({name,description,inputSchema: (.inputSchema|del(."$schema"))})' \
  > /tmp/tools.json
```

The `annotations` field already in `tools.json` is not read by the Go code, so the regenerated file may omit it.

## Adding a tool

1. Add the tool to the TypeScript server, then regenerate `tools.json` (above).
2. Write a `Handler` (`func(ctx, *Server, Args) (string, error)`) in the matching file in `internal/ads/`. Use `s.apiCall` for plain API calls. Returning an error produces `{"error":true,...}` with `isError`.
3. Add a `Tool{Name, Writes, Destructive, ClosedWorld, ReadonlyActions, Handler}` entry to that file's tool list (`accountTools`, `campaignTools`, ...). Set `Writes: true` for anything that changes state: such tools are hidden in readonly mode. `ReadonlyActions` keeps a write tool visible with a restricted action set.
4. Keep the order of the groups in `AllTools()` aligned with upstream.

## Tests

`go test ./...` covers two packages:

- `internal/ads` (`server_test.go`, `helpers_test.go`): tool list order and count, readonly mode, annotations, the budget ceiling, state changes, pagination, `build_campaign`, `send_conversions`, insights, error rendering, and the base URL override guard. `ads.Server.NewClient` is replaced to stub the upstream API.
- `internal/httpserver` (`server_test.go`): write mode requires a token, status codes and error bodies, the health `readonly` flag, and a full MCP session with per-request credentials.
