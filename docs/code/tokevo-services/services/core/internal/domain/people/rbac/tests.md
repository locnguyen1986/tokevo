# tokevo-services/services/core/internal/domain/people/rbac: tests

## manifest_test.go

### `TestPermissionCallSiteCountsAnnotateCatalog`

- `perms := []Permission{`: Pick permissions the generator finds at real RequirePermission gates (org.admin; admin.settings.manage gained its gate with the platform settings routes) and one no route gates on (admin.example.manage is no real permission, so the manifest generator never sees it).

## snapshot_apikey_test.go

### `TestNewAPIKeySnapshotForOrg_CopiesOnlyTheBoundOrg`

TestNewAPIKeySnapshotForOrg_CopiesOnlyTheBoundOrg pins the shape: the platform bucket stays the Member set even when the owner is a platform admin, the bound organization's bucket is the owner's, and the owner's other organizations and teams are not the key's.

- `snap.Permissions[orgKey(1)]["org.billing.view"] = false`: The copy is a copy: mutating the snapshot must not reach the owner map.

## snapshot_test.go

### `TestRoleNameRank_HighestWins`

- `{"qa_reviewer", RoleMember, RoleMember},`: custom role rank 0 loses to Member

### `TestScopeKey_StableAcrossNilAndZero`

- `require.Equal(t, "team:0", Scope{Kind: ScopeTeam, ID: ptr(0)}.Key())`: Nil ID at non-platform scope is still distinct from id=0 — the engine doesn't enforce that here; it's a DB invariant.

### `TestSnapshot_HasMinimumRole`

- `require.False(t, snap.HasMinimumRole(teamScope, "qa_reviewer"))`: Custom role names are never accepted as a minimum gate.
