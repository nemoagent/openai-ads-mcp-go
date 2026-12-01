# HTTP transport

[Русский](../ru/http.md) | [README](../../README.md)

The server speaks MCP streamable HTTP. It is stateless: every request is handled on its own, so each tool call uses the credentials of its own HTTP request. There are no sessions.

```bash
export OPENAI_ADS_MCP_TRANSPORT=http   # or pass --http
./openai-ads-mcp
# openai-ads-mcp listening on http://127.0.0.1:8080/mcp
```

## Read-only by default

HTTP mode forces readonly mode (write tools are hidden) unless `OPENAI_ADS_MCP_HTTP_ALLOW_WRITES=1`. Enabling writes requires `OPENAI_ADS_MCP_HTTP_TOKEN`; without it the server refuses to start with `OPENAI_ADS_MCP_HTTP_TOKEN is required when OPENAI_ADS_MCP_HTTP_ALLOW_WRITES=1.`

## Credentials

| Header | Purpose |
| --- | --- |
| `Authorization: Bearer <token>` | Required when `OPENAI_ADS_MCP_HTTP_TOKEN` is set. Compared in constant time. |
| `X-OpenAI-Ads-API-Key` | Ads API key for this request (max 400 chars). Overrides `OPENAI_ADS_API_KEY`. |
| `X-OpenAI-Ads-API-Base-Url` | Per-request API base URL (max 300 chars). Rejected unless `OPENAI_ADS_MCP_HTTP_ALLOW_BASE_URL_OVERRIDE=1`. |

If the key header is absent, `OPENAI_ADS_API_KEY` from the server environment is used. The base URL header only applies together with a key header.

## Environment variables

| Variable | Default | Purpose |
| --- | --- | --- |
| `HOST` | `127.0.0.1` (`0.0.0.0` if `PORT` is set) | Listen host. |
| `PORT`, `OPENAI_ADS_MCP_HTTP_PORT` | `8080` | Listen port. `PORT` wins. Invalid values fall back to `8080`. |
| `OPENAI_ADS_MCP_HTTP_PATH` | `/mcp` | MCP endpoint path. |
| `OPENAI_ADS_MCP_HEALTH_PATH` | `/healthz` | Health path. `/health` and `/ready` always work too. |
| `OPENAI_ADS_MCP_HTTP_TOKEN` | none | Bearer token protecting the MCP endpoint. |
| `OPENAI_ADS_MCP_HTTP_ALLOW_WRITES` | off | Expose write tools. Requires the token. |
| `OPENAI_ADS_MCP_HTTP_BODY_MAX_BYTES` | `262144` | Maximum request body size. |
| `OPENAI_ADS_MCP_HTTP_CORS_ORIGIN` | `*` | Value of `Access-Control-Allow-Origin`. Also an accepted `Origin`. |
| `OPENAI_ADS_MCP_HTTP_ALLOWED_ORIGINS` | none | Comma-separated extra allowed `Origin` values (`*` allows any). |
| `OPENAI_ADS_MCP_HTTP_ALLOW_BASE_URL_OVERRIDE` | off | Accept `X-OpenAI-Ads-API-Base-Url`. |
| `OPENAI_ADS_MCP_HTTP_ALLOW_FILE_PATH_UPLOADS` | off | Allow `upload_creative` with `file_path` over HTTP (otherwise use `image_url`). |

Requests without an `Origin` header are accepted. A browser `Origin` is accepted if it matches the allowed list, the request host, or localhost/127.0.0.1/::1.

## Endpoints and status codes

| Request | Result |
| --- | --- |
| `GET` health path, `/health`, `/ready` | `200` JSON: `ok`, `name`, `transport`, `readonly`, `hosted_public` (always `false`), `disabled` |
| `OPTIONS` any path | `204` (CORS preflight) |
| other path than the MCP path | `404 not_found` |
| bad `Origin` | `403 forbidden_origin` |
| method other than GET, POST, DELETE | `405 method_not_allowed` |
| body over limit | `413 request_too_large` (with `max_bytes`) |
| missing or wrong bearer token | `401 unauthorized` |
| base URL header while override is off | `400 openai_ads_api_base_url_not_allowed` |
| key or base URL header too long | `400 invalid_openai_ads_credentials` |
| POST body is not valid JSON | `400 invalid_json` |

Error bodies are JSON: `{"error":"<code>"}`.

## Example

```bash
OPENAI_ADS_MCP_HTTP_TOKEN=secret ./openai-ads-mcp --http &

curl -s http://127.0.0.1:8080/healthz

curl -s http://127.0.0.1:8080/mcp \
  -H "Authorization: Bearer secret" \
  -H "X-OpenAI-Ads-API-Key: $OPENAI_ADS_API_KEY" \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
```

MCP client (Claude Code):

```bash
claude mcp add --transport http openai-ads http://127.0.0.1:8080/mcp \
  --header "Authorization: Bearer secret" \
  --header "X-OpenAI-Ads-API-Key: your_ads_key_here"
```

## Not ported from the upstream TypeScript server

Compared with the original Trakkr server: hosted-public mode, rate limiting, telemetry, edge secret, server card and session TTL. Terminate TLS and apply rate limits in a reverse proxy if you expose the server beyond localhost.
