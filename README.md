# openai-ads-mcp-go

A Go Model Context Protocol server for the full official [OpenAI Ads API](https://developers.openai.com/ads/) (ChatGPT Ads, OpenAPI v2.3.0). It lets Claude, Cursor, Codex, VS Code and other MCP clients inspect Ads accounts, read insights, build paused campaigns, upload creatives, manage audiences, feeds and lead sync, and send conversion events.

The project started as a port of Trakkr's [openai-ads-mcp](https://github.com/trakkr-aisearch/openai-ads-mcp) (TypeScript, built by [Trakkr](https://trakkr.ai)) and has since grown beyond it: 45 tools (27 in readonly mode) with their own schemas. It is a single static binary built on the official [go-sdk](https://github.com/modelcontextprotocol/go-sdk) v1.9.0. Changes: [en](docs/en/changelog.md), [ru](docs/ru/changelog.md).

Documentation: [English](docs/en/) | [Русский](docs/ru/)

## Install with an AI agent

Give your agent (Claude Code, Codex, Cursor and others) this instruction: it downloads the release for your platform, checks the checksum, installs the binary and registers the server in the MCP client.

```text
Install the openai-ads-mcp MCP server following https://raw.githubusercontent.com/nemoagent/openai-ads-mcp-go/main/docs/en/agent-install.md
```

The file can also be downloaded directly: [English](https://raw.githubusercontent.com/nemoagent/openai-ads-mcp-go/main/docs/en/agent-install.md), [Русский](https://raw.githubusercontent.com/nemoagent/openai-ads-mcp-go/main/docs/ru/agent-install.md).

## Quick start

Prebuilt binaries for Linux, macOS and Windows (amd64, arm64) are attached to [GitHub releases](https://github.com/nemoagent/openai-ads-mcp-go/releases). To build from source (Go 1.25):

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

45 tools; write tools are marked with `W` and are hidden in readonly mode (27 tools remain). Full argument schemas are in [`internal/ads/schemas/`](internal/ads/schemas/), one JSON file per area.

**Account** (`account.json`)

| Tool | Description |
| --- | --- |
| `get_account` | Get the authenticated OpenAI Ads account. |
| `list_ad_accounts` | List ad accounts accessible to the API key (cursor pagination). |
| `manage_account` W | Change the ad account: `update_brand`, `activate` or `pause`. |
| `manage_spend_limits` W | Account spending limits (creating/editing needs a postpaid invoice billing account). `list` stays in readonly mode. |
| `list_audit_logs` | List audit logs (who changed what), newest first by default. |
| `create_api_key` W | Create a new API key scoped to the ad account. |

**Campaigns** (`campaigns.json`)

| Tool | Description |
| --- | --- |
| `list_campaigns` | List campaigns with cursor pagination. |
| `get_campaign` | Get one campaign by id (budget, targeting, status). |
| `create_campaign` W | Create a paused campaign (activate later with `set_campaign_state`). |
| `update_campaign` W | Update campaign fields; only given fields change. |
| `set_campaign_state` W | Activate, pause or archive a campaign. |

**Ad groups** (`adgroups.json`)

| Tool | Description |
| --- | --- |
| `list_ad_groups` | List ad groups, optionally for one campaign or by name; `include=[serving_issues]` adds delivery problems. |
| `get_ad_group` | Get one ad group by id. |
| `create_ad_group` W | Create a paused ad group under a campaign. |
| `update_ad_group` W | Update ad group fields; only given fields change. |
| `set_ad_group_state` W | Activate, pause or archive an ad group. |

**Ads** (`ads.json`)

| Tool | Description |
| --- | --- |
| `list_ads` | List ads, optionally filtered by `ad_group_id` or exact name. |
| `get_ad` | Get one ad by id, including review status and creative metadata. |
| `preview_ad` | Create a temporary (24h) iframe preview of an existing ad. |
| `get_ad_landing_page_crawl` | Get saved landing-page crawler evidence for an ad. |
| `upload_creative` W | Upload an image by `image_url` or local `file_path` and receive a `file_id`. |
| `create_ad` W | Create a paused ad. |
| `update_ad` W | Update ad name, creative, landing page configuration or status. |
| `set_ad_state` W | Activate, pause or archive an ad. |

**Insights** (`insights.json`)

| Tool | Description |
| --- | --- |
| `get_insights` | Delivery insights for account, campaign, ad group or ad scope. |
| `get_agent_insights` | Conversation metrics for the account's published Sponsored Business Agent. |
| `get_hotel_insights` | Hotel-property insights, or daily timeseries with `timeseries=true`. |

**Audiences and targeting** (`audiences.json`)

| Tool | Description |
| --- | --- |
| `list_audiences` | List custom audiences. |
| `get_audience` | Get one custom audience: status, matched counts, `membership_revision`. |
| `search_geo` | Search locations and region codes usable in `targeting.locations.include`. |
| `manage_audience` W | Manage custom audiences. `list_operations` and `get_operation` stay in readonly mode. |

**Conversions** (`conversions.json`)

| Tool | Description |
| --- | --- |
| `manage_conversions` W | Conversion setup and reporting. `get_event_settings`, `get_insights`, `list_pixels` and `list_events` stay in readonly mode. |
| `send_conversions` W | Send up to 1000 server-side events to the Conversions API after local privacy-safe validation; `validate_only=true` tests a batch. |

**Feeds** (`feeds.json`)

| Tool | Description |
| --- | --- |
| `list_feeds` | List product/hotel feeds. |
| `get_feed` | Read one feed. |
| `list_feed_uploads` | List recent feed uploads with status and diagnostics. |
| `query_feed_items` | Preview feed items that match ad group filters. |
| `manage_feeds` W | Create and change feeds. |

**Lead sync** (`leads.json`)

| Tool | Description |
| --- | --- |
| `list_lead_sync_subscriptions` | Read lead-sync (webhook lead delivery) subscriptions. |
| `manage_lead_sync_subscriptions` W | Create or delete a lead-sync subscription. |

**Partner data** (`partner.json`)

| Tool | Description |
| --- | --- |
| `get_partner_data_upload` | Get the status of a partner-data upload. |
| `create_partner_data_upload` W | Register a partner-data Parquet upload and get a presigned `upload_url`. |

**Helpers** (`helpers.json`)

| Tool | Description |
| --- | --- |
| `build_campaign` W | Create one paused campaign tree: campaign, one ad group and several paused ads, with the budget guard. |
| `draft_context_hints` | Draft deterministic `context_hints` for an ad group from product, audience, intent and keywords. |
| `bulk_ab_test_hints` W | Create multiple paused `chat_card` ad variants under one ad group for an A/B test. |

The server also exposes one resource, `openai-ads://trakkr-visibility`: a short markdown briefing on combining paid ChatGPT placements with organic AI-visibility tracking.

## Safety model

1. Create tools default to paused. `build_campaign` creates every object paused.
2. Budget-setting tools (`create_campaign`, `update_campaign`, `manage_spend_limits`, `build_campaign`) enforce `OPENAI_ADS_BUDGET_CEILING_USD` (default 100 USD) unless `confirm_budget=true`.
3. `OPENAI_ADS_MCP_READONLY=1` hides all write tools: they are absent from `tools/list` and cannot be called. 27 of the 45 tools remain. Three `manage_*` tools stay with read actions only: `manage_spend_limits` (`list`), `manage_conversions` (`get_event_settings`, `get_insights`, `list_pixels`, `list_events`) and `manage_audience` (`list_operations`, `get_operation`); their annotations switch to read-only.
4. Tools that can change spend, state or data carry `destructiveHint: true`; read tools carry `readOnlyHint` and `idempotentHint`.
5. Conversion event ingestion never logs user data. Validate batches first with `send_conversions` and `validate_only=true`.
6. Create and mutate calls send an `Idempotency-Key` header. If you do not pass `idempotency_key`, a random one is generated and returned in the response as `idempotency_key`, so a retry can reuse it.
7. The HTTP transport is read-only unless `OPENAI_ADS_MCP_HTTP_ALLOW_WRITES=1`, which in turn requires `OPENAI_ADS_MCP_HTTP_TOKEN`.

## API coverage

The tools cover the Ads API v2.3.0 endpoints available with an API key. Deliberately not implemented: the AdsOAuth-only endpoints `GET /me`, `POST /ad_account_creation_sessions` and `/sandbox/ad_eligibility_jobs*`, because the server authenticates with `OPENAI_ADS_API_KEY`. Not ported from the TypeScript server: hosted-public mode, rate limiting, telemetry, edge secret, server card, session TTL. The HTTP transport is stateless. To check coverage against the spec, see [docs/en/development.md](docs/en/development.md).

## Documentation

| | English | Русский |
| --- | --- | --- |
| Configuration | [docs/en/configuration.md](docs/en/configuration.md) | [docs/ru/configuration.md](docs/ru/configuration.md) |
| HTTP transport | [docs/en/http.md](docs/en/http.md) | [docs/ru/http.md](docs/ru/http.md) |
| Agent install | [docs/en/agent-install.md](docs/en/agent-install.md) | [docs/ru/agent-install.md](docs/ru/agent-install.md) |
| Development | [docs/en/development.md](docs/en/development.md) | [docs/ru/development.md](docs/ru/development.md) |

## License

MIT, see [LICENSE](LICENSE). Copyright (c) 2026 Trakkr; this port is derived from the upstream Trakkr project [openai-ads-mcp](https://github.com/trakkr-aisearch/openai-ads-mcp).
