# tokevo-services/services/auth/internal/domain/rbac: tests

## admin_test.go

### `TestAssignInputValidate`

- `t.Run("unknown scope kinds are rejected", func(t *testing.T) {`: The router has three RBAC scopes (platform, org, team); any other kind is rejected so the admin API cannot create assignments against entities that do not exist.

## cross_org_test.go

### `orgAdminSnapshot`

orgAdminSnapshot is a principal who administers exactly one organization and holds nothing at platform scope — the standing POST /v1/organizations hands to any authenticated caller that creates an org.

### `TestAllowsDeniesTeamScopeForForeignOrgAdmin`

- `req := contract.AuthorizationCheckRequest{`: Team 7 sits in org 42. The caller administers org 9. The team fallback is live again, which makes this the case that matters: it must bind to the RESOLVED org and never accept an admin of some other one.

### `TestAllowsAllowsTeamScopeForOwningOrgAdmin`

The OWNING org's admin reaches its teams. A team is a sub-scope of exactly one organization; without this leg an org admin could create a team and then be unable to touch it, since team-scope assignments only reach the people IN the team. Bound to the resolved org, so it is the org leg of the wall rather than a hole in it.

### `TestAllowsDeniesTeamScopeForPlatformOnlyAdmin`

Platform standing buys nothing at team scope — the wall holds for the reintroduced kind exactly as it does for org.

### `TestAllowsDeniesTeamScopeWithNoOrgContext`

- `req := contract.AuthorizationCheckRequest{`: No resolved org means no org leg — the previous canAnyOrg fallback let an admin of ANY org through here.

### `TestAllowsDeniesOrgScopeForForeignOrgAdmin`

- `req := contract.AuthorizationCheckRequest{`: The authorize handler binds req.OrganizationID to the caller's ACTIVE org for static org-scope routes; being an admin somewhere else must not help.

### `TestPlatformAdminReachesRBACAdminSurface`

The RBAC administration API is the single org-scoped prefix a platform admin may open: its targets are named per request and re-authorized per target in core, so reaching the surface grants nothing inside an organization. Without this a platform admin who administers no organization loses PLATFORM role management entirely.

### `TestPlatformAdminStillDeniedOnOtherOrgRoutes`

...and the exemption is that surface ONLY. Every other org-scoped route stays closed to platform standing.

- `"/v1/admin/organizations/1/rbac",`: A path that merely mentions rbac elsewhere must not qualify.

## org_permission_fallback_test.go

### `TestOrgFallbackHonoursTheRequestedPermission`

TestOrgFallbackHonoursTheRequestedPermission pins the behaviour change this PR exists for, so a revert cannot ship green.

Org-scoped admin routes are ScopeStatic, so the gateway strips Scope.ID to 0. ScopeKey then yields "org:" while the snapshot is keyed "org:\<id>", so the direct Can() in Allows always misses and every request falls through to scopedAdminFallback — which used to ignore the requested permission and hard-code org.admin. That made the dedicated org.usage_limits.manage policy on /v1/admin/active-org/usage decorative, and any delegated org role impossible to express.

- `snap := Snapshot{Permissions: map[string]map[string]bool{`: A principal holding EXACTLY the requested permission at org 1 — no org.admin anywhere.
- `Scope:          contract.ScopeRef{Kind: contract.ScopeOrg},`: ScopeStatic: kind pinned, id stripped — exactly what the gateway sends.
- `if allowed, _ := Allows(snap, req(2), []string{"org.usage_limits.manage"}); allowed {`: The wall: the same permission at a DIFFERENT org must not.
- `if allowed, _ := Allows(snap, contract.AuthorizationCheckRequest{`: And it must not have become a blanket grant: a permission the principal does not hold is still refused at its own org.

## rbac_test.go

### `TestOrgAdminFallbackDoesNotReachUnmodelledScopes`

The engine models three scopes (platform, org, team). The org-admin fallback must not authorize at a scope kind it does not model; see TestHardWall_UnmodelledScopeKindsDenied for the full matrix.

### `TestAllowsOrgAdminStaticScope`

TestAllowsOrgAdminStaticScope pins the gateway ScopeStatic semantics: /v1/admin/rbac/\* sends {Scope: {Kind:org, ID:0}, Permission:"org.admin"}. The authorize handler binds such org-scoped requests to the caller's ACTIVE org via OrganizationID, so a user who is org/admin at their active org passes the gate even though the gateway pins scope.ID=0.

- `OrganizationID: 1,`: active org, injected by the authorize handler

### `TestDeniesCrossOrgAdminEscalation`

TestDeniesCrossOrgAdminEscalation is the regression guard for the active-org/any-org-admin privilege escalation: a user who is org admin of org 1 but whose ACTIVE org is 2 (where they are only a member) must NOT pass an org-scoped admin route — the core repositories scope writes by the active org, so allowing this would let them manage org 2's resources.

- `"org:1": {"org.admin": true},`: admin of org 1 only
- `OrganizationID: 2,`: active org 2 — caller is NOT admin here

### `TestHardWall_DeniesPlatformWorkspaceAdminOnOrgRoute`

TestHardWall_DeniesPlatformWorkspaceAdminOnOrgRoute pins the wall: the generic platform workspace-admin grant used to carry a platform admin through any org-scoped gate that had no .manage counterpart (notably /v1/admin/rbac -> "org.admin"). It no longer does. A platform operator who needs that surface inside an org impersonates the org's owner.

### `TestAllowsOrgAdminStaticScopeDenied`

TestAllowsOrgAdminStaticScopeDenied keeps the negative path honest — the wildcard fallback must NOT pass a user with no org-admin grant.

### `TestHardWall_DeniesPlatformCounterpartOnOrgResource`

TestHardWall_DeniesPlatformCounterpartOnOrgResource pins the other half of the wall: holding admin.\<area>.manage at platform scope used to be accepted in place of org.\<area>.manage at org scope, which is how a platform admin configured an org's models without any standing in it. The mapping is gone.

### `TestHardWall_AllowsGenuineOrgAdmin`

TestHardWall_AllowsGenuineOrgAdmin is the wall's other side: an admin OF THE TARGET ORG passes, whether the org arrives as the route's resolved scope id or as the caller's bound active org. Without this the wall would just be an outage.

### `TestHardWall_PlatformScopeUnaffected`

TestHardWall_PlatformScopeUnaffected: the wall is about ORG-scoped checks. Platform operations must keep working, or platform admins lose the surfaces that are genuinely theirs (users, models catalog, settings).

### `TestHardWall_UnmodelledScopeKindsDenied`

TestHardWall_UnmodelledScopeKindsDenied: a scope kind outside platform/org/ team is not modelled. Nothing grants at it, so nothing may pass there — least of all through an org or platform grant. 'team' is excluded: it is a live scope (see the cross-org tests for its wall behaviour).

### `TestDeniesOrgScopedAdminRouteWithoutAnyGrant`

TestDeniesOrgScopedAdminRouteWithoutAnyGrant keeps the negative path honest: a caller with neither the org permission, org.admin, nor the platform admin.\<area>.manage counterpart is denied.

## team_inheritance_test.go

### `TestOrgStandingInheritsTeamPermissions`

TestOrgStandingInheritsTeamPermissions pins the gated inheritance rule from docs/architecture/rbac.md.

Before this, scopedAdminFallback's team branch returned org.admin for ANY requested team permission, so an org admin implicitly held every team permission that exists — including ones reserved for the team's Owner. The rule is narrower:

```text
org Owner/Admin   => Team Admin in every team of that org
org Billing Admin => the team's usage, read-only
org Member        => nothing; membership must be explicit
```

- `allowed, _ := Allows(orgAdmin, teamReq("team.transfer_ownership"), []string{"team.transfer_ownership"})`: Ownership moves through transfer, which core and auth perform together. An org admin inheriting it could desynchronise teams.owner_id from the RBAC owner assignment.
- `platform := Snapshot{Permissions: map[string]map[string]bool{`: The Platform -> Organization wall: a team lives inside an org, so platform standing does not reach it either.
