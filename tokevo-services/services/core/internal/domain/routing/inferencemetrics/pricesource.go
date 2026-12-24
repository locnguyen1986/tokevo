package inferencemetrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/shopspring/decimal"
)

const (
	PriceStageRoute  = "route"
	PriceStageHold   = "hold"
	PriceStageSettle = "settle"
	PriceStageCost   = "cost"
)

const (
	PriceResultMatch            = "match"
	PriceResultDiffers          = "differs"
	PriceResultOfferingUnpriced = "offering_unpriced"
	PriceResultLegacyUnpriced   = "legacy_unpriced"
	PriceResultError            = "error"
	PriceResultUnavailable      = "unavailable"
	PriceResultRealtimeLegacy   = "realtime_legacy"
)

var (
	priceStages  = []string{PriceStageRoute, PriceStageHold, PriceStageSettle, PriceStageCost}
	priceResults = []string{PriceResultMatch, PriceResultDiffers, PriceResultOfferingUnpriced,
		PriceResultLegacyUnpriced, PriceResultError, PriceResultUnavailable, PriceResultRealtimeLegacy}
	priceStageAllowed  = allowSet(priceStages)
	priceResultAllowed = allowSet(priceResults)
)

var (
	priceShadowTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_price_source_shadow_total",
		Help: "PRICE_SOURCE=shadow comparisons of the legacy price (used) with the offering price versions (compared only), by stage (route, hold, settle, cost) and result (match, differs, offering_unpriced, legacy_unpriced, error, unavailable, realtime_legacy). The cutover exit criterion is representative traffic with no unexplained settle or cost differs, zero offering_unpriced, legacy_unpriced, error and unavailable on hold, settle and cost, hold differs explained by a dearer priced candidate (the hold is the max over the candidates), and every route differs reviewed. realtime_legacy counts realtime admissions, which stay on the legacy price in every mode (D-6a2) and are outside the criterion.",
	}, []string{"stage", "result"})

	priceShadowDiffUSD = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_price_source_shadow_diff_usd_total",
		Help: "Sum of the absolute USD difference between the legacy and the offering figure of every differing PRICE_SOURCE=shadow comparison, by stage (hold, settle, cost).",
	}, []string{"stage"})

	priceUnpricedCandidates = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_price_source_unpriced_candidates_total",
		Help: "Offerings the price source left out of a request's routing candidates because they have no open sell version billing their dialect or no open cost version (decision D-6a1), by mode (shadow: would be skipped; offerings: skipped).",
	}, []string{"mode"})
)

func ObservePriceUnpricedCandidates(mode string, n int) {
	if mode != "shadow" && mode != "offerings" {
		mode = Other
	}
	priceUnpricedCandidates.WithLabelValues(mode).Add(float64(n))
}

func PriceUnpricedCandidates(mode string) float64 {
	return read("tokevo_price_source_unpriced_candidates_total", map[string]string{"mode": mode}).counter
}

func init() {
	for _, s := range priceStages {
		for _, r := range priceResults {
			priceShadowTotal.WithLabelValues(s, r)
		}
		if s != PriceStageRoute {
			priceShadowDiffUSD.WithLabelValues(s)
		}
	}
	priceUnpricedCandidates.WithLabelValues("shadow")
	priceUnpricedCandidates.WithLabelValues("offerings")
}

func priceSourceCollectors() []prometheus.Collector {
	return []prometheus.Collector{priceShadowTotal, priceShadowDiffUSD, priceUnpricedCandidates}
}

func ObservePriceShadow(stage, result string) {
	if !priceStageAllowed[stage] {
		stage = Other
	}
	if !priceResultAllowed[result] {
		result = Other
	}
	priceShadowTotal.WithLabelValues(stage, result).Inc()
}

func ObservePriceShadowAmounts(stage string, legacy, offering decimal.Decimal) {
	if legacy.Equal(offering) {
		ObservePriceShadow(stage, PriceResultMatch)
		return
	}
	ObservePriceShadow(stage, PriceResultDiffers)
	if !priceStageAllowed[stage] {
		stage = Other
	}
	f, _ := legacy.Sub(offering).Abs().Float64()
	priceShadowDiffUSD.WithLabelValues(stage).Add(f)
}

func PriceShadowCount(stage, result string) float64 {
	return read("tokevo_price_source_shadow_total", map[string]string{"stage": stage, "result": result}).counter
}

func PriceShadowDiffUSD(stage string) float64 {
	return read("tokevo_price_source_shadow_diff_usd_total", map[string]string{"stage": stage}).counter
}
