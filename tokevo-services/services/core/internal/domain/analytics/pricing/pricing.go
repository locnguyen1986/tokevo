// Package pricing is the canonical Go-side lookup for per-token model pricing.
// Prices come from one place: the provider_models.pricing catalog, read through
// DBSource. There is no hardcoded price table; a model the catalog does not
// price is estimated at FallbackRate, and billing refuses to charge at it.
package pricing

import (
	"github.com/shopspring/decimal"
)

// Rate is the per-token price pair for one model, including Anthropic-style
// prompt-cache rates. A price without a cache line carries the prompt rate in
// CacheCreationPrice / CacheReadPrice; zero means the price sets that line to zero.
type Rate struct {
	PromptPrice        decimal.Decimal
	CompletionPrice    decimal.Decimal
	CacheCreationPrice decimal.Decimal
	CacheReadPrice     decimal.Decimal
	// CacheCreation1hPrice is the one-hour cache-write rate, nil when the model
	// has no per_1k_cache_creation_1h_tokens line (1h writes then cost
	// CacheCreationPrice). See tokenusage.ModelPrice.
	CacheCreation1hPrice *decimal.Decimal
}

// Source resolves a model identifier to its price pair.
type Source interface {
	Lookup(model string) (Rate, bool)
}

// FallbackRate is the conservative $3/$6 per 1M tokens used when a model is
// not in the catalog. Surfacing it lets callers log/alert when it kicks in.
var FallbackRate = Rate{
	PromptPrice:        decimal.NewFromFloat(0.000003),
	CompletionPrice:    decimal.NewFromFloat(0.000006),
	CacheCreationPrice: decimal.NewFromFloat(0.000003),
	CacheReadPrice:     decimal.NewFromFloat(0.000003),
}
