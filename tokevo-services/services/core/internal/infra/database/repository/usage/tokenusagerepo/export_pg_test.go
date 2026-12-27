package tokenusagerepo

import (
	"context"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/usage/focus"
	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestFocusExportSplitsCostsAtTheRecordedPricePostgres(t *testing.T) {
	db := analyticsTestDB(t)
	require.NoError(t, db.Exec(`INSERT INTO organizations(id, public_id, name, slug) VALUES (1,'org_one','One','one')`).Error)
	for version, input := range map[string]int{"v1": 3000, "v2": 6000} {
		require.NoError(t, db.Exec(`INSERT INTO org_model_prices(organization_id, model_public_id, source, lines, version, superseded_at) VALUES (1, 'acme/sonnet', 'custom',
			jsonb_build_object('lines', jsonb_build_array(
				jsonb_build_object('unit','per_1k_prompt_tokens','amount_micro_usd',?::int,'currency','USD'),
				jsonb_build_object('unit','per_1k_completion_tokens','amount_micro_usd',15000,'currency','USD'),
				jsonb_build_object('unit','per_1k_cache_read_tokens','amount_micro_usd',300,'currency','USD'))), ?, now())`, input, version).Error)
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	add := func(id, version, cost string, hours, read int, tags ...string) {
		org := int64(1)
		row := &tokenusage.TokenUsage{UserID: "7", OrganizationID: &org, Model: "acme/sonnet", Provider: "acme", Source: "proxy", RequestID: &id, CostBasis: "byok_internal",
			PricingVersion: &version, EstimatedCostUSD: decimal.RequireFromString(cost), PromptTokens: 10_000, CompletionTokens: 1_000, CacheReadTokens: read, CreatedAt: start.Add(time.Duration(hours) * time.Hour)}
		if len(tags) > 0 {
			row.Tags = pq.StringArray(tags)
		}
		require.NoError(t, db.Create(row).Error)
	}
	add("a", "v1", "0.048", 1, 10_000)
	add("b", "v1", "0.048", 2, 10_000)
	add("price-changed", "v2", "0.075", 3, 0)
	add("tagged", "v1", "0.045", 4, 0, "checkout")
	add("unknown", "v9", "0.5", 5, 0)
	add("next-day", "v1", "0.045", 25, 0)

	org := uint(1)
	repository := &TokenUsageGormRepository{db: db}
	q := tokenusage.AnalyticsQuery{Scope: tokenusage.AnalyticsScope{OrganizationID: &org}, StartDate: start, EndDate: start.AddDate(0, 0, 2)}
	rows, err := tokenusage.NewService(repository).GetDailyExportRows(context.Background(), q)
	require.NoError(t, err)
	inputs, total, priced := []focus.Input{}, decimal.Zero, 0
	for _, r := range rows {
		total = total.Add(r.EstimatedCostUSD)
		if r.Price != nil {
			priced++
		}
		inputs = append(inputs, focus.Input{Day: r.Day, OrganizationPublicID: "org_one", OrganizationName: "One", Model: r.Model, Provider: r.Provider, Labels: r.Tags,
			Tokens: tokenusage.Tokens{Prompt: int(r.PromptTokens), Completion: int(r.CompletionTokens), CacheRead: int(r.CacheReadTokens)}, RequestCount: r.RequestCount, Cost: r.EstimatedCostUSD, Price: r.Price})
	}
	require.Len(t, rows, 5, "a day is split by price and by tags")
	require.Equal(t, 4, priced)
	require.Equal(t, "0.761", total.String())

	out := focus.Build(inputs)
	billed, skus := decimal.Zero, map[string]bool{}
	for _, row := range out {
		billed = billed.Add(row.BilledCost)
		skus[row.SkuPriceID] = true
	}
	require.True(t, total.Equal(billed), "%s and %s", total, billed)
	require.Equal(t, map[string]bool{"acme/sonnet:input@3": true, "acme/sonnet:input@6": true, "acme/sonnet:cache-read@0.3": true, "acme/sonnet:output@15": true, "acme/sonnet:usage": true}, skus)

	q.ExportByOrganization = true
	byOrganization, err := repository.GetDailyExportRows(context.Background(), q, 0)
	require.NoError(t, err)
	require.Len(t, byOrganization, 4)
	for _, r := range byOrganization {
		require.Empty(t, r.Tags)
	}
}
