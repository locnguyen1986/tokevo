package catalog

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/catalog/catalogadmin"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func TestRenamingAModelRenamesItsOfferingsOnlyPostgres(t *testing.T) {
	svc, repos, db := newCatalogAdminWrapped(t, activeProviders{}, func(r catalogadmin.Repos) catalogadmin.Repos { return r })
	ctx := context.Background()
	var providerID uint
	require.NoError(t, db.Raw(`INSERT INTO providers(public_id, kind, display_name) VALUES ('prov_name','openai','A') RETURNING id`).Scan(&providerID).Error)

	ids := map[string]uint{}
	for _, key := range []string{"acme/one", "acme/two"} {
		m := &domainmodel.ModelCatalog{PublicID: key, ModelDisplayName: "Old"}
		require.NoError(t, repos.Catalogs.Create(ctx, m))
		ids[key] = m.ID
		require.NoError(t, repos.Offerings.Create(ctx, &domainmodel.ProviderModel{
			PublicID: "pmdl_" + key, ProviderID: providerID, Kind: domainmodel.ProviderOpenAI, ModelCatalogID: &m.ID,
			ModelPublicID: key, ModelDisplayName: "Old", ProviderOriginalModelID: key,
		}))
	}
	name := "New"
	_, err := svc.UpdateModel(ctx, "", ids["acme/one"], catalogadmin.ModelAttributes{DisplayName: &name}, "label")
	require.NoError(t, err)

	for key, want := range map[string]string{"acme/one": "New", "acme/two": "Old"} {
		var got string
		require.NoError(t, db.Raw(`SELECT model_display_name FROM provider_models WHERE model_public_id = ?`, key).Scan(&got).Error)
		require.Equal(t, want, got, key)
	}
}
