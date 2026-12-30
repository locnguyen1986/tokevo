# RBAC architecture

Tokevo's role and permission engine lives in **tokevo-auth**: eight `rbac_*` tables in the `tokevo_auth` schema, one SQL permission resolution and an internal API gated by a service token. The gateway and core consume it. Core keeps RBAC types (`Scope`, `Snapshot`, permission constants) and per-request `Can()` checks; every snapshot comes from auth.

Related: [who owns, reads and writes what](./auth-single-source-of-truth.md), [routing-level enforcement](./url-pattern.md), [middleware](./middleware.md) and [how a request is authorized](./auth.md).

---

## The scope model: platform, org, team

| Scope | `scope_id` | Meaning |
|---|---|---|
| `platform` | `NULL` | Applies to every authenticated user of the deployment. |
| `org` | Required | Applies inside one organization. |
| `team` | Required | Applies inside one team, which belongs to exactly one organization. |

A principal (user, API key or service) holds assignments *at* a scope; "user" is not a scope. The `scope_kind` `CHECK` constraints admit exactly these three, and `contract.ScopeKind` adds only `none` and the invalid zero value. Tokevo is a router with no per-entity resources, so do not add other scope kinds, nor permissions like `platform.projects.*`, `platform.teams.*`, `*.mcp_tools.manage` or `*.agent_pool.manage`.

**There is no inheritance between scopes.** A platform admin is not implicitly an org admin. Teams can be nested in core, but a role at one team gives nothing at its child teams: auth does not read core's team tree.

> Usage limits are a separate model. `usage_limit_policies.scope_kind` has `platform`, `organization`, `team`, `user` and `agent` scopes; see [usage-budgets.md](./usage-budgets.md).

### The `team` scope

A team groups an organization's own members, mainly to attribute spend. It has five permissions (`team.view`, `team.admin`, `team.transfer_ownership`, `team.members.view`, `team.usage.view`) and none may be added. Core's tables are `teams` and `team_members`.

The admins of the owning organization administer its teams through `scopedAdminFallback`, which reads `org.admin` at the **resolved** organization. Without it an org admin could create a team and be locked out of it. Platform standing, or admin of another organization, gives nothing.

---

## Role ranks

System roles are `owner`, `admin` and `member` at every scope, plus `billing_admin` at org scope only.

| Role | Rank score | Description |
|---|---|---|
| `owner` | 4 | Full control, including ownership transfer and `delete`. |
| `admin` | 3 | Operational control without ownership transfer. |
| `member` | 1 | Read access plus collaborative writes. |
| `billing_admin` | none | **Org scope only.** Exactly `org.billing.view`, `org.billing.manage` and `org.usage_limits.manage`: no members, settings or model configuration. A lateral delegation role, not a rank. |
| custom | 0 | Legacy definitions may exist. Creating a custom or derived role is refused with `409 role_model_frozen`. |

- There is no `manager` role and no agent role. Do not add them; a team's agents are managed through `team.admin`.
- An agent key holds no permission, with one exception in auth's `authorize.go`: it may report its own runs and outcomes (`org.outcomes.report`) in its own organization, as every member may. It cannot verify them or read those of others.
- The effective role at a scope is the highest-ranked assignment held there (`RoleName.Rank()`, `Snapshot.Resolve()`).
- **The roster and RBAC vocabularies differ on purpose.** Core's `organization.Role` declares `admin`, `billing_admin` and `member`, without `RoleOwner`: the mirror writes roster role `admin` while conferring the RBAC role `owner`. "Who owns org X" is answered by auth's `rbac_assignments` and core's `organizations.owner_id` mirror, never by a roster row's `role`. Use `AtLeastAdmin()`. The `ck_organization_members_role` CHECK still admits `'owner'` for older rows.
- `team_members` holds `owner`, `admin` and `member` only.

---

## Storage

All tables live in the **`tokevo_auth` schema**, created and seeded by auth's `000001_baseline` migration. Core has **no** `rbac_*` tables.

| Table | Purpose |
|---|---|
| `rbac_role_definitions` | System and legacy custom roles, with `scope_kind` and `is_system`. Natural key `(scope_kind, name)`. |
| `rbac_permission_catalog` | Permission names in `scope.resource.action` form. Natural key `name`. |
| `rbac_role_grants` | Role-to-permission grants. |
| `rbac_role_hierarchy` | Role inheritance edges (DAG). |
| `rbac_assignments` | Direct role assignment to one principal. |
| `rbac_scope_role_grants` | Role attached to an entity, inherited by its members. |
| `rbac_audit_log` | Append-only audit of RBAC writes. |
| `rbac_meta` | `schema_version`, the platform-wide `rbac_version` that invalidates consumer caches. |

What the `rbac_assignments` columns mean:

| Column | Description |
|---|---|
| `public_id` | Stable external ID (`rba_*`); deletes use it |
| `principal_kind`, `principal_id` | `user`, `api_key` or `service`, and the auth principal id (a string on the wire) |
| `role_id` | FK to `rbac_role_definitions`: the **source of truth** |
| `role_code` | Derived from `role_id` by a trigger. Never write it |
| `scope_kind`, `scope_id` | `scope_id` is `NULL` exactly for `platform` (CHECK) |
| `organization_id` | Denormalized org context for per-org custom roles |
| `granted_by_user_id`, `granted_at` | Who granted it, and when |
| `expires_at` | Optional. Expired rows are inert and swept, within the [owner floor](#owner-floor-enforcement). Refused on an Owner or platform-admin assignment |

---

## Permission resolution

One SQL resolution in auth (`Store.PermissionSnapshot`) answers everything:

1. **Direct assignments**: live `rbac_assignments` rows of the principal,
2. **plus entity-attached grants**: live `rbac_scope_role_grants` at any scope where the principal holds a live assignment (platform grants apply to everyone),
3. with role permissions expanded through the **recursive inheritance closure** (`roleClosureCTE`).

The result maps `scopeKey → permission → true` and carries the `rbac_meta.schema_version` it was computed at. It backs:

- the gateway's per-request gate (`POST /api/auth/authorize`),
- `GET /api/auth/internal/principals/{id}/permission-snapshot`: core's request snapshot,
- `GET /api/auth/internal/principals/{id}/scopes`: bulk row-filter reads (`{scope_ids, admin_org_ids, platform_admin, rbac_version}`),
- `Store.IsPlatformAdmin`: the platform-scope check for `admin.users.manage`, `admin.workspace.manage` or `org.admin`, which feeds `is_admin` on `/v1/me/identity`.

### Who caches what

- **Gateway**: nothing. Every permission route calls auth; the returned `rbac_version` goes into the delegation JWT as `tokevo.snapshot.version`.
- **Core**: `infra/auth.AccessClient` caches snapshots by user and scope answers by `(user, scope kind, permission)` in memory. An entry is **exact** when its `rbac_version` is at least the version in the request's JWT. Callers without a version (background jobs) use a short TTL. When auth is down the client serves the last good answer: revocations may apply late, grants are never invented.
- **Per request**: `middleware.LoadAccessIntoContext` stores the `*rbac.Snapshot` on the context (anonymous gets an empty one, an API key gets the key snapshot of [auth.md](./auth.md#api-key-authentication)). `Snapshot.Can(scope, permission)` is one map lookup.

Every policy mutation in auth bumps `rbac_meta.schema_version` in the same transaction, so caches are invalidated exactly on the next request. A sweeper deletes expired rows, which every read already ignores.

---

## Assigning a role to a principal

Core's `/v1/admin/rbac/*` handlers are thin forwarders onto auth's internal RBAC API (`RBACAdmin` port → `infra/auth.RBACAdminClient`).

| Action | Endpoint | Notes |
|---|---|---|
| List assignments at a scope | `GET /v1/admin/rbac/assignments?scope_kind=org&scope_id=7` | Omit `scope_id` for `platform`. |
| Grant a role | `POST /v1/admin/rbac/assignments` | Forwards to `POST /api/auth/internal/rbac/assignments`. |
| Revoke a role | `DELETE /v1/admin/rbac/assignments/:assignmentId` | |
| List one principal's assignments | `GET /v1/admin/rbac/principals/user/42/assignments` | Users and API keys. |
| Read effective permissions | `GET /v1/admin/rbac/principals/user/42/effective-permissions` | Includes inherited permissions. |

```json
{
  "principal_kind": "user",
  "principal_id": 42,
  "role_id": 17,
  "scope_kind": "org",
  "scope_id": 7,
  "reason": "make user an org admin"
}
```

**Organization membership does not go through this API.** Adding or removing a member puts an `org.member.upsert` or `org.member.remove` fact on the auth-sync outbox. The dispatcher delivers it to `/api/auth/internal/organizations/{id}/members[/{userId}]`, where auth replaces the org-scope assignment. See [the write path](./auth-single-source-of-truth.md#the-write-path-membership-outbox).

---

## Scope role grants (entity-attached roles)

`rbac_scope_role_grants` attaches a role to a scope, so every current and future member inherits it. Use it at `platform` (everyone) or at one `org`.

| Action | Endpoint |
|---|---|
| List | `GET /v1/admin/rbac/scope-role-grants?scope_kind=org&scope_id=7` |
| Attach | `POST /v1/admin/rbac/scope-role-grants` |
| Detach | `DELETE /v1/admin/rbac/scope-role-grants/:grantId` |

- Core's public route accepts `platform` and `org`; auth's internal API also accepts `team`. Platform grants omit `scope_id`, the others require it.
- The role must exist and have the same `scope_kind`. A duplicate (same role, same scope) is rejected.
- Only principals with a **live direct assignment** at that scope inherit the grant. A platform grant reaches every authenticated user.
- API keys do not inherit scope role grants.

---

## Owner Floor Enforcement

**Invariant (R8, [AGENTS.md](../../AGENTS.md)):** every `platform`, `org` and `team` scope keeps at least one healthy Owner: live, unexpired and, for `org` and `team`, with a membership in that organization that is not disabled. Five sites, all in auth's `repository/postgres/`, check it. A new way to change an owner assignment needs its own check.

| # | Site | File | Why |
|---|---|---|---|
| 1 | Membership removal (`removePrincipalAtScope` / `SyncOrgMemberRemoval`) | `membership_sync.go` | |
| 2 | RBAC revoke (`Store.Revoke`) | `rbac_admin.go` | |
| 3 | Roster role replacement (`SyncMembershipMirror`) | `org_sync.go` | `owner` → `member` is a demotion |
| 4 | The expiry sweep (`sweepOwnerFloorGuard`) | `scope_role_grants.go` | An expiry has no transaction to intercept, so guarded rows are skipped and reported |
| 5 | Membership disable (`SyncMembershipState`) | `membership_state.go` | A disabled owner stops counting, for the organization and every team under it |

- A refusal is `rbac.ErrScopeOwnerFloor` (`ErrLastPlatformAdminFloor` at platform scope): **HTTP 409, code `owner_floor`**. Core's outbox dispatcher treats it as permanent: it records it in `auth_sync_outbox.last_error`, skips it and moves on.
- Site 5 answers `last_team_owner` for a team and `owner_floor` for the organization, and core undoes its roster write. `lockScopeOwners` locks the owner rows and counts the healthy ones in a second statement (READ COMMITTED is enforced), so of two owners disabled at once at most one succeeds.
- Member sync **never demotes an Owner**. `SyncTeamMember` leaves a current owner untouched *and returns success*, so a promote-then-demote through the member path silently skips the demote. Use the transfer endpoint.
- `TransferOwnership` (`POST /api/auth/internal/rbac/transfer-ownership`) promotes first, then demotes the previous owner to `admin`, in one transaction. Platform-scope transfers are rejected; platform ownership is seed-only. Org ownership goes through `organization.Service.SetOrganizationOwner`, which also updates `organizations.owner_id`.
- Deleting an entity purges its scope through `POST /api/auth/internal/scopes/purge` (`PurgeScopeAssignments`). Platform is never purgeable.
- **At `platform` the floor counts administrators.** It counts assignments that carry `admin.users.manage`, `admin.workspace.manage` or `org.admin`, so the last platform Owner may be revoked while an Admin remains.

**Never write `rbac_assignments` directly.** Use the admin API or the membership-sync endpoints, so floor checks, audit and version bumps run.

---

## Bootstrapping the first administrator

1. **`SYSTEM_ADMIN_EMAIL`** (read by tokevo-auth). At every start, `seedPlatformOwners` grants a durable `platform/owner` assignment to each listed operator who has a `users` row with that address verified. Operators who never signed in are skipped and logged.
2. **Allowlist short-circuit.** The authorize gate and `is_admin` on `/v1/me/identity` honour the same list directly (`isAllowlistedAdmin`), so a listed operator is an admin before the durable grant exists. The address must be verified: an identity provider that sends `email_verified` false, or omits it, gives neither. Auth's tokens carry `roles:["admin"]` for these users, which core's `RequireAdmin` accepts; core never reads the list.
3. **Promotion in the console**, through `POST /v1/admin/rbac/assignments`.

Every new auth user also receives the **platform Member baseline** (`ensurePlatformMember`).

---

## Role hierarchy (RBAC1)

`rbac_role_hierarchy` holds `role_id → inherits_from_role_id` edges, and a role gains the permissions of every ancestor. It supports stored definitions only: it does not reopen custom-role creation, and system roles cannot become derived roles.

| Action | Public endpoint | Auth internal endpoint |
|---|---|---|
| Add a parent role | `POST /v1/admin/rbac/roles/:roleId/inherits` | `POST /api/auth/internal/rbac/roles/{id}/inheritance` |
| Remove a parent role | `DELETE /v1/admin/rbac/roles/:roleId/inherits/:parentRoleId` | `DELETE /api/auth/internal/rbac/roles/{id}/inheritance/{parentId}` |

Both roles must exist and share a `scope_kind`, and the child must be a custom role. A cycle is refused with **HTTP 409, code `hierarchy_cycle`** (`ErrRoleHierarchyCycle`). Every change bumps the RBAC version and writes an audit row.

---

## Permission catalog

Sources of truth: `services/auth/migrations/000001_baseline.up.sql` (catalog, system roles, grants), `services/core/internal/domain/people/rbac/permissions.go` (Go constants) and `manifest.go` beside it (generated call sites, `make rbac-manifest`).

**27 permissions: 9 at platform scope, 13 at org scope, 5 at team scope.** Names follow `<scope>.<resource>.<action>`; `admin.*` is also platform scope. Gate with a typed constant, never a raw string.

### Platform scope (9)

| Constant | Permission | Used when |
| --- | --- | --- |
| `PermPlatformMembersInvite` | `platform.members.invite` | Inviting users into the platform or default organization. |
| `PermPlatformMembersManageRoles` | `platform.members.manage_roles` | Changing a platform member's role. |
| `PermPlatformMembersView` | `platform.members.view` | Viewing platform member lists. |
| `PermPlatformOrganizationView` | `platform.organization.view` | Opening the platform-management and platform-settings route groups. |
| `PermAdminInvitesManage` | `admin.invites.manage` | Managing invite requests. |
| `PermAdminModelsManage` | `admin.models.manage` | Providers, provider models and catalogs (`/v1/admin/providers`, `/v1/admin/models`). |
| `PermAdminSettingsManage` | `admin.settings.manage` | Global settings. |
| `PermAdminUsersManage` | `admin.users.manage` | Users (`/v1/admin/users`); satisfies `IsCentralPlatformAdmin`. |
| `PermAdminWorkspaceManage` | `admin.workspace.manage` | Organization administration (`/v1/admin`, `/v1/admin/organizations`); satisfies `IsCentralPlatformAdmin`. |

### Organization scope (13)

| Constant | Permission | Used when |
| --- | --- | --- |
| `PermOrgAdmin` | `org.admin` | `/v1/admin/rbac/*` and `/v1/admin/active-org/*`. |
| `PermOrgMembersInvite` | `org.members.invite` | Inviting org members. |
| `PermOrgMembersView` | `org.members.view` | Viewing organization membership, team rosters and the agent list. |
| `PermOrgModelsManage` | `org.models.manage` | The organization's model configuration and bring-your-own-key internal prices (`/v1/admin/active-org/model-prices`). |
| `PermOrgAgentsManage` | `org.agents.manage` | Every agent of the organization and its keys (owner and admin). `team.admin` at the exact team also manages a team-owned agent. Enforced in auth's `/auth/service-accounts*` handlers (`serviceaccount.Authority`). |
| `PermOrgProvidersManage` | `org.providers.manage` | Bring your own key (owner and admin): keys, mappings, routing and templates (`/v1/admin/active-org/provider-credentials`, `/v1/admin/active-org/byok-templates`). Management-class only. |
| `PermOrgTransferOwnership` | `org.transfer_ownership` | Transferring organization ownership. |
| `PermOrgUsageLimitsManage` | `org.usage_limits.manage` | `/v1/admin/active-org/usage*`: usage-limit policies and scoped analytics. Also `GET /auth/api-keys/agents?scope=org`. |
| `PermOrgBillingView` | `org.billing.view` | `/v1/billing/*` reads, at the gateway, and `GET /v1/admin/active-org/byok/usage`, in core. Owner, admin and `billing_admin`. |
| *(none)* | `org.billing.manage` | Anything on `/v1/billing/*` that moves money, at the gateway. Granted to `billing_admin` too. |
| `PermOrgOutcomesReport`, `PermOrgOutcomesVerify` | `org.outcomes.report`, `org.outcomes.verify` | Outcome reporting and verification (`/v1/outcomes`, `/v1/workload-runs`, `/v1/workload-experiments`); see [value-outcomes](../reference/value-outcomes.md). |
| *(none)* | `org.delete` | Seeded and grantable. Add the constant when you first gate a route on it. |

### Team scope (5)

`team.admin`, `team.view`, `team.members.view`, `team.usage.view`, `team.transfer_ownership`. Directory reads use `org.members.view`, and team management needs `org.admin`. Team usage and the default team of a personal key also check the named team and live access. Platform standing gives no tenant authority.

**Do not add finer permissions** such as `org.members.manage_roles`, `org.members.remove`, `org.settings.*`, `team.delete`, `team.members.invite`, `team.members.remove`, `team.settings.*` or `team.update`: `org.admin` already gates those routes, so the finer check would never run.

---

## Role administration routes

| Action | Endpoint |
|---|---|
| List roles | `GET /v1/admin/rbac/roles?scope_kind=org` |
| Create a custom role: always `409 role_model_frozen` | `POST /v1/admin/rbac/roles` |
| Update / delete a legacy custom role | `PUT` / `DELETE /v1/admin/rbac/roles/:roleId` |
| List permissions | `GET /v1/admin/rbac/permissions` |
| Which roles hold a permission | `GET /v1/admin/rbac/permissions/:permissionId/roles` |
| Audit log | `GET /v1/admin/rbac/audit` |

---

## People and permission checks in the web apps

Customer People lives at `/people/members` (access, usage and invitations) and `/people/teams`; older addresses redirect there.

| Action | Needs |
|---|---|
| Read the directory and team rosters of the active organization | `org.members.view` |
| Invitations, role changes, membership writes, team create, move, retype, archive and delete | `org.admin` |
| Change, disable or remove an admin, or promote to admin | The owner (403 `owner_required`), through core's `authorizeMemberMutation` |
| List suspended accounts (`GET /v1/admin/active-org/members/suspended`) | `org.admin` |

- Nobody acts on themselves, and the owner row moves only by transfer. A role on one team stays on that team.
- Rosters list live users only. The organization roster also leaves out accounts that auth has suspended.
- **Disabling a membership** sets its `status` to `disabled`. RBAC then skips the person's grants at that organization and its teams but keeps the rows; keys bound to the organization are disabled with a reason, so re-enable restores only those. The person stays signed in for other organizations. The change reaches auth as a state fact without a role, so it never overwrites a concurrent role change.
- Core answers each membership write 200 after auth applied it, 202 `pending` when auth did not acknowledge within 5 s, and 409 with auth's code when auth refused.
- Billing administrators keep billing and limit access, without directory access.

Cross-tenant administration stays in `tokevo-admin`. `/v1/admin/organizations/:id/claude-pool` needs `admin.workspace.manage` at platform scope; an organization grant cannot satisfy an `admin.*` or `platform.*` check. The pool's deployment switch and encryption configuration decide separately whether pooled credentials can be registered and used.

### Frontend permission gates

- `tokevo-web`: `useOrgPermission(PlatformPermissions.…, organizationId)`, with `PlatformPermissions` from `tokevo-web/src/stores/platform-rbac-store.ts`. It reads the active organization's bucket, never a set flattened across organizations.
- `tokevo-admin`: `usePlatformPermission(PlatformPermissions.…)`.
- `tokevo-web/src/stores/admin-store.ts` reads `/v1/me/permissions` again when the tab regains focus after at least a minute, when another tab reports a change through a `storage` event, and on `notifyAdminWriteOccurred()`. Call that after any write that can change a role or grant. When the re-read fails, the last known permissions stay in use; the backend still decides every request.

---

## Key Files

| File | Purpose |
|---|---|
| `services/auth/internal/repository/postgres/store.go` | `PermissionSnapshot` (the engine), `IsPlatformAdmin`, `UpsertUser` + Member baseline |
| `services/auth/internal/repository/postgres/membership_sync.go` | Membership-driven writes, replace-at-scope, owner floor (R8) |
| `services/auth/internal/repository/postgres/rbac_admin.go` / `rbac_admin_ext.go` | Admin CRUD, `roleClosureCTE`, hierarchy, `TransferOwnership`, `ReassignPrincipalGrants` |
| `services/auth/internal/repository/postgres/scope_role_grants.go` | Attach/detach/list, `SweepExpiredGrants` |
| `services/auth/internal/domain/rbac/admin.go` | Scope-kind validation, assignment/role DTOs, error vocabulary |
| `services/auth/internal/http/authorize.go` | The authorize gate, identity `is_admin`, allowlist short-circuit |
| `services/auth/internal/http/internal_rbac_handlers.go` | Internal RBAC API + permission snapshot + principal register |
| `services/auth/internal/http/org_sync_handlers.go` | Internal org membership sync (owner floor → 409) |
| `services/auth/internal/http/bootstrap_seed.go` | `SYSTEM_ADMIN_EMAIL` platform-owner seed, expiry sweeper |
| `services/auth/migrations/000001_baseline.up.sql` | Tables, catalog seed, system roles and grants |
| `services/core/internal/domain/people/rbac/` | Types only: `Scope`, `Snapshot`, `RoleName`, permission constants, manifest (no engine) |
| `services/core/internal/domain/people/authz/access.go` | `AccessReader` port — core's read-side contract with auth |
| `services/core/internal/infra/auth/access_client.go` | Version-keyed snapshot/scope cache |
| `services/core/internal/infra/auth/rbac_admin_client.go` | `/v1/admin/rbac/*` → auth internal API forwarding client |
| `services/core/internal/middleware/rbac.go` | `LoadAccessIntoContext`, `RequirePermission`, `RequireOrgPermission`, `RequireScopePermission`, snapshot helpers |
| `services/core/internal/handlers/people/rbac/` | Thin forwarding handlers behind the `RBACAdmin` port |
| `services/core/internal/domain/people/authsync/` + `services/core/internal/infra/jobs/auth_sync_dispatcher_job.go` | Membership outbox + dispatcher |
| `services/gateway/internal/server/route_policies.go` | Route → required permission + scope, at the edge |
| `services/contract/principal.go` | `ScopeKind` enum (public contract types) |

---

## Adding a New Permission

1. Add the Go constant to `services/core/internal/domain/people/rbac/permissions.go`:

   ```go
   const PermOrgExampleRead = "org.example.read"
   ```

2. Add a seed row in the next **auth** migration (`services/auth/migrations/`), following this pattern:

   ```sql
   INSERT INTO rbac_permission_catalog (public_id, name, description, scope_kind, resource, action)
   VALUES ('perm_' || replace(gen_random_uuid()::text, '-', ''),
           'org.example.read', 'Read org examples', 'org', 'example', 'read')
   ON CONFLICT (name) DO NOTHING;
   ```

3. Insert matching `rbac_role_grants` rows for whichever roles should hold it (same migration), then bump `rbac_meta.schema_version` so consumer caches reload.
4. Use the constant from route gates, middleware checks, or helper checks. If that adds or removes call sites, run `make rbac-manifest` to regenerate `manifest.go`.
5. **Add the route to `gatewayRoutePolicies`** (`services/gateway/internal/server/route_policies.go`) with the same permission — otherwise the gateway forwards it unchecked.
6. Deploy — auth applies pending migrations on every boot (or run `make -C tokevo-services/services/auth migrate`).

---

## Adding a New Scope Kind

`platform`, `org` and `team` are the only live principal scopes. Adding one needs a real product need, and requires:

1. Extend the CHECK constraints on `rbac_role_definitions.scope_kind`, `rbac_permission_catalog.scope_kind`, `rbac_assignments.scope_kind` and `rbac_scope_role_grants.scope_kind` in an **auth** migration.
2. Accept the new kind in auth's domain validation (`services/auth/internal/domain/rbac/admin.go` → `validScopeKinds`).
3. Add `ScopeXxx` to `services/core/internal/domain/people/rbac/entity.go` and to `services/contract/principal.go`.
4. Seed the system roles and permissions in the auth migration; bump `rbac_meta.schema_version`.
5. Teach `resolveRequestScope` in `services/gateway/internal/server/server.go` how to read the new scope id, and give the routes a `ScopeKind` in `gatewayRoutePolicies`.
6. If entities of the new kind can be deleted, emit `scope.purge` outbox events from the owning core service.

---

## Operational Checks

All queries run against the **auth** database/schema (`tokevo_auth`):

```sql
SELECT version, dirty FROM tokevo_auth.schema_migrations ORDER BY version DESC LIMIT 1;
-- expect the highest migration file number under services/auth/migrations (1 for the baseline alone)
```

Active RBAC scope catalog — should return exactly `org`, `platform` and `team`:

```sql
SELECT DISTINCT scope_kind FROM tokevo_auth.rbac_permission_catalog ORDER BY 1;
SELECT DISTINCT scope_kind FROM tokevo_auth.rbac_role_definitions   ORDER BY 1;
SELECT DISTINCT scope_kind FROM tokevo_auth.rbac_assignments        ORDER BY 1;
```

Catalog size — expect **27 permissions**: 9 `platform`, 13 `org`, 5 `team`.
System roles: `owner`/`admin`/`member` at three scopes, plus `billing_admin` at `org` — so
**10**.

```sql
SELECT (SELECT count(*) FROM tokevo_auth.rbac_role_definitions WHERE is_system) AS system_roles,
       (SELECT count(*) FROM tokevo_auth.rbac_permission_catalog)               AS permissions,
       (SELECT count(*) FROM tokevo_auth.rbac_role_grants)                      AS grants;

-- Per-scope breakdown, which is the useful form when one number is off
SELECT scope_kind, count(*) FROM tokevo_auth.rbac_permission_catalog GROUP BY 1 ORDER BY 1;
```

`manager` must not exist anywhere:

```sql
SELECT 'role_definitions' AS src, count(*) FROM tokevo_auth.rbac_role_definitions WHERE name = 'manager'
UNION ALL SELECT 'memberships',    count(*) FROM tokevo_auth.memberships     WHERE role_name = 'manager'
UNION ALL SELECT 'invite_requests',count(*) FROM tokevo_auth.invite_requests WHERE role_name = 'manager';
-- expect 0 everywhere
```

Permissions that must not exist:

```sql
SELECT name FROM tokevo_auth.rbac_permission_catalog
 WHERE name IN ('org.members.manage_roles','org.members.remove',
                'org.settings.update','org.settings.view',
                'team.delete','team.members.invite','team.members.remove',
                'team.settings.update','team.settings.view','team.update')
    OR name LIKE 'platform.projects.%'
    OR name LIKE 'platform.teams.%'
    OR name IN ('platform.project_members.manage','platform.repositories.manage',
                'org.mcp_tools.manage','org.agent_pool.manage',
                'admin.mcp_tools.manage','admin.agent_pool.manage','admin.context.manage');
-- expect 0 rows
```

Version and audit:

```sql
SELECT schema_version, updated_at FROM tokevo_auth.rbac_meta WHERE id = 1;

SELECT action, target_kind, target_id, occurred_at
  FROM tokevo_auth.rbac_audit_log
 ORDER BY occurred_at DESC
 LIMIT 20;
```

Outbox health (core schema — undelivered or rejected membership facts):

```sql
SELECT kind, count(*) FROM auth_sync_outbox WHERE dispatched_at IS NULL GROUP BY kind;
SELECT id, kind, last_error FROM auth_sync_outbox
 WHERE dispatched_at IS NOT NULL AND last_error <> '' ORDER BY id DESC LIMIT 20;
```

Confirm core has no rbac tables:

```sql
SELECT table_name FROM information_schema.tables
 WHERE table_schema = current_schema() AND table_name LIKE 'rbac_%';
-- expect 0 rows
```

Focused backend verification:

```bash
# Auth store + sync semantics
go -C tokevo-services/services/auth test ./internal/repository/postgres ./internal/http

# Core consumers (forwarders, outbox, access client, middleware)
go -C tokevo-services/services/core test ./internal/domain/people/authsync ./internal/infra/auth \
  ./internal/handlers/people/rbac ./internal/middleware
```

---

## See Also

- Single-source-of-truth overview: [auth-single-source-of-truth.md](./auth-single-source-of-truth.md) — ownership matrix, consumption paths, outbox semantics, invariants.
- URL pattern enforcement: [url-pattern.md](./url-pattern.md) — how route policies and the gateway table wire together.
- Agent contract: [../../AGENTS.md](../../AGENTS.md) → R7 (RBAC), R8 (owner floor), R9 (frontend permission checks).
