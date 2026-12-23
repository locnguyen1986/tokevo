package billingceiling

import (
	"fmt"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
)

// computeWebTools is Compute for DialectWebTools.
//
// A web search or fetch call is one call at a flat price: per_web_search for
// each search the call may perform (Units.WebSearches, 1 for /v1/web_search,
// 0 for /v1/web_fetch) plus per_request once. Nothing is estimated, so no
// safety margin applies.
func computeWebTools(in Input, lines map[domainmodel.PriceUnit]domainmodel.MicroUSD, q Quote) Quote {
	if in.Units.WebSearches < 0 {
		return unboundable(in, "a web call cannot perform a negative number of searches")
	}
	requests := in.Units.Requests
	if requests <= 0 {
		requests = 1
	}
	total := decimal.Zero
	if rate, ok := lines[domainmodel.PerWebSearch]; ok {
		if in.Units.WebSearches == 0 && !hasLine(lines, domainmodel.PerRequest) {
			return unboundable(in, "the provider prices searches only, and this call declares none")
		}
		total = total.Add(price.Cost(domainmodel.PerWebSearch, rate, in.Units.WebSearches))
	}
	if rate, ok := lines[domainmodel.PerRequest]; ok {
		total = total.Add(price.Cost(domainmodel.PerRequest, rate, requests))
	}
	q.Amount = atCanonicalScale(total)
	if q.Amount.GreaterThan(maxRepresentableAmount) || q.Amount.GreaterThan(maxSettleableAmount) {
		return unboundable(in, fmt.Sprintf("the computed ceiling of %s for one web call cannot be held or settled", q.Amount))
	}
	if q.Amount.IsZero() {
		q.Outcome = OutcomeFree
	} else {
		q.Outcome = OutcomePriced
	}
	q.raiseHold(in.HoldFloor)
	q.pricedUnits = Units{Requests: requests, WebSearches: in.Units.WebSearches}
	q.PricingVersion = PricingVersionOf(in.Catalog.Lines)
	q.Snapshot = snapshotOf(in, in.Config.safetyBP(), q)
	return q
}

func hasLine(lines map[domainmodel.PriceUnit]domainmodel.MicroUSD, unit domainmodel.PriceUnit) bool {
	_, ok := lines[unit]
	return ok
}
