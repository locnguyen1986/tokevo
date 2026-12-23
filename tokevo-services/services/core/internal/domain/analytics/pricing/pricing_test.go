package pricing

import (
	"testing"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/tokenusage"
)

// cachedRate15 is a $15/$75 per 1M rate with Anthropic-style cache lines
// (write $18.75, read $1.50).
var cachedRate15 = Rate{
	PromptPrice:        decimal.RequireFromString("0.000015"),
	CompletionPrice:    decimal.RequireFromString("0.000075"),
	CacheCreationPrice: decimal.RequireFromString("0.00001875"),
	CacheReadPrice:     decimal.RequireFromString("0.0000015"),
}

// TestLookupUnknownUsesFallback: with no catalog there is no other price to
// find, so an unknown model costs the fallback rate.
func TestLookupUnknownUsesFallback(t *testing.T) {
	calculator := tokenusage.NewCostCalculatorWith(AsPriceLookup(NewDBSource(nil, 0)))
	got := calculator.Calculate("phantom-model", 1_000_000, 0, 0, 0)
	want := decimal.NewFromInt(3) // 1M * 0.000003 fallback
	if !got.Equal(want) {
		t.Errorf("fallback cost = %s; want %s", got, want)
	}
}

func TestLookupPricesCacheTokens(t *testing.T) {
	// 1M each of prompt/completion/cache_create/cache_read = $15 + $75 + $18.75 + $1.50 = $110.25.
	calculator := tokenusage.NewCostCalculatorWith(AsPriceLookup(staticSource{cachedRate15}))
	got := calculator.Calculate("m", 1_000_000, 1_000_000, 1_000_000, 1_000_000)
	want := decimal.NewFromFloat(110.25)
	if !got.Equal(want) {
		t.Errorf("cost with cache tokens = %s; want %s", got, want)
	}
}
