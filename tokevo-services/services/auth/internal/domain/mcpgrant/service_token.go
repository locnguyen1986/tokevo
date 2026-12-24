package mcpgrant

import (
	"context"
	"errors"
	"time"
)

const (
	MaxActiveServiceTokens  = 10
	DefaultServiceTokenDays = 90
	MaxServiceTokenDays     = 365
	MaxServiceTokenName     = 64
)

var (
	ErrServiceTokenLimit    = errors.New("organization already holds the maximum number of active MCP tokens")
	ErrServiceTokenNotFound = errors.New("MCP token not found")
	ErrServiceTokenScope    = errors.New("MCP token scopes must be usage and/or insights")
	ErrServiceTokenIssuer   = errors.New("you must hold every permission an MCP token conveys")
	ErrServiceTokenExpiry   = errors.New("MCP token expiry must be between 1 and 365 days")
	ErrServiceTokenName     = errors.New("MCP token name must be 1 to 64 characters")
	ErrServiceMember        = errors.New("no active member of the organization has that email")
	ErrLegacyEmailActor     = errors.New("this organization accepts a member only by delegation (X-Tokevo-Act-For)")
	ErrDelegation           = errors.New("no live delegation from that member to this token's application")
)

type DelegatedMember struct {
	UserID       int64
	PublicID     string
	Email        string
	Subject      string
	DelegationID string
	Scopes       []string
}

const OrganizationPrincipalIssuer = "tokevo:organization-mcp"

type ServiceToken struct {
	ID              string     `json:"id"`
	PrincipalUserID int64      `json:"principal_user_id"`
	OrganizationID  int64      `json:"organization_id"`
	Name            string     `json:"name"`
	Scopes          []string   `json:"scopes"`
	CreatedBy       int64      `json:"-"`
	CreatedByName   string     `json:"created_by_name,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	ExpiresAt       time.Time  `json:"expires_at"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt      *time.Time `json:"last_used_at,omitempty"`
	TokenHash       string     `json:"-"`
	ApplicationID   string     `json:"application_id,omitempty"`
}

func (t ServiceToken) Status(now time.Time) string {
	switch {
	case t.RevokedAt != nil:
		return "revoked"
	case !t.ExpiresAt.After(now):
		return "expired"
	default:
		return "active"
	}
}

type ServiceIdentity struct {
	Token ServiceToken
}

type ServiceMember struct {
	UserID  int64
	Email   string
	Subject string
}

type ServiceTokenStore interface {
	CreateMCPServiceToken(context.Context, ServiceToken) (ServiceToken, error)
	ListMCPServiceTokens(ctx context.Context, organizationID int64) ([]ServiceToken, error)
	RevokeMCPServiceToken(ctx context.Context, organizationID int64, tokenID string, actorID int64) error
	ResolveMCPServiceToken(ctx context.Context, hash string, now time.Time) (ServiceIdentity, error)
	ResolveMCPServiceMember(ctx context.Context, organizationID int64, email string) (ServiceMember, error)
	MCPLegacyEmailActor(ctx context.Context, organizationID int64) (bool, error)
	ResolveDelegatedMember(ctx context.Context, organizationID int64, applicationID, userPublicID string, now time.Time) (DelegatedMember, error)
}
