package infrastructure

import (
	"github.com/google/wire"

	"tokevo/core/internal/domain/catalog/catalogadmin"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/infra/catalog"
	"tokevo/core/internal/infra/database/repository/usage/tokenusagerepo"
)

var CatalogAdminProvider = wire.NewSet(
	ProvideOfferingPriceResolver,
	ProvideCatalogRepos,
	catalog.NewUnitOfWork,
	wire.Bind(new(catalogadmin.UnitOfWork), new(*catalog.UnitOfWork)),
	catalog.NewAuditSink,
	wire.Bind(new(catalogadmin.AuditSink), new(*catalog.AuditSink)),
	tokenusagerepo.NewOfferingUsageReader,
	wire.Bind(new(offeringprice.UsageReader), new(*tokenusagerepo.OfferingUsageReader)),
	offeringprice.NewPreviewer,
	ProvideCatalogAdminService,
)

func ProvideOfferingPriceResolver(prices model.OfferingPriceRepository) *offeringprice.Resolver {
	return offeringprice.NewResolver(prices)
}

func ProvideCatalogRepos(
	offerings model.ProviderModelRepository,
	prices model.OfferingPriceRepository,
	discovery model.DiscoveryRepository,
	catalogs model.ModelCatalogRepository,
) catalogadmin.Repos {
	return catalogadmin.Repos{Offerings: offerings, Prices: prices, Discovery: discovery, Catalogs: catalogs}
}

func ProvideCatalogAdminService(
	repos catalogadmin.Repos,
	uow catalogadmin.UnitOfWork,
	auditSink catalogadmin.AuditSink,
	providers *model.ProviderService,
	aliases *model.ModelAliasService,
	previewer *offeringprice.Previewer,
) *catalogadmin.Service {
	return catalogadmin.NewService(catalogadmin.Deps{
		Repos:      repos,
		UnitOfWork: uow,
		Audit:      auditSink,
		Invalidate: func() {
			if fn := pricing.OnPricingUpdated; fn != nil {
				fn()
			}
		},
		Providers: providers,
		Aliases:   aliases,
		Previewer: previewer,
		CostEditsAllowed: func() bool {
			return pricesource.Current().Authoritative()
		},
	})
}
