# Backend agent guide

Rules for `tokevo-services/`. Read the [root guide](../AGENTS.md) first. Billing has its own guide: [ee/services/billing/AGENTS.md](../ee/services/billing/AGENTS.md).

Tokevo is an AI model router. The backend is not a project-management or agent-orchestration platform; do not add such packages.

Paths below are relative to `tokevo-services/`. For how the parts fit, read the [architecture document](../docs/architecture.md), then the topic you need from the [documentation index](docs/README.md).

## Commands

```bash
make fmt lint test                 # what CI requires for a backend change
go -C services/core test ./...     # one module: contract, gateway, auth, core or lite
make build                         # gateway, core, auth and billing
make swagger-all                   # after changing API annotations
make gormgen                       # after changing a database schema type
make -C services wire              # after changing dependency injection
make test-e2e-all                  # against a running stack; skips what it has no settings for
```

`make lint` runs `go vet`, the route, header, import, billing-class and API document checks in `services/tools`, and the shell checks in `scripts/ci/verify-*.sh`.

## Rules

Code and reviews cite these numbers. Do not renumber them.

### R1: Clean architecture

Domain packages never import HTTP or database packages. The domain defines interfaces and infrastructure implements them. Handlers convert requests and call domain services; they hold no business logic.

### R2: No secrets in code

Secrets come from the environment and are validated when it is loaded.

### R3: Validate input

Every handler validates its input before calling a service.

### R4: Errors carry an id

Create an error where it happens with `platformerrors.NewError(ctx, layer, type, msg, err, uuid)` and a new UUID. Routes map it with `responses.HandleError(c, err)`.

### R5: Immutable frontend state

Zustand updates return new objects: `set(state => ({ ...state, x: y }))`.

### R6: Migrations only move forward

- Schema changes are files in `services/core/migrations/`, `services/auth/migrations/` or `ee/services/billing/migrations/`. Core applies them on start when `AUTO_MIGRATE=true`; auth and billing always do.
- Take the next number after checking the tree and open pull requests. Never reuse a number and never edit a migration that has shipped. A file numbered below what a database already applied never runs there, without an error, even though it passes CI on an empty database.
- Start a migration on a populated table with `SET lock_timeout = '5s';` and make it safe to run again. Services wait for migrations when they start, so a blocked one stops the service.
- Write table names as `{{SCHEMA}}.table_name`.

### R7: Permissions, not roles

- Protected routes check a typed permission. Never check a role name, an email or a database column.
- Auth is the only role store. Core and billing use the verified gateway token or a snapshot read from auth.
- Scopes are `platform`, `org` and `team`, and nothing else. Usage limits have their own, separate scopes.
- Roles are fixed: `owner`, `admin`, `member`, and `billing_admin` at organization scope. There is no `manager` role, and custom roles are refused with `role_model_frozen`.
- Platform standing never satisfies an organization check, and that rule has no setting. Decide which side a new admin route belongs to: `/v1/admin/organizations/*` for the platform, `/v1/admin/active-org/*` for an organization.
- `/v1/admin/rbac` is reachable from both sides, so its handlers must authorize each target (`handlers/people/rbac/authority.go`).
- A new permission needs a place that enforces it, a row in an auth migration, a constant in `services/core/internal/domain/people/rbac/permissions.go`, and an entry in both apps' stores.

Reference: [roles and permissions](docs/architecture/rbac.md).

### R8: Every scope keeps an owner

A change that would remove the last owner returns `409 owner_floor`. The check lives in membership removal, membership disabling, role revocation, roster changes and assignment expiry; a new way to change an owner needs the same check. To replace the only owner, use the ownership transfer, which promotes before it demotes. Never write `rbac_assignments` directly.

### R9: Interface checks use permissions

Use a permission, never a role comparison: `useOrgPermission(PlatformPermissions.…, organizationId)` in `tokevo-web`, `usePlatformPermission(PlatformPermissions.…)` in `tokevo-admin`. `tokevo-web` and `tokevo-admin` each have a copy of the permission store; keep both in step with auth. Code that writes through `/v1/admin/rbac/assignments` calls `notifyAdminWriteOccurred()`.

### R10: Backfills join through users

A migration that copies user references joins through `{{SCHEMA}}.users`, so a deleted user's leftover rows are dropped instead of breaking the migration.

### R11: Registered routes and a frozen API

- Register every route with `contract.Registrar.Register(...)` and a complete `RoutePolicy`. Direct `gin.GET` and similar calls fail the build.
- Add the matching entry to `services/gateway/internal/server/route_policies.go`. A route without one is forwarded with no permission check.
- Path parameters are specific and camelCase, such as `:mediaId`. `:id` is refused.
- Handlers read `contract.AuthorizedRequest`, never raw identity headers.
- A renamed path keeps a `308` redirect with `Deprecation: true` and a `Sunset` date at least six months away.
- The lists in `services/core/grandfather/` may only shrink.

`POST /v1/chat/completions`, `/v1/messages*` and `/v1/responses*` are frozen: path, method, authentication, bodies and event names. Three documented behaviours are allowed on them:

| Behaviour | When | Pinned by |
|---|---|---|
| Refusals in the route's own error format | `TOKEVO_CORE_INFERENCE_DIALECT_REFUSALS` names the route; off by default | `routes/v1/refusal_golden_test.go` |
| `426` for a WebSocket upgrade on `GET /v1/responses` | Always, so Codex falls back to HTTPS at once | `handlers/inference/responses/websocket_upgrade_test.go` |
| Core starts a silent stream | A `stream: true` provider sends no headers within `STREAM_EARLY_COMMIT_AFTER` (30 s; `0` turns it off) | `infra/inference/passthrough_commit_test.go` |

Reference: [URL rules](docs/architecture/url-pattern.md).

### R12: Code stays on its side of the split

| Service | Port | Owns |
|---|---|---|
| gateway | 8080 public, 9092 metrics | Credentials at the edge, route permissions, signed tokens. No database |
| core | 8090 private, 9091 metrics | Models, forwarding, usage, limits, jobs |
| auth | 8092 private, 9093 metrics | People, sessions, API keys, roles |
| billing | 8093 private, 9094 metrics | Money. Runs when switched on |

- Services meet only through `services/contract` types and HTTP. Core calls billing's `/internal/v1/*` with a service token; customers reach billing through the gateway.
- `services/tools/depguard/main.go` is the list of forbidden imports. Among them: core handlers may not import gateway code, `infra/auth` or the token verifier; the domain may not import infrastructure; only `stripegw` may import the Stripe SDK.
- Crossing a boundary needs a `contract` interface, or an exception approved in review.
- Payment webhooks and checkout returns are the only public billing routes. Each is an exact path, checked by a provider signature or a one-time value. Anything else under `/v1/billing/` needs a signed-in caller.

Reference: [service boundaries](docs/architecture/microservices.md).

## Common tasks

**Add a domain entity.** Write the entity, service and repository interface in `internal/domain/<area>/<name>/` ([areas](docs/architecture/overview.md#areas-of-core)); the database type in `internal/infra/database/dbschema/` with pointers where zero is a real value; the migration; the repository with `EtoD`/`DtoE` conversions; then the handler and route. Run `make -C services wire` and `make gormgen swagger lint`.

**Add an endpoint.** Write the `RoutePolicy`, register the route, add the gateway entry, validate input, call the domain service, return errors through `responses.HandleError`, and annotate for the API document.

**Add an admin page's endpoint.** Mount it under `/v1/admin/*`. Platform pages belong in `tokevo-admin`; an organization managing itself belongs in `tokevo-web`.

**Add a provider or model.** That is data: use the console, the setup page or `tokevo admin`. Code is needed only for a new API format or a provider that behaves differently, and belongs in `services/core/internal/infra/inference/`.

## Where things are

| Topic | Path |
|---|---|
| Gateway routes and permissions | `services/gateway/internal/server/route_policies.go` |
| Gateway proxy and token signing | `services/gateway/internal/server/server.go`, `services/gateway/internal/delegation/` |
| Auth routes and role engine | `services/auth/internal/http/`, `services/auth/internal/domain/rbac/` |
| Core start-up and jobs | `services/core/internal/bootstrap/runtime/` |
| Core routes | `services/core/internal/bootstrap/httpserver/routes/v1/` |
| Token check in core | `services/core/internal/handlers/platform/middleware/accept_gateway_jwt.go` |
| Request forwarding | `services/core/internal/handlers/inference/passthrough/`, `services/core/internal/infra/inference/` |
| Automatic routing | `services/core/internal/domain/routing/modelrouter/`, `handlers/inference/modelroute/` |
| Bring your own key | `services/core/internal/domain/routing/orgcredential/`, `handlers/inference/byokroute/` |
| Usage and analytics | `services/core/internal/domain/usage/{usagetracking,analytics,usageretention}/` |
| Shared route and token types | `services/contract/registry.go`, `services/contract/authz/delegation/` |
| Lite launcher | `services/lite/internal/launcher/` |

`domain/routing/accesspolicy` is not used by direct inference; only the `tokevo/auto` router reads it.

## Before you finish

- `make fmt lint test` passes, and new behaviour has a test.
- New routes are registered and present in the gateway table; new permissions are enforced somewhere.
- New files stay under 800 lines, and larger ones do not grow. TypeScript has no `any` and no `console.log`.
- The document that describes what you changed is up to date.
