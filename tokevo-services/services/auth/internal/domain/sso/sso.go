package sso

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	ProtocolOIDC = "oidc"
	ProtocolSAML = "saml"

	AliasPrefix         = "tokevo-org-"
	PublicIDPrefix      = "sso_"
	ProvenanceAttribute = "tokevo_sso_alias"
)

var (
	ErrInvalid        = errors.New("invalid SSO connection")
	ErrNotFound       = errors.New("SSO connection not found")
	ErrDomainTaken    = errors.New("domain already served by another SSO connection")
	ErrDomainMismatch = errors.New("the identity provider asserted an email outside its organization's verified domains")
	ErrRequired       = errors.New("this email domain must sign in with its organization's single sign-on")
	ErrProvider       = errors.New("identity provider configuration failed")
)

type Connection struct {
	ID              int64
	PublicID        string
	OrganizationID  int64
	Alias           string
	Protocol        string
	DisplayName     string
	MetadataURL     string
	ClientID        string
	Domains         []string
	Enabled         bool
	Enforced        bool
	CreatedByUserID *int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func AliasFor(organizationID int64) string { return fmt.Sprintf("%s%d", AliasPrefix, organizationID) }

func IsConnectionAlias(alias string) bool { return strings.HasPrefix(alias, AliasPrefix) }

func (c *Connection) HasDomain(domain string) bool {
	for _, d := range c.Domains {
		if d == domain {
			return true
		}
	}
	return false
}

func EmailDomain(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") {
		return ""
	}
	return domain
}

type Store interface {
	GetSSOConnectionByOrganization(ctx context.Context, organizationID int64) (*Connection, error)
	GetSSOConnectionByAlias(ctx context.Context, alias string) (*Connection, error)
	GetSSOConnectionByDomain(ctx context.Context, domain string) (*Connection, error)
	SaveSSOConnection(ctx context.Context, c *Connection) error
	DeleteSSOConnection(ctx context.Context, organizationID int64) error
	RemoveSSODomain(ctx context.Context, organizationID int64, domain string) error
	RecordSSOAliasDomains(ctx context.Context, alias string, domains []string) error
	AnySSOProvenance(ctx context.Context) (bool, error)
	SSOAliasDomains(ctx context.Context, alias string) ([]string, error)
}

func CheckLogin(ctx context.Context, store Store, email, identityProvider string) error {
	domain := EmailDomain(email)
	if IsConnectionAlias(identityProvider) {
		conn, err := store.GetSSOConnectionByAlias(ctx, identityProvider)
		if err != nil {
			return err
		}
		if conn == nil || !conn.Enabled || domain == "" || !conn.HasDomain(domain) {
			return ErrDomainMismatch
		}
		return nil
	}
	if domain == "" {
		return nil
	}
	conn, err := store.GetSSOConnectionByDomain(ctx, domain)
	if err != nil {
		return err
	}
	if conn != nil && conn.Enabled && conn.Enforced {
		return ErrRequired
	}
	return nil
}

func CheckAccountProvenance(ctx context.Context, store Store, email string, linked, provenance []string) error {
	domain := EmailDomain(email)
	seen := map[string]bool{}
	for _, alias := range append(append([]string{}, linked...), provenance...) {
		if !IsConnectionAlias(alias) || seen[alias] {
			continue
		}
		seen[alias] = true
		allowed, err := store.SSOAliasDomains(ctx, alias)
		if err != nil {
			return err
		}
		ok := false
		for _, d := range allowed {
			if d == domain {
				ok = true
				break
			}
		}
		if !ok {
			return ErrDomainMismatch
		}
	}
	return nil
}
