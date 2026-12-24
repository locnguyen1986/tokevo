package billingoutboxrepo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"tokevo/core/internal/domain/billing/billingoutbox"
	"tokevo/core/internal/infra/database/migrationtest"
	"tokevo/core/internal/infra/database/transaction"
)

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

type randomIDs struct{}

func (randomIDs) NewUUID() uuid.UUID { return uuid.New() }

func TestUnreportedOrganizations(t *testing.T) {
	h := migrationtest.New(t)
	h.MigrateTo(t, 1)
	db, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: h.DB}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	ctx := context.Background()
	h.Exec(t, `INSERT INTO organizations (public_id, name, slug, archived_at) VALUES
		('org_00000000000000b1', 'Live', 'live-b1', NULL),
		('org_00000000000000b2', 'Archived', 'archived-b2', now()),
		('org_other', 'Other shape', 'other', NULL)`)
	repo := NewPostgresRepository(transaction.NewDatabase(db))
	svc := billingoutbox.NewService(repo, repo, systemClock{}, randomIDs{})
	last := func(id string) string {
		var kind string
		require.NoError(t, db.Raw(`SELECT kind FROM billing_outbox WHERE billing_subject_id = ? ORDER BY subject_version DESC LIMIT 1`, id).Scan(&kind).Error)
		return kind
	}

	_, err = svc.ReportMissing(ctx)
	require.NoError(t, err)
	require.Equal(t, "org.created", last("org_00000000000000b1"))
	require.Equal(t, "org.archived", last("org_00000000000000b2"))
	n, err := svc.ReportMissing(ctx)
	require.NoError(t, err)
	require.Zero(t, n, "a reported organization must not be reported again")

	h.Exec(t, `UPDATE organizations SET archived_at = CASE WHEN archived_at IS NULL THEN now() END WHERE slug IN ('live-b1', 'archived-b2')`)
	n, err = svc.ReportMissing(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, "org.archived", last("org_00000000000000b1"))
	require.Equal(t, "org.unarchived", last("org_00000000000000b2"))
}
