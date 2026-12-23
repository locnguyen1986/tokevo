package model

import (
	"sort"
	"time"
)

type OfferingIdentity struct {
	Found          bool
	ModelCatalogID *uint
	ModelPublicID  string
	Upstream       string
	Active         bool
	PausedAt       *time.Time
	ProviderActive bool
	RoutePosition  *int
}

type OfferingPricing struct {
	Authoritative bool

	Legacy Pricing

	Sell          Pricing
	SellPriced    bool
	SellVersionID *uint
	SellOverride  bool

	Cost          Pricing
	CostPriced    bool
	CostVersionID *uint
	CostSource    CostSource

	Holds []OfferingHold

	Route *OfferingHold

	ProducerChanged bool
}

type OfferingHold struct {
	OfferingID  uint
	Sell        Pricing
	SellPriced  bool
	TokenLimits *TokenLimits
}

func RouteOrderSelect(candidates []*ProviderModel) *ProviderModel {
	rows := make([]*ProviderModel, 0, len(candidates))
	for _, pm := range candidates {
		if pm != nil {
			rows = append(rows, pm)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	sort.SliceStable(rows, func(i, j int) bool { return positionLess(rows[i].RoutePosition, rows[j].RoutePosition) })
	first := rows[0].RoutePosition
	tied := []*ProviderModel{}
	for _, pm := range rows {
		if !positionLess(first, pm.RoutePosition) {
			tied = append(tied, pm)
		}
	}
	if len(tied) == 1 {
		return tied[0]
	}
	sort.SliceStable(tied, func(i, j int) bool { return tied[i].ID < tied[j].ID })
	legacy := make([]*ProviderModel, len(tied))
	for i, pm := range tied {
		cp := *pm
		if pm.Offering != nil {
			cp.Pricing = pm.Offering.Legacy
		}
		legacy[i] = &cp
	}
	winner := LegacySelect(legacy)
	for i, pm := range legacy {
		if pm == winner {
			return tied[i]
		}
	}
	return tied[0]
}

func positionLess(a, b *int) bool {
	switch {
	case a == nil:
		return false
	case b == nil:
		return true
	default:
		return *a < *b
	}
}
