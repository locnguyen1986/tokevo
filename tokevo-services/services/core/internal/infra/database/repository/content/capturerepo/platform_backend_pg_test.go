package capturerepo

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/content/capture"
)

func owner(t *testing.T, repo *Repository) string {
	t.Helper()
	var owners []string
	require.NoError(t, repo.db.Raw(`SELECT backend FROM capture_platform_backend`).Scan(&owners).Error)
	if len(owners) == 0 {
		return ""
	}
	return owners[0]
}

func platformRecord(t *testing.T, repo *Repository, id, provider, bucket string) {
	t.Helper()
	require.NoError(t, repo.db.Exec(`INSERT INTO capture_records (execution_id, organization_id, route, dialect, capture_mode,
		storage_provider, bucket, object_key, created_at, expires_at) VALUES (?, 1, 'r', 'd', 'full', ?, ?, 'k', ?, ?)`,
		id, provider, bucket, time.Now(), time.Now().Add(time.Hour)).Error)
}

func TestClaimPlatformBackendFreshInstall(t *testing.T) {
	repo := New(captureTestDB(t))
	ctx := context.Background()
	platformRecord(t, repo, "e_org", capture.DestinationOrg, "their-bucket")
	got, err := repo.PlatformBackend(ctx)
	require.NoError(t, err)
	require.Empty(t, got)
	got, err = repo.ClaimPlatformBackend(ctx, "local")
	require.NoError(t, err)
	require.Equal(t, "local", got)
	got, err = repo.ClaimPlatformBackend(ctx, "s3")
	require.NoError(t, err)
	require.Equal(t, "local", got)
	require.Equal(t, "local", owner(t, repo))
	require.Error(t, repo.db.Exec(`UPDATE capture_platform_backend SET backend = 'gcs'`).Error)
	require.Error(t, repo.db.Exec(`INSERT INTO capture_platform_backend (id, backend) VALUES (2, 's3')`).Error)
}

func TestClaimPlatformBackendUpgradeBucketNamedLocal(t *testing.T) {
	repo := New(captureTestDB(t))
	platformRecord(t, repo, "e1", capture.DestinationPlatform, "local")
	got, err := repo.PlatformBackend(context.Background())
	require.NoError(t, err)
	require.Equal(t, "s3", got)
	require.Empty(t, owner(t, repo))
	got, err = repo.ClaimPlatformBackend(context.Background(), "local")
	require.NoError(t, err)
	require.Equal(t, "s3", got)
}

func TestClaimPlatformBackendUpgradeExportOnly(t *testing.T) {
	repo := New(captureTestDB(t))
	queueExport(t, repo, "cex_old", 1, time.Now())
	require.NoError(t, repo.db.Exec(`UPDATE capture_exports SET state = 'done' WHERE id = 'cex_old'`).Error)
	got, err := repo.ClaimPlatformBackend(context.Background(), "local")
	require.NoError(t, err)
	require.Equal(t, "s3", got)
}

func TestClaimPlatformBackendConcurrent(t *testing.T) {
	repo := New(captureTestDB(t))
	var wg sync.WaitGroup
	results := make([]string, 16)
	errs := make([]error, 16)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			b := "s3"
			if i%2 == 1 {
				b = "local"
			}
			results[i], errs[i] = repo.ClaimPlatformBackend(context.Background(), b)
		}(i)
	}
	wg.Wait()
	for i := range results {
		require.NoError(t, errs[i])
		require.Equal(t, results[0], results[i])
	}
	require.Equal(t, results[0], owner(t, repo))
}

func TestRecordOwnerSQLMovesLegacyDatabase(t *testing.T) {
	repo := New(captureTestDB(t))
	ctx := context.Background()
	platformRecord(t, repo, "e1", capture.DestinationPlatform, "archive")
	got, err := repo.PlatformBackend(ctx)
	require.NoError(t, err)
	require.Equal(t, "s3", got)
	require.Empty(t, owner(t, repo), "an inferred owner has no row")

	res := repo.db.Exec(`UPDATE capture_platform_backend SET backend = 'local', recorded_at = now()`)
	require.NoError(t, res.Error)
	require.Zero(t, res.RowsAffected)

	require.NoError(t, repo.db.Exec(RecordOwnerSQL("local")).Error)
	var rows []struct {
		ID      int
		Backend string
	}
	require.NoError(t, repo.db.Raw(`SELECT id, backend FROM capture_platform_backend`).Scan(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, 1, rows[0].ID)
	require.Equal(t, "local", rows[0].Backend)
	got, err = repo.PlatformBackend(ctx)
	require.NoError(t, err)
	require.Equal(t, "local", got)
	got, err = repo.ClaimPlatformBackend(ctx, "local")
	require.NoError(t, err)
	require.Equal(t, "local", got)

	require.NoError(t, repo.db.Exec(RecordOwnerSQL("s3")).Error)
	got, err = repo.ClaimPlatformBackend(ctx, "s3")
	require.NoError(t, err)
	require.Equal(t, "s3", got)
	require.Equal(t, "s3", owner(t, repo))
}
