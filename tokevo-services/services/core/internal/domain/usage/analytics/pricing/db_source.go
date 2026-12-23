package pricing

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/usage/tokenusage"
)

// ProviderModelLookup is the narrow read surface DBSource needs from
// model.ProviderModelService. Defined here so the analytics/pricing package
// doesn't take a dependency on the full service surface.
type ProviderModelLookup interface {
	FindByModelKey(ctx context.Context, modelPublicID string) ([]*domainmodel.ProviderModel, error)
}

// DBSource resolves model pricing by reading provider_model.Pricing JSONB.
// It is the only price source: there is no hardcoded table behind it. A model
// with no active priced row is unpriced, and Lookup answers (tokenusage.FallbackPrice,
// false) with basis fallback_estimate.
//
// Lookups are cached in-process for cacheTTL to keep the hot RecordUsage path
// off the DB. Admin edits go through the existing PATCH endpoint; the cache
// is per-process and self-expires within cacheTTL — acceptable for an
// observability surface that doesn't need read-after-write consistency.
type DBSource struct {
	service  ProviderModelLookup
	cacheTTL time.Duration

	mu    sync.RWMutex
	cache map[string]cachedRate

	// The full-catalog cache is separate from the Rate cache, and separate is
	// right: the two are read by different callers on different paths (analytics
	// costing versus admission ceilings), so one entry evicting the other would
	// make each path's miss rate depend on the other's traffic.
	catalogMu    sync.RWMutex
	catalogCache map[string]cachedCatalog

	// overlay, when set, reprices the rows a lookup read before they are
	// judged (SetRowOverlay).
	overlay atomic.Pointer[RowOverlay]

	// gen counts invalidations. A lookup reads it before its database read
	// and stores its result only if no invalidation came in between, so a
	// lookup that read the old price cannot refill a cache an invalidation
	// has just cleared. Invalidate bumps it before clearing,
	// and each fill checks it under the lock of the cache it fills.
	gen atomic.Uint64
}

// RowOverlay returns copies of rows priced from another source. With
// PRICE_SOURCE=offerings it gives each row its offering sell price
// (pricesource.Overlay), so the admission catalog and the analytics
// estimate stop reading provider_models.pricing.
type RowOverlay func(ctx context.Context, rows []*domainmodel.ProviderModel) ([]*domainmodel.ProviderModel, error)

// SetRowOverlay installs the overlay every later lookup applies (nil
// removes it) and drops both caches, which hold figures of the old source.
func (d *DBSource) SetRowOverlay(fn RowOverlay) {
	if fn == nil {
		d.overlay.Store(nil)
	} else {
		d.overlay.Store(&fn)
	}
	d.Invalidate()
}

// rows reads every row serving a model key, repriced by the overlay when
// one is set.
func (d *DBSource) rows(ctx context.Context, model string) ([]*domainmodel.ProviderModel, error) {
	rows, err := d.service.FindByModelKey(ctx, model)
	if err != nil {
		return nil, err
	}
	if fn := d.overlay.Load(); fn != nil {
		return (*fn)(ctx, rows)
	}
	return rows, nil
}

type cachedRate struct {
	basis    string
	rate     tokenusage.ModelPrice
	found    bool
	expiryAt time.Time
}

// NewDBSource constructs a DBSource reading `service`. A nil service prices
// nothing. Pass cacheTTL=0 to use a 5-minute default; a non-zero positive value
// is honored verbatim. Tests pass tiny values to exercise expiry.
func NewDBSource(service ProviderModelLookup, cacheTTL time.Duration) *DBSource {
	if cacheTTL <= 0 {
		cacheTTL = 5 * time.Minute
	}
	return &DBSource{
		service:      service,
		cacheTTL:     cacheTTL,
		cache:        make(map[string]cachedRate),
		catalogCache: make(map[string]cachedCatalog),
	}
}

// Lookup implements tokenusage.PriceLookup.
func (d *DBSource) Lookup(model string) (tokenusage.ModelPrice, bool) {
	rate, ok, _ := d.LookupWithBasis(model)
	return rate, ok
}
func (d *DBSource) LookupWithBasis(model string) (tokenusage.ModelPrice, bool, string) {
	now := time.Now()

	d.mu.RLock()
	entry, ok := d.cache[model]
	d.mu.RUnlock()
	if ok && entry.expiryAt.After(now) {
		return entry.rate, entry.found, entry.basis
	}

	gen := d.gen.Load()
	rate, found, basis, err := d.resolve(model)
	if err != nil {
		// A READ FAILURE IS NOT CACHED, as in LookupCatalog. Caching it would
		// estimate every model at the fallback rate for the whole TTL after a
		// momentary database blip.
		return rate, found, basis
	}

	d.mu.Lock()
	if d.gen.Load() == gen {
		d.cache[model] = cachedRate{basis: basis, rate: rate, found: found, expiryAt: now.Add(d.cacheTTL)}
	}
	d.mu.Unlock()
	return rate, found, basis
}

// Invalidate clears the in-process cache. Called by admin handlers after a
// pricing edit lands so the new rate takes effect immediately for the
// current process (other replicas pick it up at their next TTL flush).
func (d *DBSource) Invalidate() {
	d.gen.Add(1)
	d.mu.Lock()
	d.cache = make(map[string]cachedRate)
	d.mu.Unlock()
	// The catalog cache is dropped by the SAME call, because it is the one that
	// feeds admission ceilings: an admin price edit that took effect for the
	// dashboard but not for the ceiling would leave core authorizing at a rate it
	// no longer charges, and the difference would be platform loss on every request
	// until the TTL expired.
	d.catalogMu.Lock()
	d.catalogCache = make(map[string]cachedCatalog)
	d.catalogMu.Unlock()
}

func (d *DBSource) resolve(model string) (tokenusage.ModelPrice, bool, string, error) {
	if d.service == nil {
		// No lookup wired: a build with no catalog prices nothing.
		return tokenusage.FallbackPrice, false, "fallback_estimate", nil
	}
	// Background context — we're inside a sync hot path. A short read shouldn't
	// need a deadline distinct from the parent request's. If this becomes
	// observably slow we'll plumb the request context down.
	rows, err := d.rows(context.Background(), model)
	if err != nil {
		log.Warn().Err(err).Str("model", model).
			Msg("pricing.DBSource: lookup failed, estimating at the fallback rate")
		return tokenusage.FallbackPrice, false, "fallback_estimate", err
	}

	for _, row := range rows {
		if row == nil || !row.Active {
			continue
		}
		rate, ok := tokenusage.PriceOf(row.Pricing)
		if ok {
			return rate, true, "catalog_estimate", nil
		}
	}
	// No active row, or every row had empty pricing.
	return tokenusage.FallbackPrice, false, "fallback_estimate", nil
}

// OnPricingUpdated is a package-level callback invoked by admin handlers
// (e.g. ProviderModelHandler.UpdateProviderModel) after a pricing write lands.
// It clears the in-process DBSource cache so the next lookup sees the new rate
// immediately instead of waiting for the 5-minute TTL to expire.
// SetCacheInvalidator registers it; it stays nil while none is registered.
var OnPricingUpdated func()

// SetCacheInvalidator replaces the registered callback with fn (none when fn
// is nil). The argument should be a closure that calls DBSource.Invalidate on
// the live instance, so the current process picks up admin-edited rates
// without waiting for the cache TTL to expire.
func SetCacheInvalidator(fn func()) { OnPricingUpdated = fn }
