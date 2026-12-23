# tokevo-services/services/core/internal/bootstrap/httpserver: tests

## media_security_test.go

### `TestMediaCompatibilityAliasUsesRealAuthChain`

Exercise the real delegation verifier, principal plumbing and RequireAuth with a nonnil user service. A fake gate setting AuthorizedRequest misses the bug: RequireAuth also needs the domain principal created by RequireGatewayPrincipal.

- `for _, kind := range []delegation.PrincipalType{delegation.PrincipalUser, delegation.PrincipalAPIKey} {`: The gateway's identity-only media policy must leave an orgless principal orgless. Core then refuses it before inspecting the upload or repository, even when request fields or headers nominate a real organization's ID.

### `TestMediaProductionMountRemainsProtected`

Full mountRoutes constructs every unrelated feature route. Pin the production mount here so the real-chain test above cannot silently diverge onto a private test-only registration when the v1 aggregator or HTTP server changes.
