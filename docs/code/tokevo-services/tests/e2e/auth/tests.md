# tokevo-services/tests/e2e/auth: tests

## api_key_test.go

### `TestAPIKeyLifecycle`

TestAPIKeyLifecycle creates an API key, lists it, then revokes it. Verifies the gateway routes /api/auth/\* to the auth service correctly.

- `id, _ = doc["id"].(string)`: Some deployments flatten the response — accept top-level id as a fallback.
- `if !contains(string(listBody), id) {`: The created key MUST appear in the principal's list.

## identity_test.go

### `TestIdentityHappyPath`

TestIdentityHappyPath asserts the canonical /v1/me/identity surface returns the calling principal's identity. The gateway proxies to tokevo-auth which terminates the JWT/API-key.

### `TestLegacyAuthMeRedirects`

TestLegacyAuthMeRedirects verifies /auth/me 308s to /v1/me/identity (URL pattern split). Clients pinned to the old path keep working.

- `client := *testclient.HTTPClient`: Disable redirects so we observe the 308 directly.
- `t.Fatalf("expected 308 (or 200), got %d", resp.StatusCode)`: Some deploys may have already swapped to a 200 passthrough; either is acceptable as long as auth still resolves.

### `TestIdentityUnauthenticated`

TestIdentityUnauthenticated asserts that a request without any credential is rejected before reaching auth.
