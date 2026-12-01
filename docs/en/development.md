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
| `internal/ads/account.go`, `campaigns.go`, `adgroups.go`, `ads.go`, `insights.go`, `audiences.go`, `conversions.go`, `feeds.go`, `leads.go`, `partner.go`, `helpers.go` | Tool handlers, one file per area. |
| `internal/ads/resource.go` | The `openai-ads://trakkr-visibility` resource. |
| `internal/ads/schemas/*.json` | Embedded tool names, descriptions and input schemas, one file per area. |
| `internal/httpserver/` | Streamable HTTP wrapper: auth, CORS, origin check, limits, health. Tests in `server_test.go`. |

## Tool schemas

Tool names, descriptions and input schemas live in `internal/ads/schemas/<group>.json`, one file per Go file in `internal/ads` (`account.json`, `campaigns.json`, `adgroups.json`, `ads.json`, `insights.json`, `audiences.json`, `conversions.json`, `feeds.json`, `leads.json`, `partner.json`, `helpers.json`). They are embedded with `//go:embed schemas/*.json`; each file is an array of `{name, description, inputSchema}`. The schemas are maintained by hand against the official OpenAI Ads API (OpenAPI v2.3.0); they are no longer regenerated from the TypeScript server, and `tools.json` no longer exists.

`AllTools()` registers the groups in this order: account, campaigns, ad groups, ads, insights, audiences, conversions, feeds, leads, partner, helpers. At startup `Server.MCP()` loads all schema files, registers every tool the configuration allows (write tools are skipped in readonly mode unless they have `ReadonlyActions`), and computes annotations in Go from the `Tool` flags. A tool without a schema entry panics at startup. `TestSchemasMatchTools` (`internal/ads/server_test.go`) fails on a tool without a schema, a schema without a tool, duplicate names, an empty description or a non-object input schema.

## Adding a tool

1. Add an entry `{name, description, inputSchema}` to the matching `internal/ads/schemas/<group>.json` (inputSchema must have `"type": "object"`).
2. Write a `Handler` (`func(ctx, *Server, Args) (string, error)`) in the matching file in `internal/ads/`. Use `s.apiCall` for plain API calls. Returning an error produces `{"error":true,...}` with `isError`.
3. Add a `Tool{Name, Writes, Destructive, ClosedWorld, ReadonlyActions, Handler}` entry to that file's tool list (`accountTools`, `campaignTools`, ...). Set `Writes: true` for anything that changes state: such tools are hidden in readonly mode. `ReadonlyActions` keeps a write tool visible with a restricted action set; the handler must reject other actions in readonly mode.
4. For a new group, add the file's list to `AllTools()` in `server.go` and a new `schemas/<group>.json`.
5. Update the tool counts in the tests (`server_test.go`) and in the docs.

## Checking coverage against the spec

Download the spec and list its operations, then compare them with the endpoints used in `internal/ads`:

```bash
curl -s https://developers.openai.com/ads/openapi.json -o /tmp/ads_openapi.json
jq -r '.paths | to_entries[] | .key as $p | .value | keys[] | select(. != "parameters") | "\(ascii_upcase) \($p)"' /tmp/ads_openapi.json | sort
```

Endpoints intentionally not implemented are the AdsOAuth-only ones: `GET /me`, `POST /ad_account_creation_sessions` and `/sandbox/ad_eligibility_jobs*` (the server authenticates with an API key). Anything else that is missing is a gap.

## Tests

`go test ./...` covers two packages:

- `internal/ads` (`server_test.go`, `helpers_test.go`): tool list order and count, schema consistency (`TestSchemasMatchTools`), readonly mode, annotations, the budget ceiling, state changes, pagination, `build_campaign`, `send_conversions`, insights, error rendering, and the base URL override guard. `ads.Server.NewClient` is replaced to stub the upstream API.
- `internal/httpserver` (`server_test.go`): write mode requires a token, status codes and error bodies, the health `readonly` flag, and a full MCP session with per-request credentials.

## Versioning

The project uses [semantic versioning](https://semver.org/). While the major version is `0`, a minor bump may contain breaking changes to tool names or arguments.

The version lives in `internal/ads/version.go` and is reported by `--version`, the MCP `initialize` response and the `User-Agent` header. To release:

1. Update `Version` in `internal/ads/version.go`.
2. Add an entry to `docs/en/changelog.md` and `docs/ru/changelog.md`.
3. Commit as `Bump version to X.Y.Z` and tag it: `git tag -a vX.Y.Z -m "vX.Y.Z"`.
4. Push the tag: `git push origin main vX.Y.Z`. The `Release` GitHub workflow checks that the tag matches `Version`, runs the tests, builds archives for linux, darwin and windows (amd64, arm64) with `make dist` and publishes a GitHub release with the changelog entry and `checksums.txt`.

`make build` builds the local binary, `make test` runs vet and race tests, `make dist` builds release archives into `dist/`.
