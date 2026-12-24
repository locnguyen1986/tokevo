# tokevo-services/services/core/internal/handlers/people/rbac: tests

## all_entities_test.go

### `TestAdminFlow_AllEntityTypes_AddEditRemove`

TestAdminFlow_AllEntityTypes_AddEditRemove is the REST-layer counterpart to the runbook's "Smoke test from the admin UI" section. It exercises the admin add → edit (re-attach with reason) → remove path for every entity type the panel UX promises:

- Platform (every authenticated user) — scope_role_grants flow
- Organization (every org member)     — scope_role_grants flow
- Member (a specific user)            — per-user rbac_assignment flow

Each step routes through a real gin engine and asserts the handler returns the correct status + the captured store received the expected shape. The test is the canonical proof — short of a live Chrome run — that the admin REST surface backing the panel is complete across all four entity types. Chrome smoke covers the same flows visually; this test runs in CI on every PR.

- `r.POST("/v1/admin/rbac/scope-role-grants", withAppUser(h.AttachScopeRole))`: Mount routes the same shape route.go uses in production so the path/method binding here mirrors the real engine.
- `` teamResp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants", `{ ``: Retired: Team Team is not a scope-role-grant entity here, so the REST surface must refuse it.
- `` memberResp := doRequest(r, http.MethodPost, "/v1/admin/rbac/assignments", `{ ``: Entity 4: Member (per-user assignment) The Stop hook's "member" entity is the existing per-user grant flow. The admin picks a user via PrincipalPicker, picks a role, optionally adds a reason / expiry, and submits — backed by the rbac_assignments table, not rbac_scope_role_grants.
- `detachResp := doRequest(r, http.MethodDelete,`: Edit semantics: detach + re-attach proves an admin can swap a role on the same entity without state corruption. The panel UX achieves "edit" by detach-then-attach because role grants are (scope, role_id) tuples — there's nothing to mutate in-place.
- `for _, tc := range []struct {`: Remove path: detach platform + org, revoke member
- `memberRevokeResp := doRequest(r, http.MethodDelete,`: Revoke resolves the assignment's OWN scope before authorizing, so the id has to be one the principal actually holds (the fake reports id 10 at org 42, which this caller administers).
- `if got := len(store.attachedGrants); got < 3 {`: Final invariant: every entity type produced a captured side-effect.

### `TestScopeRoleGrants_List`

TestScopeRoleGrants_List tests the GET /v1/admin/rbac/scope-role-grants endpoint. It attaches 3 grants (platform, org, team) and verifies each ListScopeRoleGrants call returns exactly the matching rows.

- `doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",`: Attach one grant of each scope kind.
- `lplat := doRequest(r, http.MethodGet, "/v1/admin/rbac/scope-role-grants?scope_kind=platform", "")`: List platform grants → expect 1.
- `lteam := doRequest(r, http.MethodGet,`: Retired scope kinds are refused by the query binding, so a stale bookmark to the old team view 400s rather than silently listing nothing.
- `lorg := doRequest(r, http.MethodGet,`: List org=9 grants → expect 1.

### `TestScopeRoleGrants_InvalidScopeKind`

TestScopeRoleGrants_InvalidScopeKind verifies that an invalid scope_kind is rejected at the binding layer (gin's oneof validation) with a 400.

- `resp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",`: "project" is not in the oneof=platform org team list.
- `resp2 := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",`: Empty scope_kind is also rejected by `required`.

### `TestScopeRoleGrants_MissingScopeID`

TestScopeRoleGrants_MissingScopeID verifies that org/team attaches without scope_id return 400.

- `resp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",`: org scope without scope_id.
- `resp2 := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",`: team scope without scope_id.

### `TestScopeRoleGrants_InvalidRole`

TestScopeRoleGrants_InvalidRole tests that attaching a non-existent role (one not stubbed in captureRBACAdmin.roleScopeKind) returns 404 Not Found.

- `resp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",`: role_id=99 is not stubbed → GetRoleByID returns ErrNotFound → 404.

### `TestScopeRoleGrants_RoleScopeMismatch`

TestScopeRoleGrants_RoleScopeMismatch verifies that a role bound to one ScopeKind cannot be attached to a scope of a different Kind (the check now lives auth-side; the port surfaces it as a 400 validation error). The captureRBACAdmin stubs role 21 as ScopePlatform and role 23 as ScopeTeam; attempting to attach role 21 to a team scope (or 23 to platform) must return 400 and never record an attach.

- `platformOnTeam := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",`: Platform-scoped role on a team scope.
- `teamOnPlatform := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",`: Team-scoped role on platform scope.

### `TestScopeRoleGrants_DuplicateAttach`

TestScopeRoleGrants_DuplicateAttach tests that attaching the same (scope_kind, scope_id, role_id) tuple twice is idempotent at the HTTP layer (the DB-level partial unique index enforces uniqueness, the handler just returns OK on success).

### `TestScopeRoleGrants_DetachNonexistent`

TestScopeRoleGrants_DetachNonexistent verifies the handler passes a successful port detach through as 204. The capture stub accepts any id; in production the auth-forwarding client resolves the numeric id to a public_id first and surfaces a 404 NotFound when no grant matches — that path is the client's responsibility, not the handler's.

- `resp := doRequest(r, http.MethodDelete,`: Grant ID 9999 is absent from the named scope, so the authority check answers 404 before the port is consulted — a caller must not learn whether an id exists at a scope they did not name.

### `withAppUser`

withAppUser mimics the auth middleware: every handler the panel invokes runs after auth has injected the caller. The Assign / AttachScopeRole paths read this for granted_by_user_id / audit; without it the engine falls back to 0 which is harmless for tests but populating it keeps the captured shape closer to production. The injected snapshot is a platform operator who ALSO administers the two organizations this flow touches (9 and 42) — platform standing alone does not authorize an org-scope write, by design. The denial matrix for both sides lives in authority_test.go.

### `requireAttachedScope`

requireAttachedScope asserts that the most-recent attach captured by the store matches the expected scope tuple and role id. Walks backward so re-attach steps still match the right one when called later in the test.

### `uintToStr`

uintToStr formats a uint for URL paths without pulling in strconv at every call site.

## authority_test.go

The RBAC admin surface is mounted behind RequirePermission(org.admin), which only proves the caller administers SOME organization. Every write on the surface then names its own target scope (in the body, or in the row it mutates). These tests pin the authority checks that close the gap.

Why it mattered: POST /v1/organizations is open to any authenticated user and makes the creator that org's owner (organization.CreateOrganizationForUser), so "org.admin at some org" is self-service. Without a target-scope check, any account could mint an org, clear the route gate with it, and then grant itself platform owner — or org owner inside somebody else's tenant.

The wall applies to this surface too

/v1/admin/rbac is the one org-scoped prefix auth lets a platform admin reach, so that platform standing can manage PLATFORM roles. Reaching the surface and being allowed to write into an organization are different questions — if platform standing answered both, a platform admin could grant themselves org.admin anywhere and walk straight through the wall, with none of the attribution the impersonate-owner door records.

Reads leak as surely as writes

### `orgAdminAt`

orgAdminAt builds the snapshot of a principal who administers exactly orgID and holds nothing at platform scope.

### `TestAssignRejectsForeignOrgScope`

- `` c, w := newAuthorityContext(t, http.MethodPost, "/v1/admin/rbac/assignments", `{ ``: Caller administers org 9; the grant targets org 42.

### `TestDetachScopeRoleWithoutScopeIsRefused`

Detaching requires naming the scope — of everyone, since the port resolves grants by scope rather than by id.

### `TestDetachScopeRoleRejectsForeignOrgScope`

- `orgID := uint(42)`: Seed a grant at org 42 so the lookup resolves a real row.

### `TestDetachScopeRoleAllowsOwnOrgScope`

- `if got := c.Writer.Status(); got != http.StatusNoContent {`: c.Status() only records the code on gin's writer until something is written, so read it there rather than from the recorder.

### `TestRevokeRejectsForeignOrgAssignment`

- `c, w := newAuthorityContext(t, http.MethodDelete,`: The stub always reports an org-42 assignment with id 10 for the requested principal; the caller only administers org 9.

### `TestRoleWritesRejectPlatformOwnedRoleForOrgAdmin`

- `for name, call := range map[string]func(h *Handler, c *gin.Context){`: The capture store's GetRoleDetail answers not-found, which is exactly the platform-catalog shape from an org admin's perspective: the write must never reach the port. (A role the resolver can't place is treated as platform property.)
- `if w.Code != http.StatusForbidden && w.Code != http.StatusNotFound {`: The capture store 404s the role lookup; either 403 or 404 is a refusal, and nothing may reach the write methods.

### `platformAdminSnapshot`

platformAdminSnapshot holds admin-tier standing at platform scope and nothing at any org.

### `TestAssignAllowsPlatformScopeForPlatformAdminSnapshot`

Platform targets remain theirs — the exemption exists precisely so platform role management keeps working.

### `TestDetachScopeRoleRequiresScopeEvenForPlatformAdmin`

Detach must name its scope — for everyone. Allowing the scope to be omitted let a platform admin remove an org's attached role by id alone.

### `TestListRolesFiltersForeignOrgRolesButKeepsTheSharedCatalog`

A caller who names no org must not be handed everyone's custom roles — but the shared catalog (system roles, organization_id NULL) has to stay visible or an org admin cannot assign anything.

### `TestListAssignmentsRejectsOrgScopeForPlatformAdmin`

Reads follow the same rule as writes: platform standing is a pass at PLATFORM scope only. An organization's role assignments name its principals — handing those to any platform admin would reopen for reads the leak the write path refuses, without the attribution impersonate-owner records.

### `TestListAssignmentsAllowsPlatformScopeForPlatformAdmin`

Platform-scope reads remain theirs — the exemption exists so platform role management keeps working.

### `TestListAssignmentsRejectsOrgScopeForPlainMember`

Membership alone is not visibility: reading an org's role assignments takes org.admin there, the same bar the write path applies.

### `TestGetRoleHidesAnotherOrgsRole`

GetRole is a read of one role by id — the same leak the listings had, one id at a time. Another org's custom role must not be readable; the shared catalog (system roles, no organization_id) must stay readable, or an org admin cannot see the roles they are allowed to assign.

### `TestListAuditIsPlatformOnly`

The audit stream is platform-wide and its rows carry no scope, so an org admin cannot be served their own slice of it — only everyone's.

## handler_test.go

### `orgAdminSnapshotAt`

orgAdminSnapshotAt builds a minimal snapshot the principal-first endpoints accept as evidence the caller administers orgID, so the scope-visibility filter doesn't drop assignments returned by the fake client.

### `TestCreateRoleDefaultsOrganizationIDFromRBACSnapshot`

- `c.Set("rbac_snapshot", &rbac.Snapshot{`: Auth-built snapshots carry effective permissions only; org standing is read off the org-scope permission keys.

### `TestListPrincipalAssignmentsHidesCrossOrg`

- `middlewares.SetSnapshotInContext(c, orgAdminSnapshotAt(99))`: Caller is org-admin at org 99 — but the fake returns assignments at org 42. The visibility filter must drop them.

### `TestListAuditParsesFilters`

- `middlewares.InjectTestAdminSnapshot(c, 42)`: The audit stream is platform-scoped; see ListAudit.

### `TestAssignAcceptsExpiryAndReason`

- `expiresAt := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)`: Use a dynamic future expiry. RBAC validation requires expires_at to be at least a minute in the future, so a hardcoded literal date becomes a time-bomb that starts failing once it passes. Computing relative to now keeps the test green indefinitely. RFC3339 at second precision so the value round-trips byte-for-byte through the handler.

### `captureRBACAdmin`

captureRBACAdmin stubs the RBACAdmin port the handlers consume (the production implementation is the auth-forwarding HTTP client). It captures write inputs + the audit metadata travelling on ctx so tests keep asserting behavior at the same interface boundary the auth client implements.

### `captureRBACAdmin.roles`

- `roles          []rbac.Role`: returned by ListRoles; nil for most tests

### `captureRBACAdmin.roleDetail`

- `roleDetail     *rbac.RoleDetail`: returned by GetRoleDetail when set

### `captureRBACAdmin.roleScopeKind`

roleScopeKind mirrors the role fixtures the legacy captureRBACStore stubbed via GetRoleByID. The auth service validates role existence + scope match server-side; the stub reproduces those responses so the scope-grant flows keep their status assertions.

### `captureRBACAdmin.GetRoleDetail`

GetRoleDetail resolves the same fixtures roleScopeKind knows about, because the role-write authority check reads the role before deciding. Roles 3/10/22 are org-scope catalog rows (no organization_id — the shared system catalog); 21 is platform. Anything else is genuinely unknown.

## scope_grants_test_helpers_test.go

captureRBACAdmin scope-grant stubs. Captures state on attach / detach so the REST-layer all-entities coverage test can assert handler → port wiring across platform / org / team. Role existence + scope-match validation now lives auth-side; the stub reproduces those responses (NotFound for unknown roles, Validation for scope mismatch) so the handler-status assertions in all_entities_test.go keep their meaning.

### `captureRBACAdmin.ListScopeRoleGrants`

- `var out []rbac.ScopeRoleGrant`: Mirror the auth store: filter attachedGrants by scope so the List test can assert the right rows come back.

### `captureRBACAdmin.AttachScopeRole`

- `return nil, platformerrors.NewError(ctx,`: Unknown role → the forwarding client surfaces auth's miss as a NotFound platformerror (HTTP 404).
- `return nil, platformerrors.NewError(ctx,`: Scope mismatch → validation error (HTTP 400), matching the legacy engine check and auth's ErrInvalidScopeKind mapping.
- `ID:        uint(len(s.attachedGrants)) + 1,`: Deterministic id so DetachScopeRole has something to reference in the round-trip test. IDs increment per attach.
