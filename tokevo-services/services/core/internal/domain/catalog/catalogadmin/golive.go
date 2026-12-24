package catalogadmin

import (
	"fmt"
	"slices"
	"sort"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
)

type GoLiveInput struct {
	Model           *domainmodel.ModelCatalog
	HasDefaultSell  bool
	Offerings       []*domainmodel.ProviderModel
	ProviderActive  map[uint]bool
	Resolved        map[uint]offeringprice.Resolved
	AliasTaken      bool
	RouteTaken      bool
	LegacyAdmission bool
	KeyRows         map[string][]*domainmodel.ProviderModel
	Listed          map[uint]bool
}

func (in GoLiveInput) candidates(key string) []*domainmodel.ProviderModel {
	out := slices.Clone(in.Offerings)
	for _, row := range domainmodel.RoutingCandidates(in.KeyRows[key], in.Listed) {
		if row.ModelCatalogID == nil || *row.ModelCatalogID != in.Model.ID {
			out = append(out, row)
		}
	}
	return out
}

func EligibleOfferings(offerings []*domainmodel.ProviderModel, providerActive map[uint]bool) []*domainmodel.ProviderModel {
	out := []*domainmodel.ProviderModel{}
	for _, pm := range offerings {
		if pm.Eligible() && providerActive[pm.ProviderID] {
			out = append(out, pm)
		}
	}
	return out
}

func CheckGoLive(in GoLiveInput) (blocks, warnings []string) {
	if in.AliasTaken {
		blocks = append(blocks, fmt.Sprintf("the public id %q is already an alias of a model", in.Model.PublicID))
	}
	if in.RouteTaken {
		blocks = append(blocks, fmt.Sprintf("the public id %q already routes to an offering of another model", in.Model.PublicID))
	}
	if !in.HasDefaultSell {
		blocks = append(blocks, "the model has no default sell price")
	}
	eligible := EligibleOfferings(in.Offerings, in.ProviderActive)
	if len(eligible) == 0 {
		blocks = append(blocks, "no offering is eligible: an offering must be active, not paused, and on an active provider")
	}
	for _, pm := range eligible {
		r := in.Resolved[pm.ID]
		if !r.SellPriced {
			blocks = append(blocks, fmt.Sprintf("offering %d (%s) has no sell price", pm.ID, pm.ProviderOriginalModelID))
			continue
		}
		if !in.LegacyAdmission {
			for _, problem := range pricesource.Problems(pm, r) {
				blocks = append(blocks, fmt.Sprintf("offering %d (%s): %s", pm.ID, pm.ProviderOriginalModelID, problem))
			}
		}
		if in.LegacyAdmission && !domainmodel.AdmissionBillable(pm, in.KeyRows[pm.ModelPublicID]) {
			warnings = append(warnings, fmt.Sprintf("offering %d (%s) has no billing price for every unit admission requires (%s), so its requests are not charged; set a sell price override on it", pm.ID, pm.ProviderOriginalModelID, pm.ServedDialect().RequiredUnits()))
		}
		if !r.CostPriced {
			continue
		}
		sell := unitAmounts(r.Sell)
		cost := unitAmounts(r.Cost)
		for _, unit := range orderedUnits(r.Cost) {
			s, ok := sell[unit]
			if !ok {
				blocks = append(blocks, fmt.Sprintf("offering %d (%s) costs %s, which its sell price does not price", pm.ID, pm.ProviderOriginalModelID, unit))
				continue
			}
			if s < cost[unit] {
				warnings = append(warnings, fmt.Sprintf("offering %d (%s) sells %s at %d micro-USD, below its cost of %d", pm.ID, pm.ProviderOriginalModelID, unit, s, cost[unit]))
			}
		}
	}
	if in.LegacyAdmission {
		var keys []string
		for _, pm := range eligible {
			if !slices.Contains(keys, pm.ModelPublicID) {
				keys = append(keys, pm.ModelPublicID)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			if routed := domainmodel.RoutedOffering(in.candidates(key), in.ProviderActive, key, 0); !domainmodel.AdmissionBillable(routed, in.KeyRows[key]) {
				blocks = append(blocks, fmt.Sprintf("routing sends %q to offering %d (%s), which has no billing price (provider_models.pricing) for every unit admission requires (%s), neither its own nor, when it has none, the model-wide rate of %q; a model default does not set one on an offering that has none, so set a sell price override on that offering or pause it", key, routed.ID, routed.ProviderOriginalModelID, routed.ServedDialect().RequiredUnits(), key))
			}
		}
	}
	return blocks, warnings
}

func unitAmounts(p domainmodel.Pricing) map[domainmodel.PriceUnit]domainmodel.MicroUSD {
	out := map[domainmodel.PriceUnit]domainmodel.MicroUSD{}
	for _, l := range p.Lines {
		if prior, ok := out[l.Unit]; !ok || l.Amount > prior {
			out[l.Unit] = l.Amount
		}
	}
	return out
}

func orderedUnits(p domainmodel.Pricing) []domainmodel.PriceUnit {
	seen := map[domainmodel.PriceUnit]bool{}
	out := []domainmodel.PriceUnit{}
	for _, l := range p.Lines {
		if !seen[l.Unit] {
			seen[l.Unit] = true
			out = append(out, l.Unit)
		}
	}
	return out
}
