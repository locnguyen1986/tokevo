package model

import (
	"fmt"
	"sort"
)

func ModelKeyRate(rows []*ProviderModel) Pricing {
	byUnit := map[PriceUnit]PriceLine{}
	for _, row := range rows {
		if row == nil || !row.Active {
			continue
		}
		for _, l := range row.Pricing.Lines {
			if prior, seen := byUnit[l.Unit]; !seen || l.Amount > prior.Amount {
				byUnit[l.Unit] = l
			}
		}
	}
	out := Pricing{Lines: make([]PriceLine, 0, len(byUnit))}
	for _, l := range byUnit {
		out.Lines = append(out.Lines, l)
	}
	sort.Slice(out.Lines, func(i, j int) bool { return out.Lines[i].Unit < out.Lines[j].Unit })
	return out
}

func PriceLineRefusal(l PriceLine) string {
	if !KnownPriceUnit(l.Unit) {
		return fmt.Sprintf(
			"the price catalog carries the unit %q, which this build cannot price; a unit it "+
				"cannot price is not a unit that costs nothing (AZ-27)", l.Unit)
	}
	if l.Amount < 0 {
		return fmt.Sprintf("the price catalog carries a negative amount for %q; a negative "+
			"price cannot bound anything", l.Unit)
	}
	return ""
}

func AdmissionPricing(pm *ProviderModel, keyRate Pricing) Pricing {
	if pm.LegacyBillable() {
		return pm.Pricing
	}
	return keyRate
}

func AdmissionBillable(pm *ProviderModel, keyRows []*ProviderModel) bool {
	if pm == nil {
		return false
	}
	return PricesRequiredUnits(pm.ServedDialectAt(DialectPrice(pm, keyRows)), AdmissionPricing(pm, ModelKeyRate(keyRows)))
}

func DialectPrice(pm *ProviderModel, keyRows []*ProviderModel) Pricing {
	if pm.LegacyBillable() || pm.ProviderOriginalModelID == "" {
		return pm.Pricing
	}
	same := make([]*ProviderModel, 0, len(keyRows))
	for _, row := range keyRows {
		if row != nil && row.ProviderOriginalModelID == pm.ProviderOriginalModelID {
			same = append(same, row)
		}
	}
	return ModelKeyRate(same)
}
