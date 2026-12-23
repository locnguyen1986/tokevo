# tokevo-services/services/core/internal/domain/people/userbootstrap

## service.go

### `Input`

Input describes the authenticated user to materialize after login.

### `Result`

Result summarizes the idempotent post-login side effects.

### `Service`

Service centralizes first-login materialization for invited/pre-assigned users: organization enrollment. These are BUSINESS facts — the RBAC grants they imply travel to the auth service (the single RBAC writer) through the auth-sync outbox the org service emits into. The platform Member baseline is granted by auth at user creation; core no longer seeds or syncs any RBAC state here.

It intentionally contains no HTTP or DB dependencies; collaborators are domain services.

### `Service.Materialize`

Materialize makes an authenticated user fully usable in Core: organization enrollment. Safe to call repeatedly.
