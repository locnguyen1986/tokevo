package application

import (
	"context"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"tokevo/auth/internal/domain/mcpgrant"
	"tokevo/contract/insightsaccess"
)

type MCPServiceTokenInput struct {
	OrganizationID int64
	ActorID        int64
	Name           string
	Scopes         []string
	ExpiresInDays  int
	Permissions    []string
	ApplicationID  string
}

func (s *MCPService) CreateServiceToken(ctx context.Context, in MCPServiceTokenInput) (mcpgrant.ServiceToken, string, error) {
	if !s.Configured() {
		return mcpgrant.ServiceToken{}, "", mcpgrant.ErrUnavailable
	}
	if in.OrganizationID <= 0 || in.ActorID <= 0 {
		return mcpgrant.ServiceToken{}, "", mcpgrant.ErrInvalidRequest
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > mcpgrant.MaxServiceTokenName || strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return mcpgrant.ServiceToken{}, "", mcpgrant.ErrServiceTokenName
	}
	days := in.ExpiresInDays
	if days == 0 {
		days = mcpgrant.DefaultServiceTokenDays
	}
	if days < 1 || days > mcpgrant.MaxServiceTokenDays {
		return mcpgrant.ServiceToken{}, "", mcpgrant.ErrServiceTokenExpiry
	}
	scopes := slices.Clone(in.Scopes)
	slices.Sort(scopes)
	if !insightsaccess.ValidServiceScopes(scopes) {
		return mcpgrant.ServiceToken{}, "", mcpgrant.ErrServiceTokenScope
	}
	for _, permission := range insightsaccess.ServicePermissions(scopes) {
		if !slices.Contains(in.Permissions, permission) {
			return mcpgrant.ServiceToken{}, "", mcpgrant.ErrServiceTokenIssuer
		}
	}
	if in.ApplicationID != "" && (s.applications == nil || !s.applications(in.ApplicationID)) {
		return mcpgrant.ServiceToken{}, "", mcpgrant.ErrInvalidRequest
	}
	secret, err := mcpSecret(insightsaccess.ServiceTokenPrefix)
	if err != nil {
		return mcpgrant.ServiceToken{}, "", err
	}
	now := time.Now().UTC()
	token, err := s.store.CreateMCPServiceToken(ctx, mcpgrant.ServiceToken{
		ID: uuid.NewString(), OrganizationID: in.OrganizationID, Name: name, Scopes: scopes,
		TokenHash: mcpHash(secret), CreatedBy: in.ActorID, CreatedAt: now, ExpiresAt: now.Add(time.Duration(days) * 24 * time.Hour),
		ApplicationID: in.ApplicationID,
	})
	if err != nil {
		return mcpgrant.ServiceToken{}, "", err
	}
	return token, secret, nil
}

func (s *MCPService) ListServiceTokens(ctx context.Context, organizationID int64) ([]mcpgrant.ServiceToken, error) {
	if s == nil || s.store == nil {
		return nil, mcpgrant.ErrUnavailable
	}
	if organizationID <= 0 {
		return nil, mcpgrant.ErrInvalidRequest
	}
	return s.store.ListMCPServiceTokens(ctx, organizationID)
}

func (s *MCPService) RevokeServiceToken(ctx context.Context, organizationID int64, tokenID string, actorID int64) error {
	if s == nil || s.store == nil {
		return mcpgrant.ErrUnavailable
	}
	if _, err := uuid.Parse(tokenID); err != nil || organizationID <= 0 {
		return mcpgrant.ErrServiceTokenNotFound
	}
	return s.store.RevokeMCPServiceToken(ctx, organizationID, tokenID, actorID)
}

func (s *MCPService) ResolveService(ctx context.Context, token string) (mcpgrant.ServiceIdentity, error) {
	if !s.Configured() {
		return mcpgrant.ServiceIdentity{}, mcpgrant.ErrUnavailable
	}
	if !validMCPSecret(token, insightsaccess.ServiceTokenPrefix) {
		return mcpgrant.ServiceIdentity{}, mcpgrant.ErrInvalidGrant
	}
	return s.store.ResolveMCPServiceToken(ctx, mcpHash(token), time.Now().UTC())
}

func (s *MCPService) ResolveServiceMember(ctx context.Context, identity mcpgrant.ServiceIdentity, email string) (mcpgrant.ServiceMember, error) {
	email = insightsaccess.NormalizeEmail(email)
	if parsed, err := mail.ParseAddress(email); err != nil || parsed.Address != email || len(email) > 254 {
		return mcpgrant.ServiceMember{}, mcpgrant.ErrServiceMember
	}
	return s.store.ResolveMCPServiceMember(ctx, identity.Token.OrganizationID, email)
}

func IsServiceToken(token string) bool {
	return strings.HasPrefix(token, insightsaccess.ServiceTokenPrefix)
}

func (s *MCPService) LegacyEmailActor(ctx context.Context, organizationID int64) (bool, error) {
	return s.store.MCPLegacyEmailActor(ctx, organizationID)
}

func (s *MCPService) ResolveDelegatedMember(ctx context.Context, identity mcpgrant.ServiceIdentity, accountID string) (mcpgrant.DelegatedMember, error) {
	if identity.Token.ApplicationID == "" || !insightsaccess.ValidAccountID(accountID) {
		return mcpgrant.DelegatedMember{}, mcpgrant.ErrDelegation
	}
	return s.store.ResolveDelegatedMember(ctx, identity.Token.OrganizationID, identity.Token.ApplicationID, accountID, time.Now().UTC())
}
