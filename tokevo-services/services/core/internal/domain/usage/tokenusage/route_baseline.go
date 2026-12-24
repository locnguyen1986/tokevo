package tokenusage

import (
	"encoding/json"
	"strings"

	"github.com/shopspring/decimal"
)

func WithRouteBaseline(routingDecision *string, model string, cost decimal.Decimal,
	promptTokens, completionTokens, cacheCreationTokens, cacheCreation1hTokens, cacheReadTokens int) *string {
	if routingDecision == nil || (!strings.Contains(*routingDecision, `"baseline_model"`) && !strings.Contains(*routingDecision, `"rule_trials"`)) {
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
	tokens := Tokens{
		Prompt: promptTokens, Completion: completionTokens, CacheRead: cacheReadTokens,
		CacheCreation: cacheCreationTokens, CacheCreation1h: cacheCreation1hTokens,
	}
	priced := func(raw json.RawMessage) (json.RawMessage, bool) {
		var target string
		if err := json.Unmarshal(raw, &target); err != nil || target == "" {
			return nil, false
		}
		amount := cost
		if !strings.EqualFold(strings.TrimSpace(target), model) {
			rate, basis := ResolvePriceWithBasis([]string{strings.ToLower(strings.TrimSpace(target))})
			if basis != "catalog_estimate" {
				return nil, false
			}
			amount = rate.Cost(tokens)
		}
		out, err := json.Marshal(amount.String())
		return out, err == nil
	}
	changed := false
	if amount, ok := priced(route["baseline_model"]); ok {
		route["baseline_cost_usd"], changed = amount, true
	}
	var trials []map[string]json.RawMessage
	if json.Unmarshal(route["rule_trials"], &trials) == nil {
		for _, trial := range trials {
			if amount, ok := priced(trial["model"]); ok {
				trial["cost_usd"], changed = amount, true
			}
		}
	}
	if !changed {
		return routingDecision
	}
	var err error
	if len(trials) > 0 {
		if route["rule_trials"], err = json.Marshal(trials); err != nil {
			return routingDecision
		}
	}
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
