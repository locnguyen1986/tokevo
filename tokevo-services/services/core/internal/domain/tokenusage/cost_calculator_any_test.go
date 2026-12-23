package tokenusage

import (
	"testing"

	"github.com/shopspring/decimal"
)

type mapLookup map[string]ModelPrice

func (m mapLookup) Lookup(model string) (ModelPrice, bool) {
	p, ok := m[model]
	return p, ok
}

func TestEstimateCostPrefersFirstKnownCandidate(t *testing.T) {
	prices := mapLookup{
		"upstream-id": {PromptPrice: decimal.NewFromFloat(0.00001), CompletionPrice: decimal.NewFromFloat(0.00002)},
	}

	// Public id unknown, upstream id known → priced by the upstream id.
	got := EstimateCost(prices, []string{"vendor/public-id", "upstream-id"}, Tokens{Prompt: 1000, Completion: 1000})
	want := decimal.NewFromFloat(0.03)
	if !got.Equal(want) {
		t.Fatalf("expected %s, got %s", want, got)
	}
}

func TestEstimateCostPublicIDWinsWhenBothKnown(t *testing.T) {
	prices := mapLookup{
		"vendor/public-id": {PromptPrice: decimal.NewFromFloat(0.00003), CompletionPrice: decimal.NewFromFloat(0.00006)},
		"upstream-id":      {PromptPrice: decimal.NewFromFloat(0.00001), CompletionPrice: decimal.NewFromFloat(0.00002)},
	}
	got := EstimateCost(prices, []string{"vendor/public-id", "upstream-id"}, Tokens{Prompt: 1000, Completion: 0})
	want := decimal.NewFromFloat(0.03)
	if !got.Equal(want) {
		t.Fatalf("expected the public id's rate %s, got %s", want, got)
	}
}

func TestEstimateCostFallsBackWhenNoCandidateMatches(t *testing.T) {
	prices := mapLookup{}
	got := EstimateCost(prices, []string{"", "unknown-model"}, Tokens{Prompt: 1_000_000, Completion: 1_000_000})
	// FallbackPrice is $3/$6 per 1M.
	want := decimal.NewFromInt(9)
	if !got.Equal(want) {
		t.Fatalf("expected fallback %s, got %s", want, got)
	}
}
