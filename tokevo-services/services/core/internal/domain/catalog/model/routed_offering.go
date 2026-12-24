package model

import "sort"

func LegacySelect(candidates []*ProviderModel) *ProviderModel {
	var best *ProviderModel
	var bestPrice MicroUSD
	var bestPriced bool
	for _, pm := range candidates {
		if pm == nil {
			continue
		}
		priced := len(pm.Pricing.Lines) > 0
		var price MicroUSD
		if priced {
			price = pm.Pricing.Lines[0].Amount
			for _, line := range pm.Pricing.Lines[1:] {
				if line.Amount < price {
					price = line.Amount
				}
			}
		}
		if best == nil || (priced && !bestPriced) || (priced && bestPriced && price < bestPrice) ||
			(priced == bestPriced && (!priced || price == bestPrice) && pm.Kind == ProviderJan && best.Kind != ProviderJan) {
			best, bestPrice, bestPriced = pm, price, priced
		}
	}
	return best
}

func RoutedOffering(offerings []*ProviderModel, providerActive map[uint]bool, key string, except uint) *ProviderModel {
	candidates := []*ProviderModel{}
	for _, pm := range offerings {
		if pm.Eligible() && providerActive[pm.ProviderID] && pm.ID != except && pm.ModelPublicID == key {
			candidates = append(candidates, pm)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
	return LegacySelect(candidates)
}
