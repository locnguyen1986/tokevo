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

type ProviderModelLookup interface {
	FindByModelKey(ctx context.Context, modelPublicID string) ([]*domainmodel.ProviderModel, error)
}

type DBSource struct {
	service  ProviderModelLookup
	cacheTTL time.Duration

	mu    sync.RWMutex
	cache map[string]cachedRate

	catalogMu    sync.RWMutex
	catalogCache map[string]cachedCatalog

	overlay atomic.Pointer[RowOverlay]

	gen atomic.Uint64
}

type RowOverlay func(ctx context.Context, rows []*domainmodel.ProviderModel) ([]*domainmodel.ProviderModel, error)

func (d *DBSource) SetRowOverlay(fn RowOverlay) {
	if fn == nil {
		d.overlay.Store(nil)
	} else {
		d.overlay.Store(&fn)
	}
	d.Invalidate()
}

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
		return rate, found, basis
	}

	d.mu.Lock()
	if d.gen.Load() == gen {
		d.cache[model] = cachedRate{basis: basis, rate: rate, found: found, expiryAt: now.Add(d.cacheTTL)}
	}
	d.mu.Unlock()
	return rate, found, basis
}

func (d *DBSource) Invalidate() {
	d.gen.Add(1)
	d.mu.Lock()
	d.cache = make(map[string]cachedRate)
	d.mu.Unlock()
	d.catalogMu.Lock()
	d.catalogCache = make(map[string]cachedCatalog)
	d.catalogMu.Unlock()
}

func (d *DBSource) resolve(model string) (tokenusage.ModelPrice, bool, string, error) {
	if d.service == nil {
		return tokenusage.FallbackPrice, false, "fallback_estimate", nil
	}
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
	return tokenusage.FallbackPrice, false, "fallback_estimate", nil
}

var OnPricingUpdated func()

func SetCacheInvalidator(fn func()) { OnPricingUpdated = fn }
