# tokevo-services/services/auth/internal/domain/rbac

## admin.go

### `PrincipalKind`

PrincipalKind is the kind of subject an assignment grants permissions to.

### `PrincipalKind.IsValid`

IsValid returns true when the value is one of the persisted kinds.

### `validScopeKinds`

validScopeKinds is the set of scopes an assignment or role may be created at: platform, org and team. It mirrors the CHECK constraint on tokevo_auth.rbac_assignments.scope_kind. 'team' is an organization's own grouping of its members.

### `IsValidScopeKind`

IsValidScopeKind returns true when the value can be persisted as a scope.

### `RoleDefinition`

RoleDefinition describes a row of tokevo_auth.rbac_role_definitions.

### `CreateRoleInput`

CreateRoleInput is the validated payload for inserting a new role.

### `UpdateRoleInput`

UpdateRoleInput patches a non-system role. Empty fields are left unchanged.

### `Assignment`

Assignment describes a row of tokevo_auth.rbac_assignments.

### `AssignInput`

AssignInput is the validated payload for creating an assignment.

### `ErrInvalidPrincipalKind`

Admin write errors. The application layer maps these to HTTP status codes so handlers stay thin.

### `ErrScopeOwnerFloor`

ErrScopeOwnerFloor preserves the owner-floor invariant (R8) for org and team scopes: a membership write that would leave the scope without a healthy Owner is refused. Maps to HTTP 409.

### `ErrRoleModelFrozen`

ErrRoleModelFrozen guards the fixed role set (Phase 2 of docs/architecture/rbac.md). The role vocabulary is a closed enum now: no custom roles, no re-parenting a system role through inheritance, and no attaching one to a scope wholesale. Maps to HTTP 409.

### `ErrOwnerNotAssignable`

ErrOwnerNotAssignable refuses a direct Owner grant. Ownership moves through the transfer path so core's owner_id column and auth's owner assignment change together; a plain assign that could mint a second owner puts the two out of step and gives the owner floor (R8) two answers. Maps to HTTP 409.

### `ErrRecoveryRoleCannotExpire`

ErrRecoveryRoleCannotExpire keeps a recovery principal reachable (Q16). An expiring Owner or platform Admin lapses with no revoke transaction for any floor to intercept: the row simply stops being read. A floor over live assignments cannot see that coming, so the expiry is refused at the point it would be set. Maps to HTTP 409.

### `AssignInput.Validate`

Validate normalises and validates an AssignInput. Returns an error that the HTTP layer maps to 400.

- `a.ScopeID = nil`: Platform scope must have NULL scope_id per the DB CHECK constraint.

### `CreateRoleInput.Validate`

Validate normalises and validates a CreateRoleInput.

## rbac.go

### `scopedAdminFallback`

scopedAdminFallback answers the checks a principal's own scope buckets do not cover directly.

THE PLATFORM -> ORGANIZATION WALL LIVES HERE. Platform standing does not satisfy an org-scoped check, by any route: not through a platform counterpart permission, not through the generic workspace-admin grant, not through "admin of some other org". An organization is administered by principals who hold org.admin AT THAT ORG, and a platform operator who must act inside one does it by impersonating its owner (POST /v1/admin/organizations/:id/impersonate-owner) — an act that is gated, audited and attributable, unlike an ambient grant.

This is deliberately not configurable. A flag would mean every deployment has to be audited for which side of the wall it is on, and the answer for the one that matters is always "closed".

- `if isRBACAdminPath(req.Path) &&`: The RBAC administration API is the one org-scoped route that is not an organization's RESOURCE. Its targets are named per request and authorized per target in core (handlers/rbac/authority.go: a platform-scope target needs platform-admin standing, an org-scope target needs org.admin AT THAT ORG, anything else is refused). The gateway pins the whole prefix at org.admin so an organization's own admins can manage their roles — which would lock a platform admin who administers no organization out of PLATFORM role management, the most consequential platform surface there is.

  Opening this prefix to platform standing is not a hole in the wall: everything reachable through it is re-authorized against its own target, so a platform admin still cannot write inside an organization. Nothing else at org scope gets this treatment.
- `orgID := req.Scope.ID`: Bound to the SPECIFIC target org: the route's resolved scope id when present, otherwise the caller's active org (req.OrganizationID, bound from the identity for org-scoped routes in the authorize handler). Admin of some OTHER org is not admin here — core scopes its writes by the caller's active org via orgscope, so an any-org gate would let an admin of org A manage org B after switching.

  The requested permission is checked FIRST, then org.admin.

  Without the first check, org.admin is the only permission that can ever be satisfied on an org-scoped admin route. Those routes are ScopeStatic, so the gateway strips Scope.ID to 0; ScopeKey then yields "org:" while the snapshot is keyed "org:\<id>", so the direct Can() in Allows always misses and every request falls through to here. Hard-coding org.admin meant a route carrying a finer permission — /v1/admin/active-org/usage carries org.usage_limits.manage — was in practice gated on org.admin, and the finer permission was decorative. It only ever appeared to work because org admins hold both.

  That made a delegated org role impossible to express: a principal holding exactly org.usage_limits.manage at the org got nothing.

  This widens nothing beyond correct RBAC: it grants permission X at org N only to a principal who holds X at org N. The wall is untouched — still bound to the specific target org, still nothing for platform standing.

  Resolved once rather than as two branches with identical bodies. Note that when the route DID carry a scope id, the permission half of the disjunction below is a no-op: target then equals req.Scope, which Allows already tested directly before calling here. It earns its place in the id-stripped case, which is the one that matters, and keeping the check unconditional means this function does not depend on its caller having made it.
- `if req.OrganizationID == 0 {`: A team is a sub-scope of exactly one organization, so the org's own admins administer it. Without this fallback an org admin could create a team and then be unable to touch it: team-scope assignments only reach the people IN the team, and the org admin is not automatically one of them.

  The wall still holds. This grants nothing to PLATFORM standing — it reads org.admin at a specific organization, exactly like the ScopeOrg branch above, and a platform operator with no org standing gets nothing here.

  Bound to the caller's ACTIVE org (req.OrganizationID, bound from the identity by the authorize handler), never to "admin of some org". req.Scope.ID is the TEAM id, not an org id, so it must not be read as one — core re-checks that the team belongs to the active org before it acts.

  GATED, not blanket. This branch used to return org.admin for ANY requested team permission, so an org admin implicitly held every team permission there is — including ones the role model reserves for the team's Owner. The plan's inheritance rule is narrower:

  ```text
  org Owner/Admin   => Team Admin in every team of that org
  org Billing Admin => the team's usage, read-only
  org Member        => nothing; membership must be explicit
  ```

  team.transfer_ownership is deliberately absent from the Team Admin set: ownership moves through transfer, which core and auth perform together, and an org admin inheriting it could desynchronise teams.owner_id from the RBAC owner assignment.
- `return false`: Any other scope kind is not modelled: nothing seeds, grants or gates on it, so answering "no" is the only safe reading. ('team' is handled above.)

### `isRBACAdminPath`

isRBACAdminPath matches the RBAC administration surface (/v1/admin/rbac/...), whose per-target authorization lives in core.

### `orgAdminInheritsTeamPermission`

orgAdminInheritsTeamPermission reports whether org Owner/Admin standing confers a team permission, i.e. whether it is in the Team Admin set.

Kept as an explicit allow-list rather than "everything except X": a team permission added later should have to be considered here deliberately, not inherited by every org admin the moment it is seeded.

- `return false`: team.transfer_ownership and anything new: not inherited.
