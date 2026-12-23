package usagetracking

import (
	"tokevo/core/internal/domain/usage/tokenusage"
)

const costBasisBYOKInternal = "byok_internal"

func withRouteBaseline(e UsageEvent) UsageEvent {
	if e.RoutingDecision == nil || e.TotalTokens == 0 || e.CostBasis == "fallback_estimate" || e.CostBasis == costBasisBYOKInternal {
		return e
	}
	e.RoutingDecision = tokenusage.WithRouteBaseline(e.RoutingDecision, e.Model, e.CostUSD,
		e.InputTokens, e.OutputTokens, e.CacheCreationTokens, e.CacheCreation1hTokens, e.CacheReadTokens)
	return e
}
