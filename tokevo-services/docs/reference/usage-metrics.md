# Usage metrics for Prometheus

`GET /v1/admin/active-org/usage/metrics` returns the active organization's usage as Prometheus text, or as OpenMetrics when the `Accept` header asks for it. The decision is in [ADR-0025](../../../docs/adr/0025-metrics-per-organization.md). It is not the operator's `/metrics` port, which covers a whole service ([infra.md](infra.md)).

It needs `org.usage_limits.manage`. A management key of someone with that permission is the credential to use; the key names the organization.

| Query | Values |
|---|---|
| `by` | `model` (default), `provider`, `team` or `api_key`. Anything else answers 400 |

| Metric | Type | Labels | Covers |
|---|---|---|---|
| `tokevo_usage_requests_total` | counter | the split | The UTC month so far |
| `tokevo_usage_tokens_total` | counter | the split, `type` (`input`, `output`) | The UTC month so far |
| `tokevo_usage_cost_usd_total` | counter | the split | The UTC month so far. Usage cost, not a wallet debit |
| `tokevo_usage_errors_total` | counter | `error_class` | The UTC day so far, for the whole organization |
| `tokevo_usage_request_duration_seconds` | gauge | `quantile` (`0.5`, `0.95`, `0.99`) | The last five minutes. Absent when nothing was measured |
| `tokevo_usage_time_to_first_token_seconds` | gauge | `quantile` (`0.95`) | The last five minutes. Absent when nothing was measured |
| `tokevo_usage_series_omitted` | gauge | | Rows left out: at most 500 are listed, highest cost first |

The split's label is `model`, `provider` or `api_key` (the key's id). `team` comes with `team_name`. Usage that belongs to none has the value `none`.

An answer is kept for 30 seconds per organization and split, in each core process. The handler is `OrgUsageMetrics` in `core/internal/handlers/usage/usage/handler_metrics.go`.
