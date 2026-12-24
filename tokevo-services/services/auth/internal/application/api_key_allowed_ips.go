package application

import (
	"context"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/serviceaccount"
)

type AllowedIPsRepository interface {
	SetAPIKeyAllowedIPs(ctx context.Context, keyID string, allowed []string) (apikey.Key, bool, error)
}

func (s *APIKeyService) SetAllowedIPs(ctx context.Context, user identity.User, keyID string, allowed []string) (apikey.Key, error) {
	if s == nil || s.repo == nil {
		return apikey.Key{}, ErrAuthDisabled
	}
	repo, ok := s.repo.(AllowedIPsRepository)
	if !ok {
		return apikey.Key{}, ErrAuthDisabled
	}
	allowed, err := apikey.NormalizeAllowedIPs(allowed)
	if err != nil {
		return apikey.Key{}, err
	}
	key, err := s.findOwnedKey(ctx, user, keyID)
	if err != nil {
		return apikey.Key{}, err
	}
	if key.IsSystem {
		return apikey.Key{}, apikey.ErrNotFound
	}
	updated, ok, err := repo.SetAPIKeyAllowedIPs(ctx, key.ID, allowed)
	if err != nil {
		return apikey.Key{}, err
	}
	if !ok {
		return apikey.Key{}, apikey.ErrRevoked
	}
	return updated, nil
}

func (s *ServiceAccountService) SetKeyAllowedIPs(ctx context.Context, orgID int64, publicID, keyID string, allowed []string, actorID int64, authority serviceaccount.Authority) (apikey.Key, error) {
	allowed, err := apikey.NormalizeAllowedIPs(allowed)
	if err != nil {
		return apikey.Key{}, err
	}
	acct, err := s.managed(ctx, orgID, publicID, authority)
	if err != nil {
		return apikey.Key{}, err
	}
	return s.repo.SetServiceAccountKeyAllowedIPs(ctx, acct.ID, keyID, allowed, actorID)
}
