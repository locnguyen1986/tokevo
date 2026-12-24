package computerrepo

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"tokevo/core/internal/domain/routing/computer"
	"tokevo/core/internal/infra/database/migrationtest"
)

func TestComputersBelongToTheirOwnerPostgres(t *testing.T) {
	h := migrationtest.New(t)
	h.MigrateTo(t, 10)
	db, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: h.DB}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	repo, ctx := NewPostgresRepository(db), context.Background()
	service := computer.NewService(repo, computer.NewRelay())
	owner, other := computer.Owner{OrganizationID: 1, UserID: 2}, computer.Owner{OrganizationID: 1, UserID: 3}

	first, secret, err := service.Register(ctx, owner, "mac", "", []string{"qwen3"})
	require.NoError(t, err)
	require.NotEmpty(t, secret)
	require.Equal(t, "http://"+first.ID+".connect.tokevo.internal/v1", first.BaseURL)
	again, none, err := service.Register(ctx, owner, "mac", secret, []string{"qwen3", "gemma3"})
	require.NoError(t, err)
	require.Empty(t, none)
	require.Equal(t, first.ID, again.ID)
	_, _, err = service.Register(ctx, owner, "mac", "wrong", []string{"qwen3"})
	require.ErrorIs(t, err, computer.ErrNameTaken)
	second, _, err := service.Register(ctx, other, "mac", "", []string{"x"})
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID)

	stored, err := repo.Get(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"qwen3", "gemma3"}, stored.Models)
	require.NotContains(t, stored.SecretHash, secret)
	require.NoError(t, repo.Seen(ctx, first.ID, time.Now().Add(time.Hour)))

	_, err = service.Next(ctx, other, first.ID, secret, 0)
	require.ErrorIs(t, err, computer.ErrUnknown)
	job, err := service.Next(ctx, owner, first.ID, secret, 0)
	require.NoError(t, err)
	require.Nil(t, job)

	all, err := service.List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 2)
	gone, err := service.Delete(ctx, first.ID)
	require.NoError(t, err)
	require.True(t, gone)
	_, err = service.Next(ctx, owner, first.ID, secret, 0)
	require.ErrorIs(t, err, computer.ErrUnknown)
}
