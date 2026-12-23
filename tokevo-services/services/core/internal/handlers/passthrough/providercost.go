package passthrough

import (
	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billingceiling"
	"tokevo/core/internal/domain/inferencemetrics"
	domainmodel "tokevo/core/internal/domain/model"
	"tokevo/core/internal/domain/routingcost"
	"tokevo/core/internal/domain/tokenusage"
	"tokevo/core/internal/infra/inference"
)

// Cost to serve: what the PROVIDER charged for a request, from the catalog's
// price lines for the provider model that served it.
//
// The row's estimated_cost_usd is the price Tokevo charges, priced from the
// catalog by model id. This is the other side of that margin. It is
// computed here, on the request path, because this is the one place that holds
// both the provider model (with its Pricing) and the token counts the upstream
// reported — recomputing it later from history would mean guessing which
// catalog row a request used at the time.
//
// The catalog stores integer micro-USD per THOUSAND tokens. The arithmetic
// stays in integers until the final scaling: micro * tokens / 1000 / 1e6, so
// what is written is exact to the twelve decimals the column carries.

// RateUsage prices the usage the upstream reported against pricing, in the
// units of dialect, the producer's own (UsageIdentity.Dialect): what the
// request IS, never what its response looks like.
//
// AN IMAGE OR A TRANSCRIPTION IS RATED ON ITS WHOLE UNITS ALONE, as the settlement rates its charge (billingceiling
// Dialect.RatedUsage): the image count or the billed seconds the upstream
// reported. Every other dialect is rated on its tokens, even when its
// response carries a top-level `data` array the usage scanner counts as
// images.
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
	// One-hour cache writes on their own line when the provider model has one,
	// and at the cache-creation rate otherwise.
	if fiveMin, oneHour := tokenusage.CacheCreationSplit(usage.CacheWriteTokens, usage.CacheWrite1hTokens); oneHour > 0 && hasLine(pricing, domainmodel.Per1KCacheCreation1hTokens) {
		units[domainmodel.Per1KCacheCreationTokens] = int64(fiveMin)
		units[domainmodel.Per1KCacheCreation1hTokens] = int64(oneHour)
	}
	// A request-only tariff is a complete alternative to token pricing.
	requestOnly := true
	for _, line := range pricing.Lines {
		if line.Unit != domainmodel.PerRequest {
			requestOnly = false
		}
	}
	if requestOnly {
		units = routingcost.Units{domainmodel.PerRequest: 1}
	} else {
		for _, line := range pricing.Lines {
			if line.Unit == domainmodel.PerRequest {
				units[domainmodel.PerRequest] = 1
			}
		}
	}
	quote := routingcost.Calculate(*pricing, units)
	if quote.Completeness != "complete" {
		return quote.Amount, false
	}
	return quote.Amount, true
}

// withCacheRates adds the cache lines a price leaves out at its prompt rate,
// which is what a billed charge falls back to (billingceiling.RateLines). It is
// for a price somebody is charged or reported at. The cost to serve does not use
// it: what a provider bills for cached input it did not price is unknown.
func withCacheRates(pricing domainmodel.Pricing) *domainmodel.Pricing {
	for _, prompt := range pricing.Lines {
		if prompt.Unit != domainmodel.Per1KPromptTokens {
			continue
		}
		lines := append([]domainmodel.PriceLine(nil), pricing.Lines...)
		for _, unit := range []domainmodel.PriceUnit{domainmodel.Per1KCacheReadTokens, domainmodel.Per1KCacheCreationTokens} {
			if !hasLine(&pricing, unit) {
				lines = append(lines, domainmodel.PriceLine{Unit: unit, Amount: prompt.Amount, Currency: prompt.Currency})
			}
		}
		pricing.Lines = lines
		break
	}
	return &pricing
}

func hasLine(pricing *domainmodel.Pricing, unit domainmodel.PriceUnit) bool {
	for _, line := range pricing.Lines {
		if line.Unit == unit {
			return true
		}
	}
	return false
}

// providerPricingOf is the price the cost to serve is rated at, or nil when
// there is none. With PRICE_SOURCE=offerings it is the serving offering's
// cost version (its Pricing holds the sell price by then); otherwise the
// provider model's own lines, the legacy price.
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

// sellPricingOf is the price pm is sold at: its Pricing, which
// PRICE_SOURCE=offerings has set to the serving offering's sell price and
// every other mode leaves at the legacy price; nil when it has none.
func sellPricingOf(pm *domainmodel.ProviderModel) *domainmodel.Pricing {
	if pm == nil || len(pm.Pricing.Lines) == 0 {
		return nil
	}
	p := pm.Pricing
	return &p
}

// shadowCostOf is the offering cost version the cost to serve is compared
// with under PRICE_SOURCE=shadow: nil outside shadow, and a pointer to an
// empty price when the offering has no cost version.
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

// shadowCostUnavailable reports, under PRICE_SOURCE=shadow, that pm's
// cost version is not the producer's: the served offering was remapped,
// rebound or removed since its row was cached (Offering.ProducerChanged).
func shadowCostUnavailable(pm *domainmodel.ProviderModel) bool {
	return pm != nil && pm.Offering != nil && !pm.Offering.Authoritative && pm.Offering.ProducerChanged
}

// observeShadowCost counts the shadow comparison of the cost to serve: the
// legacy figure (written) against the offering cost version's (compared
// only). Two sides with no figure are unavailable, never a match, and so is
// a row whose usage was not reported (observeShadowCostUnavailable).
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

// observeShadowCostUnavailable counts a shadowed row with no reported usage:
// neither side has a cost to compare.
func observeShadowCostUnavailable(shadow *domainmodel.Pricing) {
	if shadow != nil {
		inferencemetrics.ObservePriceShadow(inferencemetrics.PriceStageCost, inferencemetrics.PriceResultUnavailable)
	}
}
