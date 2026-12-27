package tokenusage

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

const (
	CacheCostsMore  = "costs_more"
	CacheHardlyUsed = "hardly_used"

	cacheHardlyUsedRate  = 0.2
	cacheHardlyUsedInput = 1_000_000
)

var cachePriceTolerance = decimal.RequireFromString("0.005")

// CacheGroup is the usage of requests with a cost that share a model, a client and a price version.
type CacheGroup struct {
	Model, Client, CostBasis                                          string
	Requests, Prompt, Completion, CacheRead, CacheWrite, CacheWrite1h int64
	CostUSD                                                           decimal.Decimal
}

// AnalyticsCache is what prompt caching saved after its own cost, at the
// prices the requests were recorded with.
type AnalyticsCache struct {
	Period Period `json:"period"`
	// Totals of every request with a cost in the window.
	CacheFigures
	// ByModel and ByClient are ordered by input tokens and hold at most 20 rows.
	ByModel  []CacheRow `json:"by_model"`
	ByClient []CacheRow `json:"by_client"`
}

type CacheFigures struct {
	Requests int64 `json:"requests"`
	// InputTokens is new input, cache reads and cache writes together.
	InputTokens      int64 `json:"input_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
	// HitRate is cache_read_tokens ÷ input_tokens. Null without input.
	HitRate  *float64        `json:"hit_rate" example:"0.82"`
	SpendUSD decimal.Decimal `json:"spend_usd" swaggertype:"string" example:"120.5"`
	// PricedSpendUSD is the part of spend_usd whose price is known. The savings cover only this part.
	PricedSpendUSD decimal.Decimal `json:"priced_spend_usd" swaggertype:"string" example:"118"`
	// SavedOnReadsUSD is what the cache reads would have cost more as new input.
	SavedOnReadsUSD decimal.Decimal `json:"saved_on_reads_usd" swaggertype:"string" example:"64"`
	// ExtraOnWritesUSD is what the cache writes cost more than new input. It is negative when writing is cheaper.
	ExtraOnWritesUSD decimal.Decimal `json:"extra_on_writes_usd" swaggertype:"string" example:"9"`
	// NetSavingsUSD is saved_on_reads_usd − extra_on_writes_usd. Negative when caching cost more than it saved.
	NetSavingsUSD decimal.Decimal `json:"net_savings_usd" swaggertype:"string" example:"55"`
}

type CacheRow struct {
	Key string `json:"key"`
	CacheFigures
	// Note is costs_more when caching cost more than it saved, hardly_used when a cheaper cached price exists and under 20% of at least a million input tokens used it, and empty otherwise.
	Note string `json:"note" example:"hardly_used"`

	cheaperReads bool
}

func (s *Service) GetAnalyticsCache(ctx context.Context, q AnalyticsQuery) (*AnalyticsCache, error) {
	groups, err := s.repo.GetCacheGroups(ctx, q)
	if err != nil {
		return nil, err
	}
	models := make([]string, 0, len(groups))
	for _, g := range groups {
		models = append(models, g.Model)
	}
	prices, err := s.knownPrices(ctx, q, models)
	if err != nil {
		return nil, err
	}
	out := cacheReport(groups, func(model string) []ModelPrice { return prices[model] })
	out.Period = Period{StartDate: q.StartDate, EndDate: q.EndDate}
	return &out, nil
}

func (s *Service) knownPrices(ctx context.Context, q AnalyticsQuery, models []string) (map[string][]ModelPrice, error) {
	models = slices.Compact(slices.Sorted(slices.Values(models)))
	history, err := s.repo.GetPriceHistory(ctx, q.Scope.OrganizationID, models)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]ModelPrice, len(models))
	for _, model := range models {
		out[model] = pricesOf(history[strings.ToLower(model)])
		if current, found := DefaultPriceLookup().Lookup(model); found {
			out[model] = append([]ModelPrice{current}, out[model]...)
		}
	}
	return out, nil
}

func pricesOf(history []domainmodel.Pricing) []ModelPrice {
	out := make([]ModelPrice, 0, len(history))
	for _, pricing := range history {
		if p, ok := PriceOf(pricing); ok {
			out = append(out, p)
		}
	}
	return out
}

func (g CacheGroup) at(p ModelPrice) decimal.Decimal {
	return p.Cost(Tokens{Prompt: int(g.Prompt), Completion: int(g.Completion), CacheRead: int(g.CacheRead), CacheCreation: int(g.CacheWrite), CacheCreation1h: int(g.CacheWrite1h)})
}

func (g CacheGroup) price(candidates []ModelPrice) (ModelPrice, bool) {
	return g.priceWithin(candidates, g.CostUSD.Mul(cachePriceTolerance))
}

func (g CacheGroup) priceWithin(candidates []ModelPrice, least decimal.Decimal) (ModelPrice, bool) {
	if g.CostBasis == "fallback_estimate" {
		return ModelPrice{}, false
	}
	var best ModelPrice
	found := false
	for _, p := range candidates {
		if off := g.at(p).Sub(g.CostUSD).Abs(); off.LessThan(least) || (!found && off.Equal(least)) {
			best, least, found = p, off, true
		}
	}
	return best, found
}

func (f *CacheFigures) add(g CacheGroup, p ModelPrice, priced bool) {
	f.Requests += g.Requests
	f.InputTokens += g.Prompt + g.CacheRead + g.CacheWrite
	f.CacheReadTokens += g.CacheRead
	f.CacheWriteTokens += g.CacheWrite
	f.SpendUSD = f.SpendUSD.Add(g.CostUSD)
	if !priced {
		return
	}
	f.PricedSpendUSD = f.PricedSpendUSD.Add(g.CostUSD)
	written := CacheGroup{CacheWrite: g.CacheWrite, CacheWrite1h: g.CacheWrite1h}.at(p)
	f.SavedOnReadsUSD = f.SavedOnReadsUSD.Add(p.PromptPrice.Sub(p.CacheReadPrice).Mul(decimal.NewFromInt(g.CacheRead)))
	f.ExtraOnWritesUSD = f.ExtraOnWritesUSD.Add(written.Sub(p.PromptPrice.Mul(decimal.NewFromInt(g.CacheWrite))))
	f.NetSavingsUSD = f.SavedOnReadsUSD.Sub(f.ExtraOnWritesUSD)
}

func (f *CacheFigures) finish() {
	if f.InputTokens > 0 {
		rate, _ := decimal.NewFromInt(f.CacheReadTokens).Div(decimal.NewFromInt(f.InputTokens)).Round(6).Float64()
		f.HitRate = &rate
	}
}

func cacheReport(groups []CacheGroup, pricesFor func(string) []ModelPrice) AnalyticsCache {
	var out AnalyticsCache
	models, clients := map[string]*CacheRow{}, map[string]*CacheRow{}
	candidates := map[string][]ModelPrice{}
	for _, g := range groups {
		prices, ok := candidates[g.Model]
		if !ok {
			prices = pricesFor(g.Model)
			candidates[g.Model] = prices
		}
		p, priced := g.price(prices)
		out.add(g, p, priced)
		for _, row := range []*CacheRow{cacheRow(models, g.Model), cacheRow(clients, g.Client)} {
			row.add(g, p, priced)
			row.cheaperReads = row.cheaperReads || (priced && p.CacheReadPrice.LessThan(p.PromptPrice))
		}
	}
	out.finish()
	out.ByModel, out.ByClient = cacheRows(models), cacheRows(clients)
	return out
}

func cacheRow(rows map[string]*CacheRow, key string) *CacheRow {
	if rows[key] == nil {
		rows[key] = &CacheRow{Key: key}
	}
	return rows[key]
}

func cacheRows(rows map[string]*CacheRow) []CacheRow {
	out := make([]CacheRow, 0, len(rows))
	for _, row := range rows {
		row.finish()
		switch {
		case row.NetSavingsUSD.IsNegative():
			row.Note = CacheCostsMore
		case row.cheaperReads && row.InputTokens >= cacheHardlyUsedInput && *row.HitRate < cacheHardlyUsedRate:
			row.Note = CacheHardlyUsed
		}
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].InputTokens != out[j].InputTokens {
			return out[i].InputTokens > out[j].InputTokens
		}
		return strings.Compare(out[i].Key, out[j].Key) < 0
	})
	return out[:min(len(out), 20)]
}
