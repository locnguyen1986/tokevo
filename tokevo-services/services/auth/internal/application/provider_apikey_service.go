package application

import (
	"context"

	"tokevo/auth/internal/repository/postgres"
)

type ProviderAPIKeyService struct {
	store *postgres.Store
}

func NewProviderAPIKeyService(store *postgres.Store) *ProviderAPIKeyService {
	return &ProviderAPIKeyService{store: store}
}

func (s *ProviderAPIKeyService) StoreProviderAPIKey(ctx context.Context, orgID int64, providerID, apiKey string) error {
	return s.store.CreateProviderAPIKey(ctx, orgID, providerID, apiKey)
}

func (s *ProviderAPIKeyService) GetProviderAPIKey(ctx context.Context, orgID int64, providerID string) (string, error) {
	return s.store.GetProviderAPIKey(ctx, orgID, providerID)
}

func (s *ProviderAPIKeyService) DeleteProviderAPIKey(ctx context.Context, orgID int64, providerID string) error {
	return s.store.DeleteProviderAPIKey(ctx, orgID, providerID)
}
