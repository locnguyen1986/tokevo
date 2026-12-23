package delegation

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"tokevo/contract"
	"tokevo/contract/agentattr"
	pkgdelegation "tokevo/contract/authz/delegation"
	"tokevo/contract/capturecap"
	"tokevo/contract/insightsaccess"
	"tokevo/contract/serviceaccount"
)

type MintRequest struct {
	MCPGrant           *insightsaccess.Grant
	EmailVerified      bool
	OnboardingEligible bool
	Subject            string
	Type               pkgdelegation.PrincipalType
	Email              string
	OrganizationID     int64
	Audience           string
	Purpose            string
	Permissions        []string
	Snapshot           int64
	RequestID          string

	APIKeyID string

	CredentialClass string

	AgentType     string
	AgentID       string
	AgentRevision int64

	ServiceAccountID string

	CaptureCap string

	ServiceAccountName string

	BillingSubjectID string

	ScopeKind           string
	ScopeID             int64
	ScopeOrganizationID int64
	ScopeParentTeamID   int64

	PrincipalTeamID int64

	TTL time.Duration
}

type Minter struct {
	kid        string
	privateKey ed25519.PrivateKey
	now        func() time.Time
}

func NewMinter(kid string, privateKey ed25519.PrivateKey) (*Minter, error) {
	if kid == "" {
		return nil, errors.New("delegation.NewMinter: kid is required")
	}
	if len(privateKey) != ed25519.PrivateKeySize {
		return nil, errors.New("delegation.NewMinter: invalid Ed25519 private key length")
	}
	return &Minter{
		kid:        kid,
		privateKey: privateKey,
		now:        time.Now,
	}, nil
}

const (
	defaultTTL = 60 * time.Second
	maxTTL     = pkgdelegation.MaxTTLSeconds * time.Second
)

func (m *Minter) Mint(req MintRequest) (string, error) {
	if err := validateMintRequest(req); err != nil {
		return "", err
	}

	ttl := req.TTL
	if ttl <= 0 {
		ttl = defaultTTL
	}
	if ttl > maxTTL {
		ttl = maxTTL
	}

	now := m.now().UTC()
	scopeOrganizationID := req.ScopeOrganizationID
	if scopeOrganizationID == 0 && req.ScopeKind == "org" {
		scopeOrganizationID = req.ScopeID
	}
	claims := pkgdelegation.Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    pkgdelegation.Issuer,
			Subject:   req.Subject,
			Audience:  jwt.ClaimStrings{req.Audience},
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ID:        uuid.NewString(),
		},
		TokevoPrincipalType:               req.Type,
		TokevoMCPGrant:                    req.MCPGrant,
		TokevoPrincipalEmail:              req.Email,
		TokevoEmailVerified:               emailVerified(req),
		TokevoOnboardingEligible:          req.Type == pkgdelegation.PrincipalUser && req.EmailVerified && req.OnboardingEligible,
		TokevoPrincipalOrganizationID:     req.OrganizationID,
		TokevoPrincipalAPIKeyID:           strings.TrimSpace(req.APIKeyID),
		TokevoPrincipalCredentialClass:    strings.TrimSpace(req.CredentialClass),
		TokevoBillingSubjectID:            strings.TrimSpace(req.BillingSubjectID),
		TokevoPrincipalAgentType:          strings.TrimSpace(req.AgentType),
		TokevoPrincipalAgentID:            strings.TrimSpace(req.AgentID),
		TokevoPrincipalAgentRevision:      req.AgentRevision,
		TokevoPrincipalServiceAccountID:   strings.TrimSpace(req.ServiceAccountID),
		TokevoPrincipalCaptureCap:         strings.TrimSpace(req.CaptureCap),
		TokevoPrincipalServiceAccountName: strings.TrimSpace(req.ServiceAccountName),
		TokevoPrincipalOrgID:              req.OrganizationID,
		TokevoDelegationPurpose:           req.Purpose,
		TokevoDelegationPermissions:       req.Permissions,
		TokevoScopeKind:                   req.ScopeKind,
		TokevoScopeID:                     req.ScopeID,
		TokevoScopeOrganizationID:         scopeOrganizationID,
		TokevoPrincipalTeamID:             req.PrincipalTeamID,
		TokevoScopeParentTeamID:           req.ScopeParentTeamID,
		TokevoSnapshotVersion:             req.Snapshot,
		TokevoRequestID:                   req.RequestID,
	}

	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	tok.Header["kid"] = m.kid
	signed, err := tok.SignedString(m.privateKey)
	if err != nil {
		return "", fmt.Errorf("delegation.Minter.Mint: sign: %w", err)
	}
	return signed, nil
}

func validateMintRequest(req MintRequest) error {
	if grant := req.MCPGrant; grant != nil {
		if req.Type != pkgdelegation.PrincipalUser || req.Audience != contract.AudienceCore || req.Purpose != contract.PurposeCoreAccess || grant.ID == "" || grant.OrganizationID <= 0 || grant.OrganizationID != req.OrganizationID || !insightsaccess.ValidScopes(grant.Scopes) {
			return errors.New("delegation.Minter.Mint: invalid MCP grant binding")
		}
		for _, permission := range grant.Permissions {
			if permission != insightsaccess.UsagePermission && permission != insightsaccess.InsightsPermission {
				return errors.New("delegation.Minter.Mint: invalid MCP grant permission")
			}
		}
		agent := grant.ServiceAccountID != ""
		organization := grant.OrganizationOwned()
		switch {
		case !grant.ValidOwner():
			return errors.New("delegation.Minter.Mint: invalid MCP grant owner")
		case (agent || organization) && !insightsaccess.ValidServiceScopes(grant.Scopes):
			return errors.New("delegation.Minter.Mint: invalid MCP service grant")
		case agent && !validServiceAccountID(grant.ServiceAccountID):
			return errors.New("delegation.Minter.Mint: invalid MCP service grant")
		case grant.Service() && strings.TrimSpace(req.Email) != "":
			return errors.New("delegation.Minter.Mint: invalid MCP service grant")
		case grant.Delegated() && (grant.OnBehalfOf != insightsaccess.NormalizeEmail(req.Email) || !req.EmailVerified || !grant.AliasConsistent()):
			return errors.New("delegation.Minter.Mint: MCP delegated grant does not match its member")
		case agent && grant.ServiceAccountName != "" && !ValidServiceAccountName(grant.ServiceAccountName):
			return errors.New("delegation.Minter.Mint: malformed MCP service grant name")
		case organization && grant.TokenName != "" && !insightsaccess.ValidTokenName(grant.TokenName):
			return errors.New("delegation.Minter.Mint: malformed MCP service token name")
		case !agent && !organization && (grant.ServiceAccountName != "" || grant.OnBehalfOf != "" || grant.RequestedAs != ""):
			return errors.New("delegation.Minter.Mint: MCP service grant fields without an owner")
		}
	}
	switch {
	case req.Subject == "":
		return errors.New("delegation.Minter.Mint: subject is required")
	case req.Type == "":
		return errors.New("delegation.Minter.Mint: principal type is required")
	case req.Audience == "":
		return errors.New("delegation.Minter.Mint: audience is required")
	case req.Purpose == "":
		return errors.New("delegation.Minter.Mint: purpose is required")
	case req.RequestID == "":
		return errors.New("delegation.Minter.Mint: request id is required")
	case strings.TrimSpace(req.APIKeyID) != "" && req.Type != pkgdelegation.PrincipalAPIKey:
		return errors.New("delegation.Minter.Mint: api key id is only valid for api_key principals")
	case strings.TrimSpace(req.CredentialClass) != "" && req.Type != pkgdelegation.PrincipalAPIKey:
		return errors.New("delegation.Minter.Mint: credential class is only valid for api_key principals")
	case strings.TrimSpace(req.ServiceAccountID) != "" && req.Type != pkgdelegation.PrincipalAPIKey:
		return errors.New("delegation.Minter.Mint: service account id is only valid for api_key principals")
	case strings.TrimSpace(req.ServiceAccountID) != "" && !validServiceAccountID(strings.TrimSpace(req.ServiceAccountID)):
		return fmt.Errorf("delegation.Minter.Mint: malformed service account id %q", req.ServiceAccountID)
	case strings.TrimSpace(req.CaptureCap) != "" && strings.TrimSpace(req.ServiceAccountID) == "":
		return errors.New("delegation.Minter.Mint: capture cap is only valid for agent keys")
	case strings.TrimSpace(req.CaptureCap) != "" && !validCaptureCapClaim(strings.TrimSpace(req.CaptureCap)):
		return fmt.Errorf("delegation.Minter.Mint: unknown capture cap %q", req.CaptureCap)
	case strings.TrimSpace(req.ServiceAccountName) != "" && strings.TrimSpace(req.ServiceAccountID) == "":
		return errors.New("delegation.Minter.Mint: service account name is only valid for agent keys")
	case strings.TrimSpace(req.ServiceAccountName) != "" && !ValidServiceAccountName(strings.TrimSpace(req.ServiceAccountName)):
		return fmt.Errorf("delegation.Minter.Mint: malformed service account name %q", req.ServiceAccountName)
	case (strings.TrimSpace(req.AgentID) != "" || strings.TrimSpace(req.AgentType) != "" || req.AgentRevision != 0) && req.Type != pkgdelegation.PrincipalAPIKey:
		return errors.New("delegation.Minter.Mint: agent attribution is only valid for api_key principals")
	case strings.TrimSpace(req.AgentID) != "" || strings.TrimSpace(req.AgentType) != "" || req.AgentRevision != 0:
		if err := validateAgentAttribution(strings.TrimSpace(req.AgentType), strings.TrimSpace(req.AgentID), req.AgentRevision); err != nil {
			return err
		}
	}
	return nil
}

func validateAgentAttribution(agentType, agentID string, revision int64) error {
	switch {
	case agentID == "":
		return errors.New("delegation.Minter.Mint: agent type or revision without an agent identity")
	case !agentattr.ValidIdentity(agentID):
		return fmt.Errorf("delegation.Minter.Mint: malformed agent identity %q", agentID)
	case agentType != string(agentattr.TypeOfIdentity(agentID)):
		return fmt.Errorf("delegation.Minter.Mint: agent type %q does not match identity %q", agentType, agentID)
	case revision <= 0:
		return errors.New("delegation.Minter.Mint: agent attribution requires a positive revision")
	}
	return nil
}

func validCaptureCapClaim(v string) bool {
	return v == string(capturecap.MetadataOnly) || v == string(capturecap.Off)
}

func ValidServiceAccountName(name string) bool {
	return serviceaccount.ValidName(name)
}

func ValidServiceAccountID(id string) bool { return validServiceAccountID(id) }

func validServiceAccountID(id string) bool {
	const prefix = "sa_"
	if !strings.HasPrefix(id, prefix) || len(id) < len(prefix)+8 || len(id) > 64 {
		return false
	}
	for _, r := range id[len(prefix):] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

func emailVerified(req MintRequest) bool {
	switch req.Type {
	case pkgdelegation.PrincipalUser:
		return req.EmailVerified
	case pkgdelegation.PrincipalAPIKey:
		return req.EmailVerified && strings.TrimSpace(req.ServiceAccountID) == ""
	default:
		return false
	}
}
