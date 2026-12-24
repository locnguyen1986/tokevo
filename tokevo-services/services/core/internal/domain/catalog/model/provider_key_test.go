package model

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/platform/query"
	"tokevo/core/internal/utils/httpclients/chat"
)

// keyStore records what reached the auth service.
type keyStore struct {
	ProviderAPIKeyManager
	stored  map[string]string
	deleted []string
}

func (k *keyStore) StoreProviderAPIKey(_ context.Context, _ uint, id, key string) error {
	if k.stored == nil {
		k.stored = map[string]string{}
	}
	k.stored[id] = key
	return nil
}

func (k *keyStore) DeleteProviderAPIKey(_ context.Context, _ uint, id string) error {
	k.deleted = append(k.deleted, id)
	return nil
}

type rowStore struct {
	ProviderRepository
	rows []*Provider
}

func (r *rowStore) FindByFilter(context.Context, ProviderFilter, *query.Pagination) ([]*Provider, error) {
	return r.rows, nil
}

func (r *rowStore) FindByPublicID(_ context.Context, id string) (*Provider, error) {
	for _, p := range r.rows {
		if p.PublicID == id {
			return p, nil
		}
	}
	return nil, nil
}
func (r *rowStore) Create(_ context.Context, p *Provider) error {
	r.rows = append(r.rows, p)
	return nil
}
func (r *rowStore) Update(context.Context, *Provider) error { return nil }
func (r *rowStore) DeleteByID(context.Context, uint) error  { r.rows = nil; return nil }

type noModels struct{ ProviderModelRepository }

func (noModels) FindByFilter(context.Context, ProviderModelFilter, *query.Pagination) ([]*ProviderModel, error) {
	return nil, nil
}

func TestARefusedProviderSaveDoesNotTouchTheStoredKey(t *testing.T) {
	ctx := context.Background()
	keys, rows := &keyStore{}, &rowStore{}
	s := NewProviderService(rows, nil, nil, keys)
	bad := map[string]string{MetadataKeySyncExcludePattern: "("}

	_, err := s.RegisterProvider(ctx, RegisterProviderInput{Name: "P", Vendor: "custom", BaseURL: "https://p.example/v1", APIKey: "k", Metadata: bad})
	require.Error(t, err)
	require.Empty(t, keys.stored)

	for _, key := range []string{"", "new"} {
		p := &Provider{PublicID: "prov_1", Kind: ProviderCustom, Category: ProviderCategoryLLM, EncryptedAPIKey: AuthServiceKeyMarker}
		_, err = s.UpdateProvider(ctx, p, UpdateProviderInput{APIKey: &key, Metadata: &bad})
		require.Error(t, err)
		require.Empty(t, keys.stored)
		require.Empty(t, keys.deleted)
		require.Equal(t, AuthServiceKeyMarker, p.EncryptedAPIKey)
	}
}

func TestEnsureProviderCreatesOnceAndThenLeavesTheRowAlone(t *testing.T) {
	ctx := context.Background()
	keys, rows := &keyStore{}, &rowStore{}
	s := NewProviderService(rows, nil, nil, keys)
	seed := RegisterProviderInput{Name: "Remote", Vendor: "custom", BaseURL: "https://seed.example/v1", APIKey: "seed-key", Active: true}

	created, err := s.EnsureProvider(ctx, seed)
	require.NoError(t, err)
	require.Equal(t, "seed-key", keys.stored[created.PublicID])

	created.Active = false
	created.Metadata = map[string]string{MetadataKeySyncExcludePattern: "beta"}
	keys.stored[created.PublicID] = "console-key"
	for _, key := range []string{"", "seed-key"} {
		seed.APIKey = key
		again, err := s.EnsureProvider(ctx, seed)
		require.NoError(t, err)
		require.Same(t, created, again)
	}
	require.False(t, created.Active)
	require.Equal(t, "beta", created.Metadata[MetadataKeySyncExcludePattern])
	require.Equal(t, "console-key", keys.stored[created.PublicID])
	require.Empty(t, keys.deleted)
	require.Len(t, rows.rows, 1)
}

func TestDeletingAProviderDeletesItsKey(t *testing.T) {
	keys := &keyStore{}
	rows := &rowStore{rows: []*Provider{{ID: 1, PublicID: "prov_1", EncryptedAPIKey: AuthServiceKeyMarker}}}
	s := NewProviderService(rows, NewProviderModelService(noModels{}, nil), nil, keys)
	require.NoError(t, s.DeleteProviderByPublicID(context.Background(), "prov_1"))
	require.Equal(t, []string{"prov_1"}, keys.deleted)
}

func TestListedPricesRoundToTheNearestMicroDollar(t *testing.T) {
	for usd, want := range map[any]MicroUSD{0.000249: 249, "0.000249": 249, 0.0000009: 1, 0.0000001: 1, 0.0: 0, 1.5: 1_500_000} {
		got := extractPricing(map[string]any{"lines": []any{map[string]any{"unit": "per_1k_prompt_tokens", "amount": usd}}})
		require.Equal(t, want, got.Lines[0].Amount, "%v", usd)
	}
}

func TestExtractFamilyPrefersTheMostSpecificFamily(t *testing.T) {
	for range 50 {
		require.Equal(t, "claude-3.5", extractFamily("anthropic/claude-3.5-sonnet"))
		require.Equal(t, "claude-3", extractFamily("anthropic/claude-3-opus"))
		require.Equal(t, "mixtral", extractFamily("mistralai/mixtral-8x7b"))
	}
}

func TestAModelIDContainingJanKeepsItsCategory(t *testing.T) {
	pm := buildProviderModelFromRaw(&Provider{Kind: ProviderCustom}, nil, chat.Model{ID: "acme/django-coder"})
	require.NotEqual(t, "jan", pm.Category)
}
