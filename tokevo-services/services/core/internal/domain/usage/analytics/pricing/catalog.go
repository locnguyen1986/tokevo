package pricing

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type Catalog struct {
	Lines []domainmodel.PriceLine

	MaxCompletionTokens int64
	ContextLength       int64
}

func (c Catalog) Priced() bool { return len(c.Lines) > 0 }

type CatalogSource interface {
	LookupCatalog(model string) (Catalog, bool, error)
}

func (d *DBSource) LookupCatalog(model string) (Catalog, bool, error) {
	if d == nil || d.service == nil {
		return Catalog{}, false, nil
	}
	now := time.Now()

	d.catalogMu.RLock()
	entry, ok := d.catalogCache[model]
	d.catalogMu.RUnlock()
	if ok && entry.expiryAt.After(now) {
		return entry.catalog, entry.found, nil
	}

	gen := d.gen.Load()
	cat, found, err := d.resolveCatalog(model)
	if err != nil {
		return Catalog{}, false, err
	}

	d.catalogMu.Lock()
	if d.catalogCache == nil {
		d.catalogCache = map[string]cachedCatalog{}
	}
	if d.gen.Load() == gen {
		d.catalogCache[model] = cachedCatalog{catalog: cat, found: found, expiryAt: now.Add(d.cacheTTL)}
	}
	d.catalogMu.Unlock()
	return cat, found, nil
}

type cachedCatalog struct {
	catalog  Catalog
	found    bool
	expiryAt time.Time
}

func (d *DBSource) resolveCatalog(model string) (Catalog, bool, error) {
	rows, err := d.rows(context.Background(), model)
	if err != nil {
		log.Warn().Err(err).Str("model", model).
			Msg("pricing.DBSource: catalog lookup failed; admission will answer a retryable 503 " +
				"rather than telling the caller their request shape is unbillable")
		return Catalog{}, false, fmt.Errorf("pricing: read the catalog for %q: %w", model, err)
	}

	var out Catalog
	any := false
	for _, row := range rows {
		if row == nil || !row.Active {
			continue
		}
		any = true
		if row.TokenLimits != nil {
			if v := int64(row.TokenLimits.MaxCompletionTokens); v > out.MaxCompletionTokens {
				out.MaxCompletionTokens = v
			}
			if v := int64(row.TokenLimits.ContextLength); v > out.ContextLength {
				out.ContextLength = v
			}
		}
	}
	if !any {
		return Catalog{}, false, nil
	}
	out.Lines = domainmodel.ModelKeyRate(rows).Lines
	return out, true, nil
}

var _ CatalogSource = (*DBSource)(nil)
