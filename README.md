# openai-ads-mcp-go

A Go port of [openai-ads-mcp](https://github.com/trakkr-aisearch/openai-ads-mcp), the typed Model Context Protocol server for OpenAI Ads (ChatGPT Ads) and the OpenAI Advertiser API, built by [Trakkr](https://trakkr.ai). It lets Claude, Cursor, Codex, VS Code and other MCP clients inspect Ads accounts, read insights, build paused campaigns, upload creatives, manage audiences and send conversion events.

It is a single static binary built on the official [go-sdk](https://github.com/modelcontextprotocol/go-sdk) v1.9.0. The 27 tools use the same names, descriptions and input schemas as the TypeScript server, and the safety model is the same. Version: `0.1.7`.

Documentation: [English](docs/en/) | [Русский](docs/ru/)

## Quick start

Requires Go 1.25.

```bash
go build -o openai-ads-mcp ./cmd/openai-ads-mcp
# or: go install ./cmd/openai-ads-mcp

export OPENAI_ADS_API_KEY="..."        # key from OpenAI Ads Manager
export OPENAI_ADS_MCP_READONLY=1       # recommended for the first connection
./openai-ads-mcp                       # stdio transport
./openai-ads-mcp --version
```

Run `go test ./...` to execute the tests.

## MCP client configuration

Claude Desktop / Claude Code JSON (`claude_desktop_config.json`, `.mcp.json`):

```json
{
  "mcpServers": {
    "openai-ads": {
      "command": "/absolute/path/to/openai-ads-mcp",
      "env": {
        "OPENAI_ADS_API_KEY": "your_ads_key_here",
        "OPENAI_ADS_MCP_READONLY": "1"
      }
    }
  }
}
```

Claude Code CLI:

```bash
claude mcp add openai-ads \
  -e OPENAI_ADS_API_KEY=your_ads_key_here \
  -e OPENAI_ADS_MCP_READONLY=1 \
  -- /absolute/path/to/openai-ads-mcp
```

Streamable HTTP (read-only by default, see [docs/en/http.md](docs/en/http.md)):

```bash
./openai-ads-mcp --http   # listens on http://127.0.0.1:8080/mcp

claude mcp add --transport http openai-ads http://127.0.0.1:8080/mcp \
  --header "X-OpenAI-Ads-API-Key: your_ads_key_here"
```

## Tools

27 tools, in upstream order. Full argument schemas are in [`internal/ads/tools.json`](internal/ads/tools.json).

| Tool | Description |
| --- | --- |
| `get_account` | Get the authenticated OpenAI Ads account. Use this first to verify that OPENAI_ADS_API_KEY works and to read account id, name, timezone, currency, and settings. |
| `list_campaigns` | List campaigns in the authenticated ad account with cursor pagination. |
| `get_campaign` | Get one campaign by id. |
| `create_campaign` | Create an OpenAI Ads campaign, safely paused by default, with a guarded lifetime budget. |
| `update_campaign` | Update campaign fields. Budget changes use the same ceiling guard as create_campaign. |
| `set_campaign_state` | Activate, pause, or archive a campaign. Activation can start real spend when child layers are active. |
| `list_ad_groups` | List ad groups for a campaign. |
| `get_ad_group` | Get one ad group by id. |
| `create_ad_group` | Create a paused ad group under a campaign with bid config and optional context hints. |
| `update_ad_group` | Update ad group fields, including bid config and context hints. |
| `set_ad_group_state` | Activate, pause, or archive an ad group. Activation can start delivery when parent and child layers are active. |
| `list_ads` | List ads in an ad group. |
| `get_ad` | Get one ad by id, including review_status and creative metadata. |
| `upload_creative` | Upload a creative image by image_url or local file_path and receive a file_id. |
| `create_ad` | Create a paused ad. chat_card creatives require target_url and file_id. |
| `update_ad` | Update ad name, creative, or status. |
| `set_ad_state` | Activate, pause, or archive an ad. Activation can start real delivery once parent layers are active. |
| `get_insights` | Get performance insights for account, campaign, ad group, or ad scope. Supports fields, filters, sort, product/country/device segments, time ranges, and cursor pagination. |
| `list_audiences` | List custom audiences for the authenticated ad account. |
| `get_audience` | Get one custom audience by id. |
| `search_geo` | Search geo targets for targeting.locations.include and return ids usable in campaign targeting. |
| `manage_audience` | Create, upload, or archive a custom audience. |
| `manage_conversions` | Manage conversion pixels, API keys, event settings, and conversion reporting. |
| `send_conversions` | Send conversion events to the OpenAI conversion ingest host after local privacy-safe validation. Use validate_only=true to test a batch without ingesting it. |
| `build_campaign` | Build one paused campaign tree with one ad group and multiple paused ads, with guarded budget handling. |
| `draft_context_hints` | Draft deterministic context_hints for an ad group from product, audience, intent, and keywords. |
| `bulk_ab_test_hints` | Create multiple paused chat_card ad variants under one ad group for a clean A/B test. |

The server also exposes one resource, `openai-ads://trakkr-visibility`: a short markdown briefing on combining paid ChatGPT placements with organic AI-visibility tracking.

## Safety model

1. Create tools default to paused. `build_campaign` creates every object paused.
2. Budget-setting tools enforce `OPENAI_ADS_BUDGET_CEILING_USD` (default 100 USD) unless `confirm_budget=true`.
3. `OPENAI_ADS_MCP_READONLY=1` hides all write tools: they are absent from `tools/list` and cannot be called. 13 of the 27 tools remain; `manage_conversions` stays available with only the `get_event_settings` and `get_insights` actions.
4. Conversion event ingestion never logs user data. Validate batches first with `send_conversions` and `validate_only=true`.
5. The HTTP transport is read-only unless `OPENAI_ADS_MCP_HTTP_ALLOW_WRITES=1`, which in turn requires `OPENAI_ADS_MCP_HTTP_TOKEN`.

## Differences from the TypeScript server

Not ported: hosted-public mode, rate limiting, telemetry, edge secret, server card, session TTL. The HTTP transport is stateless.

## Documentation

| | English | Русский |
| --- | --- | --- |
| Configuration | [docs/en/configuration.md](docs/en/configuration.md) | [docs/ru/configuration.md](docs/ru/configuration.md) |
| HTTP transport | [docs/en/http.md](docs/en/http.md) | [docs/ru/http.md](docs/ru/http.md) |
| Development | [docs/en/development.md](docs/en/development.md) | [docs/ru/development.md](docs/ru/development.md) |

## License

MIT, see [LICENSE](LICENSE). Copyright (c) 2026 Trakkr; this port is derived from the upstream Trakkr project [openai-ads-mcp](https://github.com/trakkr-aisearch/openai-ads-mcp).
