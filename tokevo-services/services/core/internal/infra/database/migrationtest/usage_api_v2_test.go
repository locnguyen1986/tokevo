package migrationtest

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/infra/database/repository/usage/tokenusagerepo"
)

func TestUsageAPIV2Queries(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	gdb, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: h.DB}), &gorm.Config{})
	require.NoError(t, err)
	repo := tokenusagerepo.NewTokenUsageGormRepository(gdb)
	ctx := context.Background()

	base := time.Date(2026, 8, 24, 9, 0, 0, 0, time.UTC)
	key := "a3f1c5d2-8b4e-4f6a-9c7d-1e2f3a4b5c6d"
	errClass := "upstream_error"
	rid1, rid2 := "req_v2_1", "req_v2_2"

	rows := []*tokenusage.TokenUsage{
		{UserID: "9", Model: "vendor/alpha", Provider: "prov-a", PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15,
			EstimatedCostUSD: decimal.NewFromFloat(0.10), RequestID: &rid1, APIKeyID: &key, Source: "proxy", CreatedAt: base},
		{UserID: "9", Model: "vendor/alpha", Provider: "prov-a", PromptTokens: 20, CompletionTokens: 10, TotalTokens: 30,
			EstimatedCostUSD: decimal.NewFromFloat(0.20), RequestID: &rid2, Source: "proxy", CreatedAt: base.Add(time.Hour)},
		{UserID: "9", Model: "vendor/beta", Provider: "prov-b", ErrorClass: &errClass, Source: "proxy",
			CreatedAt: base.Add(2 * time.Hour)},
		{UserID: "10", Model: "vendor/alpha", Provider: "prov-a", PromptTokens: 999, CompletionTokens: 999,
			TotalTokens: 1998, RequestID: strPtr("req_other_user"), Source: "proxy", CreatedAt: base},
	}
	inserted, err := repo.CreateBatchWithRollups(ctx, rows)
	require.NoError(t, err)
	require.Equal(t, int64(4), inserted)

	gen, err := repo.GetGenerationByRequestID(ctx, "9", rid1)
	require.NoError(t, err)
	require.NotNil(t, gen)
	require.Equal(t, "vendor/alpha", gen.Model)
	require.NotNil(t, gen.APIKeyID)

	other, err := repo.GetGenerationByRequestID(ctx, "9", "req_other_user")
	require.NoError(t, err)
	require.Nil(t, other, "another user's generation must read as not-found")

	page1, err := repo.ListUserRequests(ctx, tokenusage.RequestFilter{UserID: "9", Limit: 2})
	require.NoError(t, err)
	require.Len(t, page1, 3, "limit+1 rows signal another page")
	require.Equal(t, "vendor/beta", page1[0].Model, "newest first")

	page2, err := repo.ListUserRequests(ctx, tokenusage.RequestFilter{
		UserID: "9", Limit: 2,
		BeforeCreatedAt: page1[1].CreatedAt, BeforeID: page1[1].ID,
	})
	require.NoError(t, err)
	require.Len(t, page2, 1)
	require.Equal(t, rid1, *page2[0].RequestID)

	errs, err := repo.ListUserRequests(ctx, tokenusage.RequestFilter{UserID: "9", Status: tokenusage.RequestsError, Limit: 10})
	require.NoError(t, err)
	require.Len(t, errs, 1)
	require.Equal(t, "vendor/beta", errs[0].Model)

	alphas, err := repo.ListUserRequests(ctx, tokenusage.RequestFilter{UserID: "9", Model: "vendor/alpha", Limit: 10})
	require.NoError(t, err)
	require.Len(t, alphas, 2)

	keys, err := repo.GetUserKeyUsage(ctx, "9", base.Add(-time.Hour), base.Add(3*time.Hour))
	require.NoError(t, err)
	require.Len(t, keys, 2)
	var keyed, nullBucket *tokenusage.KeyUsageSummary
	for i := range keys {
		if keys[i].APIKeyID != nil {
			keyed = &keys[i]
		} else {
			nullBucket = &keys[i]
		}
	}
	require.NotNil(t, keyed)
	require.NotNil(t, nullBucket)
	require.Equal(t, int64(1), keyed.RequestCount)
	require.Equal(t, int64(15), keyed.TotalTokens)
	require.Equal(t, int64(2), nullBucket.RequestCount)
	require.Equal(t, int64(1), nullBucket.ErrorCount)

	day := time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)
	points, err := repo.GetActivityPoints(ctx, tokenusage.ActivityFilter{
		UserID: "9", StartDate: day, EndDate: day.Add(24 * time.Hour), Granularity: tokenusage.ActivityDay,
	})
	require.NoError(t, err)
	require.Len(t, points, 1)
	require.Equal(t, int64(3), points[0].RequestCount)
	require.Equal(t, int64(45), points[0].TotalTokens)
	require.True(t, points[0].EstimatedCostUSD.Equal(decimal.NewFromFloat(0.30)), "cost %s", points[0].EstimatedCostUSD)

	filtered, err := repo.GetActivityPoints(ctx, tokenusage.ActivityFilter{
		UserID: "9", StartDate: day, EndDate: day.Add(24 * time.Hour),
		Granularity: tokenusage.Activity5Min, Model: "vendor/alpha",
	})
	require.NoError(t, err)
	require.Len(t, filtered, 2, "two distinct 5-minute buckets for vendor/alpha")
}

func strPtr(s string) *string { return &s }

func TestUsageAPIV2KeyDimensionQueries(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	gdb, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: h.DB}), &gorm.Config{})
	require.NoError(t, err)
	repo := tokenusagerepo.NewTokenUsageGormRepository(gdb)
	ctx := context.Background()

	base := time.Date(2026, 8, 24, 9, 1, 0, 0, time.UTC)
	key := "a3f1c5d2-8b4e-4f6a-9c7d-1e2f3a4b5c6d"
	errClass := "upstream_error"
	rid := "req_key_detail_1"

	inserted, err := repo.CreateBatchWithRollups(ctx, []*tokenusage.TokenUsage{
		{UserID: "12", Model: "vendor/alpha", Provider: "prov-a", PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15,
			EstimatedCostUSD: decimal.NewFromFloat(0.10), RequestID: &rid, APIKeyID: &key, Source: "proxy", CreatedAt: base},
		{UserID: "12", Model: "vendor/alpha", Provider: "prov-a", PromptTokens: 20, CompletionTokens: 10, TotalTokens: 30,
			EstimatedCostUSD: decimal.NewFromFloat(0.20), APIKeyID: &key, ErrorClass: &errClass, Source: "proxy",
			CreatedAt: base.Add(10 * time.Minute)},
		{UserID: "12", Model: "vendor/alpha", Provider: "prov-a", PromptTokens: 40, CompletionTokens: 20, TotalTokens: 60,
			EstimatedCostUSD: decimal.NewFromFloat(0.40), Source: "proxy", CreatedAt: base.Add(20 * time.Minute)},
	})
	require.NoError(t, err)
	require.Equal(t, int64(3), inserted)

	day := time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)
	nextDay := day.Add(24 * time.Hour)

	points, err := repo.GetActivityPoints(ctx, tokenusage.ActivityFilter{
		UserID: "12", StartDate: day, EndDate: nextDay, Granularity: tokenusage.ActivityHour,
	})
	require.NoError(t, err)
	require.Len(t, points, 1)
	require.Equal(t, int64(105), points[0].TotalTokens)
	require.Equal(t, int64(3), points[0].RequestCount)
	require.Equal(t, time.Date(2026, 8, 24, 9, 0, 0, 0, time.UTC), points[0].BucketTime.UTC())

	points, err = repo.GetActivityPoints(ctx, tokenusage.ActivityFilter{
		UserID: "12", StartDate: day, EndDate: nextDay, Granularity: tokenusage.ActivityHour, APIKeyID: key,
	})
	require.NoError(t, err)
	require.Len(t, points, 1)
	require.Equal(t, int64(45), points[0].TotalTokens)

	points, err = repo.GetActivityPoints(ctx, tokenusage.ActivityFilter{
		UserID: "12", StartDate: day, EndDate: nextDay, Granularity: tokenusage.ActivityHour,
		APIKeyID: tokenusage.KeyFilterUnattributed,
	})
	require.NoError(t, err)
	require.Len(t, points, 1)
	require.Equal(t, int64(60), points[0].TotalTokens)

	reqs, err := repo.ListUserRequests(ctx, tokenusage.RequestFilter{UserID: "12", APIKeyID: key, Limit: 10})
	require.NoError(t, err)
	require.Len(t, reqs, 2)
	reqs, err = repo.ListUserRequests(ctx, tokenusage.RequestFilter{
		UserID: "12", APIKeyID: tokenusage.KeyFilterUnattributed, Limit: 10,
	})
	require.NoError(t, err)
	require.Len(t, reqs, 1)
	require.Nil(t, reqs[0].APIKeyID)

	totals, err := repo.GetUserKeyTotals(ctx, "12", key, day, nextDay)
	require.NoError(t, err)
	require.Equal(t, int64(45), totals.TotalTokens)
	require.Equal(t, int64(2), totals.RequestCount)
	require.Equal(t, int64(1), totals.ErrorCount)
	require.NotNil(t, totals.APIKeyID)
	require.Equal(t, key, *totals.APIKeyID)
	require.Equal(t, base.Add(10*time.Minute).UTC(), totals.LastUsedAt.UTC())

	unattributed, err := repo.GetUserKeyTotals(ctx, "12", tokenusage.KeyFilterUnattributed, day, nextDay)
	require.NoError(t, err)
	require.Equal(t, int64(60), unattributed.TotalTokens)
	require.Nil(t, unattributed.APIKeyID)
}
