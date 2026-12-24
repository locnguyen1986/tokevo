package tokenusage

import (
	"testing"

	"github.com/shopspring/decimal"
)

func perM(dollars float64) decimal.Decimal {
	return decimal.NewFromFloat(dollars).Div(decimal.NewFromInt(1_000_000))
}

func fixturePrices() *stubLookup {
	return &stubLookup{rates: map[string]ModelPrice{
		"flat-model": {PromptPrice: perM(5), CompletionPrice: perM(15)},
		"cached-model": {
			PromptPrice:        perM(15),
			CompletionPrice:    perM(75),
			CacheCreationPrice: perM(18.75),
			CacheReadPrice:     perM(1.5),
		},
	}}
}

func TestEstimateCost_KnownModel(t *testing.T) {
	tests := []struct {
		name             string
		model            string
		promptTokens     int
		completionTokens int
		want             decimal.Decimal
	}{
		{
			name:             "flat model 1k prompt 500 completion",
			model:            "flat-model",
			promptTokens:     1000,
			completionTokens: 500,
			want:             decimal.NewFromFloat(0.0125),
		},
		{
			name:             "cached model per 1M tokens",
			model:            "cached-model",
			promptTokens:     1_000_000,
			completionTokens: 1_000_000,
			want:             decimal.NewFromInt(90),
		},
		{
			name:             "zero tokens returns zero",
			model:            "flat-model",
			promptTokens:     0,
			completionTokens: 0,
			want:             decimal.Zero,
		},
	}

	prices := fixturePrices()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := EstimateCost(prices, []string{tt.model}, Tokens{Prompt: tt.promptTokens, Completion: tt.completionTokens})
			if !got.Equal(tt.want) {
				t.Errorf("EstimateCost(%s, %d, %d) = %s; want %s",
					tt.model, tt.promptTokens, tt.completionTokens, got, tt.want)
			}
		})
	}
}

func TestEstimateCost_UnknownModelFallback(t *testing.T) {
	prices := fixturePrices()
	got := EstimateCost(prices, []string{"not-a-real-model-id"}, Tokens{Prompt: 1_000_000, Completion: 1_000_000})
	want := decimal.NewFromInt(9)
	if !got.Equal(want) {
		t.Errorf("EstimateCost(unknown) = %s; want %s (fallback $3/$6 per 1M)", got, want)
	}
}

func TestDefaultLookup_PricesNothingBeforeBootstrap(t *testing.T) {
	SetDefaultPriceLookup(nil)
	for _, model := range []string{"gpt-4o", "claude-opus-4-6", "claude-sonnet-4-6", "tokevo-1-preview"} {
		if _, ok := DefaultPriceLookup().Lookup(model); ok {
			t.Errorf("default lookup priced %q; only the DB catalog may price a model", model)
		}
		if got, want := EstimateCost(DefaultPriceLookup(), []string{model}, Tokens{Prompt: 1_000_000, Completion: 1_000_000}), decimal.NewFromInt(9); !got.Equal(want) {
			t.Errorf("EstimateCost(%s) = %s; want the fallback %s", model, got, want)
		}
	}
}

func TestEstimateCost_CacheTokens(t *testing.T) {
	prices := fixturePrices()

	got := EstimateCost(prices, []string{"cached-model"}, Tokens{Prompt: 1_000_000, Completion: 1_000_000, CacheCreation: 1_000_000, CacheRead: 10_000_000})
	want := decimal.NewFromFloat(123.75)
	if !got.Equal(want) {
		t.Errorf("cached-model cache cost = %s; want %s", got, want)
	}
}

func TestEstimateCost_CacheTokens_NoCachePricing(t *testing.T) {
	prices := fixturePrices()
	got := EstimateCost(prices, []string{"flat-model"}, Tokens{Prompt: 1_000_000, Completion: 1_000_000, CacheCreation: 1_000_000, CacheRead: 1_000_000})
	want := decimal.NewFromInt(20)
	if !got.Equal(want) {
		t.Errorf("flat-model cost with cache tokens = %s; want %s (no cache rate ⇒ ignored)", got, want)
	}
}

func TestCacheSavings(t *testing.T) {
	prices := fixturePrices()
	tests := []struct {
		name            string
		model           string
		cacheReadTokens int
		want            decimal.Decimal
	}{
		{
			name:            "cache-priced model saves (prompt − cacheRead) per token",
			model:           "cached-model",
			cacheReadTokens: 1_000_000,
			want:            decimal.NewFromFloat(13.5),
		},
		{
			name:            "flat-priced model has no cache rate ⇒ no savings",
			model:           "flat-model",
			cacheReadTokens: 1_000_000,
			want:            decimal.Zero,
		},
		{
			name:            "unknown model ⇒ no savings",
			model:           "not-a-real-model",
			cacheReadTokens: 1_000_000,
			want:            decimal.Zero,
		},
		{
			name:            "zero cache reads ⇒ no savings",
			model:           "cached-model",
			cacheReadTokens: 0,
			want:            decimal.Zero,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CacheSavings(prices, tt.model, tt.cacheReadTokens)
			if !got.Equal(tt.want) {
				t.Errorf("CacheSavings(%s, %d) = %s; want %s", tt.model, tt.cacheReadTokens, got, tt.want)
			}
		})
	}
}

func TestSetDefaultPriceLookup_RoundTrip(t *testing.T) {
	t.Cleanup(func() { SetDefaultPriceLookup(nil) })

	stub := &stubLookup{rates: map[string]ModelPrice{
		"test-model": {
			PromptPrice:     decimal.NewFromFloat(0.0001),
			CompletionPrice: decimal.NewFromFloat(0.0002),
		},
	}}
	SetDefaultPriceLookup(stub)

	got := EstimateCost(DefaultPriceLookup(), []string{"test-model"}, Tokens{Prompt: 1_000_000, Completion: 1_000_000})
	want := decimal.NewFromInt(300)
	if !got.Equal(want) {
		t.Errorf("stub-priced cost = %s; want %s", got, want)
	}
}

type stubLookup struct{ rates map[string]ModelPrice }

func (s *stubLookup) Lookup(model string) (ModelPrice, bool) {
	r, ok := s.rates[model]
	return r, ok
}

func TestParseGranularity(t *testing.T) {
	tests := []struct {
		in   string
		want Granularity
	}{
		{"minutes", GranularityMinutes},
		{"hours", GranularityHours},
		{"days", GranularityDays},
		{"", GranularityDays},
		{"invalid", GranularityDays},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			if got := ParseGranularity(tt.in); got != tt.want {
				t.Errorf("ParseGranularity(%q) = %s; want %s", tt.in, got, tt.want)
			}
		})
	}
}
