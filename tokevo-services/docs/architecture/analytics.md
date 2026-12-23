# Usage analytics design

The design rules behind usage capture and analytics. The routes, columns, prices, metrics and limits themselves are in [usage metering](../reference/usage-metering.md); partitions and retention are in [usage partitioning](../reference/usage-partitioning.md); client telemetry is a separate store, described in [client telemetry](../reference/client-telemetry.md).

## Principles

1. **One usage event per request.** Every inference handler reports the same `usagetracking.UsageEvent`. Enrichment such as the organization, price and request id happens in the service, not in handlers.
2. **Failures are recorded.** Upstream errors and refusals after dispatch write a row with their status and `error_class`, so error rates are truthful.
3. **`model` is the public model id; `routing_target` is the provider's own id.**
4. **Dashboards read rollups.** Series and breakdowns use `token_usage_5min` and `token_usage_daily`. Only point lookups, the request list, reliability figures and a few filters read `token_usage`, and those are limited to a 92-day window.
5. **Analytics never moves money.** It reports `estimated_cost_usd`; it does not read or write wallet state. Client telemetry never enters token usage or billing.
6. **PostgreSQL only.** Partitions and rollups carry the load; no separate analytics database.

## One query family, five surfaces

Personal, team, organization-member, organization-admin and platform analytics share the same queries. `tokenusage.AnalyticsScope` holds the filters, and each surface in `services/core/internal/handlers/usage/usage/handler_analytics.go` declares its scope, its allowed filters and dimensions, and whether individual requests are visible.

- Team analytics require being on the team's roster.
- The member view of an organization depends on its `member_usage_transparency` feature.
- The platform surface shows aggregates only: no member dimension and no request list, because those belong to the organization.

Both apps render these surfaces with the shared [`@tokevo/analytics`](../../../packages/analytics) package.

## Agent attribution

An API key can name the agent that uses it: `agent_type` is `claude_code`, `codex`, `opencode` or `custom`, and a custom agent has a label of at most 60 characters. `agent_id` is the type name, or for a custom agent `custom:` plus the first 16 hex digits of the SHA-256 of the normalized label (NFKC, lower case, collapsed spaces). A custom agent named "Codex" is therefore `custom:…`, never `codex`. The catalog and normalization are in the shared contract package `agentattr`.

- **Attribution is decided at request time.** Auth returns the key's current assignment, the gateway signs it into the core token (`tokevo.principal.agent_type`, `agent_id`, `agent_revision`; API-key principals only), and core stores it on the usage row.
- **History does not change.** Reassigning a key raises `agent_revision` and affects later requests only. Changes are kept in the append-only `api_key_agent_revisions` table.
- **`none` means unassigned.** Agents plus unassigned add up to the summary for the same window and filters.
- **The agent dimension and filter read the fact table**, so they are limited to 92 days. They exist on every surface except the platform one.

The organization's Agents page joins `by=agent` with auth's `GET /auth/api-keys/agents?scope=me|org`. Organization scope needs `org.usage_limits.manage`, and key names and owners appear only to holders of `org.admin`. It lists at most 100 active keys per group, and inactive keys only with `include_inactive=true`.
