package creditgate

import (
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billing/billingceiling"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/usage/analytics/pricing"
)

func CatalogOf(pm *domainmodel.ProviderModel, catalog *domainmodel.ModelCatalog) *pricing.Catalog {
	if pm == nil {
		return nil
	}
	out := pricing.Catalog{Lines: pm.Pricing.Lines}
	if pm.TokenLimits != nil {
		out.MaxCompletionTokens = int64(pm.TokenLimits.MaxCompletionTokens)
		out.ContextLength = int64(pm.TokenLimits.ContextLength)
	}
	if out.ContextLength == 0 && catalog != nil && catalog.ContextLength != nil {
		out.ContextLength = int64(*catalog.ContextLength)
	}
	if !out.Priced() {
		return nil
	}
	return &out
}

type OfferingPrices struct {
	Authoritative   bool
	Catalog         pricing.Catalog
	Holds           []pricing.Catalog
	Ref             billingceiling.PriceRef
	Prospective     *pricing.Catalog
	ProducerChanged bool
}

func OfferingPricesOf(pm *domainmodel.ProviderModel) *OfferingPrices {
	if pm == nil || pm.Offering == nil {
		return nil
	}
	o := pm.Offering
	out := &OfferingPrices{
		Authoritative: o.Authoritative,
		Catalog:       limitsOf(pm.TokenLimits),
		Ref: billingceiling.PriceRef{
			OfferingID: pm.ID, SellVersionID: o.SellVersionID, SellOverride: o.SellOverride,
			CostVersionID: o.CostVersionID,
		},
	}
	if o.SellPriced {
		out.Catalog.Lines = o.Sell.Lines
	}
	for _, h := range o.Holds {
		if !h.SellPriced {
			continue
		}
		hold := limitsOf(h.TokenLimits)
		hold.Lines = h.Sell.Lines
		out.Holds = append(out.Holds, hold)
	}
	if !o.Authoritative {
		route := pricing.Catalog{}
		if r := o.Route; r != nil {
			route = limitsOf(r.TokenLimits)
			if r.SellPriced {
				route.Lines = r.Sell.Lines
			}
		}
		out.Prospective = &route
		out.ProducerChanged = o.ProducerChanged
	}
	return out
}

func limitsOf(tl *domainmodel.TokenLimits) pricing.Catalog {
	out := pricing.Catalog{}
	if tl != nil {
		out.MaxCompletionTokens = int64(tl.MaxCompletionTokens)
		out.ContextLength = int64(tl.ContextLength)
	}
	return out
}

func observeShadowSettle(t Ticket, obs billingceiling.Observed, rated decimal.Decimal) {
	if !t.shadow {
		return
	}
	if len(t.servedSnapshot) > 0 || t.shadowProducerChanged {
		observeShadowSettleUnavailable(t)
		return
	}
	if len(t.shadowSnapshot) == 0 {
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageSettle, inferencemetrics.PriceResultOfferingUnpriced)
		return
	}
	shadow, err := billingceiling.RateFromSnapshot(t.shadowSnapshot, obs)
	if err != nil {
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageSettle, inferencemetrics.PriceResultError)
		return
	}
	inferencemetrics.ObservePriceShadowAmounts(inferencemetrics.PriceStageSettle, rated, shadow)
}

func observeShadowBypass(t Ticket, obs SettleOutcome) {
	if !t.shadow {
		return
	}
	if !obs.UsageKnown || len(t.shadowLegacySnapshot) == 0 {
		observeShadowSettleUnavailable(t)
		return
	}
	observed := t.dialect.RatedUsage(observedOf(obs))
	legacy, err := billingceiling.RateFromSnapshot(t.shadowLegacySnapshot, observed)
	if err != nil {
		observeShadowSettleUnavailable(t)
		return
	}
	observeShadowSettle(t, observed, legacy)
}

func observeShadowSettleUnavailable(t Ticket) {
	if t.shadow {
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageSettle, inferencemetrics.PriceResultUnavailable)
	}
}
