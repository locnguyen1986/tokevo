package models

import (
	"context"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/modelrouter"
	modelresponses "tokevo/core/internal/responses/model"
)

type autoModelSource interface {
	Enabled(ctx context.Context, organizationID uint) (*modelrouter.Policy, bool)
}

const (
	autoModelDisplayName = "Tokevo Auto"
	autoModelOwner       = "Tokevo"
)

func autoModelMetadata(policy *modelrouter.Policy, providerModels []*domainmodel.ProviderModel) modelresponses.ModelMetadata {
	candidates := map[string]bool{}
	for _, t := range policy.Tiers {
		for _, m := range t.Models {
			candidates[m] = true
		}
	}
	var md modelresponses.ModelMetadata
	for _, pm := range providerModels {
		if pm == nil || pm.TokenLimits == nil || !candidates[pm.ModelPublicID] {
			continue
		}
		if c := pm.TokenLimits.ContextLength; c > 0 && (md.ContextLength == 0 || c < md.ContextLength) {
			md.ContextLength = c
		}
		if c := pm.TokenLimits.MaxCompletionTokens; c > 0 && (md.MaxCompletionTokens == 0 || c < md.MaxCompletionTokens) {
			md.MaxCompletionTokens = c
		}
	}
	return md.WithInputWindow()
}

func autoModelRow(policy *modelrouter.Policy, providerModels []*domainmodel.ProviderModel) modelresponses.ModelResponse {
	return modelresponses.ModelResponse{
		ID:               modelrouter.VirtualModelID,
		Object:           "model",
		Created:          policy.CreatedAt.Unix(),
		OwnedBy:          autoModelOwner,
		ModelDisplayName: autoModelDisplayName,
		DisplayName:      autoModelDisplayName,
		ModelMetadata:    autoModelMetadata(policy, providerModels),
	}
}

func autoModelProviderRow(policy *modelrouter.Policy, providerModels []*domainmodel.ProviderModel) modelresponses.ModelResponseWithProvider {
	return modelresponses.ModelResponseWithProvider{
		ID:               modelrouter.VirtualModelID,
		Object:           "model",
		Created:          policy.CreatedAt.Unix(),
		OwnedBy:          autoModelOwner,
		ModelDisplayName: autoModelDisplayName,
		DisplayName:      autoModelDisplayName,
		ProviderID:       "tokevo",
		ProviderVendor:   "tokevo",
		ProviderName:     "Tokevo auto router",
		ModelMetadata:    autoModelMetadata(policy, providerModels),
	}
}
