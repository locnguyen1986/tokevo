// Package headers exposes the canonical X-Tokevo-Authz-* header names that
// form the gateway → core handoff contract. The constants live under pkg/ so that
// future external services (notably the post-split tokevo-core binary and
// connector MCPs) can import them without crossing Go's internal/ boundary.
//
// The bare X-Tokevo-* prefix (Dispatch-Source, Event, TaskId, ...) is
// reserved for application-level signals and is NOT part of this package
// (plan §2.6, §5.1).
package headers

const (
	// PrincipalID is the numeric principal identifier (users.id /
	// api_keys.id). Stringified for transport.
	PrincipalID = "X-Tokevo-Authz-Principal-ID"

	// PrincipalType is one of "user", "api_key", "service".
	PrincipalType = "X-Tokevo-Authz-Principal-Type"

	// PrincipalEmail is the caller email; empty for non-user principals.
	PrincipalEmail = "X-Tokevo-Authz-Principal-Email"

	// Subject mirrors the JWT `sub` claim for audit purposes.
	Subject = "X-Tokevo-Authz-Subject"

	// OrgID is the numeric organization identifier.
	OrgID = "X-Tokevo-Authz-Org-ID"

	// SnapshotVersion is the rbac_meta.schema_version observed at the
	// gateway when authorization was decided. Core uses it to detect
	// stale snapshots without re-running the gateway's RBAC chain.
	SnapshotVersion = "X-Tokevo-Authz-Snapshot-Version"

	// Permission is the RBAC permission string the gateway already
	// verified. Core may treat it as authoritative.
	Permission = "X-Tokevo-Authz-Permission"

	// ScopeKind is one of "platform", "org", "team", or "none".
	ScopeKind = "X-Tokevo-Authz-Scope-Kind"

	// ScopeID is the resolved numeric scope identifier (slugs are
	// resolved at the gateway before this header is set).
	ScopeID = "X-Tokevo-Authz-Scope-ID"

	// DelegatedToken is the optional gateway-minted JWS used by the few
	// outbound paths that must call back into Tokevo on the user's
	// behalf (plan §5.4).
	DelegatedToken = "X-Tokevo-Authz-Delegated-Token" //nolint:gosec // G101: a header name, not a credential

	// Authorization is the standard HTTP header carrying inbound bearer
	// tokens (Keycloak JWT, sk_* API key, runner token). The gateway-side
	// auth middleware reads it; the strip middlewares delete it after
	// extraction so handlers cannot accidentally re-read it.
	Authorization = "Authorization"

	// APIKey is the canonical channel for sk_* API keys arriving via
	// non-Authorization channels (OTLP exporters, programmatic clients).
	APIKey = "X-API-Key" //nolint:gosec // G101: a header name, not a credential
)

// All returns the full set of X-Tokevo-Authz-* header names. It exists so
// gateway sanitization middleware and tests can iterate the list without
// duplicating string literals.
func All() []string {
	return []string{
		PrincipalID,
		PrincipalType,
		PrincipalEmail,
		Subject,
		OrgID,
		SnapshotVersion,
		Permission,
		ScopeKind,
		ScopeID,
		DelegatedToken,
	}
}
