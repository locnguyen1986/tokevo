package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
	"tokevo/core/internal/infra/inference"
)

func remoteUpstream(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var listings atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		listings.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"boot","object":"model"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &listings
}

func bootCatalog(t *testing.T, h *pgInstall) (providerID uint, offeringPublicID string) {
	t.Helper()
	ctx := context.Background()
	providerID = h.provider(t, "prov_remote", model.ProviderCustom, "Remote LLM Provider", `{}`)
	require.NoError(t, h.db.Exec(`UPDATE providers SET active = false WHERE id = ?`, providerID).Error)
	m := &model.ModelCatalog{PublicID: "acme/boot", ModelDisplayName: "Boot"}
	require.NoError(t, h.repos.Catalogs.Create(ctx, m))
	require.NoError(t, h.repos.Catalogs.SetLifecycle(ctx, m.ID, model.LifecycleLive))
	sell := model.Pricing{Lines: []model.PriceLine{usd(model.Per1KPromptTokens, 3000), usd(model.Per1KCompletionTokens, 15000)}}
	pm := &model.ProviderModel{PublicID: "pmdl_boot_order", ProviderID: providerID, Kind: model.ProviderCustom, ModelCatalogID: &m.ID,
		ModelPublicID: "acme/boot", ModelDisplayName: "Boot", ProviderOriginalModelID: "boot", Active: true, Pricing: sell}
	require.NoError(t, h.repos.Offerings.Create(ctx, pm))
	_, err := h.repos.Prices.AppendSell(ctx, model.SellPriceVersion{ModelCatalogID: m.ID, Price: sell, Reason: "launch"})
	require.NoError(t, err)
	return providerID, pm.PublicID
}

func (h *pgInstall) providerActive(t *testing.T, id uint) bool {
	t.Helper()
	var active bool
	require.NoError(t, h.db.Raw(`SELECT active FROM providers WHERE id = ?`, id).Scan(&active).Error)
	return active
}

func TestInstallLeavesAnExistingConfiguredProviderAlonePostgres(t *testing.T) {
	resetPricingHooks(t)
	t.Cleanup(func() { pricesource.Install(nil) })
	srv, listings := remoteUpstream(t)
	loadConfig(t, map[string]string{"PRICE_SOURCE": "offerings", "CATALOG_SYNC_MODE": "inbox", "REMOTE_LLM_PROVIDER_URL": srv.URL})
	h := newPGInstall(t)
	providerID, _ := bootCatalog(t, h)

	d := h.initializer(offeringprice.NewResolver(h.repos.Prices)).withOfferings(h)
	d.InferenceProvider = inference.NewInferenceProvider(config.GetGlobal())
	require.NoError(t, d.Install(context.Background()))
	require.False(t, h.providerActive(t, providerID))
	require.Zero(t, listings.Load())
}

func TestInstallRefusesAnInvalidPriceSourceBeforeAnyWriterPostgres(t *testing.T) {
	resetPricingHooks(t)
	t.Cleanup(func() { pricesource.Install(nil) })
	srv, listings := remoteUpstream(t)
	loadConfig(t, map[string]string{"PRICE_SOURCE": "offerings", "CATALOG_SYNC_MODE": "legacy", "REMOTE_LLM_PROVIDER_URL": srv.URL})
	h := newPGInstall(t)
	providerID, _ := bootCatalog(t, h)

	d := h.initializer(offeringprice.NewResolver(h.repos.Prices)).withOfferings(h)
	d.InferenceProvider = inference.NewInferenceProvider(config.GetGlobal())
	err := d.Install(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "CATALOG_SYNC_MODE=inbox")
	require.False(t, h.providerActive(t, providerID), "no writer ran")
	require.Zero(t, listings.Load(), "no listing was fetched")
}
