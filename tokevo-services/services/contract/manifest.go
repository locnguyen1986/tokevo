package contract

// Service names the binary that owns a route.
type Service string

const (
	ServiceUnset   Service = ""
	ServiceGateway Service = "gateway"
	ServiceAuth    Service = "auth"
	ServiceCore    Service = "core"
	// ServiceBilling is the tokevo-billing binary (ee/services/billing,
	// `tokevo_billing` schema). It owns credit grants, authorizations
	// and Stripe effects; the gateway proxies /v1/billing/* to it.
	ServiceBilling Service = "billing"
)

// AuthorizationKind enumerates how the gateway authorizes the route.
// Standard kinds are enforced by gateway middleware; nonstandard kinds are
// checked inside core handlers.
type AuthorizationKind string

const (
	// AuthzUnset is the zero value; a registered route names a kind.
	AuthzUnset AuthorizationKind = ""

	// Standard — gateway terminates.
	AuthzNone          AuthorizationKind = "none"           // explicit public route, no auth
	AuthzAuthOnly      AuthorizationKind = "auth-only"      // standard JWT/API-key, no permission gate
	AuthzPermission    AuthorizationKind = "permission"     // RBAC permission check
	AuthzInternalEmail AuthorizationKind = "internal-email" // /v1/usage/* model
	//nolint:gosec // G101: an authorization kind label, not a credential
	AuthzAPIKeyOrJWT AuthorizationKind = "apikey-or-jwt" // FROZEN public-API surface

	// The handler's own middleware checks the key.
	//nolint:gosec // G101: an authorization kind label, not a credential
	AuthzOTLPAPIKey AuthorizationKind = "otlp-apikey"
)

// ScopeSource tells the gateway where to find the scope ID at request
// time. Each value implies a different extraction strategy.
type ScopeSource string

const (
	// ScopeSourceUnset is the zero value; a registered route names a source.
	ScopeSourceUnset ScopeSource = ""

	// ScopeNotApplicable declares no scope extraction policy for ScopeNone.
	// It does not strip request-derived scope attribution; identity-only routes
	// that must ignore caller-supplied scope use ScopeStatic instead.
	ScopeNotApplicable ScopeSource = "none"

	// ScopeStatic means there is no caller-selected scope ID. The gateway clears
	// request-derived scope, organization and parent-team IDs. Used for platform
	// scope, implicit active-organization scope, and identity-only ScopeNone
	// routes such as media/files; it does not clear the principal's organization.
	ScopeStatic ScopeSource = "static"

	// ScopeFromPath: ScopeParam names a path token like ":teamId".
	ScopeFromPath ScopeSource = "path"

	// ScopeFromBody: ScopeParam names a JSON field on the request body.
	// Gateway middleware MUST buffer-and-restore the body so the handler
	// can re-read it.
	ScopeFromBody ScopeSource = "body"
)

// RoutePolicy is the manifest entry attached to every registered route.
// Literals use named fields.
type RoutePolicy struct {
	// Method and Path are filled in by Registrar.Register from the call
	// site; authors leave them zero in the literal.
	Method string
	Path   string

	// Service is filled in from the registrar's ownership; authors leave
	// it zero in the literal.
	Service Service

	// AuthzKind is what the gateway enforces TODAY.
	AuthzKind AuthorizationKind

	// TargetAuthzKind is the post-migration goal. Equal to AuthzKind once
	// the migration completes. The graduation lint reads this to decide
	// what middleware must exist before a row leaves
	// nonstandard_auth_in_core.txt.
	TargetAuthzKind AuthorizationKind

	ScopeKind   ScopeKind
	ScopeSource ScopeSource
	ScopeParam  string // path-param name OR body-JSON field name

	// Permission is empty unless AuthzKind == AuthzPermission.
	Permission string

	// Frozen marks the §3 stable public API surface — exempt from
	// path-param standardization (§8) and auth-mechanism changes.
	Frozen bool
}
