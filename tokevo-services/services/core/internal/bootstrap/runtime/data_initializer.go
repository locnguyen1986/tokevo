package runtime

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
	"tokevo/core/internal/domain/platform/adminconfig"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/infra/database/transaction"
	"tokevo/core/internal/infra/inference"
	"tokevo/core/internal/infra/logger"
)

type DataInitializer struct {
	Provider             *model.ProviderService
	ProviderModelService *model.ProviderModelService
	ModelCatalogService  *model.ModelCatalogService
	InferenceProvider    *inference.InferenceProvider
	AdminConfigService   *adminconfig.Service

	Audit *audit.AdminAuditLogger

	PricingSource *pricing.DBSource

	PriceResolver *offeringprice.Resolver

	OfferingPrices model.OfferingPriceRepository

	DB *transaction.Database
}

func (d *DataInitializer) installPriceSource(ctx context.Context, cfg *config.Config) error {
	log := logger.GetLogger()
	mode, ok, err := d.validatePriceSource(ctx, cfg)
	if err != nil {
		return err
	}
	if !ok {
		log.Error().Str("value", cfg.PriceSource).Msg("unknown TOKEVO_CORE_PRICE_SOURCE; prices stay on provider_models.pricing (legacy)")
	}
	if mode != pricesource.Legacy {
		report, err := d.preflight(ctx)
		switch {
		case err != nil && mode == pricesource.Offerings:
			return platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err,
				"failed to check that every routable offering has its price versions")
		case err != nil:
			log.Warn().Err(err).Msg("price source shadow: the preflight could not read the catalog")
		case !report.Ready() && mode == pricesource.Offerings:
			return platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeValidation,
				fmt.Sprintf("TOKEVO_CORE_PRICE_SOURCE=offerings refused: %d of %d routable offering(s) cannot be "+
					"priced from their versions; run cmd/backfill_model_offerings (-reconcile) or price them in "+
					"the Models area, or keep PRICE_SOURCE=legacy or shadow: %s",
					len(report.Violations), report.Checked, report.Summary()),
				nil, "34aae065-757d-486e-a758-0a79f83bff75")
		case !report.Ready():
			log.Warn().Int("checked", report.Checked).Int("violations", len(report.Violations)).
				Str("offerings", report.Summary()).
				Msg("price source shadow: PRICE_SOURCE=offerings would be refused at boot until these offerings are priced")
		default:
			log.Info().Int("checked", report.Checked).Str("mode", string(mode)).
				Msg("price source preflight: every routable offering has its sell and cost versions")
		}
	}
	pricesource.Install(pricesource.New(mode, d.PriceResolver))
	if mode != pricesource.Legacy {
		log.Warn().Str("mode", string(mode)).
			Msg("price source: realtime (sessions, calls, their transcription, speech) stays on legacy pricing in this release: " +
				"it is routed by the legacy selection and charged provider_models.pricing, which the catalog admin mirror keeps " +
				"at each offering's current sell price; its provider_cost_usd is that same price, not the cost version")
	}
	if mode == pricesource.Offerings && d.PricingSource != nil {
		prices := d.OfferingPrices
		d.PricingSource.SetRowOverlay(func(ctx context.Context, rows []*model.ProviderModel) ([]*model.ProviderModel, error) {
			resolved, err := offeringprice.Load(ctx, prices, rows)
			if err != nil {
				return nil, err
			}
			return pricesource.Overlay(rows, resolved, true), nil
		})
	}
	log.Info().Str("price_source", string(mode)).Msg("price source installed")
	return nil
}

func (d *DataInitializer) validatePriceSource(ctx context.Context, cfg *config.Config) (pricesource.Mode, bool, error) {
	mode, ok, err := validatePriceSourceConfig(ctx, cfg)
	if err != nil {
		return mode, ok, err
	}
	if mode != pricesource.Legacy && (d.PriceResolver == nil || d.OfferingPrices == nil || d.Provider == nil || d.ProviderModelService == nil) {
		return mode, ok, platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeInternal,
			fmt.Sprintf("TOKEVO_CORE_PRICE_SOURCE=%s needs the offering price resolver and repositories, which are not wired", mode),
			nil, "d4f83c48-5197-454c-b05d-c588e04cb54d")
	}
	return mode, ok, nil
}

func validatePriceSourceConfig(ctx context.Context, cfg *config.Config) (pricesource.Mode, bool, error) {
	raw, syncMode := "", ""
	if cfg != nil {
		raw, syncMode = cfg.PriceSource, cfg.CatalogSyncMode
	}
	mode, ok := pricesource.ParseMode(raw)
	if mode == pricesource.Offerings && model.ParseCatalogSyncMode(syncMode) != model.CatalogSyncInbox {
		return mode, ok, platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeValidation,
			fmt.Sprintf("TOKEVO_CORE_PRICE_SOURCE=offerings refused: it needs TOKEVO_CORE_CATALOG_SYNC_MODE=inbox "+
				"(it is %q), so provider sync cannot publish a routable offering without price versions", syncMode),
			nil, "c7e2a915-4b3d-4f80-9d16-25e8b0f4a7c3")
	}
	return mode, ok, nil
}

func (d *DataInitializer) preflight(ctx context.Context) (pricesource.Report, error) {
	if d.DB == nil {
		return pricesource.Preflight(ctx, d.Provider, d.ProviderModelService, d.OfferingPrices)
	}
	var report pricesource.Report
	err := d.DB.GetTx(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		report, err = pricesource.Preflight(transaction.WithTx(ctx, tx), d.Provider, d.ProviderModelService, d.OfferingPrices)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return report, err
}

func (d *DataInitializer) Install(ctx context.Context) error {
	log := logger.GetLogger()
	cfg := config.GetGlobal()

	if _, _, err := d.validatePriceSource(ctx, cfg); err != nil {
		return err
	}

	if err := d.AdminConfigService.SyncFromConfig(ctx); err != nil {
		log.Warn().Err(err).Msg("failed to sync admin config from env, continuing")
	}

	if d.PricingSource != nil {
		tokenusage.SetDefaultPriceLookup(d.PricingSource)
		source := d.PricingSource
		pricing.SetCacheInvalidator(func() { source.Invalidate() })
		log.Info().Msg("pricing.DBSource registered as default price lookup and admission catalog")
	}

	if err := d.checkPricingReadiness(ctx, cfg); err != nil {
		return err
	}

	if err := d.bootstrapProviders(ctx, cfg); err != nil {
		return err
	}

	return d.installPriceSource(ctx, cfg)
}

func (d *DataInitializer) bootstrapProviders(ctx context.Context, cfg *config.Config) error {
	log := logger.GetLogger()
	entries := cfg.ProviderBootstrapEntries()
	if len(entries) == 0 {
		return nil
	}
	activeProviders, err := d.Provider.FindAllActiveProviders(ctx)
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to check existing providers before bootstrap")
	}
	if len(activeProviders) > 0 {
		log.Info().
			Int("active_providers", len(activeProviders)).
			Msg("skipping provider bootstrap because active providers already exist")
		return nil
	}
	return d.setupConfiguredProviders(ctx, entries)
}

func (d *DataInitializer) checkPricingReadiness(ctx context.Context, cfg *config.Config) error {
	log := logger.GetLogger()

	if cfg == nil || cfg.BillingMode == "" || cfg.BillingMode == config.BillingModeDisabled {
		return nil
	}
	if mode, _ := pricesource.ParseMode(cfg.PriceSource); mode == pricesource.Offerings {
		return nil
	}
	if d.ProviderModelService == nil || d.Provider == nil {
		return platformerrors.NewError(ctx,
			platformerrors.LayerInfrastructure,
			platformerrors.ErrorTypeInternal,
			fmt.Sprintf("TOKEVO_BILLING_MODE=%s requires the DB price catalog, but the "+
				"provider/provider-model services are not wired; every cost would be computed at "+
				"the hardcoded $3/$6 per 1M fallback", cfg.BillingMode),
			nil,
			"1e7a4c93-58d2-4b06-9f31-c85d0b62a74e")
	}

	report, err := pricing.CheckReadiness(ctx, d.Provider, d.ProviderModelService)
	if err != nil {
		return platformerrors.AsError(ctx, platformerrors.LayerInfrastructure, err,
			"failed to verify that the DB price catalog is installed")
	}
	if report.Ready() {
		log.Info().
			Str("billing_mode", cfg.BillingMode).
			Int("models_checked", report.Checked).
			Msg("DB price catalog is installed for every servable model")
		return nil
	}

	if report.CatalogMissing() {
		return platformerrors.NewError(ctx,
			platformerrors.LayerInfrastructure,
			platformerrors.ErrorTypeValidation,
			fmt.Sprintf("TOKEVO_BILLING_MODE=%s but none of the %d servable provider-model row(s) "+
				"has catalog pricing (%d distinct model id(s): %s). The price catalog is not "+
				"installed; seed provider_models.pricing before enabling billing. Under AUTHORITY core "+
				"deactivates individual unpriced models (SHADOW only reports them), never all of them.",
				cfg.BillingMode, report.Checked, len(report.Unpriced), strings.Join(report.Unpriced, ", ")),
			nil,
			"7c30b95e-4a18-42df-86b7-2e5019cad463")
	}

	rows := make([]string, 0, len(report.ToDeactivate))
	for _, row := range report.ToDeactivate {
		rows = append(rows, row.PublicID+" ("+row.Model+")")
	}

	if cfg.BillingMode != config.BillingModeAuthority {
		log.Warn().
			Str("billing_mode", cfg.BillingMode).
			Int("models_checked", report.Checked).
			Strs("unpriced_models", report.Unpriced).
			Strs("provider_models", rows).
			Msg("provider models have no catalog pricing; SHADOW charges nothing, so they stay in " +
				"service. Price them before switching to AUTHORITY, which deactivates them at boot")
		return nil
	}

	deactivated, err := pricing.DeactivateUnpriced(ctx, d.ProviderModelService, report)
	if err != nil {
		log.Error().Err(err).
			Str("billing_mode", cfg.BillingMode).
			Strs("unpriced_models", report.Unpriced).
			Msg("could not deactivate unpriced provider models; admission refuses them for " +
				"enforced orgs until provider_models.pricing is set")
	} else {
		if deactivated > 0 {
			d.Audit.Log(ctx, audit.AdminAuditEntry{
				AdminUserID: pricingReadinessActor,
				AdminEmail:  pricingReadinessActor,
				Action:      "provider_model.deactivate_unpriced",
				Resource:    "provider_model",
				Payload: map[string]any{
					"billing_mode":     cfg.BillingMode,
					"rows_deactivated": deactivated,
					"provider_models":  rows,
					"reason":           "no catalog pricing; set provider_models.pricing and re-activate",
				},
			})
		}
		log.Warn().
			Str("billing_mode", cfg.BillingMode).
			Int("models_checked", report.Checked).
			Int64("deactivated_rows", deactivated).
			Strs("unpriced_models", report.Unpriced).
			Strs("provider_models", rows).
			Msg("deactivated provider models with no catalog pricing; set their pricing and " +
				"re-activate them to serve them again")
	}
	if d.PricingSource != nil {
		d.PricingSource.Invalidate()
	}
	return nil
}

const pricingReadinessActor = "system:pricing-readiness"

func (d *DataInitializer) ApplyOverrides(ctx context.Context, cfg *config.Config) error {
	return d.AdminConfigService.ApplyOverrides(ctx, cfg)
}

func (d *DataInitializer) setupConfiguredProviders(ctx context.Context, entries []config.ProviderBootstrapEntry) error {
	for i := range entries {
		entry := entries[i]
		if err := d.bootstrapProvider(ctx, entry); err != nil {
			return platformerrors.AsError(ctx, platformerrors.LayerDomain, err, fmt.Sprintf("failed to bootstrap provider %q", entry.Name))
		}
	}
	return nil
}

func (d *DataInitializer) bootstrapProvider(ctx context.Context, entry config.ProviderBootstrapEntry) error {
	provider, err := d.ensureProvider(ctx, entry)
	if err != nil {
		return err
	}

	if !entry.SyncModels {
		return nil
	}
	if provider == nil || !provider.Active || provider.Category != model.ProviderCategoryLLM {
		return nil
	}

	listedAt := d.Provider.ListingStart()
	models, err := d.InferenceProvider.ListModels(ctx, provider)
	if err != nil {
		return err
	}

	_, err = d.Provider.SyncProviderModelsWithOptions(ctx, provider, listedAt, models, entry.AutoEnableNewModels)
	return err
}

func (d *DataInitializer) ensureProvider(ctx context.Context, entry config.ProviderBootstrapEntry) (*model.Provider, error) {
	kind := model.ProviderKindFromVendor(entry.Vendor)
	metadata := cloneMetadata(entry.Metadata)
	endpoints := toDomainEndpoints(entry.Endpoints)
	category := model.ProviderCategory(entry.Category)
	if category == "" {
		switch kind {
		case model.ProviderOCR:
			category = model.ProviderCategoryOCR
		default:
			category = model.ProviderCategoryLLM
		}
	}

	input := model.RegisterProviderInput{
		Name:      entry.Name,
		Vendor:    entry.Vendor,
		Category:  category,
		BaseURL:   entry.BaseURL,
		Endpoints: endpoints,
		APIKey:    entry.APIKey,
		Metadata:  metadata,
		Active:    entry.Active,
	}
	if kind == model.ProviderCustom {
		return d.Provider.EnsureProvider(ctx, input)
	}

	existing, err := d.Provider.FindProviderByVendor(ctx, entry.Vendor)
	if err != nil || existing != nil {
		return existing, err
	}
	return d.Provider.RegisterProvider(ctx, input)
}

func cloneMetadata(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func toDomainEndpoints(cfgs []config.EndpointConfig) model.EndpointList {
	if len(cfgs) == 0 {
		return nil
	}
	endpoints := make(model.EndpointList, 0, len(cfgs))
	for _, ep := range cfgs {
		urlStr := strings.TrimSpace(ep.URL)
		if urlStr == "" {
			continue
		}
		weight := ep.Weight
		if weight <= 0 {
			weight = 1
		}
		endpoints = append(endpoints, model.Endpoint{
			URL:      urlStr,
			Weight:   weight,
			Priority: ep.Priority,
			Healthy:  true,
		})
	}
	return endpoints
}
