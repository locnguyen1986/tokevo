package infrastructure

import (
	"context"
	"time"

	"github.com/google/wire"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/infra/catalog"
	"tokevo/core/internal/infra/database/repository/catalog/modelrepo"
)

var CatalogSyncProvider = wire.NewSet(
	catalog.NewSyncTx,
	wire.Bind(new(model.CatalogTx), new(*catalog.SyncTx)),
	modelrepo.NewProviderSyncStamps,
	wire.Bind(new(model.SyncStamps), new(*modelrepo.ProviderSyncStamps)),
	ProvideInboxSync,
)

func ProvideInboxSync(
	cfg *config.Config,
	tx model.CatalogTx,
	stamps model.SyncStamps,
	discovery model.DiscoveryRepository,
	prices model.OfferingPriceRepository,
	offerings model.ProviderModelRepository,
	catalogs model.ModelCatalogRepository,
) model.InboxSync {
	mode := model.CatalogSyncLegacy
	var interval time.Duration
	if cfg != nil {
		mode = model.ParseCatalogSyncMode(cfg.CatalogSyncMode)
		interval = time.Duration(cfg.ModelSyncIntervalMinutes) * time.Minute
	}
	return model.InboxSync{
		Mode:         mode,
		Discovery:    discovery,
		Prices:       prices,
		Offerings:    offerings,
		Catalogs:     catalogs,
		Tx:           tx,
		Stamps:       stamps,
		SyncInterval: interval,
		Invalidate: func() {
			if fn := pricing.OnPricingUpdated; fn != nil {
				fn()
			}
		},
		OfferingProblems: func(ctx context.Context, rows []*model.ProviderModel) (map[uint][]string, bool, error) {
			if !pricesource.Current().Authoritative() {
				return nil, false, nil
			}
			resolved, err := offeringprice.Load(ctx, prices, rows)
			if err != nil {
				return nil, true, err
			}
			out := make(map[uint][]string, len(rows))
			for _, pm := range rows {
				if pm == nil {
					continue
				}
				if problems := pricesource.Problems(pm, resolved[pm.ID]); len(problems) > 0 {
					out[pm.ID] = problems
				}
			}
			return out, true, nil
		},
	}
}
