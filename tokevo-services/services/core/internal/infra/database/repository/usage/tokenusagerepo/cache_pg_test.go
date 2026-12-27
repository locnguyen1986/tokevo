package tokenusagerepo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestCacheSavingsReadOldPricesPostgres(t *testing.T) {
	db := analyticsTestDB(t)
	require.NoError(t, db.Exec(`INSERT INTO organizations(id, public_id, name, slug) VALUES (1,'org_one','One','one'),(2,'org_two','Two','two')`).Error)
	lines := func(input, output, write, read int) string {
		return fmt.Sprintf(`{"lines":[{"unit":"per_1k_prompt_tokens","amount_micro_usd":%d,"currency":"USD"},{"unit":"per_1k_completion_tokens","amount_micro_usd":%d,"currency":"USD"},
			{"unit":"per_1k_cache_creation_tokens","amount_micro_usd":%d,"currency":"USD"},{"unit":"per_1k_cache_read_tokens","amount_micro_usd":%d,"currency":"USD"}]}`, input, output, write, read)
	}
	for org, price := range map[int]string{1: lines(3000, 15000, 3750, 300), 2: lines(8000, 15000, 8000, 800)} {
		require.NoError(t, db.Exec(`INSERT INTO org_model_prices(organization_id, model_public_id, source, lines, version, superseded_at) VALUES (?, 'Acme/Sonnet', 'custom', ?::jsonb, 'org-v1-x', now())`, org, price).Error)
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	add := func(org int64, id, cost string, prompt, read, write int) {
		client, version := "claude-code", "org-v1-x"
		require.NoError(t, db.Create(&tokenusage.TokenUsage{UserID: "7", OrganizationID: &org, Model: "acme/sonnet", Provider: "p", Source: "proxy", RequestID: &id, ClientName: &client, CostBasis: "byok_internal",
			PricingVersion: &version, EstimatedCostUSD: decimal.RequireFromString(cost), PromptTokens: prompt, CacheReadTokens: read, CacheCreationTokens: write, CreatedAt: start.Add(time.Hour)}).Error)
	}
	add(1, "a", "0.0675", 10_000, 0, 10_000)
	add(1, "b", "0.033", 10_000, 10_000, 0)
	add(1, "free", "0", 10_000, 10_000, 0)
	add(2, "c", "0.088", 10_000, 10_000, 0)

	org := uint(1)
	repository := &TokenUsageGormRepository{db: db}
	q := tokenusage.AnalyticsQuery{Scope: tokenusage.AnalyticsScope{OrganizationID: &org}, StartDate: start, EndDate: start.AddDate(0, 0, 1)}
	out, err := tokenusage.NewService(repository).GetAnalyticsCache(context.Background(), q)
	require.NoError(t, err)
	require.EqualValues(t, 2, out.Requests, "a request without a cost saves nothing")
	require.Equal(t, []string{"0.1005", "0.1005", "0.027", "0.0075", "0.0195"},
		[]string{out.SpendUSD.String(), out.PricedSpendUSD.String(), out.SavedOnReadsUSD.String(), out.ExtraOnWritesUSD.String(), out.NetSavingsUSD.String()})
	require.InDelta(t, 0.25, *out.HitRate, 1e-9)
	require.Equal(t, "claude-code", out.ByClient[0].Key)

	history, err := repository.GetPriceHistory(context.Background(), &org, []string{"acme/sonnet"})
	require.NoError(t, err)
	require.Len(t, history["acme/sonnet"], 1, "another organization's price is not read")
}
