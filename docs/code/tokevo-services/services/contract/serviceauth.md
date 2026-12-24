# tokevo-services/services/contract/serviceauth

## gateway_jwt.go

### `PermissiveRevocation`

PermissiveRevocation always reports "not revoked": a leaked token stays valid until it expires (60 seconds by default, pkgdelegation.MaxTTLSeconds at most). It is for development and CI; production configuration refuses the setting that selects it.

### `AcceptGatewayJWTConfig`

AcceptGatewayJWTConfig pins the verifier at boot. AllowedPurposes is the closed set of envelope purposes this service accepts.

### `AcceptGatewayJWTConfig.SkipPath`

SkipPath returns true for routes that must bypass the verifier — healthz/readyz and HMAC-protected webhook endpoints, typically. Returning true is equivalent to "this route handles its own auth".

### `AcceptGatewayJWTConfig.LogPrefix`

LogPrefix is prepended to debug logs (e.g. "[ads/gateway-jwt]"). Optional; defaults to "[serviceauth]".

### `AcceptGatewayJWT`

AcceptGatewayJWT returns a gin middleware that verifies inbound gateway-minted delegation JWTs. Mirrors the core-side middleware (services/core/internal/handlers/platform/middleware/accept_gateway_jwt.go) so peer services accept the same envelope.

Behaviour:

- SkipPath(path) → next() (healthz, webhooks, etc.)
- missing/blank Bearer → 401 (no other auth method supported)
- pkgdelegation.Verify failure → 401 (issuer/aud/purpose/exp/sig)
- success → next() (claims left on the request; consumers parse if needed)

- `panic("serviceauth.AcceptGatewayJWT: AcceptedAudience required")`: Without an audience this verifier would accept tokens minted for any service. Refuse to boot a misconfigured gateway-JWT middleware — pkgdelegation.Verify enforces the same invariant.

## jwks_client.go

Package serviceauth provides reusable gateway-JWT inbound auth for downstream peer services. Core has its own copy under internal/handlers/platform/middleware because depguard blocks cross-service internal imports; this shared package serves the new peer services that have no such fence.

Every peer service that accepts gateway-minted delegation JWTs MUST refresh its JWKS at least every 5 minutes, MUST consult a revocation checker (fail-closed if unavailable), and MUST verify the audience pinned at boot.

### `JWKSClient`

JWKSClient resolves a JWS `kid` header to an Ed25519 public key by fetching /.well-known/tokevo-authz-jwks.json from the gateway and caching the result. Mirrors core's JWKSClient (services/core/internal/ handlers/platform/auth/jwks_client.go) so the verify semantics stay identical across services.

### `JWKSClient.lastAttempt`

- `lastAttempt time.Time`: end of the last fetch, successful or not

### `JWKSClient.lastErr`

- `lastErr     error`: result of the last fetch, surfaced to PublicKey on miss

### `JWKSClient.refreshMu`

refreshMu admits one fetch at a time, so concurrent cache misses share one HTTP request.

### `failureBackoff`

failureBackoff is how long a stale key is served after a failed fetch before another request tries again.

### `unknownKeyInterval`

unknownKeyInterval bounds how often unknown kids cause a fetch, so tokens with made-up kids cannot flood the gateway.

### `maxJWKSBodyBytes`

maxJWKSBodyBytes caps the size of a fetched JWKS document to defend against a misbehaving / hostile gateway returning a massive response. A real JWKS doc is well under 4 KB; 1 MiB is generous.

### `NewJWKSClient`

NewJWKSClient builds a fetcher against jwksURL. refreshInterval is how long a cached snapshot stays fresh before the next lookup triggers a refresh; pass 0 for the 5-minute default.

### `JWKSClient.PublicKey`

PublicKey resolves a kid. An unknown kid causes a fetch, at most once per unknownKeyInterval, so a key the gateway has just started signing with is accepted at once. A known key past the refresh interval also causes a fetch, and is served while the gateway cannot be reached.

When the kid stays unknown and the last fetch failed, that error is wrapped beside ErrUnknownKey so a log line shows the cause.

- `return key, nil`: another request is fetching
- `if key, known, _, _ = c.lookup(kid); known {`: Another request may have fetched while this one waited.

### `JWKSClient.tooSoon`

tooSoon reports that a kid that is still unknown must not cause a fetch yet. Before the first successful fetch the interval does not apply: a service that starts ahead of the gateway would refuse the first requests for no reason. Requests that waited for a fetch then share its result.

### `JWKSClient.Refresh`

Refresh fetches the JWKS unless the cached one is still fresh. Services call it at start so the first request does not wait for the fetch. Concurrent callers share one fetch.

### `JWKSClient.fetch`

fetch replaces the cached keys and records the outcome. The caller holds refreshMu. The body is capped at maxJWKSBodyBytes.

## revocation_snapshot.go

### `SnapshotRevocation`

SnapshotRevocation is a strict RevocationChecker backed by a durable store the owning service already has, kept in memory and refreshed on a timer.

\# Why a snapshot and not a lookup per request

The obvious shape — query the store for each presented jti, cache the answer — does nothing here, because the gateway mints a NEW token with a NEW jti for every request. A per-jti cache would never hit, so that shape is one database round trip added to the authentication path of every inbound call.

The revocation set, by contrast, is tiny by construction: an entry is only useful for as long as a token carrying that jti could still verify, and pkgdelegation.MaxTTLSeconds caps that at five minutes. So the whole live set fits in memory with room to spare, and the request path becomes a map lookup. This is the same trade the JWKS client already makes for signing keys.

\# What it costs

Propagation is not instant: a revocation published to the store becomes effective at the next refresh. With the default interval that is a couple of seconds against a token lifetime of sixty, which is the point of the exercise. A design that needed sub-refresh propagation would need a push channel, and that is a different (and much larger) piece of work.

\# Fail closed, and what that actually means

Two distinct failures, and neither may answer "not revoked":

- The FIRST load fails. Then the service does not start. A process that has never read the revocation set cannot distinguish an empty set from an unreachable one, and starting anyway is exactly the silent-permissive behaviour this type exists to replace.
- Refreshes stop succeeding for longer than staleAfter. Then IsRevoked returns an error, and pkgdelegation's verifier treats an error as unavailable and rejects the token. Requests fail rather than being admitted against a set that may be missing a revocation.

The second failure mode is the one worth being explicit about: it turns a store outage into an authentication outage. That is the intended trade — but it is only defensible because the store is the service's OWN database, which it cannot serve without anyway. Backing this with a separate system would add a failure domain that can take down authentication while the service is otherwise healthy; backing it with the local database does not.

### `SnapshotRevocationConfig`

SnapshotRevocationConfig tunes the refresher. Zero values take the defaults, which are chosen against pkgdelegation.MaxTTLSeconds (300s): a revocation is effective well inside the lifetime of any token that could still carry the revoked jti, and staleness is declared long before a token minted at the last good refresh would itself have expired.

### `SnapshotRevocationConfig.Load`

Load returns the currently-live revoked jtis. Entries whose usefulness has expired SHOULD be filtered by the query — see the migrations, which index on expires_at for exactly this.

### `SnapshotRevocationConfig.Refresh`

Refresh is the interval between loads. Default 2s.

### `SnapshotRevocationConfig.StaleAfter`

StaleAfter is how long the snapshot may go without a successful load before IsRevoked starts failing closed. Default 30s — five refreshes' worth of grace, and an order of magnitude inside MaxTTLSeconds.

### `SnapshotRevocationConfig.Timeout`

Timeout bounds a single load. Default 3s.

### `NewSnapshotRevocation`

NewSnapshotRevocation performs the first load synchronously and returns an error if it fails: a service that cannot read the revocation set must not start. Call Start to begin refreshing, and Close to stop.

### `SnapshotRevocation.Start`

Start begins refreshing in the background. Safe to call once.

- `_ = s.reload(context.Background())`: A failed refresh is deliberately not fatal here: the staleness check in IsRevoked is what turns sustained failure into refusal, and a single blip should not take the process down.

### `SnapshotRevocation.Close`

Close stops the refresher. Idempotent.

### `SnapshotRevocation.IsRevoked`

IsRevoked implements pkgdelegation.RevocationChecker.

- `return false, errors.New("serviceauth: empty jti")`: A token with no jti cannot be revoked individually, so admitting it would create a credential with no kill switch at all.
- `return true, nil`: A positive answer is trustworthy even from a stale snapshot: a jti that was revoked does not become un-revoked, so report it without consulting the staleness bound.

### `SnapshotRevocation.Healthy`

Healthy reports whether the snapshot is fresh enough to answer. Readiness probes can gate traffic on it, so a replica whose snapshot has gone stale stops receiving requests instead of rejecting them one at a time.
