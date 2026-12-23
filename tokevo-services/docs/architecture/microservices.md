# Services, boundaries and settlement

What each backend service owns, who may call whom, and how core settles a request with billing. The system-wide picture is in the [architecture document](../../../docs/architecture.md); the request path through the code is in [overview.md](./overview.md).

## Topology

```mermaid
flowchart TB
  Client["Web app / CLI / SDK"] --> Gateway["tokevo-gateway :8080<br/>identity, authorization, routing"]
  Gateway -->|"/api/auth/*, /auth/*, /v1/me/{identity,organizations,active-organization}"| Auth["tokevo-auth :8092<br/>identity, tokens, API keys, roles"]
  Gateway -->|"everything else<br/>delegation JWT"| Core["tokevo-core :8090<br/>models, forwarding, usage, jobs"]
  Gateway -->|"/v1/billing/*<br/>delegation JWT"| Billing["tokevo-billing :8093<br/>full version only"]
  Core -->|"internal APIs, service token"| Auth
  Core -->|"/internal/v1/*, service token"| Billing
  Core --> Providers["Model and web-search providers"]
```

**Auth never calls core or the gateway.** The gateway calls auth for identity and authorization. Core calls auth's internal APIs for access snapshots, membership changes and role administration.

In the full version each service is its own container. In Tokevo Lite the launcher in `services/lite` runs gateway, core and auth as child processes of one container and there is no billing service; the calls between them are the same HTTP calls.

## Service boundaries

| Service | Module | Responsibility |
|---|---|---|
| `tokevo-gateway` | `services/gateway` | The only public listener. CORS, health probes, JWKS, identity resolution, route authorization, delegation tokens, reverse proxy. Imports no core package and holds no database. Its one background loop is the refresh-token reaper, which calls core's `/v1/internal/sessions/sweep` |
| `tokevo-auth` | `services/auth` | Identity, sessions, access and refresh tokens, CLI sign-in, API keys, service tokens, invitations, encrypted provider API keys, **the only RBAC store and permission engine**, and the RBAC audit log |
| `tokevo-core` | `services/core` | Inference handlers, provider and model catalog, media, data capture, usage, prices, limits, analytics and background jobs. **No RBAC store or engine** |
| `tokevo-billing` | `ee/services/billing` | Wallets, grants, credit authorizations, the ledger, debt, deposits, saved cards, auto top-up, refunds, disputes and wallet freezes |

`services/contract` is the only shared code: wire contracts, the delegation claims and verifier, and small runtime helpers in `contract/serviceruntime`. `services/tools` holds build-time checks.

## Boundary rules

1. **Auth, RBAC and API-key work belongs in `tokevo-auth`**, never in core.
2. **The gateway never touches a database.** `scripts/ci/verify-no-db-from-gateway.sh` checks it, and the gateway's `go.mod` has no database driver.
3. **Core never validates a caller's credential**, except on the telemetry ingest routes, which the gateway forwards with the caller's own key. Everywhere else the identity and the decision arrive in the delegation JWT. `verify-no-keycloak-import-in-core.sh` keeps identity-provider code out of core handlers.
4. **Services talk over HTTP with `contract.*` types.** No service reads another's tables.
5. **Core is a router.** Project-management, automation, bot and agent-pool features do not belong in it. This is a review rule; no import check enforces it.
6. Use `organization_id` on the wire, in tokens and in the database. `OrgID` is Go shorthand only. It is the top-level tenant boundary; do not add a separate `tenant_id`.
7. Client tokens carry no permission lists or role documents.
8. `contract` stays small: wire contracts and stable cross-service metadata only.

The import rules that `depguard` does enforce are in [coding-standards.md](../coding-standards.md#checks).

## Route surface

| Prefix | Target |
|---|---|
| `/api/auth/*`, `/auth/*`, OAuth discovery documents | auth |
| `/v1/me/identity`, `/v1/me/organizations`, `/v1/me/active-organization` | auth |
| `/v1/billing/*` | billing, only when `TOKEVO_BILLING_URL` is set |
| `/api/core/*` (rewritten to `/v1/*`), `/swagger`, `/api/swagger`, and everything else | core |

`/healthz`, `/readyz`, `/healthcheck` and `/.well-known/tokevo-authz-jwks.json` are answered by the gateway. Permissions per route are in the policy table: see [overview.md](./overview.md#2-route-policy-table).

## Auth internal APIs and the membership outbox

Core uses auth's service-token-protected routes under `/api/auth/internal/`:

| Surface | Routes |
|---|---|
| Membership and lifecycle (writes) | `organizations`, `organizations/{id}/members`, `organizations/lifecycle/{kind}`, `teams/{id}/owner`, `teams/{id}/members`, `scopes/purge` |
| Authorization reads | `principals/{id}/permission-snapshot`, `/scopes`, `/effective-permissions` |
| RBAC administration, forwarded from `/v1/admin/rbac/*` | `rbac/*` |
| Principals and users | `principals/register`, `users/*` |
| Provider API keys | `providers/{provider_id}/api-key` |
| Invitations and sign-in | `invites/*`, `org-invites/*`, `signin-settings`, `sso-connections/*`, `idp-sync/*` |

Membership writes go through a durable outbox. See [auth-single-source-of-truth.md](./auth-single-source-of-truth.md#the-write-path-membership-outbox).

## Database ownership

| Service | Schema | Migrations |
|---|---|---|
| gateway | None | None |
| auth | `tokevo_auth` (`TOKEVO_AUTH_DB_SCHEMA`) | On every boot. Not configurable, so a binary never runs against an older schema |
| core | `llm_api` (`TOKEVO_CORE_DB_SCHEMA`) | On boot when `AUTO_MIGRATE=true`, the default |
| billing | `tokevo_billing` | [Billing reference](../../../ee/docs/billing.md) |

The default setup uses one PostgreSQL instance with one schema per service. Each service has its own DSN, so the schemas can move to separate instances without an API change. Conventions are in [data-model.md](./data-model.md). If a local database holds a migration version your branch does not have, reset the volume or restore the file; do not add an empty placeholder migration.

## Billing's surfaces

Billing has four surfaces with four different credentials, and each one fails closed:

| Surface | Credential | Caller | When not configured |
|---|---|---|---|
| `/v1/billing/*` | Delegation JWT (`aud=tokevo-billing`, purpose `billing-access`) | The gateway, for a user | `TOKEVO_DELEGATION_JWKS_URL` unset: routes not registered |
| `/internal/v1/*` (authorizations, resolutions, late evidence, subject status) | Scoped service token | Core, directly | `TOKEVO_BILLING_INTERNAL_TOKENS` unset: routes not registered |
| `/internal/v1/ops/*` (inbox, replay, deposit reconcile, close and refund, refund orders, wallets, activation, fee schedules, disputes, freezes) | A **separate** service token | An operator, or core's relay | `TOKEVO_BILLING_OPS_TOKENS` unset: routes not registered |
| `/v1/billing/webhooks/<provider>` and `/v1/billing/checkout/*` | A provider **signature**; a **capability** in the link | Stripe or Airwallex; a browser returning from checkout | No webhook secret: that route is not mounted |

- The tokens are separate variables so that either can be rotated without breaking the other caller.
- The fourth row is public on purpose: a payment provider holds no Tokevo credential, and a redirected browser sends no `Authorization` header. Those routes are outside billing's identity group **and** marked `Public: true` in the gateway's table. Both halves are required.
- Core calls `/internal/v1/*` without a gateway hop because admission cannot afford one and there is no end user to delegate for.
- Core relays the ops surface to the platform console at `/v1/admin/billing/ops/*` (`services/core/internal/handlers/billingadmin`). It needs core's `TOKEVO_BILLING_OPS_TOKEN` to be one of billing's ops tokens, requires a `reason`, stamps `on_behalf_of` with the verified administrator, forwards other fields unchanged, and answers `503` when the token is unset.
- `TOKEVO_BILLING_DEPLOYMENT_BAND` must be `test` or `live` when a payment provider is configured. It is checked against the provider credentials at boot, and a mismatch stops the service.

How money moves inside billing, including deposits, reversals and freezes, is in the [billing reference](../../../ee/docs/billing.md), [ADR-0003](../../../ee/docs/adr/0003-ledger-grants-debt.md) and the [billing agent guide](../../../ee/services/billing/AGENTS.md).

### The status read before admission

Before core admits a billable request it reads `GET /internal/v1/subjects/{billing_subject_id}/status`. Admission is budgeted at one billing round trip, so one answer carries the activation state, the status lease and the balance. The payload is in the [status contract](../../../ee/docs/billing-internal-status-contract.md). These properties are required:

- **Core never computes the activation expiry.** `valid_until` is issued by billing, and an answer without it is refused.
- **The status lease is optional on the wire.** Without one, a free model is refused with `503` (AT-5), and the rest of the read still works.
- **Every non-2xx answer means "billing unavailable", including a `404`.** Reading "no wallet" as "not enrolled, continue unbilled" would stop charging an enforced organization during a routing mistake.
- **`status.not_after` never exceeds `activation.valid_until`** (AZ-35). Billing's lifetimes (`TOKEVO_BILLING_ACTIVATION_TTL_SECONDS`, `TOKEVO_BILLING_STATUS_LEASE_TTL_SECONDS`) and copies of core's limits (`TOKEVO_BILLING_PEER_CLOCK_SKEW_SECONDS`, `TOKEVO_BILLING_PEER_LEASE_CEILING_SECONDS`) are compared at boot. See [env.md](../reference/env.md).
- **Both expiries come from one anchor**, normalized to the second and sampled before the read, so they cannot differ by a fraction of a second.
- **`freeze_epoch` goes up on every freeze, unfreeze and debt crossing** (AZ-34). That invalidates outstanding leases without billing having to reach the replicas that hold them.
- **Every grant in an authorization answer carries `currency`**, including a replayed one. Core fails closed without it.

## Billing settlement (core-owned)

Core owns the metering half of billing; the billing service owns the ledger. The
protocol between them is [ADR-0001](../../../ee/docs/adr/0001-credit-authorization-protocol.md)
(credit authorization) and [ADR-0002](../../../ee/docs/adr/0002-attempt-admission-settlement.md)
(attempt lifecycle and settlement). This section is the **settlement** half — what core
commits when a request finishes, and how that reaches the peer.

### One transaction, on the request path

Settlement is the **synchronous tail of the request**, not a background job
(ADR-0002 AT-16/AT-17). One core transaction writes, atomically:

1. the attempt row to `SETTLED`, guarded on the settlement fence token it holds;
2. the settlement resolution — `CAPTURE`, `RELEASE` or `SHADOW_OBSERVATION` — with
   its four tagged money fields;
3. the `token_usage` row, keyed on `execution_id`, whose cost **is** the customer
   charge and nothing else (AT-30);
4. the usage-limit finalize;
5. the resolution envelope, appended to `billing_charge_outbox`.

`creditgate.Gate.Settle` is the single entry point for every producer. Never move
settlement into a fire-and-forget goroutine: a settlement lost in a restart is a charge
nobody can reconstruct or a hold nobody releases.

The settle context is derived with `context.WithoutCancel`, so a **client that
disconnects mid-stream cancels the response and not the settlement** (AT-21). The
tokens were generated and they are not free. It is bounded by
`TOKEVO_BILLING_SETTLE_PERSIST_TIMEOUT`.

### Three loops behind it

All three start in **every** deployment, including ones with billing disabled: a
job that only runs once billing is enabled is a job nobody has seen run, and
activation day is the worst time to discover a wiring mistake. Each is inert while
nothing settles.

| Job | What it does | Inert because |
|---|---|---|
| `billing-charge-dispatcher` | Claims due envelopes (`FOR UPDATE SKIP LOCKED` + an expiring, fenced claim) and `POST`s them to billing's `/internal/v1/authorizations/{id}/resolve`. Delivered **only** on a 2xx; exponential backoff; dead-letter queue after `TOKEVO_BILLING_CHARGE_MAX_ATTEMPTS` | no billing peer is configured, or nothing is pending. **Not** the activation ceiling: a resolution releases a hold billing is already holding, so a rollback to `DISABLED` must not strand it |
| `billing-settlement-finalizer` | Claims the settlement fence with a strictly higher token and resolves ABANDONED attempts — past `stale_after`, or UNCERTAIN. Prefers authoritative provider evidence, falls back to the child record committed before the outbound call, and at the evidence window's expiry releases at `EXPOSURE_ONLY` with a page (AT-36) | no attempt is past its `stale_after` and none is UNCERTAIN |
| `billing-settlement-reconciler` | Row-level check of every settled attempt against its resolution, envelope, observation and usage row, forward from a watermark | behind `TOKEVO_BILLING_RECONCILE_ENABLED` |

**Delivery is at-least-once; the charge is exactly-once.** The envelope is stored
whole and is immutable (AT-19a/AT-I11a), so every delivery, redrive and disaster
replay sends the identical bytes — and billing answers a redelivery with its stored
result rather than applying a second capture. Nothing re-derives a resolution at
delivery time, which is also what licenses ADR-0001 AZ-22a to evaluate fence
precedence *before* payload equality.

### Tables

| Table | Holds | Retention |
|---|---|---|
| `billing_charge_outbox` | one immutable resolution envelope per settled billable attempt, plus its dispatch state | prunable only once `dispatched_at` is set **and** it is older than the AZ-11 disaster-replay window. An undelivered or dead-lettered row is money owed and is never prunable |
| `billing_shadow_observations` | what a SHADOW/FREE attempt **would** have been charged. Never dispatched anywhere | with the attempt |
| `billing_settlement_repairs` | append-only audit of the operator verbs (redrive, park, requeue), each naming its actor and reason | permanent |
| *(constraints on existing tables)* | a post-dispatch attempt must carry `stale_after`; an authorization must be settleable; a settled `token_usage` row cannot be deleted or moved between rollup buckets; a cost correction reaches both aggregates | — |
| `billing_reconcile_watermark` | the singleton forward cursor of reconciliation | permanent |
| `billing_breaker_work` | AZ-29 trips owed by failed provider interactions (AT-14), committed **with** the settlement and discharged after it | until discharged; the row is the durable record and the drain is what retries |
| `token_usage_rollup_folds` | both halves of every rollup fold performed inside the declared usage-maintenance window, matched at COMMIT. Append-only | permanent — it is the audit trail of every mutation of the usage aggregates |

`billing_attempts` also carries four **analytics-attribution** columns
(`usage_user_id`, `usage_organization_id`, `usage_model`, `usage_provider`). The
finalizer writes the `token_usage` row from the attempt alone, so it needs them to
attribute that row. **No money decision reads them**; the subject is `billing_subject_id`.

### Metrics

Registered on core's own registry, scraped at `tokevo-core:9091`:

| Metric | Alert on |
|---|---|
| `tokevo_billing_charge_outbox_pending` | a rising backlog is a delivery problem |
| `tokevo_billing_charge_outbox_oldest_seconds` | one old row is a **stuck** resolution — a customer's hold standing on the billing side. An alert that can only see the count will not fire on this |
| `tokevo_billing_charge_outbox_dead_lettered` | money owed that needs a human. The per-row page fires once on entry; this is the standing depth |
| `tokevo_billing_attempts_uncertain` | AT-11 makes an UNCERTAIN attempt an open alert rather than a queue entry |
| `tokevo_billing_reconcile_inconsistent` | `-1` until the first pass runs, so "never ran" is distinguishable from "found nothing" |
| `tokevo_billing_reconcile_undelivered` | the reconciler's own view of outstanding envelopes |
| `tokevo_billing_breaker_work_pending` | AT-14 trips owed and not yet discharged. The per-row page fires when one trip fails; only the depth says whether the backlog is draining, and every row is a route that may be mispriced and is **still serving** |

### Operating notes

- **The reconciler's watermark only advances past rows it proved consistent.** One
  unrepaired row therefore pins the cursor and the alarm keeps firing — which is
  the difference between a reconciler and a report, and also means a discrepancy
  blocks progress until it is repaired.
- **A dead-lettered resolution comes back only through the audited redrive**, and
  the redrive is an admin route:

      GET  /v1/admin/billing/settlements/{execution_id}
      POST /v1/admin/billing/settlements/{execution_id}/repair
           {"action": "redrive" | "dead_letter" | "requeue_from_dlq", "reason": "..."}

  The ACTOR is taken from the verified principal and never from the body, and the
  audit row is written in the same transaction as the change — a log line afterwards
  is not a record, because a crash between the two leaves a repaired row with no
  repairer. A delivered resolution is terminal and the repair is refused. The GET
  exists because an operator deciding whether to redrive needs to see why the row
  stopped: redriving a malformed envelope twelve more times is not a repair.
- **The dispatcher's gate is "is a peer configured", not "is billing switched on".**
  A resolution releases or captures a hold billing is ALREADY holding, so gating it
  on the activation mode would let an operator rolling back to DISABLED during an
  incident strand every outstanding authorization for the duration of the rollback.
  The backlog gauges are read on the skipped pass too, so a deployment that cannot
  deliver does not look identical to an idle one.
- **An UNCERTAIN attempt with no evidence inside its window is left alone**, on
  purpose: settling it would turn every transient provider outage into a wave of
  platform-absorbed releases.
- **No provider in this build is queryable.** None of core's provider clients
  exposes a "what did interaction X cost" surface, so the finalizer's authoritative
  source answers "not queryable" every time and the child record is used, recorded
  as `PARTIAL` evidence (AT-26). The seam exists for the first provider that has one.
- **The finalizer only touches ABANDONED attempts.** `PROVIDER_ACCEPTED` is the
  normal state of a live streaming request and holds no lease, so the candidate query
  is bounded by `stale_after` (`max_request_duration + clock_skew`, written on the
  DISPATCHING edge). Without that bound the finalizer would claim in-flight requests'
  fences on its own timer and settle them from the child record's partial figures
  while the handler that watched the generation was fenced out.
- **A failed provider's own cost does not reach the LEDGER** (known limitation),
  but it does reach the BREAKER. AT-14 makes that cost platform loss, and the
  ADR-0001 resolution carries one rated figure with AT-28 tying every other money
  field to it — so there is no wire field a second interaction's cost can occupy,
  and transmitting it needs a linked per-child loss effect on the billing side.
  Core does the part it owns: if a failed interaction ALONE exceeded the hold, its
  own `(route, provider, pricing_version)` triple owes a trip. Without that, a
  primary that keeps failing expensively would accumulate loss with nothing to stop it.
  The cost itself stays queryable on `billing_attempt_providers`.

  **The owed trip is committed with the settlement; the doing of it is not.** The
  row goes into `billing_breaker_work` inside the settle transaction, keyed on
  `(execution_id, child_seq)` so a retried settlement owes one trip, and the
  finalizer loop drains it on its own bounded deadline. Performing the trip *inside*
  the transaction would hold a customer's authorization hostage to another route's
  protection; performing it *after* the commit would lose it in a crash.
  `tokevo_billing_breaker_work_pending` is the standing depth; every row in it is
  a route that may be mispriced and is still serving.

### The usage-maintenance window — a release dependency

`token_usage` and its two rollups are a financial record: a
settled row is sealed and immutable, a bucket cannot be moved, its totals cannot be
edited, and neither can be deleted or fabricated. Exactly one operation mutates that
record legitimately — the admin **legacy-user merge** (`POST /v1/admin/users/merge`),
which re-points a duplicate account's history onto the surviving one. It declares
itself with the transaction-local setting `tokevo.usage_maintenance = 'on'`, and the
guards grant it the narrowest thing that lets it work: an owner change on a usage row
(whitelisted, so any column added later is protected on the day it is added), an owner
change on a bucket, and a **fold** — a growth on one bucket paired with the removal of
another. The period, the model, the provider, the project, the organisation, the cost,
the seal, the execution id and the row's identity are all outside the window, and no
direct bucket INSERT is inside it.

**A fold has to conserve, and that is checked at COMMIT.** "A total may grow" and "a
bucket with a sibling may go" are row-local rules, and a pair of row-local rules is not
a conservation law: they would still permit deleting a source nothing had absorbed, or
growing a destination by less than the source and pocketing the difference. So both
halves are recorded in `token_usage_rollup_folds` as they happen and a deferred
constraint trigger requires each removal to be matched by a growth on the same bucket
identity whose delta equals the removed totals **exactly, on every total**. The table
is append-only and is also the audit trail of every mutation of the aggregates.

**The declaration alone is not a security boundary.** Any session holding the runtime
role can set the flag, and in a single-role deployment that role also owns the guards.
There, the guards protect against *mistakes*, not against someone holding the
application's database credentials. The role boundary closes that gap in two halves.

*What the schema ships.* `merge_legacy_user_usage(legacy, surviving)` is a `SECURITY
DEFINER` procedure that owns every maintenance write, the `token_usage` re-point and
both folds. It declares the window as a **function attribute**, so the setting is
restored on every exit path. `POST /v1/admin/users/merge` calls it.
`usage_maintenance_declared()` honours the flag only when `current_user` is the
procedure's owner, so a declaration proves *where* it was made.

*What a database administrator does.* `install_usage_maintenance_boundary(owner_role,
runtime_role)` moves the protected tables (`usage_maintenance_tables()`) and every guard
function to the owner, makes the writing functions (`usage_maintenance_definer_functions()`)
`SECURITY DEFINER` under it, with `search_path = pg_catalog, pg_temp` and no PUBLIC
execute, and revokes the maintenance verbs at table *and* column level. It **refuses**
when the runtime is a superuser, holds `CREATEROLE`, is a `MEMBER` of the owner
(`MEMBER`, not `USAGE`: a NOINHERIT membership can still `SET ROLE`), owns the schema,
holds `CREATE` on the schema, or when an unexpected function has a guard's name. Each of
those would verify green and enforce nothing. The exact commands are in
[the activation runbook](../../../ee/docs/billing-activation-runbook.md#2-the-usage-maintenance-role-boundary).

*What is revoked.* The runtime still inserts into `token_usage` on the hot path and
updates it to seal a settlement. It loses `DELETE` on `token_usage`, and **all** writes
on `token_usage_5min`, `token_usage_daily` and `token_usage_rollup_folds`, which only the
owner's functions and triggers write.

*What a deploy asserts.* `SELECT llm_api.usage_maintenance_boundary_installed('<runtime
role>')` is the gate; `SELECT * FROM llm_api.usage_maintenance_boundary('<runtime
role>')` is the report per property. It covers role shapes, schema ownership and
`CREATE`, verbs at column and table level, ownership of the tables and guards, guard
overloads, the definer flags and pinned paths, and that every guard trigger is present
and enabled. Both say `false` in a single-role deployment, on purpose. The permission
tests connect **as the runtime role** (a `SET ROLE` is authorized against `session_user`
and would prove nothing) and are in
`services/core/internal/infra/database/migrationtest/migration_000080_test.go`.

*The operational cost.* Once installed, core's `AUTO_MIGRATE` can no longer `ALTER` the
protected tables. Either run migrations as a role that is a member of the owner, or
bracket the change with `uninstall_usage_maintenance_boundary` and
`install_usage_maintenance_boundary`. The uninstall raises a `WARNING` naming what is off.

## Running and observing the services

Compose layout, ports, metrics, dashboards and alert rules are in [infra.md](../reference/infra.md). A deployment on another orchestrator must model every service, keep the gateway as the only public backend endpoint, and set the service URLs; see [deployment.md](../deployment.md).

All services use `contract/serviceruntime` for structured logs, a Prometheus registry on a private port, OpenTelemetry traces with W3C propagation, and optional Pyroscope profiling (`PYROSCOPE_*`, off by default). `/debug/pprof` is never public: when `PPROF_ENABLED` is set it binds to `127.0.0.1:6060` unless `PPROF_ADDR` says otherwise.
