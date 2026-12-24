package pricing

import (
	"testing"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/usage/tokenusage"
)

// TestLookupUnknownUsesFallback: with no catalog there is no other price to
// find, so an unknown model costs the fallback rate.
func TestLookupUnknownUsesFallback(t *testing.T) {
	got := tokenusage.EstimateCost(NewDBSource(nil, 0), []string{"phantom-model"}, tokenusage.Tokens{Prompt: 1_000_000})
	if want := decimal.NewFromInt(3); !got.Equal(want) {
		t.Errorf("fallback cost = %s; want %s", got, want)
	}
}
