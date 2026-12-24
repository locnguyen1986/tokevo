package models

import (
	"context"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	modelresponses "tokevo/core/internal/responses/model"
)

type virtualModelSource interface {
	Enabled(ctx context.Context) []*domainmodel.VirtualModel
}

const virtualModelOwner = "Tokevo"

func listedVirtualModels(ctx context.Context, src virtualModelSource, providerModels []*domainmodel.ProviderModel) []*domainmodel.VirtualModel {
	if src == nil {
		return nil
	}
	listed := map[string]bool{}
	for _, pm := range providerModels {
		if pm != nil {
			listed[pm.ModelPublicID] = true
		}
	}
	var out []*domainmodel.VirtualModel
	for _, vm := range src.Enabled(ctx) {
		if vm.Fuses() && !listed[vm.Judge] {
			continue
		}
		for _, c := range vm.Candidates {
			if listed[c] {
				out = append(out, vm)
				break
			}
		}
	}
	return out
}

func virtualModelMetadata(vm *domainmodel.VirtualModel, providerModels []*domainmodel.ProviderModel) modelresponses.ModelMetadata {
	candidates := map[string]bool{}
	for _, c := range vm.Candidates {
		candidates[c] = true
	}
	if vm.Fuses() {
		candidates[vm.Judge] = true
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

func virtualModelName(vm *domainmodel.VirtualModel) string {
	if vm.DisplayName != "" {
		return vm.DisplayName
	}
	return vm.PublicID
}

func virtualModelRow(vm *domainmodel.VirtualModel, providerModels []*domainmodel.ProviderModel) modelresponses.ModelResponse {
	return modelresponses.ModelResponse{
		ID:               vm.PublicID,
		Object:           "model",
		Created:          vm.CreatedAt.Unix(),
		OwnedBy:          virtualModelOwner,
		ModelDisplayName: virtualModelName(vm),
		DisplayName:      virtualModelName(vm),
		ModelMetadata:    virtualModelMetadata(vm, providerModels),
	}
}

func virtualModelProviderRow(vm *domainmodel.VirtualModel, providerModels []*domainmodel.ProviderModel) modelresponses.ModelResponseWithProvider {
	return modelresponses.ModelResponseWithProvider{
		ID:               vm.PublicID,
		Object:           "model",
		Created:          vm.CreatedAt.Unix(),
		OwnedBy:          virtualModelOwner,
		ModelDisplayName: virtualModelName(vm),
		DisplayName:      virtualModelName(vm),
		ProviderID:       "tokevo",
		ProviderVendor:   "tokevo",
		ProviderName:     "Tokevo virtual model",
		ModelMetadata:    virtualModelMetadata(vm, providerModels),
	}
}
