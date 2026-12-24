package usagetracking

import (
	"encoding/json"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/usage/tokenusage"
)

type baselinePrices struct{}

func (baselinePrices) Lookup(string) (tokenusage.ModelPrice, bool) {
	return tokenusage.ModelPrice{}, false
}
func (baselinePrices) LookupWithBasis(model string) (tokenusage.ModelPrice, bool, string) {
	switch model {
	case "mock/small":
		return tokenusage.ModelPrice{PromptPrice: decimal.RequireFromString("0.001"), CompletionPrice: decimal.RequireFromString("0.002")}, true, "catalog_estimate"
	case "mock/large":
		return tokenusage.ModelPrice{PromptPrice: decimal.RequireFromString("0.01"), CompletionPrice: decimal.RequireFromString("0.03")}, true, "catalog_estimate"
	}
	return tokenusage.ModelPrice{}, false, "fallback_estimate"
}

func withBaselinePrices(t *testing.T) {
	t.Helper()
	old := tokenusage.DefaultPriceLookup()
	t.Cleanup(func() { tokenusage.SetDefaultPriceLookup(old) })
	tokenusage.SetDefaultPriceLookup(baselinePrices{})
}

func routed(route string) *string {
	doc := `{"requested_model":"tokevo/auto","model_route":` + route + `}`
	return &doc
}

func baselineCostOf(t *testing.T, e UsageEvent) (string, bool) {
	t.Helper()
	var doc struct {
		Requested  string         `json:"requested_model"`
		ModelRoute map[string]any `json:"model_route"`
	}
	require.NoError(t, json.Unmarshal([]byte(*e.RoutingDecision), &doc))
	require.Equal(t, "tokevo/auto", doc.Requested, "the rest of the routing document is kept")
	v, ok := doc.ModelRoute["baseline_cost_usd"].(string)
	return v, ok
}

func TestNormalize_PricesARoutedRequestAtItsBaseline(t *testing.T) {
	withBaselinePrices(t)
	e := UsageEvent{Model: "mock/small", InputTokens: 100, OutputTokens: 10,
		RoutingDecision: routed(`{"model":"mock/small","tier":"fast","tier_rank":0,"baseline_model":"mock/large"}`)}.normalize()
	require.True(t, e.CostUSD.Equal(decimal.RequireFromString("0.12")), "own cost %s", e.CostUSD)
	cost, ok := baselineCostOf(t, e)
	require.True(t, ok)
	require.Equal(t, "1.3", cost, "100×0.01 + 10×0.03 at the baseline's catalog price")

	again := e.normalize()
	cost, _ = baselineCostOf(t, again)
	require.Equal(t, "1.3", cost)
}

func TestNormalize_ARequestOnItsBaselineCostsTheSame(t *testing.T) {
	withBaselinePrices(t)
	e := UsageEvent{Model: "mock/large", InputTokens: 100, OutputTokens: 10,
		RoutingDecision: routed(`{"model":"mock/large","tier":"frontier","tier_rank":2,"baseline_model":"mock/large"}`)}.normalize()
	cost, ok := baselineCostOf(t, e)
	require.True(t, ok)
	require.True(t, decimal.RequireFromString(cost).Equal(e.CostUSD))
}

func TestNormalize_NoBaselineCostWithoutRealPrices(t *testing.T) {
	withBaselinePrices(t)
	cases := map[string]UsageEvent{
		"baseline has no catalog price": {Model: "mock/small", InputTokens: 100, OutputTokens: 10,
			RoutingDecision: routed(`{"model":"mock/small","baseline_model":"unpriced/big"}`)},
		"served cost was a fallback guess": {Model: "unpriced/small", InputTokens: 100, OutputTokens: 10,
			RoutingDecision: routed(`{"model":"unpriced/small","baseline_model":"mock/large"}`)},
		"no tokens": {Model: "mock/small",
			RoutingDecision: routed(`{"model":"mock/small","baseline_model":"mock/large"}`)},
		"no baseline recorded": {Model: "mock/small", InputTokens: 100,
			RoutingDecision: routed(`{"model":"mock/small","tier":"fast"}`)},
	}
	for name, event := range cases {
		t.Run(name, func(t *testing.T) {
			before := *event.RoutingDecision
			e := event.normalize()
			if e.RoutingDecision == nil {
				return
			}
			_, ok := baselineCostOf(t, e)
			require.False(t, ok)
			require.JSONEq(t, before, *e.RoutingDecision, "the document is left as written")
		})
	}

	t.Run("not a routed request", func(t *testing.T) {
		e := UsageEvent{Model: "mock/small", InputTokens: 100}.normalize()
		require.Nil(t, e.RoutingDecision)
		damaged := `{"model_route": not json baseline_model`
		e = UsageEvent{Model: "mock/small", InputTokens: 100, RoutingDecision: &damaged}.normalize()
		require.Equal(t, damaged, *e.RoutingDecision)
	})
}

func TestNormalize_AnOrgKeyRowRecordsNoBaseline(t *testing.T) {
	withBaselinePrices(t)
	doc := routed(`{"model":"mock/small","tier":"fast","tier_rank":0,"baseline_model":"mock/large"}`)
	e := UsageEvent{Model: "mock/small", InputTokens: 100, OutputTokens: 10, HasExplicitCost: true,
		CostUSD: decimal.RequireFromString("0.05"), CostBasis: costBasisBYOKInternal, RoutingDecision: doc}.normalize()
	_, ok := baselineCostOf(t, e)
	require.False(t, ok, "an org-key row must not carry a baseline cost")
}

func TestNormalize_PricesTheRulesThatWereOnlyTried(t *testing.T) {
	withBaselinePrices(t)
	e := UsageEvent{Model: "mock/small", InputTokens: 100, OutputTokens: 10, RoutingDecision: routed(
		`{"model":"mock/small","rule_trials":[{"rule":"up","outcome":"shadow","model":"mock/large"},{"rule":"odd","outcome":"control","model":"unpriced/big"},{"rule":"none","outcome":"shadow"}]}`)}.normalize()
	var doc struct {
		ModelRoute struct {
			Trials []map[string]string `json:"rule_trials"`
		} `json:"model_route"`
	}
	require.NoError(t, json.Unmarshal([]byte(*e.RoutingDecision), &doc))
	require.Equal(t, []map[string]string{
		{"rule": "up", "outcome": "shadow", "model": "mock/large", "cost_usd": "1.3"},
		{"rule": "odd", "outcome": "control", "model": "unpriced/big"},
		{"rule": "none", "outcome": "shadow"},
	}, doc.ModelRoute.Trials)
}
