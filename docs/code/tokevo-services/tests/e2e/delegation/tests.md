# tokevo-services/tests/e2e/delegation: tests

## jwks_test.go

### `TestJWKSPublished`

TestJWKSPublished verifies the gateway exposes its public Ed25519 key set at /.well-known/tokevo-authz-jwks.json so downstream services can verify minted delegation JWTs. Plan §5.4.

- `resp, body := testclient.DoWithToken(t, http.MethodGet, "/.well-known/tokevo-authz-jwks.json", nil, "-")`: The JWKS doc is public — no token.
