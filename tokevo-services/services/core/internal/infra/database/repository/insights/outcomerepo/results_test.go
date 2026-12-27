package outcomerepo_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/infra/database/migrationtest"
	"tokevo/core/internal/infra/database/repository/insights/outcomerepo"
)

func TestResultsByStatusTeamAndFailedRun(t *testing.T) {
	h := migrationtest.New(t)
	h.MigrateTo(t, 13)
	db, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: h.DB}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	h.Exec(t, `INSERT INTO organizations(id,public_id,name,slug) VALUES (1,'org_one','One','one'),(2,'org_two','Two','two')`)
	h.Exec(t, `INSERT INTO teams(id,public_id,organization_id,name,slug,kind_id) SELECT 5,'team_five',1,'Platform','platform',min(id) FROM team_kinds`)
	h.Exec(t, `INSERT INTO usage_outcomes(id,organization_id,team_id,user_id,kind,occurred_at,reporter_ns,attribution_state,acceptance_status,attributed_cost_usd) VALUES
		(1,1,5,7,'pr_merged','2026-12-20T00:00:00Z','user:7','complete','accepted',3),
		(2,1,5,7,'pr_merged','2026-12-20T00:00:00Z','user:7','complete','reverted',2),
		(3,1,NULL,8,'ticket_closed','2026-12-20T00:00:00Z','user:8','pending','reported',1),
		(4,1,NULL,8,'ticket_closed','2026-12-20T00:00:00Z','user:8','exploratory','accepted',50),
		(5,2,NULL,9,'pr_merged','2026-12-20T00:00:00Z','user:9','complete','accepted',99)`)
	h.Exec(t, `INSERT INTO workload_runs(id,organization_id,reporter_ns,user_id,external_id,workload,acceptance,state,ended_at) VALUES
		('00000000-0000-0000-0000-0000000000a1',1,'user:7',7,'a','code','tests pass','failed','2026-12-21T00:00:00Z'),
		('00000000-0000-0000-0000-0000000000a2',1,'user:7',7,'b','code','tests pass','completed','2026-12-21T00:00:00Z'),
		('00000000-0000-0000-0000-0000000000a3',1,'user:7',7,'c','code','tests pass','failed','2026-12-21T00:00:00Z')`)
	h.Exec(t, `INSERT INTO token_usage(user_id,model,provider,estimated_cost_usd,organization_id,team_id,created_at,execution_id) VALUES
		('7','m','p',4,1,5,'2026-12-20T00:00:00Z','00000000-0000-0000-0000-0000000000e1'),
		('7','m','p',5,1,5,'2026-12-20T00:00:00Z','00000000-0000-0000-0000-0000000000e2'),
		('7','m','p',6,1,5,'2026-12-20T00:00:00Z','00000000-0000-0000-0000-0000000000e3'),
		('7','m','p',0.5,1,5,'2026-12-20T00:00:00Z','00000000-0000-0000-0000-0000000000e4')`)
	h.Exec(t, `INSERT INTO workload_run_executions(execution_id,run_id) VALUES
		('00000000-0000-0000-0000-0000000000e1','00000000-0000-0000-0000-0000000000a1'),
		('00000000-0000-0000-0000-0000000000e4','00000000-0000-0000-0000-0000000000a1'),
		('00000000-0000-0000-0000-0000000000e2','00000000-0000-0000-0000-0000000000a2'),
		('00000000-0000-0000-0000-0000000000e3','00000000-0000-0000-0000-0000000000a3')`)
	h.Exec(t, `INSERT INTO outcome_run_allocations(run_id,outcome_id) VALUES ('00000000-0000-0000-0000-0000000000a3',2)`)

	repo := outcomerepo.NewRepository(db)
	org := uint(1)
	start, end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	read := func(scope tokenusage.AnalyticsScope) string {
		agg, err := repo.Aggregate(context.Background(), scope, start, end)
		require.NoError(t, err)
		require.Equal(t, int64(1), agg.FailedRuns, "only a failed run that no outcome has")
		return agg.Results.CostUSD.String() + " " + agg.Results.CostPerResult.String()
	}
	require.Equal(t, "10.5 5.25", read(tokenusage.AnalyticsScope{OrganizationID: &org}), "3 + 2 + 1 + 4.5 over two results")
	team := uint(5)
	require.Equal(t, "9.5 9.5", read(tokenusage.AnalyticsScope{OrganizationID: &org, TeamID: &team}))
	require.Equal(t, "9.5 9.5", read(tokenusage.AnalyticsScope{OrganizationID: &org, UserID: "7"}))

	agg, err := repo.Aggregate(context.Background(), tokenusage.AnalyticsScope{OrganizationID: &org}, start, end)
	require.NoError(t, err)
	teams := map[string]string{}
	for _, row := range agg.ByTeam {
		teams[row.Name] = row.Results.CostPerResult.String()
	}
	require.Equal(t, map[string]string{"Platform": "5", "": "1"}, teams)
	for _, kind := range agg.ByKind {
		if kind.Key == "pr_merged" {
			require.Equal(t, "5", kind.Results.CostPerAccepted.String())
			require.EqualValues(t, 1, kind.Results.Reverted)
		}
	}
}
