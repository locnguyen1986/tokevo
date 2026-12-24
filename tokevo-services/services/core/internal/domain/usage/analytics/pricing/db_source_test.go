package pricing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/usage/tokenusage"
)

type stubLookup struct {
	rows  map[string][]*domainmodel.ProviderModel
	calls int
}

func (s *stubLookup) FindByModelKey(_ context.Context, modelPublicID string) ([]*domainmodel.ProviderModel, error) {
	s.calls++
	return s.rows[modelPublicID], nil
}

func activeRow(modelID string, lines ...domainmodel.PriceLine) *domainmodel.ProviderModel {
	return &domainmodel.ProviderModel{
		ModelPublicID: modelID,
		Active:        true,
		Pricing:       domainmodel.Pricing{Lines: lines},
	}
}

func line(unit domainmodel.PriceUnit, microUSDPer1K int64) domainmodel.PriceLine {
	return domainmodel.PriceLine{
		Unit:     unit,
		Amount:   domainmodel.MicroUSD(microUSDPer1K),
		Currency: "USD",
	}
}

func TestDBSource_LookupRoundTrip(t *testing.T) {
	stub := &stubLookup{
		rows: map[string][]*domainmodel.ProviderModel{
			"claude-opus-4-6": {activeRow("claude-opus-4-6",
				line(domainmodel.Per1KPromptTokens, 15000),
				line(domainmodel.Per1KCompletionTokens, 75000),
				line(domainmodel.Per1KCacheCreationTokens, 18750),
				line(domainmodel.Per1KCacheReadTokens, 1500),
			)},
		},
	}
	src := NewDBSource(stub, time.Minute)

	got, ok := src.Lookup("claude-opus-4-6")
	if !ok {
		t.Fatal("expected ok=true for DB-seeded model")
	}
	wantPrompt := decimal.NewFromFloat(0.000015)
	if !got.PromptPrice.Equal(wantPrompt) {
		t.Errorf("PromptPrice = %s; want %s", got.PromptPrice, wantPrompt)
	}
	wantCacheRead := decimal.NewFromFloat(0.0000015)
	if !got.CacheReadPrice.Equal(wantCacheRead) {
		t.Errorf("CacheReadPrice = %s; want %s", got.CacheReadPrice, wantCacheRead)
	}
}

func TestDBSource_MissIsUnpriced(t *testing.T) {
	stub := &stubLookup{rows: map[string][]*domainmodel.ProviderModel{}}
	src := NewDBSource(stub, time.Minute)

	got, ok, basis := src.LookupWithBasis("gpt-4o")
	if ok {
		t.Fatal("a model with no catalog row must be unpriced")
	}
	if basis != "fallback_estimate" || !got.PromptPrice.Equal(tokenusage.FallbackPrice.PromptPrice) {
		t.Errorf("miss = %+v (%s); want tokenusage.FallbackPrice with basis fallback_estimate", got, basis)
	}
}

func TestDBSource_NilServicePricesNothing(t *testing.T) {
	if _, ok := NewDBSource(nil, time.Minute).Lookup("gpt-4o"); ok {
		t.Fatal("a DBSource with no service must price nothing")
	}
}

type failingLookup struct{ calls int }

func (f *failingLookup) FindByModelKey(context.Context, string) ([]*domainmodel.ProviderModel, error) {
	f.calls++
	return nil, errors.New("connection refused")
}

func TestDBSource_ReadFailureIsNotCached(t *testing.T) {
	stub := &failingLookup{}
	src := NewDBSource(stub, time.Minute)

	for i := 0; i < 3; i++ {
		if _, ok := src.Lookup("claude-haiku-4-5"); ok {
			t.Fatal("a failed read must not price the model")
		}
	}
	if stub.calls != 3 {
		t.Errorf("expected every lookup to retry the read, got %d calls", stub.calls)
	}
}

func TestDBSource_CachesLookups(t *testing.T) {
	stub := &stubLookup{
		rows: map[string][]*domainmodel.ProviderModel{
			"claude-haiku-4-5": {activeRow("claude-haiku-4-5",
				line(domainmodel.Per1KPromptTokens, 1000),
				line(domainmodel.Per1KCompletionTokens, 5000),
			)},
		},
	}
	src := NewDBSource(stub, time.Minute)

	for i := 0; i < 10; i++ {
		_, _ = src.Lookup("claude-haiku-4-5")
	}
	if stub.calls != 1 {
		t.Errorf("expected 1 DB call across 10 lookups (cache hit), got %d", stub.calls)
	}

	src.Invalidate()
	_, _ = src.Lookup("claude-haiku-4-5")
	if stub.calls != 2 {
		t.Errorf("expected DB re-fetch after Invalidate, got total calls=%d", stub.calls)
	}
}

func TestDBSource_CachedInputWithoutALineCarriesThePromptRate(t *testing.T) {
	src := NewDBSource(&stubLookup{rows: map[string][]*domainmodel.ProviderModel{
		"plain": {activeRow("plain",
			line(domainmodel.Per1KPromptTokens, 3000), line(domainmodel.Per1KCompletionTokens, 15000))},
		"free-cache": {activeRow("free-cache",
			line(domainmodel.Per1KPromptTokens, 3000), line(domainmodel.Per1KCompletionTokens, 15000),
			line(domainmodel.Per1KCacheReadTokens, 0), line(domainmodel.Per1KCacheCreationTokens, 0))},
	}}, time.Minute)

	got, ok := src.Lookup("plain")
	if !ok || !got.CacheReadPrice.Equal(got.PromptPrice) || !got.CacheCreationPrice.Equal(got.PromptPrice) {
		t.Errorf("cache rates = %s read, %s write; want the prompt rate %s", got.CacheReadPrice, got.CacheCreationPrice, got.PromptPrice)
	}
	got, ok = src.Lookup("free-cache")
	if !ok || !got.CacheReadPrice.IsZero() || !got.CacheCreationPrice.IsZero() {
		t.Errorf("cache rates = %s read, %s write; want the zero the price sets", got.CacheReadPrice, got.CacheCreationPrice)
	}
}

func TestDBSource_InactiveRowsAreSkipped(t *testing.T) {
	inactive := &domainmodel.ProviderModel{
		ModelPublicID: "x",
		Active:        false,
		Pricing: domainmodel.Pricing{Lines: []domainmodel.PriceLine{
			line(domainmodel.Per1KPromptTokens, 999999),
		}},
	}
	stub := &stubLookup{rows: map[string][]*domainmodel.ProviderModel{"x": {inactive}}}
	src := NewDBSource(stub, time.Minute)

	got, _ := src.Lookup("x")
	if !got.PromptPrice.Equal(tokenusage.FallbackPrice.PromptPrice) {
		t.Errorf("expected fallback rate, got %s", got.PromptPrice)
	}
}

func TestSetCacheInvalidatorReplacesTheCallback(t *testing.T) {
	t.Cleanup(func() { SetCacheInvalidator(nil) })
	var first, second int
	SetCacheInvalidator(func() { first++ })
	OnPricingUpdated()
	SetCacheInvalidator(func() { second++ })
	OnPricingUpdated()
	if first != 1 || second != 1 {
		t.Fatalf("callbacks ran %d and %d times; want 1 and 1", first, second)
	}
}

func TestOnPricingUpdatedNilWithNothingRegistered(t *testing.T) {
	t.Cleanup(func() { SetCacheInvalidator(nil) })
	SetCacheInvalidator(nil)
	if OnPricingUpdated != nil {
		t.Fatal("OnPricingUpdated is set with nothing registered")
	}
}
