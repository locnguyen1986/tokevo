package migrationtest

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"tokevo/contract/dbutil"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/infra/database/repository/usage/tokenusagerepo"
)

func TestTheBatchWriterCanStillFillTheRollupBuckets(t *testing.T) {
	h := New(t)
	h.MigrateTo(t, baselineVersion)

	dsn := SkipIfNoDSN(t)
	bound, err := dbutil.WithSearchPath(dsn, SchemaName)
	require.NoError(t, err)
	gdb, err := gorm.Open(postgres.Open(bound), &gorm.Config{})
	require.NoError(t, err)

	repo := tokenusagerepo.NewTokenUsageGormRepository(gdb)
	execStr := uuid.New().String()
	now := time.Now()

	inserted, err := repo.CreateBatchWithRollups(context.Background(), []*tokenusage.TokenUsage{{
		UserID:           "4242",
		Model:            "gpt-5",
		Provider:         "openai",
		PromptTokens:     10,
		CompletionTokens: 5,
		TotalTokens:      15,
		ExecutionID:      &execStr,
		Source:           "proxy",
		CreatedAt:        now,
	}})
	require.NoError(t, err,
		"the batch writer is the ONLY thing that fills these buckets once 000064 "+
			"retired the triggers; if the rollup guard refuses it, every usage write fails")
	require.Equal(t, int64(1), inserted)

	var buckets int
	require.NoError(t, h.DB.QueryRow(
		`SELECT COUNT(*) FROM `+SchemaName+`.token_usage_5min WHERE user_id = '4242'`).Scan(&buckets))
	require.Equal(t, 1, buckets,
		"a usage row with no 5-minute bucket makes every later settlement correction "+
			"abort, holding the customer's credit over an analytics aggregate")

	exec2 := uuid.New().String()
	inserted, err = repo.CreateBatchWithRollups(context.Background(), []*tokenusage.TokenUsage{{
		UserID:           "4242",
		Model:            "gpt-5",
		Provider:         "openai",
		PromptTokens:     7,
		CompletionTokens: 3,
		TotalTokens:      10,
		ExecutionID:      &exec2,
		Source:           "proxy",
		CreatedAt:        now,
	}})
	require.NoError(t, err,
		"the second usage row in a 5-minute window updates the bucket the first one "+
			"created; if the update guard refuses that, every write after the first "+
			"in each bucket fails")
	require.Equal(t, int64(1), inserted)

	var total int
	require.NoError(t, h.DB.QueryRow(
		`SELECT total_tokens FROM `+SchemaName+`.token_usage_5min WHERE user_id = '4242'`).Scan(&total))
	require.Equal(t, 25, total, "both rows must be summed into the one bucket")
}
