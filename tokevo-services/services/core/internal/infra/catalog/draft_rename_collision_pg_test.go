package catalog

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/catalog/catalogadmin"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func draftWithOffering(t *testing.T, repos catalogadmin.Repos, providerID uint, publicID, key, offeringID string) (*domainmodel.ModelCatalog, *domainmodel.ProviderModel) {
	t.Helper()
	ctx := context.Background()
	m := &domainmodel.ModelCatalog{PublicID: publicID, ModelDisplayName: "Draft"}
	require.NoError(t, repos.Catalogs.Create(ctx, m))
	require.NoError(t, repos.Catalogs.SetLifecycle(ctx, m.ID, domainmodel.LifecycleDraft))
	return m, addOffering(t, repos, providerID, m.ID, key, offeringID)
}

func addOffering(t *testing.T, repos catalogadmin.Repos, providerID, modelID uint, key, offeringID string) *domainmodel.ProviderModel {
	t.Helper()
	pm := &domainmodel.ProviderModel{
		PublicID: offeringID, ProviderID: providerID, Kind: domainmodel.ProviderOpenAI, ModelCatalogID: &modelID,
		ModelPublicID: key, ModelDisplayName: "Draft", ProviderOriginalModelID: key, Active: true,
	}
	require.NoError(t, repos.Offerings.Create(context.Background(), pm))
	return pm
}

func requireKeys(t *testing.T, db *gorm.DB, want map[uint]string) {
	t.Helper()
	for id, key := range want {
		var got string
		require.NoError(t, db.Raw(`SELECT model_public_id FROM provider_models WHERE id = ?`, id).Scan(&got).Error)
		require.Equal(t, key, got, "offering %d", id)
	}
}

func TestDraftRenameRefusesTwoOfferingsOfOneProviderPostgres(t *testing.T) {
	svc, repos, db := newCatalogAdmin(t)
	ctx := context.Background()
	var providerID uint
	require.NoError(t, db.Raw(`INSERT INTO providers(public_id, kind, display_name) VALUES ('prov_collide','openai','A') RETURNING id`).Scan(&providerID).Error)
	m, a := draftWithOffering(t, repos, providerID, "acme/draft", "acme/draft", "pmdl_collide_1")
	b := addOffering(t, repos, providerID, m.ID, "draft-legacy", "pmdl_collide_2")

	newID := "acme/renamed"
	_, err := svc.UpdateModel(ctx, "", m.ID, catalogadmin.ModelAttributes{PublicID: &newID}, "rename")
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "error %v; want 409", err)
	require.Contains(t, err.Error(), "delete one of them")
	requireKeys(t, db, map[uint]string{a.ID: "acme/draft", b.ID: "draft-legacy"})
	var stored string
	require.NoError(t, db.Raw(`SELECT public_id FROM model_catalogs WHERE id = ?`, m.ID).Scan(&stored).Error)
	require.Equal(t, "acme/draft", stored)
}

func TestDraftRenameOntoADeletedOfferingsKeyIsAConflictPostgres(t *testing.T) {
	svc, repos, db := newCatalogAdmin(t)
	ctx := context.Background()
	var providerID uint
	require.NoError(t, db.Raw(`INSERT INTO providers(public_id, kind, display_name) VALUES ('prov_deleted','openai','A') RETURNING id`).Scan(&providerID).Error)
	m, a := draftWithOffering(t, repos, providerID, "acme/draft", "acme/draft", "pmdl_deleted_1")
	_, gone := draftWithOffering(t, repos, providerID, "acme/old", "acme/renamed", "pmdl_deleted_2")
	require.NoError(t, db.Exec(`UPDATE provider_models SET deleted_at = now() WHERE id = ?`, gone.ID).Error)

	newID := "acme/renamed"
	_, err := svc.UpdateModel(ctx, "", m.ID, catalogadmin.ModelAttributes{PublicID: &newID}, "rename")
	require.True(t, platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict), "error %v; want 409", err)
	requireKeys(t, db, map[uint]string{a.ID: "acme/draft"})
}
