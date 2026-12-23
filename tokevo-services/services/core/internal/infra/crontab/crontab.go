package crontab

import (
	"context"
	"errors"
	"sync"
	"time"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/inference"
	"tokevo/core/internal/infra/logger"
)

const (
	MetadataAutoEnableNewModels = "auto_enable_new_models"
	DefaultModelSyncInterval    = 1
	CronJobTimeout              = 10 * time.Minute
)

type Crontab struct {
	providerService   *model.ProviderService
	inferenceProvider *inference.InferenceProvider
}

func NewCrontab(
	providerService *model.ProviderService,
	inferenceProvider *inference.InferenceProvider,
) *Crontab {
	return &Crontab{
		providerService:   providerService,
		inferenceProvider: inferenceProvider,
	}
}

func (c *Crontab) Run(ctx context.Context) error {
	log := logger.GetLogger()

	cfg := config.GetGlobal()
	if cfg == nil {
		<-ctx.Done()
		return nil
	}

	c.syncAllProviderModels(ctx)

	syncInterval := cfg.ModelSyncIntervalMinutes
	if syncInterval <= 0 {
		syncInterval = DefaultModelSyncInterval
	}

	log.Info().Msgf("Model sync scheduled: every %d minute(s)", syncInterval)

	runEvery(ctx, time.Duration(syncInterval)*time.Minute, func() {
		jobCtx, cancel := context.WithTimeout(ctx, CronJobTimeout)
		defer cancel()
		c.syncAllProviderModels(jobCtx)
	})
	return nil
}

func runEvery(ctx context.Context, interval time.Duration, job func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			job()
		}
	}
}

func (c *Crontab) syncAllProviderModels(ctx context.Context) {
	log := logger.GetLogger()
	providers, err := c.providerService.FindAllActiveProviders(ctx)

	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		log.Error().Err(err).Msg("Failed to list providers for sync")
		return
	}

	if len(providers) == 0 {
		return
	}

	const maxConcurrentSyncs = 10
	sem := make(chan struct{}, maxConcurrentSyncs)
	var wg sync.WaitGroup

	for _, provider := range providers {
		wg.Add(1)
		go func(p *model.Provider) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			c.syncProviderModels(ctx, p)
		}(provider)
	}
	wg.Wait()
}

func (c *Crontab) syncProviderModels(ctx context.Context, provider *model.Provider) {
	log := logger.GetLogger()

	if provider == nil || provider.Category != model.ProviderCategoryLLM {
		return
	}
	cfg := config.Runtime()
	if !model.NativeModelsEnabled(provider) && (cfg == nil || !cfg.ModelSyncEnabled) {
		return
	}

	listedAt := c.providerService.ListingStart()
	models, err := c.inferenceProvider.ListModels(ctx, provider)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch models from provider")
		return
	}

	if len(models) == 0 {
		return
	}

	autoEnable := provider.Metadata != nil && provider.Metadata[MetadataAutoEnableNewModels] == "true"
	if model.NativeModelsEnabled(provider) && c.providerService.CatalogSyncMode() != model.CatalogSyncInbox {
		autoEnable = true
	}

	if _, err := c.providerService.SyncProviderModelsWithOptions(ctx, provider, listedAt, models, autoEnable); err != nil {
		log.Error().Err(err).Msg("Failed to sync provider models")
		return
	}

	log.Info().Msgf("Synced %d models", len(models))
}
