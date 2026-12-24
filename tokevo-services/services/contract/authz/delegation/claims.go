package delegation

import (
	"crypto/ed25519"
	"errors"
	"tokevo/contract/insightsaccess"

	"github.com/golang-jwt/jwt/v5"
)

const Issuer = "tokevo-gateway"

const MaxTTLSeconds = 300

type PrincipalType string

const (
	PrincipalUser    PrincipalType = "user"
	PrincipalAPIKey  PrincipalType = "api_key"
	PrincipalService PrincipalType = "service"
)

type Claims struct {
	jwt.RegisteredClaims
	TokevoMCPGrant *insightsaccess.Grant `json:"tokevo.mcp.grant,omitempty"`

	TokevoPrincipalType           PrincipalType `json:"tokevo.principal.type"`
	TokevoPrincipalEmail          string        `json:"tokevo.principal.email,omitempty"`
	TokevoEmailVerified           bool          `json:"tokevo.principal.email_verified,omitempty"`
	TokevoOnboardingEligible      bool          `json:"tokevo.principal.onboarding_eligible,omitempty"`
	TokevoPrincipalOrganizationID int64         `json:"tokevo.principal.organization_id,omitempty"`

	TokevoPrincipalAPIKeyID string `json:"tokevo.principal.api_key_id,omitempty"`

	TokevoPrincipalCredentialClass string `json:"tokevo.principal.credential_class,omitempty"`

	TokevoBillingSubjectID string `json:"tokevo.billing.subject_id,omitempty"`

	TokevoPrincipalOrgID int64 `json:"tokevo.principal.org_id,omitempty"`

	TokevoPrincipalTeamID int64 `json:"tokevo.principal.team_id,omitempty"`

	TokevoPrincipalAgentType     string `json:"tokevo.principal.agent_type,omitempty"`
	TokevoPrincipalAgentID       string `json:"tokevo.principal.agent_id,omitempty"`
	TokevoPrincipalAgentRevision int64  `json:"tokevo.principal.agent_revision,omitempty"`

	TokevoPrincipalServiceAccountID string `json:"tokevo.principal.service_account_id,omitempty"`

	TokevoPrincipalCaptureCap string `json:"tokevo.principal.capture_cap,omitempty"`

	TokevoPrincipalServiceAccountName string `json:"tokevo.principal.service_account_name,omitempty"`

	TokevoDelegationPurpose     string   `json:"tokevo.delegation.purpose"`
	TokevoDelegationPermissions []string `json:"tokevo.delegation.permissions"`

	TokevoScopeKind           string `json:"tokevo.scope.kind,omitempty"`
	TokevoScopeID             int64  `json:"tokevo.scope.id,omitempty"`
	TokevoScopeOrganizationID int64  `json:"tokevo.scope.organization_id,omitempty"`
	TokevoScopeParentTeamID   int64  `json:"tokevo.scope.parent_team_id,omitempty"`

	TokevoSnapshotVersion int64  `json:"tokevo.snapshot.version"`
	TokevoRequestID       string `json:"tokevo.request_id"`
}

func (c *Claims) PrincipalOrganizationID() int64 {
	if c == nil {
		return 0
	}
	if c.TokevoPrincipalOrganizationID != 0 {
		return c.TokevoPrincipalOrganizationID
	}
	return c.TokevoPrincipalOrgID
}

type VerifyOptions struct {
	AcceptedAudience string

	AllowedPurposes []string

	PublicKeys KeyResolver

	Revocation RevocationChecker

	Now NowFunc
}

type KeyResolver interface {
	PublicKey(kid string) (ed25519.PublicKey, error)
}

type RevocationChecker interface {
	IsRevoked(jti string) (bool, error)
}

type NowFunc func() int64

var (
	ErrMalformed             = errors.New("delegation: malformed token")
	ErrSignatureInvalid      = errors.New("delegation: signature invalid")
	ErrUnknownKey            = errors.New("delegation: unknown signing key")
	ErrIssuerMismatch        = errors.New("delegation: unexpected issuer")
	ErrAudienceMismatch      = errors.New("delegation: audience not accepted")
	ErrPurposeNotAllowed     = errors.New("delegation: purpose not in allowlist")
	ErrTTLTooLong            = errors.New("delegation: lifetime exceeds 300s cap")
	ErrExpired               = errors.New("delegation: token expired")
	ErrNotYetValid           = errors.New("delegation: token not yet valid")
	ErrJTIRevoked            = errors.New("delegation: jti revoked")
	ErrRevocationUnavailable = errors.New("delegation: revocation checker unavailable")
	ErrMissingClaim          = errors.New("delegation: required claim missing")
)
