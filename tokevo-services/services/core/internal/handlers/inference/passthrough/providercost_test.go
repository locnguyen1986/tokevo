package passthrough

import (
	"testing"

	"tokevo/core/internal/domain/billing/billingceiling"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/inference"
)

func lines(ls ...domainmodel.PriceLine) *domainmodel.Pricing {
	return &domainmodel.Pricing{Lines: ls}
}

func TestProviderCostUSD_ExactFromMicroPerThousand(t *testing.T) {
	p := lines(
		domainmodel.PriceLine{Unit: domainmodel.Per1KPromptTokens, Amount: 2000, Currency: "USD"},
		domainmodel.PriceLine{Unit: domainmodel.Per1KCompletionTokens, Amount: 12000, Currency: "USD"},
		domainmodel.PriceLine{Unit: domainmodel.Per1KCacheReadTokens, Amount: 200, Currency: "USD"},
	)
	got, ok := RateUsage(billingceiling.DialectPassthrough, p, &inference.PassthroughUsage{PromptTokens: 87, CompletionTokens: 28, CacheReadTokens: 1000})
	if !ok {
		t.Fatal("priced model must report ok")
	}
	if got.String() != "0.00071" {
		t.Errorf("cost = %s, want 0.00071", got.String())
	}
}

func TestProviderCostUSD_UnpricedIsNotZero(t *testing.T) {
	if _, ok := RateUsage(billingceiling.DialectPassthrough, nil, &inference.PassthroughUsage{PromptTokens: 5}); ok {
		t.Error("nil pricing must not read as priced")
	}
	if _, ok := RateUsage(billingceiling.DialectPassthrough, lines(), &inference.PassthroughUsage{PromptTokens: 5}); ok {
		t.Error("no lines must not read as priced")
	}
	img := lines(domainmodel.PriceLine{Unit: domainmodel.PerImage, Amount: 40000})
	if _, ok := RateUsage(billingceiling.DialectPassthrough, img, &inference.PassthroughUsage{PromptTokens: 5}); ok {
		t.Error("an image-only price list prices no text request")
	}
	got, ok := RateUsage(billingceiling.DialectPassthrough, lines(domainmodel.PriceLine{Unit: domainmodel.Per1KPromptTokens, Amount: 2000}), &inference.PassthroughUsage{})
	if !ok || !got.IsZero() {
		t.Errorf("zero-token priced request: ok=%v cost=%s, want ok and 0", ok, got)
	}
}

func TestProviderCostUSD_ZeroLinesArePricedAtZero(t *testing.T) {
	usage := &inference.PassthroughUsage{PromptTokens: 1000, CompletionTokens: 10}
	for name, lines := range map[string][]domainmodel.PriceLine{
		"per request": {{Unit: domainmodel.PerRequest, Amount: 0}},
		"per 1K":      {{Unit: domainmodel.Per1KPromptTokens, Amount: 0}, {Unit: domainmodel.Per1KCompletionTokens, Amount: 0}},
	} {
		got, ok := RateUsage(billingceiling.DialectPassthrough, &domainmodel.Pricing{Lines: lines}, usage)
		if !ok || !got.IsZero() {
			t.Errorf("%s: got (%s, %v), want (0, true)", name, got, ok)
		}
	}
}

func TestProviderCostUSD_PerRequestLineAdds(t *testing.T) {
	p := lines(
		domainmodel.PriceLine{Unit: domainmodel.Per1KPromptTokens, Amount: 1000},
		domainmodel.PriceLine{Unit: domainmodel.PerRequest, Amount: 15000},
	)
	got, _ := RateUsage(billingceiling.DialectPassthrough, p, &inference.PassthroughUsage{PromptTokens: 1000})
	if got.String() != "0.016" {
		t.Errorf("cost = %s, want 0.016", got.String())
	}
}

func TestProviderPricingOf_NilForUnpricedModel(t *testing.T) {
	if providerPricingOf(nil) != nil {
		t.Error("nil model")
	}
	if providerPricingOf(&domainmodel.ProviderModel{}) != nil {
		t.Error("model without lines")
	}
	pm := &domainmodel.ProviderModel{Pricing: domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 1}}}}
	if p := providerPricingOf(pm); p == nil || len(p.Lines) != 1 {
		t.Error("model with lines must yield its pricing")
	}
}

func TestProviderCostUSD_PartialUsagePricingIsUnknown(t *testing.T) {
	p := lines(domainmodel.PriceLine{Unit: domainmodel.Per1KPromptTokens, Amount: 2000, Currency: "USD"})
	for name, usage := range map[string]*inference.PassthroughUsage{
		"completion": {PromptTokens: 100, CompletionTokens: 10},
		"cache read": {PromptTokens: 100, CacheReadTokens: 10},
	} {
		t.Run(name, func(t *testing.T) {
			if _, ok := RateUsage(billingceiling.DialectPassthrough, p, usage); ok {
				t.Fatal("a partially priced request must report unknown supplier cost")
			}
		})
	}
}
