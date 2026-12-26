package models

import (
	"context"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func (modelHandler *ModelHandler) liveModels(ctx context.Context, classifiers bool) ([]*domainmodel.ProviderModel, error) {
	accessible, err := modelHandler.BuildAccessibleProviderModels(ctx)
	if err != nil {
		return nil, err
	}
	providers := make(map[uint]*domainmodel.Provider, len(accessible.Providers))
	for _, provider := range accessible.Providers {
		if provider != nil && (provider.Kind == domainmodel.ProviderJev) == classifiers {
			providers[provider.ID] = provider
		}
	}
	return modelHandler.MergeModels(accessible.ProviderModels, providers), nil
}

func (modelHandler *ModelHandler) LiveModels(ctx context.Context) ([]*domainmodel.ProviderModel, error) {
	return modelHandler.liveModels(ctx, false)
}

func (modelHandler *ModelHandler) ClassifierModel(ctx context.Context) (string, error) {
	live, err := modelHandler.liveModels(ctx, true)
	if err != nil || len(live) == 0 {
		return "", err
	}
	return live[0].ModelPublicID, nil
}
