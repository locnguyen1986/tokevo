package infrastructure

import (
	"context"

	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/pricesource"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/domain/routing/orgcredential"
)

type ModelKeyRows interface {
	FindActiveByModelKey(ctx context.Context, modelPublicID string) ([]*model.ProviderModel, error)
}

type ProvidersByID interface {
	GetByIDs(ctx context.Context, ids []uint) (map[uint]*model.Provider, error)
}

type offeringListPrices struct {
	orgcredential.Repository
	models    ModelKeyRows
	providers ProvidersByID
}

func listPricesRepository(repo orgcredential.Repository, models ModelKeyRows, providers ProvidersByID) orgcredential.Repository {
	return offeringListPrices{Repository: repo, models: models, providers: providers}
}

func (r offeringListPrices) ListPrices(ctx context.Context, ids []string) (map[string]orgcredential.ListPrice, error) {
	src := pricesource.Current()
	if !src.Authoritative() || r.models == nil {
		return r.Repository.ListPrices(ctx, ids)
	}
	out := map[string]orgcredential.ListPrice{}
	for _, id := range ids {
		if _, done := out[id]; done {
			continue
		}
		rows, err := r.models.FindActiveByModelKey(ctx, id)
		if err != nil {
			return nil, err
		}
		eligible := make([]*model.ProviderModel, 0, len(rows))
		providerIDs := []uint{}
		for _, pm := range rows {
			if pm != nil && pm.Eligible() {
				eligible = append(eligible, pm)
				providerIDs = append(providerIDs, pm.ProviderID)
			}
		}
		if len(eligible) == 0 {
			continue
		}
		providers, err := r.providers.GetByIDs(ctx, providerIDs)
		if err != nil {
			return nil, err
		}
		eligible = model.ServableRows(eligible, providers)
		if len(eligible) == 0 {
			continue
		}
		pm, err := src.Select(routingcost.Detached(ctx), eligible)
		if err != nil {
			return nil, err
		}
		if pm == nil || len(pm.Pricing.Lines) == 0 {
			continue
		}
		out[id] = orgcredential.ListPrice{ModelPublicID: id, Pricing: pm.Pricing, TokenLimits: pm.TokenLimits}
	}
	return out, nil
}
