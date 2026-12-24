package passthrough

import (
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billing/billingceiling"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
	"tokevo/core/internal/domain/catalog/routingcost"
	"tokevo/core/internal/domain/routing/inferencemetrics"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/infra/inference"
)

func RateUsage(dialect billingceiling.Dialect, pricing *domainmodel.Pricing, usage *inference.PassthroughUsage) (decimal.Decimal, bool) {
	if pricing == nil || usage == nil || len(pricing.Lines) == 0 {
		return decimal.Zero, false
	}
	if dialect == billingceiling.DialectImages || dialect == billingceiling.DialectTranscription {
		units := routingcost.Units{domainmodel.PerImage: int64(usage.Images), domainmodel.Per1KAudioInputSeconds: int64(usage.AudioSeconds)}
		if hasLine(pricing, domainmodel.PerRequest) {
			units[domainmodel.PerRequest] = 1
		}
		quote := routingcost.Calculate(*pricing, units)
		return quote.Amount, quote.Completeness == "complete"
	}
	units := routingcost.Units{domainmodel.Per1KPromptTokens: int64(usage.PromptTokens), domainmodel.Per1KCompletionTokens: int64(usage.CompletionTokens), domainmodel.Per1KCacheReadTokens: int64(usage.CacheReadTokens), domainmodel.Per1KCacheCreationTokens: int64(usage.CacheWriteTokens)}
	if fiveMin, oneHour := tokenusage.CacheCreationSplit(usage.CacheWriteTokens, usage.CacheWrite1hTokens); oneHour > 0 && hasLine(pricing, domainmodel.Per1KCacheCreation1hTokens) {
		units[domainmodel.Per1KCacheCreationTokens] = int64(fiveMin)
		units[domainmodel.Per1KCacheCreation1hTokens] = int64(oneHour)
	}
	quote := routingcost.ForRequest(*pricing, units)
	return quote.Amount, quote.Completeness == "complete"
}

func hasLine(pricing *domainmodel.Pricing, unit domainmodel.PriceUnit) bool {
	_, ok := price.Line(pricing.Lines, unit)
	return ok
}

func providerPricingOf(pm *domainmodel.ProviderModel) *domainmodel.Pricing {
	if pm == nil {
		return nil
	}
	if o := pm.Offering; o != nil && o.Authoritative {
		if !o.CostPriced || len(o.Cost.Lines) == 0 {
			return nil
		}
		p := o.Cost
		return &p
	}
	if len(pm.Pricing.Lines) == 0 {
		return nil
	}
	p := pm.Pricing
	return &p
}

func sellPricingOf(pm *domainmodel.ProviderModel) *domainmodel.Pricing {
	if pm == nil || len(pm.Pricing.Lines) == 0 {
		return nil
	}
	p := pm.Pricing
	return &p
}

func shadowCostOf(pm *domainmodel.ProviderModel) *domainmodel.Pricing {
	if pm == nil || pm.Offering == nil || pm.Offering.Authoritative {
		return nil
	}
	p := domainmodel.Pricing{}
	if pm.Offering.CostPriced {
		p = pm.Offering.Cost
	}
	return &p
}

func shadowCostUnavailable(pm *domainmodel.ProviderModel) bool {
	return pm != nil && pm.Offering != nil && !pm.Offering.Authoritative && pm.Offering.ProducerChanged
}

func observeShadowCost(dialect billingceiling.Dialect, shadow *domainmodel.Pricing, legacy decimal.Decimal, legacyPriced bool, usage *inference.PassthroughUsage) {
	if shadow == nil {
		return
	}
	offering, priced := RateUsage(dialect, shadow, usage)
	switch {
	case legacyPriced && priced:
		inferencemetrics.ObservePriceShadowAmounts(inferencemetrics.PriceStageCost, legacy, offering)
	case legacyPriced:
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageCost, inferencemetrics.PriceResultOfferingUnpriced)
	case priced:
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageCost, inferencemetrics.PriceResultLegacyUnpriced)
	default:
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageCost, inferencemetrics.PriceResultUnavailable)
	}
}

func observeShadowCostUnavailable(shadow *domainmodel.Pricing) {
	if shadow != nil {
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageCost, inferencemetrics.PriceResultUnavailable)
	}
}
