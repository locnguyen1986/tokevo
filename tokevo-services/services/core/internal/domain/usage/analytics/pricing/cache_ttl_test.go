package pricing

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestPriceOf_OneHourCacheWriteLine(t *testing.T) {
	base := []domainmodel.PriceLine{
		{Unit: domainmodel.Per1KPromptTokens, Amount: 3000},
		{Unit: domainmodel.Per1KCompletionTokens, Amount: 15000},
		{Unit: domainmodel.Per1KCacheCreationTokens, Amount: 3750},
	}
	rate, ok := tokenusage.PriceOf(domainmodel.Pricing{Lines: base})
	if !ok || rate.CacheCreation1hPrice != nil {
		t.Fatalf("no 1h line: ok=%v 1h=%v, want ok and nil", ok, rate.CacheCreation1hPrice)
	}

	rate, ok = tokenusage.PriceOf(domainmodel.Pricing{Lines: append(base,
		domainmodel.PriceLine{Unit: domainmodel.Per1KCacheCreation1hTokens, Amount: 6000})})
	if !ok || rate.CacheCreation1hPrice == nil {
		t.Fatalf("1h line: ok=%v 1h=%v", ok, rate.CacheCreation1hPrice)
	}
	if want := decimal.RequireFromString("0.000006"); !rate.CacheCreation1hPrice.Equal(want) {
		t.Fatalf("1h per-token price = %s, want %s", rate.CacheCreation1hPrice, want)
	}
}

func TestDBSource_OneHourRateReachesTheAnalyticsEstimate(t *testing.T) {
	stub := &stubLookup{rows: map[string][]*domainmodel.ProviderModel{
		"anthropic/ttl": {activeRow("anthropic/ttl",
			line(domainmodel.Per1KPromptTokens, 3000),
			line(domainmodel.Per1KCompletionTokens, 15000),
			line(domainmodel.Per1KCacheCreationTokens, 3750),
			line(domainmodel.Per1KCacheReadTokens, 300),
			line(domainmodel.Per1KCacheCreation1hTokens, 6000),
		)},
	}}
	old := tokenusage.DefaultPriceLookup()
	t.Cleanup(func() { tokenusage.SetDefaultPriceLookup(old) })
	tokenusage.SetDefaultPriceLookup(NewDBSource(stub, time.Minute))

	rate, basis := tokenusage.ResolvePriceWithBasis([]string{"anthropic/ttl"})
	if basis != "catalog_estimate" || rate.CacheCreation1hPrice == nil {
		t.Fatalf("ResolvePriceWithBasis = %+v (%s), want the 1h rate from the catalog", rate, basis)
	}
	want := decimal.RequireFromString("0.05235")
	if got := rate.Cost(tokenusage.Tokens{Prompt: 1000, Completion: 500, CacheCreation: 8000, CacheCreation1h: 5000, CacheRead: 2000}); !got.Equal(want) {
		t.Fatalf("row estimate = %s, want %s", got, want)
	}
	if got := tokenusage.EstimateCost(tokenusage.DefaultPriceLookup(), []string{"", "anthropic/ttl"}, tokenusage.Tokens{Prompt: 1000, Completion: 500, CacheCreation: 8000, CacheCreation1h: 5000, CacheRead: 2000}); !got.Equal(want) {
		t.Fatalf("response estimate = %s, want %s", got, want)
	}
}
