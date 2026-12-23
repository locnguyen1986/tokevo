package tokenusage

import (
	"encoding/json"
	"strings"

	"github.com/shopspring/decimal"
)

func WithRouteBaseline(routingDecision *string, model string, cost decimal.Decimal,
	promptTokens, completionTokens, cacheCreationTokens, cacheCreation1hTokens, cacheReadTokens int) *string {
	if routingDecision == nil || !strings.Contains(*routingDecision, `"baseline_model"`) {
		return routingDecision
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(*routingDecision), &doc); err != nil {
		return routingDecision
	}
	var route map[string]json.RawMessage
	if err := json.Unmarshal(doc["model_route"], &route); err != nil || route == nil {
		return routingDecision
	}
	var baseline string
	if err := json.Unmarshal(route["baseline_model"], &baseline); err != nil || baseline == "" {
		return routingDecision
	}
	baselineCost := cost
	if !strings.EqualFold(strings.TrimSpace(baseline), model) {
		rate, basis := ResolvePriceWithBasis([]string{strings.ToLower(strings.TrimSpace(baseline))})
		if basis != "catalog_estimate" {
			return routingDecision
		}
		baselineCost = rate.Cost(Tokens{
			Prompt: promptTokens, Completion: completionTokens, CacheRead: cacheReadTokens,
			CacheCreation: cacheCreationTokens, CacheCreation1h: cacheCreation1hTokens,
		})
	}
	priced, err := json.Marshal(baselineCost.String())
	if err != nil {
		return routingDecision
	}
	route["baseline_cost_usd"] = priced
	if doc["model_route"], err = json.Marshal(route); err != nil {
		return routingDecision
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return routingDecision
	}
	out := string(raw)
	return &out
}
