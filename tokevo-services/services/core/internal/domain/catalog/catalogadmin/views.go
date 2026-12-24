package catalogadmin

import (
	"context"
	"slices"
	"strings"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
)

type OfferingView struct {
	Offering *domainmodel.ProviderModel
	Provider *domainmodel.Provider
	Eligible bool
	Price    offeringprice.Resolved
}

type ModelView struct {
	Model     *domainmodel.ModelCatalog
	Offerings []OfferingView
}

type UnitRange struct {
	Unit domainmodel.PriceUnit
	Min  domainmodel.MicroUSD
	Max  domainmodel.MicroUSD
}

type ModelSummary struct {
	Model             *domainmodel.ModelCatalog
	DefaultSell       *domainmodel.Pricing
	CostRange         []UnitRange
	OfferingCount     int
	EligibleOfferings int
}

type ListFilter struct {
	Lifecycle  domainmodel.Lifecycle
	Query      string
	ProviderID *uint
}

func (s *Service) resolve(ctx context.Context, offerings []*domainmodel.ProviderModel) (map[uint]offeringprice.Resolved, error) {
	return offeringprice.Load(ctx, s.repos.Prices, offerings)
}

func (s *Service) ListModels(ctx context.Context, f ListFilter) ([]ModelSummary, error) {
	if f.Lifecycle != "" && !f.Lifecycle.Valid() {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "lifecycle is draft, live or retired", nil, "91356570-80b8-4639-9647-23781a8b56b7")
	}
	models, err := s.repos.Catalogs.FindByFilter(ctx, domainmodel.ModelCatalogFilter{}, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to list models")
	}
	offerings, err := s.repos.Offerings.FindByFilter(ctx, domainmodel.ProviderModelFilter{}, nil)
	if err != nil {
		return nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to list offerings")
	}
	byModel := map[uint][]*domainmodel.ProviderModel{}
	linked := []*domainmodel.ProviderModel{}
	for _, pm := range offerings {
		if pm != nil && pm.ModelCatalogID != nil {
			byModel[*pm.ModelCatalogID] = append(byModel[*pm.ModelCatalogID], pm)
			linked = append(linked, pm)
		}
	}
	_, active, err := s.providerActive(ctx, linked)
	if err != nil {
		return nil, err
	}
	resolved, err := s.resolve(ctx, linked)
	if err != nil {
		return nil, err
	}
	modelIDs := make([]uint, 0, len(models))
	for _, m := range models {
		modelIDs = append(modelIDs, m.ID)
	}
	sells := map[uint][]domainmodel.SellPriceVersion{}
	if len(modelIDs) > 0 {
		if sells, err = s.repos.Prices.OpenSells(ctx, modelIDs); err != nil {
			return nil, err
		}
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	out := []ModelSummary{}
	for _, m := range models {
		if f.Lifecycle != "" && m.Lifecycle != f.Lifecycle {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(m.PublicID), q) && !strings.Contains(strings.ToLower(m.ModelDisplayName), q) {
			continue
		}
		mine := byModel[m.ID]
		if f.ProviderID != nil && !offeredBy(mine, *f.ProviderID) {
			continue
		}
		sum := ModelSummary{Model: m, OfferingCount: len(mine), EligibleOfferings: len(EligibleOfferings(mine, active))}
		for _, v := range sells[m.ID] {
			if v.ProviderModelID == nil {
				p := v.Price
				sum.DefaultSell = &p
			}
		}
		costs := []domainmodel.Pricing{}
		for _, pm := range mine {
			if r := resolved[pm.ID]; r.CostPriced {
				costs = append(costs, r.Cost)
			}
		}
		sum.CostRange = costRange(costs)
		out = append(out, sum)
	}
	return out, nil
}

func offeredBy(offerings []*domainmodel.ProviderModel, providerID uint) bool {
	for _, pm := range offerings {
		if pm.ProviderID == providerID {
			return true
		}
	}
	return false
}

func costRange(costs []domainmodel.Pricing) []UnitRange {
	idx := map[domainmodel.PriceUnit]int{}
	out := []UnitRange{}
	for _, c := range costs {
		for unit, amount := range unitAmounts(c) {
			i, ok := idx[unit]
			if !ok {
				idx[unit] = len(out)
				out = append(out, UnitRange{Unit: unit, Min: amount, Max: amount})
				continue
			}
			if amount < out[i].Min {
				out[i].Min = amount
			}
			if amount > out[i].Max {
				out[i].Max = amount
			}
		}
	}
	sortRanges(out)
	return out
}

func sortRanges(r []UnitRange) {
	for i := 1; i < len(r); i++ {
		for j := i; j > 0 && r[j].Unit < r[j-1].Unit; j-- {
			r[j], r[j-1] = r[j-1], r[j]
		}
	}
}

func (s *Service) GetModel(ctx context.Context, modelID uint) (*ModelView, error) {
	m, err := loadModel(ctx, s.repos, modelID)
	if err != nil {
		return nil, err
	}
	offerings, err := offeringsOf(ctx, s.repos, m.ID)
	if err != nil {
		return nil, err
	}
	views, err := s.offeringViews(ctx, offerings)
	if err != nil {
		return nil, err
	}
	return &ModelView{Model: m, Offerings: views}, nil
}

func (s *Service) GetOffering(ctx context.Context, offeringID uint) (*OfferingView, error) {
	pm, err := loadOffering(ctx, s.repos, offeringID)
	if err != nil {
		return nil, err
	}
	views, err := s.offeringViews(ctx, []*domainmodel.ProviderModel{pm})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

func (s *Service) OfferingViews(ctx context.Context, offerings []*domainmodel.ProviderModel) ([]OfferingView, error) {
	return s.offeringViews(ctx, offerings)
}

func (s *Service) offeringViews(ctx context.Context, offerings []*domainmodel.ProviderModel) ([]OfferingView, error) {
	providers, active, err := s.providerActive(ctx, offerings)
	if err != nil {
		return nil, err
	}
	resolved, err := s.resolve(ctx, offerings)
	if err != nil {
		return nil, err
	}
	out := make([]OfferingView, 0, len(offerings))
	for _, pm := range offerings {
		out = append(out, OfferingView{
			Offering: pm, Provider: providers[pm.ProviderID],
			Eligible: pm.Eligible() && active[pm.ProviderID], Price: resolved[pm.ID],
		})
	}
	return out, nil
}

type SellHistory struct {
	Default   []domainmodel.SellPriceVersion
	Overrides map[uint][]domainmodel.SellPriceVersion
}

func (s *Service) SellPriceHistory(ctx context.Context, modelID uint) (*SellHistory, error) {
	if _, err := loadModel(ctx, s.repos, modelID); err != nil {
		return nil, err
	}
	versions, err := s.repos.Prices.SellHistory(ctx, modelID)
	if err != nil {
		return nil, err
	}
	h := &SellHistory{Default: []domainmodel.SellPriceVersion{}, Overrides: map[uint][]domainmodel.SellPriceVersion{}}
	for _, v := range versions {
		if v.ProviderModelID == nil {
			h.Default = append(h.Default, v)
		} else {
			h.Overrides[*v.ProviderModelID] = append(h.Overrides[*v.ProviderModelID], v)
		}
	}
	return h, nil
}

func (s *Service) CostHistory(ctx context.Context, offeringID uint) ([]domainmodel.CostVersion, error) {
	if _, err := loadOffering(ctx, s.repos, offeringID); err != nil {
		return nil, err
	}
	return s.repos.Prices.CostHistory(ctx, offeringID)
}

func (s *Service) Discovery(ctx context.Context, view domainmodel.InboxView, providerID *uint) ([]domainmodel.InboxRow, error) {
	if !view.Valid() {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation, "view is new, price_changed or gone", nil, "7a56bb80-20a6-4750-a906-d9f00e795b4a")
	}
	return s.repos.Discovery.ListView(ctx, view, providerID)
}

func (s *Service) PreviewPrice(ctx context.Context, modelID uint, offeringID *uint, price domainmodel.Pricing) (*offeringprice.PreviewResult, []uint, error) {
	if err := ValidatePrice(ctx, price); err != nil {
		return nil, nil, err
	}
	m, err := loadModel(ctx, s.repos, modelID)
	if err != nil {
		return nil, nil, err
	}
	offerings, err := offeringsOf(ctx, s.repos, m.ID)
	if err != nil {
		return nil, nil, err
	}
	resolved, err := offeringprice.Load(ctx, s.repos.Prices, offerings)
	if err != nil {
		return nil, nil, err
	}
	all := make([]offeringprice.PreviewOffering, 0, len(offerings))
	ids := []uint{}
	found := offeringID == nil
	scope := sellEditScope(offeringID, s.offeringsMode())
	legacyAdmission := !s.costEditsAllowed()
	inScope := map[uint]bool{}
	for _, pm := range offerings {
		if scope.includes(pm, resolved[pm.ID]) {
			inScope[pm.ID] = true
		}
	}
	var keyOld, keyNew map[string]domainmodel.Pricing
	var outside []*domainmodel.ProviderModel
	if legacyAdmission {
		if keyOld, keyNew, outside, err = s.legacyModelKeyRates(ctx, offerings, inScope, price); err != nil {
			return nil, nil, err
		}
	}
	for _, pm := range offerings {
		r := resolved[pm.ID]
		old, next := domainmodel.Pricing{}, domainmodel.Pricing{}
		switch {
		case legacyAdmission && pm.LegacyBillable():
			old = normalizedPrice(pm.Pricing)
			next = old
		case legacyAdmission:
			old, next = keyOld[pm.ModelPublicID], keyNew[pm.ModelPublicID]
		case r.SellPriced:
			old, next = r.Sell, r.Sell
		}
		o := offeringprice.PreviewOffering{OfferingID: pm.ID, ProviderID: pm.ProviderID, ModelKey: pm.ModelPublicID,
			Old: old, New: next, Unaffected: true}
		if offeringID != nil && pm.ID == *offeringID {
			found = true
		}
		if inScope[pm.ID] {
			o.New, o.Unaffected = normalizedPrice(price), false
			ids = append(ids, pm.ID)
		} else if domainmodel.PricingHash(old.Lines) != domainmodel.PricingHash(next.Lines) {
			o.Unaffected = false
		}
		all = append(all, o)
	}
	for _, row := range outside {
		old, next := keyOld[row.ModelPublicID], keyNew[row.ModelPublicID]
		if domainmodel.PricingHash(old.Lines) == domainmodel.PricingHash(next.Lines) {
			continue
		}
		all = append(all, offeringprice.PreviewOffering{OfferingID: row.ID, ProviderID: row.ProviderID, ModelKey: row.ModelPublicID,
			Old: old, New: next})
	}
	if !found {
		return nil, nil, notFound(ctx, "offering of this model", "b5a4bcda-76ad-4a48-bb2e-a5dff370fca2")
	}
	res, err := s.previewer.Preview(ctx, all)
	if err != nil {
		return nil, nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to preview the price")
	}
	return &res, ids, nil
}

func (s *Service) legacyModelKeyRates(ctx context.Context, offerings []*domainmodel.ProviderModel, inScope map[uint]bool, price domainmodel.Pricing) (before, after map[string]domainmodel.Pricing, outside []*domainmodel.ProviderModel, err error) {
	own := map[uint]bool{}
	keys := []string{}
	for _, pm := range offerings {
		own[pm.ID] = true
		if (inScope[pm.ID] || !pm.LegacyBillable()) && !slices.Contains(keys, pm.ModelPublicID) {
			keys = append(keys, pm.ModelPublicID)
		}
	}
	before, after = map[string]domainmodel.Pricing{}, map[string]domainmodel.Pricing{}
	if len(keys) == 0 {
		return before, after, nil, nil
	}
	slices.Sort(keys)
	rows, err := s.repos.Offerings.FindByFilter(ctx, domainmodel.ProviderModelFilter{ModelPublicIDs: &keys}, nil)
	if err != nil {
		return nil, nil, nil, platformerrors.AsError(ctx, platformerrors.LayerDomain, err, "failed to read the model-wide rate")
	}
	byKey := map[string][]*domainmodel.ProviderModel{}
	for _, row := range rows {
		byKey[row.ModelPublicID] = append(byKey[row.ModelPublicID], row)
		if !own[row.ID] && !row.LegacyBillable() {
			outside = append(outside, row)
		}
	}
	for _, key := range keys {
		before[key] = maxRate(byKey[key], nil, price)
		after[key] = maxRate(byKey[key], inScope, price)
	}
	return before, after, outside, nil
}

func maxRate(rows []*domainmodel.ProviderModel, override map[uint]bool, price domainmodel.Pricing) domainmodel.Pricing {
	priced := make([]*domainmodel.ProviderModel, 0, len(rows))
	for _, row := range rows {
		if row != nil && override[row.ID] {
			cp := *row
			cp.Pricing = price
			row = &cp
		}
		priced = append(priced, row)
	}
	return normalizedPrice(domainmodel.ModelKeyRate(priced))
}
