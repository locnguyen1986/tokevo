package contract

type Service string

const (
	ServiceUnset   Service = ""
	ServiceGateway Service = "gateway"
	ServiceAuth    Service = "auth"
	ServiceCore    Service = "core"
	ServiceBilling Service = "billing"
)

type AuthorizationKind string

const (
	AuthzUnset AuthorizationKind = ""

	AuthzNone          AuthorizationKind = "none"
	AuthzAuthOnly      AuthorizationKind = "auth-only"
	AuthzPermission    AuthorizationKind = "permission"
	AuthzInternalEmail AuthorizationKind = "internal-email"
	//nolint:gosec // G101: an authorization kind label, not a credential
	AuthzAPIKeyOrJWT AuthorizationKind = "apikey-or-jwt"

	//nolint:gosec // G101: an authorization kind label, not a credential
	AuthzOTLPAPIKey AuthorizationKind = "otlp-apikey"
)

type ScopeSource string

const (
	ScopeSourceUnset ScopeSource = ""

	ScopeNotApplicable ScopeSource = "none"

	ScopeStatic ScopeSource = "static"

	ScopeFromPath ScopeSource = "path"

	ScopeFromBody ScopeSource = "body"
)

type RoutePolicy struct {
	Method string
	Path   string

	Service Service

	AuthzKind AuthorizationKind

	TargetAuthzKind AuthorizationKind

	ScopeKind   ScopeKind
	ScopeSource ScopeSource
	ScopeParam  string

	Permission string

	Frozen bool
}
