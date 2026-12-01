# Configuration

[Русский](../ru/configuration.md) | [README](../../README.md)

All settings come from environment variables. There are no config files or flags other than the transport selection.

## Transport selection

stdio is the default. HTTP is selected by any of:

- argument `--http`, `http` or `--transport=http`
- `OPENAI_ADS_MCP_TRANSPORT=http`

`--version` prints the version and exits. See [http.md](http.md) for the HTTP transport.

## Environment variables

| Variable | Default | Purpose |
| --- | --- | --- |
| `OPENAI_ADS_API_KEY` | none | Bearer key for the Advertiser API. Required for any tool call (stdio), or sent per request over HTTP. |
| `OPENAI_ADS_API_BASE_URL` | `https://api.ads.openai.com/v1` | Override for tests or proxies. Must be `https`, with a hostname, no credentials, no query or fragment. |
| `OPENAI_ADS_MCP_READONLY` | off | `1`, `true`, `yes` or `on` registers read tools only. |
| `OPENAI_ADS_BUDGET_CEILING_USD` | `100` | Budget guard. Invalid or non-positive values fall back to `100`. |
| `OPENAI_ADS_MCP_UPSTREAM_TIMEOUT_MS` | none | Timeout of upstream API requests. Unset or invalid means no client timeout. |
| `OPENAI_ADS_MCP_UPSTREAM_RESPONSE_MAX_BYTES` | none | Maximum size of an upstream response body. Unset or invalid means no limit. |
| `OPENAI_ADS_MCP_TRANSPORT` | `stdio` | Set to `http` to serve streamable HTTP. |

Variables that only affect HTTP are listed in [http.md](http.md).

## Safety model

1. Create tools default to paused. `build_campaign` creates every object paused.
2. Budget-setting tools (`create_campaign`, `update_campaign`, `manage_spend_limits`, `build_campaign`) enforce `OPENAI_ADS_BUDGET_CEILING_USD` unless `confirm_budget=true`.
3. In readonly mode write tools are hidden from `tools/list`. 27 of 45 tools stay. `manage_spend_limits` (`list`), `manage_conversions` (`get_event_settings`, `get_insights`, `list_pixels`, `list_events`) and `manage_audience` (`list_operations`, `get_operation`) stay with only those read actions, and their annotations switch to read-only.
4. Conversion event ingestion never logs user data. `send_conversions` accepts `validate_only=true` to test a batch locally without ingesting it.

Tools that can change spend or delete data (`manage_account`, `manage_spend_limits`, `create_campaign`, `update_campaign`, `set_campaign_state`, `set_ad_group_state`, `set_ad_state`, `manage_audience`, `manage_feeds`, `manage_lead_sync_subscriptions`, `build_campaign`) carry `destructiveHint: true`. Read tools carry `readOnlyHint` and `idempotentHint`.

Recommended workflow: `get_account`, then campaigns and insights, then build new campaigns paused, review them, and activate each layer explicitly.

## Upstream hosts

Ads API calls go to `OPENAI_ADS_API_BASE_URL` (default `https://api.ads.openai.com/v1`). Conversion events are sent to `https://bzr.openai.com/v1`. Redirects are not followed.

## Resource

`openai-ads://trakkr-visibility` (`text/markdown`): a short briefing on combining paid ChatGPT placements with organic AI-visibility tracking.

## Proxy

Outgoing requests to `api.ads.openai.com` and `bzr.openai.com` (conversions) use the standard proxy variables:

| Variable | Example |
| --- | --- |
| `HTTPS_PROXY` | `http://proxy:3128`, `http://user:pass@proxy:3128`, `socks5://user:pass@proxy:1080` |
| `HTTP_PROXY` | used only for `http://` URLs, so it does not affect the API calls |
| `NO_PROXY` | comma-separated hosts that bypass the proxy |

Lowercase names (`https_proxy`, `no_proxy`) work too. Supported schemes: `http`, `https`, `socks5`, `socks5h`. With `socks5` the proxy resolves host names. The variables do not affect the server's own `--http` listener.
