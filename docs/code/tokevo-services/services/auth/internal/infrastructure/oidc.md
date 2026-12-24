# tokevo-services/services/auth/internal/infrastructure/oidc

## google.go

### `NewGoogle`

- `validator.alternateIssuer = "accounts.google.com"`: Google ID tokens can use either spelling. Store the canonical issuer.

## keycloak.go

Package oidc owns RS256 token validation against an OIDC provider's JWKS endpoint. Today's only consumer is Keycloak, but the package is shaped so any RS256-based identity provider with a discoverable JWKS endpoint can be wired in by passing its issuer + JWKS URL.

OAuth login in Tokevo is a token-passing flow: the browser redirects to Keycloak, Keycloak issues an RS256 JWT, the SPA forwards it on every API request in `Authorization: Bearer ...`. The "callback" lives entirely in packages/session/src/oauth.ts. Auth's job is to validate the resulting token, ensure a `tokevo_auth.users` row exists for the subject, and let the rest of the identity machinery (RBAC, API keys, refresh tokens) treat the principal like any other authenticated user.

### `Claims`

Claims captures the subset of OIDC claims Auth cares about for upsert / identity resolution. The full token payload is not retained.

### `Claims.Audience`

Audience is the aud claim as a list (a single string becomes one).

### `Claims.IdentityProvider`

IdentityProvider is the alias of the provider Keycloak brokered the login through ("" for a realm password login). Keycloak emits it only when the login client maps the identity_provider session note, which organization SSO ensures (keycloakdir.EnsureIdentityProviderClaim).

### `ErrNotConfigured`

ErrNotConfigured is returned when callers ask the validator to handle a token but the validator was constructed in disabled state.

### `ErrKeysUnavailable`

ErrKeysUnavailable means the provider's signing keys could not be fetched, so the token was neither accepted nor refused.

### `Config`

Config controls validator construction.

### `Validator`

Validator validates RS256 JWTs against an OIDC provider's JWKS keyset.

### `NewValidator`

NewValidator constructs a validator and best-effort fetches the JWKS once at startup. Returns nil + nil when cfg is zero so callers can ask for a validator unconditionally and route by the result.

### `Validator.Ready`

Ready returns true if the validator has at least one usable key. Callers can use this for readiness probes; a not-ready validator will still try to lazily fetch on the next Validate call.

### `Validator.Validate`

Validate parses and validates a RS256 token, returning the trimmed Claims.

### `Validator.refreshKeys`

refreshKeys re-fetches JWKS. Calls are coalesced to one per minute.

### `PeekAlgorithm`

PeekAlgorithm returns the `alg` field from a JWT header without verifying the signature. Used by callers to route between HS256/RS256 paths.
