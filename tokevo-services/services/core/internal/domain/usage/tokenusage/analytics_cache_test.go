package tokenusage

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func perMillion(input, output, write, read string) ModelPrice {
	m := func(s string) decimal.Decimal { return decimal.RequireFromString(s).Shift(-6) }
	return ModelPrice{PromptPrice: m(input), CompletionPrice: m(output), CacheCreationPrice: m(write), CacheReadPrice: m(read)}
}

func TestCacheReportUsesThePriceThatExplainsTheCost(t *testing.T) {
	now, before := perMillion("6", "30", "7.5", "0.6"), perMillion("3", "15", "3.75", "0.3")
	charge := func(g CacheGroup, p ModelPrice) CacheGroup {
		g.CostUSD, g.CostBasis, g.Requests = g.at(p), "catalog_estimate", 1
		return g
	}
	unknown := CacheGroup{Model: "sonnet", Client: "codex", Prompt: 2_000_000, Requests: 1, CostUSD: decimal.NewFromInt(100), CostBasis: "catalog_estimate"}
	guessed := charge(CacheGroup{Model: "sonnet", Client: "codex", Prompt: 1000}, now)
	guessed.CostBasis = "fallback_estimate"
	report := cacheReport([]CacheGroup{
		charge(CacheGroup{Model: "sonnet", Client: "claude-code", Prompt: 100_000, Completion: 50_000, CacheRead: 1_000_000, CacheWrite: 100_000}, before),
		charge(CacheGroup{Model: "sonnet", Client: "writer", Prompt: 1000, CacheWrite: 200_000}, now),
		unknown, guessed,
	}, func(string) []ModelPrice { return []ModelPrice{now, before} })

	require.Equal(t, "2.7", report.SavedOnReadsUSD.String(), "one million reads at the old price: $3 less $0.30")
	require.Equal(t, "0.375", report.ExtraOnWritesUSD.String(), "0.1M at $0.75 more and 0.2M at $1.50 more")
	require.Equal(t, "2.325", report.NetSavingsUSD.String())
	require.True(t, report.PricedSpendUSD.LessThan(report.SpendUSD), "a cost that no price explains is left out")
	require.Equal(t, "100.006", report.SpendUSD.Sub(report.PricedSpendUSD).String())
	require.InDelta(t, 1_000_000.0/3_402_000.0, *report.HitRate, 1e-6)

	notes := map[string]string{}
	for _, row := range report.ByClient {
		notes[row.Key] = row.Note
	}
	require.Equal(t, map[string]string{"claude-code": "", "writer": CacheCostsMore, "codex": ""}, notes, "no advice about a price that is not known")
}

func TestCacheHardlyUsedNeedsACheaperPriceAndEnoughInput(t *testing.T) {
	note := func(p ModelPrice, input int64) string {
		g := CacheGroup{Model: "m", Client: "c", Prompt: input, Requests: 1, CostBasis: "catalog_estimate"}
		g.CostUSD = g.at(p)
		return cacheReport([]CacheGroup{g}, func(string) []ModelPrice { return []ModelPrice{p} }).ByClient[0].Note
	}
	require.Equal(t, CacheHardlyUsed, note(perMillion("3", "15", "3.75", "0.3"), 1_000_000))
	require.Empty(t, note(perMillion("3", "15", "3.75", "0.3"), 900_000))
	require.Empty(t, note(perMillion("3", "15", "3", "3"), 5_000_000), "this model has no cheaper cached price")
	require.Nil(t, cacheReport(nil, nil).HitRate)
}
