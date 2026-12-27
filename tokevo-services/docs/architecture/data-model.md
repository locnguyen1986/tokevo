# Data model

Three schemas, on one PostgreSQL instance by default. Tokevo Lite has only the first two.

| Schema | Owner | Env override | Migrations |
|---|---|---|---|
| `llm_api` | tokevo-core | `TOKEVO_CORE_DB_SCHEMA` | `services/core/migrations/` (golang-migrate, run on boot when `AUTO_MIGRATE=true`) |
| `tokevo_auth` | tokevo-auth | `TOKEVO_AUTH_DB_SCHEMA` | `services/auth/migrations/` (always run on boot) |
| `tokevo_billing` | tokevo-billing | `TOKEVO_BILLING_DB_SCHEMA` | `ee/services/billing` (run on boot; plain SQL, no GORM). See the [billing reference](../../../ee/docs/billing.md) |

Core resolves the schema through a connection-level `search_path`, so GORM models normally carry no schema prefix. Migration SQL writes `{{SCHEMA}}.table_name`; `SchemaTemplateFS` (`services/core/internal/infra/database/migrate_template_fs.go`) substitutes the configured schema at load time.

GORM schema structs live in `services/core/internal/infra/database/dbschema/` and convert to domain entities via `EtoD()` (schema → domain) and `NewSchema*()` / `*DtoE()` (domain → schema). A few tables define their schema struct next to the domain instead (`usagelimits/model.go`, the token-usage repositories).

---

## Core tables (`llm_api`)

### Catalog — what the router can route to

| Table | Purpose |
|---|---|
| `providers` | One row per upstream provider. `kind` (openai, anthropic, azure_openai, …), `category` (`llm` or `image`), `base_url`, `endpoints` (jsonb), `encrypted_api_key` + `api_key_hint`, `active`, `is_moderated`, `last_synced_at` (every sync), `misses_counted_at` (the last sync that claimed the inbox miss count), `metadata`. `organization_id` is nullable and vestigial — these are the platform's providers. An organization's own keys are in `org_provider_credentials`. |
| `provider_models` | A model as offered by one provider: provider FK, upstream model id, display name, capability flags, pricing inputs, active flag. |
| `model_catalogs` | The catalog entry a client sees, decoupled from any one provider. |
| `model_aliases` | Other names for a catalog model. |
| `model_sell_prices`, `offering_costs` | Versioned prices and costs ([ADR-0011](../../../docs/adr/0011-prices-are-confirmed-and-versioned.md)). |
| `provider_discovered_models` | Models found by a sync, before an administrator adds them. |
| `model_router_policies`, `access_policies` | `tokevo/auto` routing and access policy. |
| `eval_runs` | Saved scores and costs of [evaluations](../reference/models.md#evaluations), without prompts or answers. |
| `connected_computers` | [Computers](../reference/connected-computers.md) that share a local model: owner, models and a hash of the secret. |
| `prompts`, `prompt_versions` | An organization's [prompts](../reference/prompts.md) and their versions. A version is never updated. |
| `org_projects`, `org_project_sources` | An organization's [projects](../reference/projects.md) and their tags and API keys. A source belongs to one project. |
| `org_spend_alert_emails` | One row for each day whose spending was unusual in an organization that asked for the email. |
| `org_weekly_emails` | One row for each weekly email: attempts, lease and which recipients were reached. |
| `org_provider_credentials`, `org_credential_models`, `org_model_prices`, `org_byok_settings` | [Bring your own key](../reference/byok.md). |
| `claude_pool_*` | [Claude Pool](../reference/claude-pool-operations.md) credentials and organization settings. |

Every provider is forwarded to the same way: `handlers/inference/passthrough` + `infra/inference` forward the request body byte-for-byte and stream the response back untransformed for chat completions, messages and responses alike.

### Chat surface

| Table | Purpose |
|---|---|
| `response_routes` | An id → provider index for the `/v1/responses` dialect. Tokevo forwards the Responses object graph rather than storing it; this table remembers only which provider minted a given response id, so a later retrieve/delete/cancel/input-items request for that id is forwarded to the same provider. |
| `media_objects` | Uploaded media metadata; bytes live in S3/MinIO or local storage. |

### Metering and limits

| Table | Purpose |
|---|---|
| `token_usage` | One row per metered call. It carries request-grade attribution and cost, and is [partitioned by month](../reference/usage-partitioning.md). It is **not** in the AutoMigrate registry: a new column needs an explicit migration. |
| `token_usage_5min`, `token_usage_daily` | Rollups behind the analytics endpoints. |
| `billing_*` | Core's half of settlement: attempts, outboxes, observations and repairs ([settlement](./microservices.md#billing-settlement-core-owned)). |
| `inference_capacity_*` | Shared concurrency, rate and cooldown state ([capacity](./cli-credentials-and-capacity.md#capacity-across-servers-and-keys)). |
| `usage_limit_policies` | Limit policy. `scope_kind ∈ {platform, organization, team, user, agent}`. Team/user policies are organization-anchored; `AncestorChain` (`domain/limits/usagelimits/hierarchy.go`) walks `team/user → organization → platform`, not department-parent ancestry. Legacy unanchored user policies match across organization contexts and are clamped by policies of each organization the user belongs to, plus platform policies. **This is not the RBAC scope model; see [rbac.md](./rbac.md).** |
| `usage_limit_windows` | Counters per policy, subject and period. |
| `usage_limit_reservations` | In-flight reservations so concurrent requests cannot both slip under a limit. |
| `usage_limit_window_adjustments`, `budget_events`, `notification_*` | Extend and reset log, alerts and their delivery ([budgets](./usage-budgets.md)). |
| `capture_*`, `guardrail_*`, `client_*`, `insights_*`, `usage_outcomes`, `workload_*`, `github_*` | Capture, guardrails, client telemetry, insights and outcomes; see the [reference index](../reference/README.md). |

### Identity, tenancy, config

Team hierarchy is a reporting structure, not an inherited budget or permission
tree. Current-subtree reporting may regroup old usage after a move; the stored
usage attribution is unchanged.

| Table | Purpose |
|---|---|
| `users` | Core-side **profile**, keyed by the same id auth mints. Auth is the id authority; core self-heals a missing row via `user.Service.ProvisionByID`. |
| `organizations`, `organization_members` | Tenancy. `organization_id` is the top-level tenant boundary — do not add a `tenant_id`. A roster row is only a seat while its user is live: every roster read joins `users.deleted_at IS NULL`, and no roster row points at a soft-deleted account (a recorded `organizations.owner_id` is left for the ownership-transfer path). |
| `teams`, `team_members` | An organization's grouping of its own members (core). A team may have a `parent_team_id` (five levels at most, materialized `ancestor_ids`) and carries a `kind_id` into `team_kinds` (system Department / Sub-department / Team plus per-organization labels); names are unique among live siblings, `(organization_id, parent, slug)`; `owner_id` mirrors `organizations.owner_id`, and the RBAC owner floor for the matching `team` scope lives in tokevo-auth. See [rbac.md](./rbac.md#the-team-scope). |
| `api_keys`, `refresh_tokens` | Unused since auth took over identity. `auth-backfill` copies them on an install from before that. |
| `invite_requests` | Legacy core-side invites. Auth owns the canonical `tokevo_auth.invite_requests`; when `AUTH_SERVICE_URL` + token are set, the internal/invited gate reads auth instead. |
| `auth_sync_outbox` | Durable queue: core appends membership facts, `AuthSyncDispatcherJob` delivers them to auth. |
| `domain_mappings` | Email-domain → organization auto-join rules. |
| `admin_config` | Curated non-secret startup overrides; config writes require a core restart. |

---

## Auth tables (`tokevo_auth`)

Full reference: [rbac.md](./rbac.md) and [auth-single-source-of-truth.md](./auth-single-source-of-truth.md).

| Table | Purpose |
|---|---|
| `users`, `organizations`, memberships | The id authority. Auth mints every principal id. |
| `refresh_tokens` | Sign-in sessions. They belong to the account, not to an organization. `sessions` exists in the schema but nothing writes it. |
| `api_keys` | Canonical API keys. `allowed_ips` lists the addresses a key may be used from; empty means any. |
| `service_tokens` | Service-to-service credentials for the `/api/auth/internal/*` surface. |
| `invite_requests` | Canonical invites. |
| `cli_login_sessions` | Browser-approval CLI login. |
| `service_accounts` | [Agents](../reference/agents.md) and their backing principals. |
| `provider_api_keys` | Encrypted provider keys. |
| `sso_*`, `signin_settings`, `email_login_challenges`, `idp_sync_runs`, `local_*` | Sign-in methods and directory sync. |
| `second_factors`, `second_factor_recovery_codes` | [Authenticators](./auth.md#authenticator-codes): encrypted secret, last accepted time step, hashed recovery codes. |
| `mcp_*`, `application_delegations`, `directory_tokens`, `identity_events` | MCP access and [connected applications](../reference/connected-applications.md). |
| `rbac_role_definitions` | Roles at `platform`, `org` or `team` scope. |
| `rbac_permission_catalog` | Permission names, `scope.resource.action`. |
| `rbac_role_grants` | Role → permission junction. |
| `rbac_role_hierarchy` | RBAC1 inheritance edges (DAG, cycle-checked). |
| `rbac_assignments` | "Principal P holds role R at scope S" — the only place that fact lives. |
| `rbac_scope_role_grants` | Role attached to an entity; members inherit dynamically. |
| `rbac_audit_log` | Append-only policy-mutation history. |
| `rbac_meta` | Single row; `schema_version` is the `rbac_version` that drives exact cache invalidation. |

RBAC concepts:

- **Scope kinds**: `platform`, `org`, `team` — the auth baseline's `scope_kind` CHECK constraints admit nothing else. `team` carries a router-only permission set.
- **Principal kinds**: `user`, `api_key`, `service`.
- **System roles** have `is_system = true` and `organization_id IS NULL`; **custom roles** have `is_system = false` and an `organization_id`.
- `expires_at IS NULL` means permanent; expired rows are inert (every read filters them) and are swept periodically.
- Owner floor is enforced in auth's membership-sync store methods — violations surface as HTTP 409 `owner_floor`.

---

## Migration Conventions

- Location: `services/core/migrations/NNNNNN_description.{up,down}.sql` (the first is `000001_baseline`), embedded via `migrations.go`; auth and billing follow the same layout.
- Tool: **golang-migrate**.
- Write table references as `{{SCHEMA}}.table_name`.
- Migrations are monotone in practice — production never relies on a down-migration.
- `AUTO_MIGRATE=true` (default) applies pending migrations before the HTTP server accepts traffic. Auth applies its migrations unconditionally on boot.
- **R10:** a backfill that reads an existing relation must JOIN through `{{SCHEMA}}.users` so orphan FK references in older dumps are dropped by the join rather than tripping a constraint.

### Schema history

Each service starts from one `000001_baseline` migration that creates the whole current schema (core, auth and billing alike). Migration numbers above the current files, cited in some comments and runbooks, describe the history before the baseline. New schema changes are forward migrations numbered after the baseline.

---

## Conversion Patterns

```go
// Schema → Domain
func (u *User) EtoD() *user.User { ... }

// Domain → Schema
func NewSchemaUser(u *user.User) *User { ... }
func UserDtoE(u *user.User) *User { ... }
```

## Constraints and Conventions

- **Pointer types for fields whose zero value is meaningful** (`*bool`, `*int`). GORM skips zero values in `.Updates()`, so a plain `bool` can never be set back to `false`. See the `Provider.Active`, `Provider.IsModerated` fields for the pattern.
- Timestamps use `autoCreateTime` / `autoUpdateTime` on `BaseModel`.
- Soft deletes via `deleted_at` where applicable.
- `jsonb` columns use `datatypes.JSON`; PostgreSQL text arrays use `pq.StringArray`.
- Public identifiers are prefixed opaque strings (`public_id`) — never expose the numeric primary key on the wire.

## Repositories

One package per aggregate under `services/core/internal/infra/database/repository/`:

Each implements an interface **defined in the domain package** (`services/core/internal/domain/<name>/repository.go`) — `depguard` keeps the dependency pointing that way.
