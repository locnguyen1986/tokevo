package offeringprice

import (
	"context"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type Resolved struct {
	Sell          domainmodel.Pricing
	SellVersionID *uint
	SellPriced    bool
	SellOverride  bool

	Cost          domainmodel.Pricing
	CostVersionID *uint
	CostPriced    bool
	CostSource    domainmodel.CostSource

	Identity *domainmodel.OfferingIdentity
}

func Pick(offeringID uint, sells []domainmodel.SellPriceVersion, costs []domainmodel.CostVersion) Resolved {
	var r Resolved
	var def, override *domainmodel.SellPriceVersion
	for i := range sells {
		v := &sells[i]
		switch {
		case v.ProviderModelID == nil:
			def = v
		case *v.ProviderModelID == offeringID:
			override = v
		}
	}
	if chosen := override; chosen != nil || def != nil {
		if chosen == nil {
			chosen = def
		}
		id := chosen.ID
		r.Sell, r.SellVersionID, r.SellPriced, r.SellOverride = chosen.Price, &id, true, override != nil
	}

	var best *domainmodel.CostVersion
	for i := range costs {
		v := &costs[i]
		if best == nil || costRank(v.Source) < costRank(best.Source) {
			best = v
		}
	}
	if best != nil {
		id := best.ID
		r.Cost, r.CostVersionID, r.CostPriced, r.CostSource = best.Price, &id, true, best.Source
	}
	return r
}

func costRank(s domainmodel.CostSource) int {
	switch s {
	case domainmodel.CostSourceManual:
		return 0
	case domainmodel.CostSourceSynced:
		return 1
	default:
		return 2
	}
}

type Resolver struct {
	prices domainmodel.OfferingPriceRepository
}

func NewResolver(prices domainmodel.OfferingPriceRepository) *Resolver {
	return &Resolver{prices: prices}
}

func (r *Resolver) Resolve(ctx context.Context, pm *domainmodel.ProviderModel) (Resolved, error) {
	out, err := r.ResolveMany(ctx, []*domainmodel.ProviderModel{pm})
	if err != nil {
		return Resolved{}, err
	}
	return out[pm.ID], nil
}

func (r *Resolver) ResolveMany(ctx context.Context, offerings []*domainmodel.ProviderModel) (map[uint]Resolved, error) {
	return Load(ctx, r.prices, offerings)
}

type SnapshotReader interface {
	OpenPrices(ctx context.Context, modelCatalogIDs, providerModelIDs []uint) (map[uint][]domainmodel.SellPriceVersion, map[uint][]domainmodel.CostVersion, map[uint]domainmodel.OfferingIdentity, error)
}

func openPrices(ctx context.Context, prices domainmodel.OfferingPriceRepository, modelIDs, offeringIDs []uint) (map[uint][]domainmodel.SellPriceVersion, map[uint][]domainmodel.CostVersion, map[uint]domainmodel.OfferingIdentity, error) {
	if snap, ok := prices.(SnapshotReader); ok {
		return snap.OpenPrices(ctx, modelIDs, offeringIDs)
	}
	sells := map[uint][]domainmodel.SellPriceVersion{}
	if len(modelIDs) > 0 {
		var err error
		if sells, err = prices.OpenSells(ctx, modelIDs); err != nil {
			return nil, nil, nil, err
		}
	}
	costs, err := prices.OpenCosts(ctx, offeringIDs)
	if err != nil {
		return nil, nil, nil, err
	}
	return sells, costs, nil, nil
}

func Load(ctx context.Context, prices domainmodel.OfferingPriceRepository, offerings []*domainmodel.ProviderModel) (map[uint]Resolved, error) {
	modelIDs := []uint{}
	offeringIDs := []uint{}
	seen := map[uint]bool{}
	for _, pm := range offerings {
		if pm == nil {
			continue
		}
		offeringIDs = append(offeringIDs, pm.ID)
		if pm.ModelCatalogID != nil && !seen[*pm.ModelCatalogID] {
			seen[*pm.ModelCatalogID] = true
			modelIDs = append(modelIDs, *pm.ModelCatalogID)
		}
	}
	sells, costs, identities, err := openPrices(ctx, prices, modelIDs, offeringIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uint]Resolved, len(offerings))
	for _, pm := range offerings {
		if pm == nil {
			continue
		}
		var modelSells []domainmodel.SellPriceVersion
		if pm.ModelCatalogID != nil {
			modelSells = sells[*pm.ModelCatalogID]
		}
		r := Pick(pm.ID, modelSells, costs[pm.ID])
		if identities != nil {
			id := identities[pm.ID]
			r.Identity = &id
		}
		out[pm.ID] = r
	}
	return out, nil
}
