package catalogadmin

import (
	"context"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
)

type PricedModel struct {
	UpstreamID string
	Price      domainmodel.Pricing
}

type PublishedModel struct {
	UpstreamID string
	PublicID   string
	Err        error
}

func (s *Service) Publish(ctx context.Context, actorID string, providerID uint, models []PricedModel, reason string) ([]PublishedModel, error) {
	if err := requireReason(ctx, reason); err != nil {
		return nil, err
	}
	for _, m := range models {
		if err := ValidatePrice(ctx, m.Price); err != nil {
			return nil, err
		}
	}
	rows, err := s.repos.Offerings.FindByFilter(ctx, domainmodel.ProviderModelFilter{ProviderID: &providerID}, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the provider's models")
	}
	offered := make(map[string]*domainmodel.ProviderModel, len(rows))
	for _, pm := range rows {
		offered[pm.ProviderOriginalModelID] = pm
	}
	inbox, err := s.repos.Discovery.ListView(ctx, domainmodel.InboxViewNew, &providerID)
	if err != nil {
		return nil, err
	}
	waiting := make(map[string]domainmodel.DiscoveredModel, len(inbox))
	for _, row := range inbox {
		waiting[row.UpstreamModelID] = row.DiscoveredModel
	}
	out := make([]PublishedModel, 0, len(models))
	for _, m := range models {
		result := PublishedModel{UpstreamID: m.UpstreamID}
		pm := offered[m.UpstreamID]
		if found, ok := waiting[m.UpstreamID]; pm == nil && ok {
			pm, result.Err = s.offerDiscovered(ctx, actorID, found, m.Price, reason)
		}
		if result.Err == nil {
			result.PublicID, result.Err = s.publishOffering(ctx, actorID, pm, m.Price, reason)
		}
		out = append(out, result)
	}
	return out, nil
}

func (s *Service) offerDiscovered(ctx context.Context, actorID string, found domainmodel.DiscoveredModel, price domainmodel.Pricing, reason string) (*domainmodel.ProviderModel, error) {
	publicID := found.UpstreamModelID
	if found.SuggestedModelPublicID != nil && *found.SuggestedModelPublicID != "" {
		publicID = *found.SuggestedModelPublicID
	}
	model, err := s.repos.Catalogs.FindByPublicID(ctx, publicID)
	if platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {
		model, err = s.CreateModel(ctx, actorID, CreateModelInput{
			ModelAttributes: ModelAttributes{PublicID: &publicID}, DiscoveredModelID: &found.ID, DefaultPrice: &price, Reason: reason,
		})
	}
	if err != nil {
		return nil, err
	}
	return s.MapDiscovered(ctx, actorID, model.ID, found.ID, false, reason)
}

func samePrice(a, b domainmodel.Pricing) bool {
	return domainmodel.PricingHash(normalizedPrice(a).Lines) == domainmodel.PricingHash(normalizedPrice(b).Lines)
}

func (s *Service) publishOffering(ctx context.Context, actorID string, pm *domainmodel.ProviderModel, price domainmodel.Pricing, reason string) (string, error) {
	if pm == nil || pm.ModelCatalogID == nil {
		return "", notFound(ctx, "the model in the provider's list", "5d1f3a86-0b7e-4c5d-9e42-b1f7c60a9e01")
	}
	modelID := *pm.ModelCatalogID
	before := pm.Pricing
	repriced := !samePrice(before, price)
	if repriced {
		if _, err := s.AppendSellPrice(ctx, actorID, modelID, &pm.ID, price, reason); err != nil {
			return "", err
		}
	}
	view, err := s.GetOffering(ctx, pm.ID)
	if err != nil {
		return "", err
	}
	if needsCost(view.Price, before, pm.Active, repriced) {
		if _, err := s.AppendManualCost(ctx, actorID, pm.ID, price, reason); err != nil {
			return "", err
		}
	}
	if !pm.Active {
		on := true
		if _, err := s.UpdateOffering(ctx, actorID, pm.ID, OfferingChange{Active: &on}, reason); err != nil {
			return "", err
		}
	}
	model, err := loadModel(ctx, s.repos, modelID)
	if err != nil {
		return "", err
	}
	if model.Lifecycle != domainmodel.LifecycleLive {
		if _, _, err := s.ChangeLifecycle(ctx, actorID, modelID, domainmodel.LifecycleLive, reason); err != nil {
			return "", err
		}
	}
	after, err := loadOffering(ctx, s.repos, pm.ID)
	if err != nil {
		return "", err
	}
	if !samePrice(after.Pricing, price) {
		return "", conflict(ctx, "the model did not take its price", "5d1f3a86-0b7e-4c5d-9e42-b1f7c60a9e02")
	}
	return after.ModelPublicID, nil
}

func needsCost(now offeringprice.Resolved, before domainmodel.Pricing, active, repriced bool) bool {
	if !now.CostPriced {
		return !active
	}
	return repriced && now.CostSource != domainmodel.CostSourceSynced && len(before.Lines) > 0 && samePrice(now.Cost, before)
}
