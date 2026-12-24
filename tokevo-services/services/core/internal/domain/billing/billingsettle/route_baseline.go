package billingsettle

import (
	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/usage/tokenusage"
)

func routeBaseline(plan settlementPlan, req SettleRequest) *string {
	m := plan.money
	if plan.kind != billingcontract.ResolutionCapture || !m.RatedActualKnown ||
		!m.CustomerCharge.Equal(m.RatedActual) {
		return req.Usage.RoutingDecision
	}
	o := req.Observed
	if o.PromptTokens+o.CompletionTokens+o.CacheReadTokens+o.CacheWriteTokens == 0 {
		return req.Usage.RoutingDecision
	}
	return tokenusage.WithRouteBaseline(req.Usage.RoutingDecision, req.Usage.Model, m.CustomerCharge,
		o.PromptTokens, o.CompletionTokens, o.CacheWriteTokens, o.CacheWrite1hTokens, o.CacheReadTokens)
}
