package outcomerepo_test

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"tokevo/core/internal/domain/insights/outcome"
	"tokevo/core/internal/infra/database/migrationtest"
	"tokevo/core/internal/infra/database/repository/insights/outcomerepo"
)

func TestRunsHaveABudgetAndAreListedForTheirOrganizationOnly(t *testing.T) {
	h := migrationtest.New(t)
	h.MigrateTo(t, 16)
	db, err := gorm.Open(gormpostgres.New(gormpostgres.Config{Conn: h.DB}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	ctx, repo, now := context.Background(), outcomerepo.NewRepository(db), time.Now().UTC()
	h.Exec(t, `INSERT INTO organizations(id,public_id,name,slug) VALUES (1,'org_one','One','one'),(2,'org_two','Two','two')`)

	five, six := decimal.NewFromInt(5), decimal.NewFromInt(6)
	mara := outcome.Actor{OrganizationID: 1, UserID: 7}
	in := outcome.RunInput{ExternalID: "ci:1", Workload: "factory", Acceptance: "exit 0", BudgetUSD: &five}
	first, err := repo.BeginRun(ctx, mara, in)
	require.NoError(t, err)
	again, err := repo.BeginRun(ctx, mara, in)
	require.NoError(t, err)
	require.Equal(t, first.ID, again.ID, "the same id returns the same run")
	in.BudgetUSD = &six
	_, err = repo.BeginRun(ctx, mara, in)
	require.Error(t, err, "a budget cannot be raised by asking again")
	in.BudgetUSD = nil
	_, err = repo.BeginRun(ctx, mara, in)
	require.Error(t, err, "nor dropped")
	open, err := repo.BeginRun(ctx, mara, outcome.RunInput{ExternalID: "ci:2", Workload: "factory", Acceptance: "exit 0"})
	require.NoError(t, err)
	other, err := repo.BeginRun(ctx, outcome.Actor{OrganizationID: 2, UserID: 9}, outcome.RunInput{ExternalID: "ci:1", Workload: "factory", Acceptance: "exit 0"})
	require.NoError(t, err)

	use := func(n string, run outcome.Run, cost, model string) {
		t.Helper()
		execution := "00000000-0000-0000-0000-0000000000" + n
		h.Exec(t, `INSERT INTO token_usage(user_id,model,provider,estimated_cost_usd,total_tokens,organization_id,created_at,execution_id,tags) VALUES ('7',$1,'p',$2,100,$3,$4,$5,'{repo:acme/shop,exp-1}')`, model, cost, run.OrganizationID, now, execution)
		h.Exec(t, `INSERT INTO workload_run_executions(execution_id,run_id) VALUES ($1,$2)`, execution, run.ID)
	}
	use("e1", first, "3.5", "large")
	use("e2", first, "1.5", "small")
	use("e3", other, "99", "large")

	cost, err := repo.RunCost(ctx, first)
	require.NoError(t, err)
	require.Equal(t, "5", cost.String())
	report, err := repo.ReadRun(ctx, mara, first.ID)
	require.NoError(t, err)
	require.True(t, report.BudgetReached)
	require.Equal(t, "5", report.CostUSD.String())

	h.Exec(t, `INSERT INTO usage_outcomes(id,organization_id,user_id,kind,title,url,occurred_at,reporter_ns,attribution_state,acceptance_status) VALUES (3,1,7,'pr_merged','Add checkout','https://github.com/acme/shop/pull/4',now(),'user:7','complete','reported')`)
	h.Exec(t, `INSERT INTO outcome_run_allocations(run_id,outcome_id) VALUES ($1,3)`, first.ID)
	h.Exec(t, `UPDATE workload_runs SET started_at=$1 WHERE id=$2`, now.Add(-time.Hour), first.ID)

	q := outcome.RunListQuery{OrganizationID: 1, Start: now.Add(-24 * time.Hour), End: now.Add(time.Hour), Limit: 1}
	list, err := repo.ListRuns(ctx, q)
	require.NoError(t, err)
	require.EqualValues(t, 2, list.Total)
	require.EqualValues(t, 1, list.Stopped)
	require.Equal(t, "5", list.CostUSD.String(), "the other organization is not in it")
	require.Len(t, list.Runs, 1)
	require.Equal(t, open.ID, list.Runs[0].ID, "newest first")
	require.Nil(t, list.Runs[0].Result)
	require.Empty(t, list.Runs[0].Models)
	require.Equal(t, 1, *list.NextOffset)

	q.Offset = 1
	list, err = repo.ListRuns(ctx, q)
	require.NoError(t, err)
	require.Nil(t, list.NextOffset)
	run := list.Runs[0]
	require.Equal(t, first.ID, run.ID)
	require.Equal(t, []string{"large", "small"}, run.Models)
	require.Equal(t, "acme/shop", run.Repository)
	require.EqualValues(t, 2, run.Requests)
	require.True(t, run.BudgetReached)
	require.Equal(t, outcome.RunResult{Kind: "pr_merged", Status: "reported", Title: "Add checkout", URL: "https://github.com/acme/shop/pull/4"}, *run.Result)
}
