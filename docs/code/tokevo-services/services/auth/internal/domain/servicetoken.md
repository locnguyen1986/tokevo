# tokevo-services/services/auth/internal/domain/servicetoken

## servicetoken.go

Package servicetoken owns service-to-service tokens issued by Auth.

Service tokens authenticate one Tokevo service to another (e.g. an ingest endpoint authenticating to a peer) without binding a human user. They are opaque, prefixed strings (`svc_*`) stored as a SHA-256 hash in `tokevo_auth.service_tokens`. Validation is a hash lookup; issuance returns the secret once and never again.

### `Prefix`

Prefix is the canonical prefix for issued tokens.

### `DefaultTTL`

DefaultTTL is the lifetime applied when a caller does not request a shorter value. 30 days is short enough for routine rotation; production callers may pass a tighter TTL.

### `MaxTTL`

MaxTTL caps how long an issued token can live.

### `ErrInvalidServiceName`

Errors returned by the package; the HTTP layer maps these to status codes.

### `Token`

Token is one row of tokevo_auth.service_tokens.

### `IssueInput`

IssueInput is the validated payload to issue a new token.

### `Status`

Status returns a human-readable status for the token at the given time.

### `IssueInput.Validate`

Validate normalises and validates an IssueInput. Caps TTL at MaxTTL and applies DefaultTTL when ttl \<= 0.

### `GenerateSecret`

GenerateSecret returns a freshly generated opaque token and its sha256 hex digest. The plaintext is returned once at issuance and never stored.

### `HashToken`

HashToken returns the canonical digest for an already-issued token. Used by Validate to look up the row.

### `SuffixOf`

SuffixOf returns the last `n` characters of the token plaintext for display purposes. Defaults to the last 6 characters.
