# tokevo-services/services/core/internal/domain/people/userbootstrap: tests

## service_test.go

### `TestMaterializeIsBusinessOnly`

TestMaterializeIsBusinessOnly pins the post-RBAC-consolidation contract: the materializer performs business linking only (organization auto-enrollment) — it seeds no RBAC state and syncs nothing. The grants implied by the business writes travel through the auth-sync outbox the org service emits into, and the platform Member baseline is granted by auth at user creation.

### `TestMaterializeZeroUserNoOp`

TestMaterializeZeroUserNoOp keeps the guard for anonymous callers.
