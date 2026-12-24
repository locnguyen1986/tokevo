package promptrepo

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"tokevo/core/internal/domain/content/promptregistry"
	"tokevo/core/internal/infra/database/migrationtest"
)

func TestPromptVersionsPostgres(t *testing.T) {
	h := migrationtest.New(t)
	h.MigrateTo(t, 12)
	db, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: h.DB}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	service, ctx := promptregistry.NewService(NewPostgresRepository(db)), context.Background()
	const org, other = uint(1), uint(2)

	_, err = service.Create(ctx, org, "support", "Answers customers", promptregistry.Draft{Text: "Help {{who}}.", CreatedBy: "a"})
	require.NoError(t, err)
	_, err = service.Create(ctx, org, "support", "", promptregistry.Draft{Text: "x"})
	require.ErrorIs(t, err, promptregistry.ErrNameTaken)
	_, err = service.Create(ctx, other, "support", "", promptregistry.Draft{Text: "Another organization"})
	require.NoError(t, err)

	p, err := service.AddVersion(ctx, org, "support", promptregistry.Draft{Text: "Help {{who}} kindly.", Note: "kinder"}, false)
	require.NoError(t, err)
	require.Equal(t, []int{1, 2}, []int{p.LiveVersion, p.LatestVersion})
	live, err := service.Get(ctx, org, "support", 0)
	require.NoError(t, err)
	require.Equal(t, "Help {{who}}.", live.Text)
	require.Equal(t, "prompt:support@1", live.Tag)

	p, err = service.AddVersion(ctx, org, "support", promptregistry.Draft{Text: "Help {{who}} kindly."}, true)
	require.NoError(t, err)
	require.Equal(t, []int{2, 2}, []int{p.LiveVersion, p.LatestVersion})

	p, err = service.SetLive(ctx, org, "support", 1)
	require.NoError(t, err)
	require.Equal(t, []int{1, 2}, []int{p.LiveVersion, p.LatestVersion})
	_, err = service.SetLive(ctx, org, "support", 3)
	require.ErrorIs(t, err, promptregistry.ErrNotFound)

	_, versions, err := service.Versions(ctx, org, "support")
	require.NoError(t, err)
	require.Len(t, versions, 2)
	require.Equal(t, "kinder", versions[0].Note)
	require.False(t, versions[0].Live)
	require.True(t, versions[1].Live)

	require.NoError(t, service.Delete(ctx, org, "support"))
	require.ErrorIs(t, service.Delete(ctx, org, "support"), promptregistry.ErrNotFound)
	kept, err := service.Get(ctx, other, "support", 0)
	require.NoError(t, err)
	require.Equal(t, "Another organization", kept.Text)
	_, err = service.Create(ctx, org, "support", "", promptregistry.Draft{Text: "Again"})
	require.NoError(t, err)
}
