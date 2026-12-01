# Changelog

## 0.2.0

Full coverage of the official OpenAI Ads API (OpenAPI v2.3.0): 45 tools, 27 in readonly mode. The server no longer mirrors the TypeScript version.

- Added: account management, spend limits, audit logs, API keys; product feeds, lead sync, partner data; ad preview and landing page crawl; agent and hotel insights; audience member operations and merge.
- Extended: daily budgets, objectives, full targeting, bidding strategies and audience bid multipliers, multi-image ads, attribution windows, conversion insights options.
- Fixed: audience upload now uses `/uploads` + `file_id` (the old `/custom_audiences/upload` endpoint does not exist); `send_conversions` accepts all documented user data fields; removed the invented 100 USD max bid cap.
- Breaking: `manage_audience` actions and arguments changed (`members` and `upload` removed, `upload_file`, `add`, `remove`, `replace`, `merge` added); tool schemas moved to `internal/ads/schemas/`.
- Generated idempotency keys are returned in responses as `idempotency_key`.
- Not implemented: AdsOAuth-only endpoints (`GET /me`, `/ad_account_creation_sessions`, `/sandbox/ad_eligibility_jobs*`).

## 0.1.7

Initial Go port of Trakkr's openai-ads-mcp 0.1.7: the same 27 tools and schemas, stdio and stateless streamable HTTP transports.
