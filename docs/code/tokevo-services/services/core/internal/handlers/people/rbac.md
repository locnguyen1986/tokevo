# tokevo-services/services/core/internal/handlers/people/rbac

## authority.go

### `Handler.authorizeTargetScope`

authorizeTargetScope is the authority check the route-level permission gate cannot perform: `RequirePermission(org.admin)` only proves the caller is an admin of SOME org, while every write on this surface names its own target scope in the request body or in the row being mutated. Without this check a principal holding org.admin at one org could grant any role at any scope — including platform — which combined with self-serve org creation (POST /v1/organizations makes the creator that org's owner) turned any authenticated user into a platform owner.

Authority required per target scope:

- platform : platform-admin standing (admin-tier permission at platform scope, or the auth-issued admin principal signal).
- org      : org.admin at THAT org — INCLUDING for platform admins.
- anything else (retired vocabulary: team/project/...): refused outright.

Platform standing is deliberately NOT a universal pass here. This surface is the one org-scoped prefix the auth-side wall lets a platform admin reach (rbac.isRBACAdminPath), so a blanket platform short-circuit would hand them `POST /v1/admin/rbac/assignments {scope_kind: org, scope_id: <any org>}` — self-granting org.admin anywhere, with none of the attribution the impersonate-owner door records. Reaching the surface and being allowed to write into an organization are two different questions, and this function answers the second one.

Returns false and writes a 403 when the caller falls short.

- `if middlewares.HasPlatformAdminSignal(c) {`: Read from both signals core can see (RBAC snapshot + auth-issued principal roles) so a SYSTEM_ADMIN_EMAIL operator whose durable grant isn't seeded yet is not locked out of platform roles.
- `denyScope(c, "rbac: org access denied for target scope",`: A platform admin lands here too. To act inside an organization they impersonate its owner; the platform-scoped org lifecycle endpoints (/v1/admin/organizations/:id/{admins,owner}) are how the first admin of an org is seeded without one.

### `Handler.authorizeRoleTarget`

authorizeRoleTarget authorizes a write against an existing role definition: the caller must have authority at the role's own scope. A platform-scope role, or an org-scope role belonging to another org, is off limits.

### `roleScope`

roleScope projects a role definition onto the scope a caller must have authority at in order to mutate it. Org-scoped custom roles are owned by their organization; a role without an organization_id is platform property regardless of the scope kind it grants at.

### `Handler.authorizeAssignmentTarget`

authorizeAssignmentTarget authorizes a revoke by resolving the assignment row's own scope — undoing a grant needs the authority the grant itself needed. The caller supplies the principal (required for cache invalidation), so the lookup is a single principal-scoped list.

- `responses.HandleNewError(c, platformerrors.ErrorTypeNotFound, "assignment not found",`: Nothing to revoke for this principal. Answer 404 rather than leaking whether the id exists at some other principal/scope.

### `Handler.authorizeScopeGrantTarget`

authorizeScopeGrantTarget authorizes a detach against the scope the caller named (?scope_kind=&scope_id=), then confirms the grant actually lives there.

Order matters: authorize the named scope BEFORE reading it. Looking up first would answer 403 when the id exists at a scope the caller can't touch and 404 when it doesn't, so an unauthorized caller could probe grant ids across tenants — and it would read another org's grant list to do it. Authorizing first means a caller only ever lists a scope they administer, and a grant id belonging to somewhere else is simply absent (404).

### `scopeFromQuery`

scopeFromQuery reads a scope_kind/scope_id pair off the query string.

## handler.go

Package rbacadmin exposes the admin REST surface for the centralized RBAC engine. Auth is the single RBAC store: every method forwards through the RBACAdmin port (implemented by the HTTP client in internal/infra/auth) to auth's service-token-gated internal API, so core no longer reads or writes its own rbac tables on the admin path. The frontend "Admin → RBAC" tabs and the per-team admin pages call these endpoints to list/CRUD roles, view the permission catalog, and manage role assignments at any scope — the public URL shapes and JSON envelopes are unchanged by the forwarding.

All methods require an Owner or Admin assignment at the relevant scope; the route layer enforces that with permission middlewares. This handler trusts the request has cleared those gates and only adds payload validation + client plumbing on top.

### `RBACAdmin`

RBACAdmin is the consumer-side port this handler package depends on. Auth is the single RBAC store; the production implementation is the HTTP forwarding client in internal/infra/auth (RBACAdminClient), which translates these calls onto auth's service-token-gated internal API. Method signatures intentionally mirror the legacy rbac.Service so the handler bodies (and their JSON response shapes) stay unchanged.

### `Handler`

Handler bundles the admin endpoint methods. It is constructed by Wire against the auth-backed RBAC admin client.

### `NewHandler`

NewHandler wires the admin handler against the RBAC admin port.

### `Handler.requireSvc`

requireSvc emits a 500 and returns false when the RBAC admin client wasn't wired. Used by every handler method as a constructor-time sanity guard.

### `AuditContextMiddleware`

AuditContextMiddleware attaches RBAC audit metadata to the request context for write handlers that eventually open audited database transactions.

### `listRolesQuery`

listRolesQuery is the optional filter accepted by GET /admin/rbac/roles. detail=true returns the same shape as GET /admin/rbac/roles/:id for every row, saving the admin UI an N+1 fan-out.

### `Handler.ListRoles`

ListRoles returns all role definitions matching the optional scope_kind / organization_id filter. System roles are always included in the result. When detail=true, each row is returned as a rbac.RoleDetail (with hierarchy + permission_ids).

- `visibility := callerScopeVisibility(c)`: Reads leak as surely as writes: the route gate proves org.admin at SOME org, so an unchecked organization_id would hand one tenant another tenant's custom roles. Refuse a filter the caller cannot see, then filter what comes back — a caller who names no org must not receive everyone's.

### `Handler.GetRole`

GetRole returns one role definition with hierarchy and permission metadata.

- `if role != nil && !callerScopeVisibility(c).canSeeRole(role.Role) {`: Same visibility rule the listings apply — otherwise this endpoint is a way to walk role ids and read another organization's custom roles, their permission sets and their inheritance edges, one id at a time. The read predicate is canSeeRole rather than the write-authority check, so the shared catalog (system roles, no organization_id) stays readable: an org admin has to see those to assign them.

### `Handler.AddRoleInheritance`

- `if !h.authorizeRoleTarget(c, uint(id)) || !h.authorizeRoleTarget(c, body.InheritsFromRoleID) {`: Both ends of the edge: the role receiving it, and the role being inherited FROM — inheriting a platform role into an org role would pull platform permissions across the wall. Auth's store rejects a scope mismatch too, but core owns this check rather than relying on a downstream service as its only backstop.

### `createRolePayload`

createRolePayload is the body for POST /admin/rbac/roles. CRUD on custom roles may omit `organization_id`; the handler defaults it from the caller's authenticated organization context when possible.

### `Handler.CreateRole`

CreateRole authors a new custom role + grants in one call.

- `if scopeKind == rbac.ScopePlatform && body.OrganizationID != nil && *body.OrganizationID != 0 {`: A platform-scope role owned by an organization is incoherent, and it would authorize as an ORG target (roleScope keys off organization_id) while granting at platform scope. Refuse the combination outright.

### `callerOrganizationID`

callerOrganizationID returns the caller's org id when it's unambiguous — either supplied via the resolved org middleware, or the caller holds standing at exactly one org. Returns (0, false) when ambiguous so the handler refuses to write to a non-deterministic org.

Org standing is read off the snapshot's org-scope permission buckets: auth-built snapshots carry effective permissions only (no assignment rows), and the engine denormalized one bucket per assignment scope, so the org-scope keys are the same org set the assignment walk produced.

### `orgIDFromScopeKey`

orgIDFromScopeKey parses a Scope.Key()-format map key ("org:5") back to the org id. Returns false for non-org scopes.

### `updateRolePayload`

updateRolePayload mirrors createRolePayload minus the immutable fields.

### `Handler.UpdateRole`

UpdateRole rewrites a custom role's display fields and grants. System roles return 403 from the engine.

### `Handler.DeleteRole`

DeleteRole removes a custom role; system rows return 403.

### `Handler.ListPermissions`

ListPermissions returns the entire permission catalog. Used by the admin UI to render the role-permission matrix.

### `Handler.ListPermissionRoles`

- `c.JSON(http.StatusOK, gin.H{"data": gin.H{"direct": direct, "inherited": inherited}})`: NOTE: these rows carry role id, name and scope KIND but no owning organization, so there is nothing here to filter a custom role by. The exposure is role names across organizations — no assignments, no principals. Closing it properly means adding organization_id to the grant DTO auth returns; tracked as follow-up rather than faked here.

### `scopeVisibility`

scopeVisibility represents the set of scopes a caller is authorized to inspect via the principal-first endpoints. Org admins see only assignments at orgs they administer, and platform admins (any platform-scope assignment) only platform-scope ones. Team-scope rows are shown to neither.

### `scopeVisibility.canSeeScope`

canSeeScope answers who may READ rows at a scope, and it deliberately mirrors authorizeTargetScope's write rule rather than being laxer.

Platform standing is a pass at PLATFORM scope only. It is not a pass into an organization: an org's role assignments name its principals and are exactly the access-control data the wall protects, and this surface is the one org-scoped prefix a platform admin can reach at all. Letting the read side through would hand them every organization's roster with none of the attribution the impersonate-owner door records — reopening for reads the leak the write side refuses.

- `return false`: Team→org mapping isn't resolved here; refusing to show team rows prevents cross-org leaks at the cost of hiding intra-org team rows. The team-scope endpoints (which run ResolveTeamRef) remain the right surface for that.

### `scopeVisibility.canSeeRole`

canSeeRole reports whether a role definition may be shown. Roles with no organization_id are the shared catalog (the seeded system roles an org admin must see in order to assign them); a role owned by an organization is visible only to someone who can see that organization.

### `callerScopeVisibility`

callerScopeVisibility derives the caller's visibility from the request snapshot's permission buckets. Auth-built snapshots carry no assignment rows, so platform standing is resolved via the admin-tier permission check (the same invariant IsCentralPlatformAdmin enforces across the handler layer).

An org is visible only where the caller holds org.admin there — the same bar the write path applies. Being a plain member of an org does not make its role assignments readable.

### `Handler.ListAssignments`

ListAssignments returns every active role assignment at a scope.

- `if !callerScopeVisibility(c).canSeeScope(rbac.ScopeKind(q.ScopeKind), q.ScopeID) {`: The scope is caller-supplied, so it needs the same visibility check the per-principal listings already run — otherwise an admin of one org reads another org's assignment rows, principal ids included.

### `Handler.ListAudit`

ListAudit returns paginated append-only RBAC audit rows.

- `if !middlewares.HasPlatformAdminSignal(c) {`: The audit stream is platform-wide and its rows carry no scope, so there is nothing to filter an organization's slice by: served to an org admin it hands over every grant, revoke and role change on the deployment, other organizations' included. Platform-only until the rows record the scope they happened at, at which point this can become a filter.

### `assignPayload`

assignPayload is the body for POST /admin/rbac/assignments.

### `parseAuditTimeParam`

parseAuditTimeParam accepts RFC3339 (with offset) or a YYYY-MM-DD date. Bare dates are interpreted as UTC; clients in other zones should send RFC3339 to avoid the boundary shift.

### `Handler.Assign`

Assign grants a role to a principal at a scope.

### `Handler.Revoke`

Revoke deletes a single assignment by id. The principal_kind + principal_id query params let the engine invalidate the caller's snapshot cache; without them the cache stays stale until TTL expiry.

### `Handler.MyPermissions`

MyPermissions returns the snapshot for the calling user. The frontend uses this to gate UI affordances (hide buttons the user can't click) without requesting a separate permission per gate.

The snapshot is the one LoadAccessIntoContext already resolved from the auth service for this request — no engine reload happens here. When the middleware produced no snapshot (auth unreachable, misconfigured chain) an empty snapshot is served so the response shape stays stable.

## route.go

Package rbacadmin mounts the centralized-RBAC admin REST endpoints under /v1/admin/rbac/... and the caller-self introspection at /v1/me/permissions. It also registers the team-admin transfer- ownership endpoint at /v1/pm/teams/:id/admin/transfer-ownership.

Mounting strategy: every admin endpoint runs under authHandler's app-user chain so the app_user context key is populated before the RBAC snapshot middleware fires; the org-level admin gate uses org.admin. The transfer-ownership endpoint additionally runs ResolveTeamRef + team.transfer_ownership.

### `Route`

Route bundles the dependencies needed to register the RBAC admin endpoints. Constructed by Wire DI.

### `NewRoute`

NewRoute wires the route registrar.

### `Route.RegisterAdminRouter`

RegisterAdminRouter mounts /v1/admin/rbac/... + /v1/me/permissions. Caller passes the protected /v1 subrouter (already auth-gated by http_server.go).

Every endpoint in the admin tree requires org.admin through the central RBAC middleware; /v1/me/permissions is the caller's own identity.

- `writePolicy := readPolicy`: same permission gate, different audit posture handled by middleware chain
- `admin.Register(http.MethodGet, "/scope-role-grants", readPolicy, r.handler.ListScopeRoleGrants, mwRead...)`: Scope Role Grants — attach a role to an ENTITY (platform / org / team) so every member inherits the role's permissions dynamically. Added to fix the "give Team A the Environment feature" UX problem (one click instead of per-user fan-out).
- `gw.Register(http.MethodGet, "/me/permissions", contract.RoutePolicy{`: Caller-self introspection. No org-admin gate — every authenticated user can read their own permissions; that's how the UI knows which buttons to show.

## scope_grants.go

Package rbacadmin — scope_grants.go exposes the admin endpoints for the Scope Role Grants feature (attach a role to platform / org / team so every member inherits it dynamically).

### `listScopeRoleGrantsQuery`

listScopeRoleGrantsQuery is the query string for GET /v1/admin/rbac/scope-role-grants.

### `Handler.ListScopeRoleGrants`

ListScopeRoleGrants returns active entity-attached role grants at a scope. Used by the admin UI's "Attached roles" panel.

GET /v1/admin/rbac/scope-role-grants?scope_kind=org&scope_id=21

- `if !callerScopeVisibility(c).canSeeScope(scope.Kind, scope.ID) {`: scope_id is caller-supplied; without this an admin of one org reads the roles attached to another org.
- `c.Header("Cache-Control", "no-store")`: Admin reads change every time someone attaches / detaches a grant elsewhere — never serve stale from browser cache.

### `attachScopeRolePayload`

attachScopeRolePayload is the body for POST /v1/admin/rbac/scope-role-grants.

### `Handler.AttachScopeRole`

AttachScopeRole binds a role to an entity. All current and future members of the entity automatically inherit the role's permissions on their next snapshot reload.

POST /v1/admin/rbac/scope-role-grants

- `if !h.authorizeTargetScope(c, scope) {`: Attaching a role to an entity hands that role to every current and future member of the entity — attaching at platform scope grants it to every authenticated principal. The route gate only proved org.admin SOMEWHERE; the target scope needs its own authority check.

### `Handler.DetachScopeRole`

DetachScopeRole removes one grant by id.

DELETE /v1/admin/rbac/scope-role-grants/:grantId

- `scope, hasScope := scopeFromQuery(c)`: The port resolves grants by scope, not by id, so undoing a grant requires the caller to name the scope it was attached at — and to hold the same authority attaching there required. Required of EVERYONE, platform admins included: letting the scope be omitted would detach any grant by id alone, which is the org-scope write the wall exists to prevent.
