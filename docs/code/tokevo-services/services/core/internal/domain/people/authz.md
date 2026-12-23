# tokevo-services/services/core/internal/domain/people/authz

## access.go

Package authz defines core's read-side port to the auth service — the single owner of RBAC state. Core consumes authorization three ways:

1. The delegation JWT minted by the gateway (verified permission, scope, principal, rbac_version) — covers "may this request do this action".
2. ScopeAccess from this package — covers row filtering ("which teams may this user read?") without core keeping an RBAC copy.
3. Resource containment checks against core's own business data.

There is no core-local RBAC engine behind any of these.

### `ScopeAccess`

ScopeAccess is a principal's standing for one (scope kind, permission) pair, as reported by the auth service.

### `ScopeAccess.ScopeIDs`

ScopeIDs are the scopes where live assignments grant the permission.

### `ScopeAccess.AdminOrgIDs`

AdminOrgIDs are organizations where the principal holds org.admin. Org admins reach every team/project of their org — expand against business data (the scope's organization_id).

### `ScopeAccess.PlatformAdmin`

PlatformAdmin reports platform owner/admin standing: access to everything, no expansion needed.

### `ScopeAccess.Version`

Version is the auth RBAC version the answer was computed at. Compare with the rbac_version in the delegation JWT to decide cache freshness.

### `ScopeAccess.Allows`

Allows reports whether the access covers a concrete scope, given the scope's owning organization (0 when unknown — org-admin expansion is then skipped for that scope).

### `PermissionSnapshot`

PermissionSnapshot is a principal's full effective permission set as reported by the auth service. Keys of Permissions are scope keys in the "\<kind>:\<id>" format ("platform:", "org:5", "team:77") — identical to core's rbac.Scope.Key() — so the snapshot drops into the existing \*rbac.Snapshot check helpers without translation.

### `PermissionSnapshot.Version`

Version is the auth RBAC version the snapshot was computed at. Compare with the rbac_version in the delegation JWT to decide cache freshness.

### `AccessReader`

AccessReader answers bulk authorization reads from the auth service. Implemented by the HTTP client in infra (with a version-keyed cache); tests use fakes.

### `AccessReader.ScopeAccess`

ScopeAccess resolves the principal's standing for one (scope kind, permission) pair. minVersion is the rbac_version the caller knows (from the delegation JWT); implementations may serve a cached answer at or above it. Pass 0 to accept any reasonably fresh answer.

### `AccessReader.PermissionSnapshot`

PermissionSnapshot resolves the principal's full permission snapshot. Same freshness contract as ScopeAccess: a cached answer computed at or above minVersion is exact; minVersion 0 accepts any answer within the implementation's TTL.
