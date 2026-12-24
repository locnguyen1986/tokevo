package passthrough

import (
	"testing"

	"tokevo/core/internal/domain/billing/billingceiling"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/inference"
)

func TestProviderCostUSD_OneHourCacheWrites(t *testing.T) {
	base := []domainmodel.PriceLine{
		{Unit: domainmodel.Per1KPromptTokens, Amount: 3000, Currency: "USD"},
		{Unit: domainmodel.Per1KCompletionTokens, Amount: 15000, Currency: "USD"},
		{Unit: domainmodel.Per1KCacheCreationTokens, Amount: 3750, Currency: "USD"},
	}
	usage := &inference.PassthroughUsage{CacheWriteTokens: 1000, CacheWrite1hTokens: 400}

	got, ok := RateUsage(billingceiling.DialectPassthrough, lines(base...), usage)
	if !ok {
		t.Fatal("priced model must report ok")
	}
	if got.String() != "0.00375" {
		t.Errorf("without a 1h line cost = %s, want 0.00375", got.String())
	}

	with1h := append(append([]domainmodel.PriceLine(nil), base...),
		domainmodel.PriceLine{Unit: domainmodel.Per1KCacheCreation1hTokens, Amount: 6000, Currency: "USD"})
	got, ok = RateUsage(billingceiling.DialectPassthrough, lines(with1h...), usage)
	if !ok {
		t.Fatal("a 1h line is a known unit and must not make the quote unknown")
	}
	if got.String() != "0.00465" {
		t.Errorf("with a 1h line cost = %s, want 0.00465", got.String())
	}
}
