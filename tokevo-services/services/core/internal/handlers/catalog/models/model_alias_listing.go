package models

import (
	"context"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type modelAliasSource interface {
	AliasesByModel(ctx context.Context) (map[string]string, error)
	Resolve(ctx context.Context, requested string) (string, bool, error)
}

func applyModelAliases(models []*domainmodel.ProviderModel, aliases map[string]string) []*domainmodel.ProviderModel {
	if len(aliases) == 0 {
		return models
	}
	out := make([]*domainmodel.ProviderModel, 0, len(models))
	for _, pm := range models {
		if pm == nil {
			continue
		}
		alias, ok := aliases[pm.ModelPublicID]
		if !ok || alias == "" {
			out = append(out, pm)
			continue
		}
		renamed := *pm
		renamed.ModelPublicID = alias
		out = append(out, &renamed)
	}
	return out
}
