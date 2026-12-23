# tokevo-services/services/core/internal/domain/people/user: tests

## user_test.go

### `stubUserRepo`

stubUserRepo is a minimal Repository for the post-upsert hook test. Only Upsert is exercised; the rest panic to surface accidental dependencies.

### `TestEnsureUser_NilHookIsIgnored`

- `svc.AddPostUpsertHook(nil)`: shouldn't blow up or be counted

### `TestProvisionByID`

- `if _, err := svc.ProvisionByID(context.Background(), &User{Issuer: "tokevo-gateway", Subject: "1"}); err ==...`: Rejects a zero id (the auth user id is the whole point) and missing issuer/subject placeholders.
- `out, err := svc.ProvisionByID(context.Background(), &User{`: Happy path: persists under the supplied id and defaults auth_provider.

### `TestProvisionByID_FiresPostUpsertHooks`

ProvisionByID must fire the same post-upsert hooks as EnsureUser — it's the only reachable materialization point for new SSO users (team-link, org enroll, RBAC platform-member), since /auth/post-login is gateway-shadowed.
