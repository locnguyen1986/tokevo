# tokevo-services/services/core/internal/domain/people/rbac

## audit.go

### `AuditContext`

AuditContext is metadata attached to RBAC write transactions so the database trigger can append a complete audit row.

### `AuditLogQuery`

AuditLogQuery is the read-side filter for RBAC audit evidence.

### `AuditLogEntry`

AuditLogEntry is one append-only row from rbac_audit_log.

### `AuditLogPage`

AuditLogPage is a single page of audit rows plus pagination metadata.

### `ContextWithAudit`

ContextWithAudit stores RBAC audit metadata on ctx.

### `AuditFromContext`

AuditFromContext returns RBAC audit metadata from ctx, defaulting to a system actor when none has been supplied.

## entity.go

Package rbac holds the RBAC value types and snapshot helpers core consumes. The auth service is the single RBAC store and engine; core no longer keeps rbac_\* tables or a local engine. The types here exist for two read paths:

- Request-time snapshots: middleware builds a \*Snapshot from the auth service's permission snapshot (NewSnapshotFromPermissions / NewAPIKeySnapshot / NewEmptySnapshot) and handlers issue many Can() checks against it without further I/O.
- Admin forwarding: the RBAC admin client in internal/infra/auth translates auth's wire shapes onto these types so handler JSON envelopes stay unchanged.

Resolution semantics:

- Each Assignment binds a (principal, role, scope). A user can have many assignments — one per scope they participate in. A scope is identified by (kind, id); kind=platform has id=nil.
- Within a single scope, the user's effective role is the highest- ranked assignment (Owner > Admin > Manager > Member). There is no auto-inheritance between scopes; callers that want fallback check both scopes explicitly.
- Can(scope, permission) is a literal map lookup. The Snapshot's Permissions field is denormalized at load time so we don't pay for a join on every check.

### `ScopeKind`

ScopeKind enumerates every scope where a role can be assigned.

### `ScopePlatform`

Three principal scope kinds. The model is a strict containment hierarchy: every user lives in a Team (or directly under an Org or Platform for cross-team admins); resources are CONTENT inside a team, not principal containers — their access rights are expressed via team.\<resource>.\<action> permissions, not a separate scope kind.

### `RoleName`

RoleName is the canonical name of a system role. Custom roles can use arbitrary strings — the engine treats unknown names as having rank 0 for the highest-wins comparator and never auto-grants permissions based on the name alone.

### `RoleName.IsSystem`

IsSystem reports whether the name is one of the three seeded roles.

### `RoleName.Rank`

Rank powers highest-wins comparisons. Custom (non-system) roles are rank 0 — they grant whatever permissions they were configured with but never beat a system role on the comparator. This keeps "is this user effectively an Admin?" answerable for admin-UI gates.

### `PrincipalKind`

PrincipalKind enumerates the kinds of subject a role can be granted to.

### `Scope`

Scope addresses a single (kind, id) pair. ID is nil only when Kind == ScopePlatform.

### `Scope.Key`

Key is the deterministic string used as a map key inside a Snapshot. Format: "\<kind>:" for platform, "\<kind>:\<id>" for everything else.

### `Scope.Equal`

Equal reports whether two scopes refer to the same instance.

### `Role`

Role is a row from rbac_role_definitions.

### `RoleHierarchyEdge`

RoleHierarchyEdge is one RBAC1 inheritance edge: RoleID inherits the permissions of InheritsFromRoleID.

### `RoleHierarchyRef`

RoleHierarchyRef is a compact role reference used by hierarchy APIs.

### `RoleDetail`

RoleDetail extends Role with direct and inherited hierarchy metadata.

### `Permission`

Permission is a row from rbac_permission_catalog.

### `Permission.Name`

- `Name          string`: canonical "{scope}.{resource}.{action}"

### `Assignment`

Assignment is a row from rbac_assignments enriched with the role's name (joined for cheap snapshot reads).

### `ScopeRoleGrant`

ScopeRoleGrant attaches a role directly to an entity scope. Unlike an Assignment, it is not tied to one principal; callers resolve the entity membership separately and then apply the attached role to each member.

### `EffectivePermission`

EffectivePermission is one direct permission grant flattened from a principal's assignments and each role's direct grants. Inherited scope is not resolved here.

### `PermissionRoleGrant`

PermissionRoleGrant is a direct role grant for a permission. The reverse lookup returns only direct grants, never inherited ones.

### `PermissionInheritedRoleGrant`

PermissionInheritedRoleGrant is a role that inherits a permission from another role. Via lists the chain from the direct-grant ancestor back toward the inheriting role.

### `PtrUint`

PtrUint returns nil for v==0 and &v otherwise. Helper for nullable scope IDs (org/team/etc.) where 0 means "global / unspecified".

### `Snapshot`

Snapshot is the per-principal permission view handlers check against. It is intentionally JSON-marshalable so cache serialization stays trivial for any layer that wants to persist one.

### `Snapshot.Version`

- `` Version     int                        `json:"version"` ``: schema_version at load time

## errors.go

Error sentinels shared by the auth-backed RBAC admin client and its handler consumers. The local RBAC engine is gone — auth is the single RBAC store — but the HTTP layer still maps these onto the same status codes (403 / 409 / 404) the legacy engine produced, and the forwarding client wraps auth's error codes back onto them so errors.Is contracts hold across the service boundary.

### `ErrSystemRoleProtected`

ErrSystemRoleProtected is returned for mutations against rows where is_system=true. Callers should map it to HTTP 403.

### `ErrOwnerFloorViolation`

ErrOwnerFloorViolation is returned when a grant/revoke/update would leave a scope without a healthy owner. Callers map it to HTTP 409.

### `ErrNotFound`

ErrNotFound is returned by lookups that miss. Callers map it to 404.

## permissions.go

### `PermOrgOutcomesReport`

Permission constants for the names that appear in route gates, middleware checks, and handler-side permission lookups. The values match the catalog seeded by the auth service — tokevo-auth is the single RBAC store (R7), and this file only mirrors the names Go code references. Keep it in sync with new RequirePermission()/Can() call sites.

The catalog covers the router product: organization membership and admin, platform membership, and the admin capabilities behind /v1/admin/\*. There are no project, automation, agent-pool or MCP permission families.

The team scope and its permissions are live in auth's catalog — this file simply has no team.\* constants because no Go code in core references one yet. Absence here is "not referenced", NOT "not in the catalog"; do not read it as licence to prune the team rows from auth.

### `PermOrgModelsManage`

Org scope — admin-resource management (granted to the org Owner/Admin roles). The gateway gates the corresponding /v1/admin/\* surfaces on these so an org's own admins manage that org's resources.

### `PermOrgProvidersManage`

Bring your own key: the organization's own provider keys. Internal model prices use PermOrgModelsManage.

### `PermOrgAgentsManage`

Agents on service accounts: create and manage every agent of the organization, organization-owned ones included. Granted to Owner and Admin; a team's own owners and admins manage that team's agents through team.admin. Enforced in auth's /auth/service-accounts handlers.

### `PermOrgBillingView`

Billing reads; the BYOK usage split is one.

### `PermOrgUsageLimitsManage`

Usage-limit delegation (seeded in the schema). Org Owners/Admins manage usage-limit policies for their org and its members via /v1/admin/active-org/usage-limits/\*.

### `PermPlatformMembersInvite`

Platform scope (single-org installs / system-admin capabilities).

### `PermAdminInvitesManage`

Admin capabilities (formerly is_admin gates, now permission-driven).

## snapshot.go

### `Snapshot.Can`

Can reports whether the snapshot grants the given permission at the given scope. Pure map lookup — safe to call thousands of times per request.

### `Snapshot.CanAny`

CanAny reports whether the snapshot grants any of the listed permissions at the given scope. Useful for "read OR admin" checks.

### `Snapshot.Resolve`

Resolve returns the user's highest-ranked role at the given scope. Returns the zero RoleName ("") when the user has no assignment there. Highest-wins among system roles; custom roles (rank 0) only win if no system role assignment exists at the scope.

### `Snapshot.HasMinimumRole`

HasMinimumRole returns true when the resolved role at the scope is at least min in rank. Custom roles never satisfy a minimum check (they have rank 0); use Can() for permission-level gates instead.

### `Snapshot.AssignmentsAt`

AssignmentsAt returns all assignments matching the given scope. Used by the admin UI to render "who has access here?" tables.

### `Snapshot.Scopes`

Scopes returns the distinct (kind, id) tuples the user has any role at. Useful for "list teams I belong to" without a separate query.

### `scopeIDMatches`

scopeIDMatches handles the (NULL == NULL) case that normal pointer equality gets wrong.

## snapshot_build.go

Exported snapshot constructors for callers that source permission data from OUTSIDE the core rbac engine (the auth service's permission snapshot), so every source yields the same snapshot shape.

### `NewEmptySnapshot`

NewEmptySnapshot returns the snapshot served to anonymous / pre-auth callers and used as the availability-over-consistency fallback when the snapshot source errors.

### `NewAPIKeySnapshot`

NewAPIKeySnapshot collapses an API key to a platform member: it deliberately grants the platform-scope Member permission set and nothing else. It is the answer for a key with no organization to act as; a bound key gets NewAPIKeySnapshotForOrg, which keeps this platform set and adds the owner's standing in that one organization.

### `NewAPIKeySnapshotForOrg`

NewAPIKeySnapshotForOrg is the snapshot for an API key acting as one organization: the legacy platform Member set, plus the key owner's effective permissions in that organization, copied from auth's snapshot.

Why the org bucket is copied at all. Enforcement never used the two-grant snapshot for organization routes: the gateway asks auth, auth resolves the key's OWNER and binds the check to the key's organization, and the delegation token carries the matched permission into core (delegationGrants). So a bound key could read its organization's billing while /v1/me/permissions — this snapshot — said it held no organization scope at all, and the web app, which trusts the snapshot, drew a "you cannot view this organization's billing" banner over data the API would have returned. The snapshot now says what enforcement does.

Why only that one bucket. The key is bound to a single organization, so the owner's standing in other organizations is not the key's; team buckets are left out because a key has no team of its own (the "api_key principal kind" assignment is still the way to grant one). The platform bucket stays the Member set on purpose: a key must not inherit its owner's platform administration, whatever auth's snapshot says about the owner.

### `NewSnapshotFromPermissions`

NewSnapshotFromPermissions builds a snapshot from an externally computed effective-permission map (auth's permission snapshot). Keys must be Scope.Key() format ("platform:", "org:5", "team:77") — the format auth already emits. Assignments are empty by design: the auth snapshot carries effective permissions only, and every live check helper (Can / CanAny and the middleware Snapshot\* helpers) resolves through the Permissions table.
