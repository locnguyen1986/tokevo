# tokevo-services/services/contract/authz/headers

## headers.go

Package headers exposes the canonical X-Tokevo-Authz-\* header names that form the gateway → core handoff contract. The constants live under pkg/ so that future external services (notably the post-split tokevo-core binary and connector MCPs) can import them without crossing Go's internal/ boundary.

The bare X-Tokevo-\* prefix (Dispatch-Source, Event, TaskId, ...) is reserved for application-level signals and is NOT part of this package.

### `PrincipalID`

PrincipalID is the numeric principal identifier (users.id / api_keys.id). Stringified for transport.

### `PrincipalType`

PrincipalType is one of "user", "api_key", "service".

### `PrincipalEmail`

PrincipalEmail is the caller email; empty for non-user principals.

### `Subject`

Subject mirrors the JWT `sub` claim for audit purposes.

### `OrgID`

OrgID is the numeric organization identifier.

### `SnapshotVersion`

SnapshotVersion is the rbac_meta.schema_version observed at the gateway when authorization was decided. Core uses it to detect stale snapshots without re-running the gateway's RBAC chain.

### `Permission`

Permission is the RBAC permission string the gateway already verified. Core may treat it as authoritative.

### `ScopeKind`

ScopeKind is one of "platform", "org", "team", or "none".

### `ScopeID`

ScopeID is the resolved numeric scope identifier (slugs are resolved at the gateway before this header is set).

### `DelegatedToken`

DelegatedToken is the optional gateway-minted JWS used by the few outbound paths that must call back into Tokevo on the user's behalf.

### `Authorization`

Authorization is the standard HTTP header carrying inbound bearer tokens (Keycloak JWT, sk_\* API key, runner token). The gateway-side auth middleware reads it; the strip middlewares delete it after extraction so handlers cannot accidentally re-read it.

### `APIKey`

APIKey is the canonical channel for sk_\* API keys arriving via non-Authorization channels (OTLP exporters, programmatic clients).

### `All`

All returns the full set of X-Tokevo-Authz-\* header names. It exists so gateway sanitization middleware and tests can iterate the list without duplicating string literals.
