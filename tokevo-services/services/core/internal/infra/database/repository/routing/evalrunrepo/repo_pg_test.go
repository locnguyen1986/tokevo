package evalrunrepo

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"tokevo/core/internal/domain/routing/evalrun"
	"tokevo/core/internal/infra/database/migrationtest"
)

func TestRunsAreStoredListedAndDeletedPostgres(t *testing.T) {
	h := migrationtest.New(t)
	h.MigrateTo(t, 9)
	db, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: h.DB}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	repo, ctx := NewPostgresRepository(db), context.Background()
	cost, version := decimal.RequireFromString("0.0123"), 4
	at := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	for i, name := range []string{"support", "code"} {
		run := &evalrun.Run{ID: "evl_" + name, Name: name, SetDigest: strings.Repeat("a", 64), PolicyVersion: &version, JudgeModel: "a/judge", JudgeCostUSD: &cost,
			Candidates: []evalrun.Candidate{{Model: "a/b"}}, CreatedAt: at.Add(time.Duration(i) * time.Minute),
			Results: []evalrun.CaseResult{{Case: "one", Tier: "fast", Outcomes: []evalrun.Outcome{{Status: evalrun.StatusPass, CostUSD: &cost, DurationMS: 9}}}}}
		require.NoError(t, run.Prepare())
		require.NoError(t, repo.Create(ctx, run))
		read, err := repo.Get(ctx, run.ID)
		require.NoError(t, err)
		require.True(t, read.CreatedAt.Equal(run.CreatedAt))
		require.Equal(t, run.Results, read.Results)
		require.Equal(t, "0.0123", read.Candidates[0].CostUSD.String())
		require.Equal(t, "0.0123", read.JudgeCostUSD.String())
	}
	all, err := repo.List(ctx, "", 10)
	require.NoError(t, err)
	require.Len(t, all, 2)
	require.Equal(t, "evl_code", all[0].ID)
	require.Nil(t, all[0].Results)
	one, err := repo.List(ctx, "support", 10)
	require.NoError(t, err)
	require.Len(t, one, 1)
	gone, err := repo.Delete(ctx, "evl_code")
	require.NoError(t, err)
	require.True(t, gone)
	read, err := repo.Get(ctx, "evl_code")
	require.NoError(t, err)
	require.Nil(t, read)
}
