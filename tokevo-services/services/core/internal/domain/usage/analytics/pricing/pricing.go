// Package pricing is the canonical Go-side lookup for per-token model pricing.
// Prices come from one place: the provider_models.pricing catalog, read through
// DBSource. There is no hardcoded price table; a model the catalog does not
// price is estimated at tokenusage.FallbackPrice, and billing refuses to charge at it.
package pricing
