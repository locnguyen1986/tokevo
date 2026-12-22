# Tokevo Documentation

See [CLI organization credentials and shared capacity](architecture/cli-credentials-and-capacity.md) for key lifecycle, multi-server limits and rollout.

> **For AI agents:** Start here. This index points to every authoritative doc under `tokevo-services/`. Load only what you need — each topical doc is self-contained.

**Tokevo is an AI API router.** It fronts many upstream model providers behind one authenticated, metered, multi-dialect API. It is not a project-management or agent-orchestration platform; a depguard fence keeps such packages out of core.

For the agent contract (rules, conventions, pre-commit checklist), see [../AGENTS.md](../AGENTS.md).

---

## I want to…

**Get it running locally**

See the [configuration contract](reference/configuration-contract.md) for the typed configuration names, the generated catalog and the validation commands.

1. The [quickstart](../../README.md#quickstart) for Tokevo Lite, or [onboarding](../../ee/docs/onboarding.md) for the full version
2. [reference/env.md](./reference/env.md) — service-scoped environment reference
3. [reference/infra.md](./reference/infra.md) — Docker Compose layout, ports

**Understand how it works**
1. [architecture/overview.md](./architecture/overview.md) — the trunk doc: four binaries, request lifecycle, depguard fences, API surface, inference paths, data model, RBAC, observability
2. [architecture/microservices.md](./architecture/microservices.md) — the gateway / core / auth / billing split, boundaries, database ownership

**Contribute code**
1. [../AGENTS.md](../AGENTS.md) — R1–R12 rules (non-negotiable)
2. [contributing.md](./contributing.md) — PR process, commit conventions, review checklist
3. [coding-standards.md](./coding-standards.md) — Go/TS/React standards + CI gates

**Work on the router itself**
- [reference/platform-status.md](./reference/platform-status.md): the deployment status page and `GET /v1/status`, covering the evidence, the status rules, the public summary for a status site, and how to add a feature
- [reference/operator-incident-controls.md](./reference/operator-incident-controls.md) — on-call switch map, audit/rollback procedure and explicitly unavailable breaker/cooldown actions
- [architecture/gateway-runtime.md](./architecture/gateway-runtime.md) — traffic controls, body deadlines, resilience, readiness, signing-key rotation and rollout
- [reference/api.md](./reference/api.md) — the live HTTP surface, by service and family
- [reference/organization-domains.md](./reference/organization-domains.md) — DNS-verified organization domains, auto-join and re-verification
- [reference/enterprise-sso.md](./reference/enterprise-sso.md) — organization OIDC/SAML single sign-on, domain binding and enforcement
- [reference/models.md](./reference/models.md) — providers, provider models, catalogs, passthrough forwarding
- [reference/stream-lifetime.md](./reference/stream-lifetime.md) — upstream pooling, upload deadlines, idle/lifetime metrics, disconnect draining and billing hold bounds
- [reference/claude-native-models.md](./reference/claude-native-models.md) — native Claude discovery, verified pricing, Pool routing and rollout
- [reference/claude-pool-operations.md](./reference/claude-pool-operations.md) — token replacement, failed accounts, capacity and shared-key rotation boundaries
- [reference/agents.md](./reference/agents.md) — agents on service accounts: organization-owned agents with their own inference keys, the backing principal, who manages which agent (authority follows the owner), the request path and the Agents page
- [reference/byok.md](./reference/byok.md) — bring your own key: organization provider keys, alias templates, internal prices, the org-key request path, fallback and upkeep
- [reference/guardrails.md](./reference/guardrails.md) — content guardrails: secrets/PII/keyword rules, flag/mask/cloak/block, the request and response path, events, platform enforcement
- [reference/remote-llm-provider.md](./reference/remote-llm-provider.md) — the remote LLM provider; how self-hosted inference reaches Tokevo
- [reference/media.md](./reference/media.md) — upload, S3, and the Images API passthrough (generations, edits)
- [reference/voice.md](./reference/voice.md) — `/v1/audio/transcriptions` and the OpenAI Realtime relay (WebSocket, WebRTC, `tkrt_` client secrets), per-turn and per-second billing
- [reference/web-search.md](./reference/web-search.md) — `/v1/web_search` and `/v1/web_fetch`: web search providers (Serper, Exa, DeepSeek) configured on the console, one request shape, billed per successful call
- [architecture/url-pattern.md](./architecture/url-pattern.md) — route manifest discipline, `RoutePolicy`, the gateway policy table

**Manage customer invitations**
- [architecture/organization-invitations.md](./architecture/organization-invitations.md) - delivery configuration, pending teams and recipient recovery

**Reason about auth or RBAC**
1. [architecture/auth-single-source-of-truth.md](./architecture/auth-single-source-of-truth.md) — who owns what: auth as the only RBAC store/engine, the three consumption paths, the membership outbox
2. [architecture/auth.md](./architecture/auth.md) — JWT, API key, and delegation-token flows
3. [architecture/rbac.md](./architecture/rbac.md) — the full RBAC reference (platform, org and team scopes, permission catalog, role hierarchy, owner floor)
4. [architecture/middleware.md](./architecture/middleware.md) — the gateway chain and the core chain

**Manage usage, costs, limits, or admin config**
- [reference/connected-applications.md](reference/connected-applications.md) — example-app and other connected applications: eligibility, directory tokens, change feed, delegations, email re-keying allowlist
- [reference/insights-mcp.md](reference/insights-mcp.md) — organization opt-in, email-bound read-only insights/usage MCP; OAuth, role boundaries, deployment and limits
- [reference/mcp-observability.md](reference/mcp-observability.md) — MCP HTTP/protocol access logs, safe fields, Prometheus metrics, Grafana dashboard and alert rules
- [architecture/usage-budgets.md](./architecture/usage-budgets.md) — organization/team/member budgets, calendar windows, scope, reset and exact settlement

1. [reference/usage-metering.md](./reference/usage-metering.md) — the metering pipeline, pricing, usage limits, analytics endpoints
2. [architecture/analytics.md](./architecture/analytics.md) — the analytics layer (per-request capture, batched ingest + rollups, usage API v2, Activity page) and the PR train that delivered it
3. [reference/api.md](./reference/api.md) — search for `/v1/usage` or `/v1/admin/usage-limits`
4. [billing-parity-surfaces.md](../../ee/docs/billing-parity-surfaces.md) — `usage.cost`, `execution_id`, `client_request_id`, `GET /v1/generation`
5. [reference/models.md](./reference/models.md) — provider-model pricing inputs
6. [reference/focus-export.md](./reference/focus-export.md) — deferred FOCUS reference; excluded from the verified product/customer introduction scope
7. [reference/workload-class.md](./reference/workload-class.md) — `X-Tokevo-Workload-Class`: an open workload tag on the usage fact, grouped in every breakdown, ready for the Big-T taxonomy
8. [reference/tags.md](./reference/tags.md) — `X-Tokevo-Tag`: free caller labels on the usage fact (many per request), the `tag` analytics dimension
9. [reference/value-outcomes.md](./reference/value-outcomes.md) — `POST /v1/outcomes` and the analytics value view: link spend to what it produced (spend per outcome, cost per KLOC, attributed share), with the GitHub Action reporter
10. [reference/usage-partitioning.md](./reference/usage-partitioning.md) — monthly `token_usage` partitions, the maintenance and retention job, and the shape consequences
11. [reference/usage-reports.md](./reference/usage-reports.md) — monthly usage reports: a frozen snapshot of one organization month, HTML and CSV downloads, the schedule on the 1st and the admin email (feature `usage_reports`)

**Operate billing** — *an alert fired, or support is asking why a customer was refused*
1. [billing.md](../../ee/docs/billing.md) — every `TOKEVO_BILLING_*` knob, every alert signal and what to do about it, and the error-envelope truth table
2. [billing-activation-runbook.md](../../ee/docs/billing-activation-runbook.md) — turning it on: flags-off deploy, per-org SHADOW, the ENFORCED canary, the two-phase cutover, `PAUSED_CLOSED` rollback, the restore/replay drill

**Work on billing (credits, authorizations, charging)**
0. [`ee/services/billing/`](../../ee/services/billing) — the service. Read `internal/domain/money/amount.go` FIRST (why money is an int64 at scale 1e-12 and never a float), then `internal/infrastructure/ledger/store.go` (the one wallet-lock + idempotency primitive every mutation goes through). `make -C ee/services/billing test-db TOKEVO_BILLING_TEST_DB_DSN=…` runs the DB-backed suite, including the migration up/down/up drill and the ADR-0003 §8 worked examples
1. [billing-subject-contract.md](../../ee/docs/billing-subject-contract.md) — who gets billed: the immutable `billing_subject_id`, personal-org provisioning, principal→org binding, `execution_id` semantics
1. [billing-internal-status-contract.md](../../ee/docs/billing-internal-status-contract.md) — the implemented internal status route read by the admission gate; activation and deployment configuration remain separate
2. [0001-credit-authorization-protocol.md](../../ee/docs/adr/0001-credit-authorization-protocol.md) — admission-time credit holds and the full failure lattice
3. [0002-attempt-admission-settlement.md](../../ee/docs/adr/0002-attempt-admission-settlement.md) — the attempt state machine, the coordinator saga, settlement resolutions
4. [0003-ledger-grants-debt.md](../../ee/docs/adr/0003-ledger-grants-debt.md) — the ledger identity, grants, the explicit debt account, refunds, with worked numeric examples
5. [`services/contract/billingcontract/`](../services/contract/billingcontract/) — the machine-checkable projection of all four documents

**Deploy**
1. [deployment.md](./deployment.md) — Compose-based deployment and configuration

---

Customer guides are the source of [the documentation site](../../tokevo-docs/README.md). Folder indexes: [architecture](architecture/README.md), [reference](reference/README.md), [decision records](adr/README.md).

## Client telemetry and tool analytics

See [the canonical client telemetry contract](reference/client-telemetry.md) for setup, scope,
retention, metric definitions and deployment validation requirements, and
[the Insights data model and calculations](reference/insights-data-model.md) for the
adapter registry, the launch id, how metered requests are joined to client
sessions and the formula behind every Insights figure.
