# ADR-0025 — An organization's metrics are pulled in the Prometheus format, from usage already recorded

> **Status:** IMPLEMENTED
> **Date:** 2026-12-24
> **Supersedes / Superseded by:** —
> **Related:** [ADR-0024](0024-api-keys-limited-by-address.md) · [usage-metrics.md](../../tokevo-services/docs/reference/usage-metrics.md)

## Context

Teams already watch their systems in Grafana or a similar tool, and want model usage beside the rest. Each service has a `/metrics` port, but that is for the operator: it mixes all organizations and must not reach a customer.

## Decision

`GET /v1/admin/active-org/usage/metrics` returns one organization's usage as Prometheus text, or as OpenMetrics when the client asks. It reads the records behind Analytics and keeps no counters of its own.

- **Requests, tokens and cost count from the start of the UTC month,** and errors from the start of the UTC day. Going back to zero is a counter reset, which Prometheus handles.
- **One split at a time:** model, provider, team or API key.
- **People and request tags are not offered.** A name or an email would leave Tokevo's access rules and stay in another system, and tags have no bound on their number.
- **The permission is that of organization usage,** `org.usage_limits.manage`.

## Invariants

1. An answer MUST contain one organization only.
2. An answer MUST NOT contain a person's name, email or id, or a request tag.
3. Rows that are left out MUST be counted in the answer.

## Consequences

- The numbers agree with Analytics and survive a restart, and several core processes give the same answer.
- The usage between the last scrape and midnight of the last day of a month, or of a day for errors, is missing from `increase()`. Analytics has it.
- Cost is a floating-point number in this format. It is for graphs and alerts, not for invoices.
- Each question is answered from the database at most once every 30 seconds per organization and split.

## Alternatives considered

- **Push to the customer's collector.** Rejected for now: it needs an address and a credential for each organization, retries, and a guard against sending to internal networks.
- **Counters in memory.** Rejected: they start again with each process, and each process has different ones.
- **Counters since the beginning of time.** Rejected: each scrape would read all history, and deleting old records would lower them.
