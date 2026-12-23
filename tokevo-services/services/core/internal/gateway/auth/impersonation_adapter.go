package auth

import (
	"time"

	"tokevo/contract"
	"tokevo/core/internal/domain/people/user"
	infraauth "tokevo/core/internal/infra/auth"
)

type ImpersonationAdapter struct {
	issuer *infraauth.TokenIssuer
}

func NewImpersonationAdapter(issuer *infraauth.TokenIssuer) *ImpersonationAdapter {
	return &ImpersonationAdapter{issuer: issuer}
}

func (a *ImpersonationAdapter) IssueImpersonationAccessToken(target *contract.AppUser, roles []string, impersonatorID, impersonatorEmail string) (string, error) {
	return a.issuer.IssueImpersonationAccessToken(toDomainUser(target), roles, impersonatorID, impersonatorEmail)
}

func (a *ImpersonationAdapter) AccessTTL() time.Duration {
	return a.issuer.AccessTTL()
}

func toDomainUser(u *contract.AppUser) *user.User {
	if u == nil {
		return nil
	}
	return &user.User{
		ID:           u.ID,
		AuthProvider: u.AuthProvider,
		Issuer:       u.Issuer,
		Subject:      u.Subject,
		Username:     u.Username,
		Email:        u.Email,
		Name:         u.Name,
		Picture:      u.Picture,
		LastLoginAt:  u.LastLoginAt,
		CreatedAt:    u.CreatedAt,
		UpdatedAt:    u.UpdatedAt,
	}
}
