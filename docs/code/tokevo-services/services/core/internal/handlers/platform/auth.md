# tokevo-services/services/core/internal/handlers/platform/auth

## jwks_client.go

Package auth resolves the gateway's signing keys for the middleware that accepts gateway-minted tokens (handlers/platform/middleware).

### `JWKSClient`

JWKSClient resolves a JWS kid to an Ed25519 public key by fetching /.well-known/tokevo-authz-jwks.json from a remote gateway and caching the result for refreshInterval. Implements pkgdelegation.KeyResolver.

The client is fail-closed: with no cached key for a kid it returns ErrUnknownKey and the verifier answers 401. A cached key is served past the refresh interval while the gateway cannot be reached, because briefly accepting a retired key is better than refusing every request during a JWKS outage.

Only one fetch runs at a time. While it runs, and for failureBackoff after it fails, requests with a cached key use that key without waiting.

### `JWKSClient.refreshMu`

refreshMu admits one fetch at a time. It is never held together with mu across a network call.

### `JWKSClient.lastAttempt`

- `lastAttempt time.Time`: end of the last fetch, successful or not

### `failureBackoff`

failureBackoff is how long a stale key is served after a failed fetch before another request tries again.

### `unknownKeyInterval`

unknownKeyInterval bounds how often unknown kids cause a fetch.

### `jwksDocument`

jwksDocument matches the RFC 7517 JWKS shape the gateway serves.

### `NewJWKSClient`

NewJWKSClient builds a fetcher against jwksURL. refreshInterval is how long a cached snapshot stays fresh; the first lookup after that fetches again. 0 means 5 minutes. A nil httpClient uses one with a 5 second timeout.

### `JWKSClient.PublicKey`

PublicKey resolves a kid, or returns ErrUnknownKey.

- `if key, known, _, _ = c.lookup(kid); known {`: Another request may have fetched while this one waited.

### `JWKSClient.tooSoon`

tooSoon reports that a kid that is still unknown must not cause a fetch yet. Before the first successful fetch the interval does not apply: a service that starts ahead of the gateway would refuse the first requests for no reason. Requests that waited for a fetch then share its result.

### `JWKSClient.Refresh`

Refresh fetches and parses the JWKS, replacing the in-memory cache on success. Exported so cmd/core's startup can do an eager fetch before serving requests (so the very first inbound is not penalised by the network round-trip).

### `JWKSClient.LastRefreshAge`

LastRefreshAge returns the wall-clock age of the most recent successful JWKS fetch. Used by the metrics exporter to surface tokevo_gateway_jwks_last_refresh_seconds_ago. Returns -1 if no refresh has happened yet.

### `staticResolver`

staticResolver is used by tests to inject a fixed key set without running an HTTP server.

### `NewStaticKeyResolver`

NewStaticKeyResolver returns a KeyResolver backed by an in-memory map. Useful for unit tests; production wires JWKSClient.

### `_`

Compile-time conformance check.
