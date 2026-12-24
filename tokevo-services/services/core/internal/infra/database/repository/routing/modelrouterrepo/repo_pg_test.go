package modelrouterrepo

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/infra/database/migrationtest"
)

func TestPolicyRulesAreStoredPostgres(t *testing.T) {
	h := migrationtest.New(t)
	h.MigrateTo(t, 7)
	db, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: h.DB}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	repo := NewPostgresRepository(db)
	yes := true
	policy := &modelrouter.Policy{
		Enabled: true, ClassifierModel: "jev/jev-latest", MinConfidence: 0.5, TaskMinConfidence: 0.5, ClassifierTimeout: time.Second,
		Tiers: []modelrouter.Tier{{Name: "fast", Description: "easy", Models: []string{"a/b"}}},
		Rules: []modelrouter.Rule{{
			Name: "nightly", Mode: modelrouter.RuleCanary, Percent: 10,
			When: modelrouter.RuleWhen{Team: []uint{3}, Tag: []string{"job:*"}, API: []string{"chat"}, Tools: &yes, MaxInputTokens: 4000},
			Use:  modelrouter.RuleUse{Models: []string{"a/b"}},
		}},
	}
	saved, err := repo.Upsert(context.Background(), policy)
	require.NoError(t, err)
	require.Equal(t, policy.Rules, saved.Rules)
	read, err := repo.Get(context.Background(), nil)
	require.NoError(t, err)
	require.Equal(t, policy.Rules, read.Rules)

	policy.Rules = nil
	saved, err = repo.Upsert(context.Background(), policy)
	require.NoError(t, err)
	require.Nil(t, saved.Rules)
	require.Equal(t, 2, saved.Version)
}
