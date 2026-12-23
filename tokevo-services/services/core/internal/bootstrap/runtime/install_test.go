package runtime

import (
	"context"
	"errors"
	"maps"
	"testing"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/platform/adminconfig"
	"tokevo/core/internal/domain/platform/query"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/domain/usage/tokenusage"
)

type storedProviders struct {
	model.ProviderRepository
	rows []*model.Provider
}

func (s *storedProviders) FindByFilter(_ context.Context, f model.ProviderFilter, _ *query.Pagination) ([]*model.Provider, error) {
	var out []*model.Provider
	for _, p := range s.rows {
		if f.Active != nil && p.Active != *f.Active {
			continue
		}
		if f.Kind != nil && p.Kind != *f.Kind {
			continue
		}
		c := *p
		c.Metadata = maps.Clone(p.Metadata)
		out = append(out, &c)
	}
	return out, nil
}

type noAdminConfig struct{ adminconfig.Repository }

func (noAdminConfig) RetireKeys(context.Context, []string) error {
	return errors.New("no admin config store in this test")
}

func loadConfig(t *testing.T, env map[string]string) {
	t.Helper()
	t.Setenv("DB_POSTGRESQL_WRITE_DSN", "postgres://test:test@localhost:5432/test")
	t.Setenv("REMOTE_LLM_ENABLED", "true")
	for k, v := range env {
		t.Setenv(k, v)
	}
	if _, err := config.Load(); err != nil {
		t.Fatal(err)
	}
}

func resetPricingHooks(t *testing.T) {
	t.Cleanup(func() {
		pricing.SetCacheInvalidator(nil)
		tokenusage.SetDefaultPriceLookup(nil)
	})
}

func TestInstallLeavesThePriceResolverUncached(t *testing.T) {
	resetPricingHooks(t)
	pricing.SetCacheInvalidator(nil)
	loadConfig(t, nil)

	prices := &countingPrices{}
	pms := model.NewProviderModelService(&fakeProviderModelRepo{}, nil)
	d := &DataInitializer{
		Provider:             model.NewProviderService(&storedProviders{}, pms, nil, nil),
		ProviderModelService: pms,
		AdminConfigService:   adminconfig.NewService(noAdminConfig{}),
		PricingSource:        pricing.NewDBSource(pms, 0),
		PriceResolver:        offeringprice.NewResolver(prices),
	}
	if err := d.Install(context.Background()); err != nil {
		t.Fatal(err)
	}

	catalogID := uint(3)
	pm := &model.ProviderModel{ID: 7, ModelCatalogID: &catalogID}
	ctx := context.Background()
	if _, err := d.PriceResolver.Resolve(ctx, pm); err != nil {
		t.Fatal(err)
	}
	warm := prices.reads.Load()
	if _, err := d.PriceResolver.Resolve(ctx, pm); err != nil {
		t.Fatal(err)
	}
	if got := prices.reads.Load(); got == warm {
		t.Fatal("the second resolve did not read the store: the resolver cached the first")
	}
}
