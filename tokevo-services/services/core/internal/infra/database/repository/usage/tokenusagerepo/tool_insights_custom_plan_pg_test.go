package tokenusagerepo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/insights/toolinsights"
	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestToolInsightsCustomPlanPostgres(test *testing.T) {
	db := analyticsTestDB(test)
	pool, err := db.DB()
	require.NoError(test, err)
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	end := seedToolInsightsFixture(test, db)
	organization := uint(910001)
	repository := &TokenUsageGormRepository{db: db}
	require.NoError(test, db.WithContext(ctx).Exec("SET plan_cache_mode = force_generic_plan").Error)

	windows := []tokenusage.AnalyticsQuery{
		{Scope: tokenusage.AnalyticsScope{OrganizationID: &organization}, StartDate: end.Add(-7 * 24 * time.Hour), EndDate: end},
		{Scope: tokenusage.AnalyticsScope{OrganizationID: &organization}, StartDate: end.Add(-30 * 24 * time.Hour), EndDate: end},
		{Scope: tokenusage.AnalyticsScope{OrganizationID: &organization}, StartDate: end.Add(-92 * 24 * time.Hour), EndDate: end},
		{Scope: tokenusage.AnalyticsScope{OrganizationID: &organization}, StartDate: end.Add(-36*time.Hour - 17*time.Second), EndDate: end.Add(-5 * time.Hour)},
	}
	const executions = 7
	type result struct {
		totals   toolinsights.Row
		rows     []toolinsights.Row
		activity []toolinsights.Activity
	}
	var results []result
	for execution := range executions {
		query := windows[execution%len(windows)]
		totals, rows, err := repository.Inference(ctx, query)
		require.NoError(test, err)
		activity, err := repository.Activity(ctx, query)
		require.NoError(test, err)
		results = append(results, result{totals, rows, activity})
	}
	for _, statement := range []struct{ name, pattern string }{
		{"inference", "WITH owner_keys AS MATERIALIZED (%"},
		{"activity", "SELECT r.client_name AS client,%FROM client_telemetry_events r%"},
	} {
		var counts struct {
			Statements int
			Generic    int64
			Custom     int64
		}
		require.NoError(test, db.WithContext(ctx).Raw(`SELECT COUNT(*) AS statements, COALESCE(SUM(generic_plans),0) AS generic,
 COALESCE(SUM(custom_plans),0) AS custom FROM pg_prepared_statements WHERE statement LIKE ? AND statement NOT LIKE '%pg_prepared_statements%'`,
			statement.pattern).Scan(&counts).Error)
		require.Equal(test, 1, counts.Statements, "%s statement was not cached once by the driver", statement.name)
		require.Zero(test, counts.Generic, "%s used a generic plan", statement.name)
		require.Equal(test, int64(executions), counts.Custom, "%s was not planned per request", statement.name)
	}
	for execution, got := range results {
		query := windows[execution%len(windows)]
		for _, mode := range []string{"force_generic_plan", "force_custom_plan"} {
			wantTotals, wantRows, wantActivity := directToolInsights(test, db, mode, query)
			require.Equal(test, wantTotals, got.totals, "inference totals differ from direct %s execution", mode)
			require.Equal(test, wantRows, got.rows, "inference tools differ from direct %s execution", mode)
			require.Equal(test, wantActivity, got.activity, "activity differs from direct %s execution", mode)
		}
		if execution == 0 {
			require.Positive(test, got.totals.Requests)
			require.Greater(test, len(got.rows), 1)
			require.NotEmpty(test, got.activity)
		}
	}
	require.NoError(test, db.WithContext(ctx).Exec("SET plan_cache_mode = force_generic_plan").Error)
	var mode string
	require.NoError(test, db.WithContext(ctx).Raw("SHOW plan_cache_mode").Scan(&mode).Error)
	require.Equal(test, "force_generic_plan", mode, "committed read leaked its planner setting")
	cancelled, stop := context.WithCancel(ctx)
	stop()
	_, _, err = repository.Inference(cancelled, windows[0])
	require.Error(test, err)
	_, err = repository.Activity(cancelled, windows[0])
	require.Error(test, err)
	require.NoError(test, db.WithContext(ctx).Raw("SHOW plan_cache_mode").Scan(&mode).Error)
	require.Equal(test, "force_generic_plan", mode, "failed read leaked its planner setting")

	pool.SetMaxOpenConns(2)
	report, err := toolinsights.NewService(repository).Report(ctx, windows[2])
	require.NoError(test, err)
	wantTotals, wantRows, wantActivity := directToolInsights(test, db, "force_custom_plan", windows[2])
	require.Equal(test, wantTotals.Requests, report.Totals.Requests)
	require.Len(test, report.Tools, len(wantRows))
	require.Equal(test, wantActivity, report.Activity)
}

func directToolInsights(test *testing.T, db *gorm.DB, mode string, query tokenusage.AnalyticsQuery) (toolinsights.Row, []toolinsights.Row, []toolinsights.Activity) {
	test.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var totals toolinsights.Row
	var rows []toolinsights.Row
	var activity []toolinsights.Activity
	require.NoError(test, db.WithContext(ctx).Connection(func(connection *gorm.DB) error {
		if err := connection.Exec("SET plan_cache_mode = " + mode).Error; err != nil {
			return err
		}
		defer connection.Exec("RESET plan_cache_mode")
		direct := &TokenUsageGormRepository{db: connection}
		where, args := rawScopeSQL(query.Scope, "r")
		args = append([]interface{}{query.StartDate, query.EndDate}, args...)
		var aggregates []struct {
			toolinsights.Row `gorm:"embedded"`
			IsTotal          int
		}
		if err := direct.db.Raw(toolInferenceSQL(where), args...).Scan(&aggregates).Error; err != nil {
			return err
		}
		for _, aggregate := range aggregates {
			if aggregate.IsTotal == 1 {
				totals = aggregate.Row
			} else {
				rows = append(rows, aggregate.Row)
			}
		}
		return direct.db.Raw(toolActivitySQL(where), args...).Scan(&activity).Error
	}))
	return totals, rows, activity
}

func seedToolInsightsFixture(test *testing.T, db *gorm.DB) time.Time {
	test.Helper()
	require.NoError(test, db.Exec(`INSERT INTO organizations(id,public_id,name,slug) VALUES (910001,'org_tools','Tools','tools'),(910002,'org_tools_other','Other','tools-other')`).Error)
	require.NoError(test, db.Exec(`INSERT INTO users(id,issuer,subject,email) SELECT 920000+n,'synthetic','tools-'||n,'tools-'||n||'@example.invalid' FROM generate_series(1,6) n`).Error)
	end := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	clients := []string{"claude", "Claude_Code", " codex ", "codex_exec", "tokevo-app", "dsh", "copilot-cli", "omp", "cowork", "opencode", "droid", "pi", "jan-agent", "jan", "mystery", ""}
	var usages []*tokenusage.TokenUsage
	for index := range 640 {
		identity := fmt.Sprintf("tools-%d", index)
		organization := int64(910001)
		if index%11 == 0 {
			organization = 910002
		}
		source := []string{"proxy", "passthrough", "image", "proxy", "otlp"}[index%5]
		row := &tokenusage.TokenUsage{UserID: fmt.Sprintf("%d", 920001+index%6), OrganizationID: &organization,
			Model: "synthetic", Provider: "synthetic", Source: source, RequestID: &identity, CostBasis: "catalog_estimate",
			EstimatedCostUSD: decimal.New(int64(1000+index*37), -12), TotalTokens: 10 + index%97, PromptTokens: 5, CompletionTokens: 5,
			CreatedAt: end.Add(-time.Duration(index)*3*time.Hour - time.Duration(index%13)*time.Second)}
		if client := clients[index%len(clients)]; client != "" || index%3 == 0 {
			row.ClientName = &client
		}
		if index%4 != 0 {
			key := fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", index%5)
			row.APIKeyID = &key
		}
		if index%7 != 0 {
			duration := 20 + (index*7919)%4000
			row.DurationMS = &duration
		}
		usages = append(usages, row)
	}
	_, err := (&TokenUsageGormRepository{db: db}).CreateBatchWithRollups(context.Background(), usages)
	require.NoError(test, err)
	require.NoError(test, db.Exec(`UPDATE token_usage SET
 status = CASE WHEN id%9=0 THEN NULL WHEN id%6=0 THEN 429 WHEN id%5=0 THEN 502 ELSE 200 END,
 error_class = CASE WHEN id%13=0 THEN 'upstream' WHEN id%17=0 THEN '' ELSE NULL END,
 usage_reported = CASE WHEN id%3=0 THEN NULL ELSE id%2=0 END`).Error)
	require.NoError(test, db.Exec(`INSERT INTO client_telemetry_events (id,organization_id,user_id,signal,client_name,name,operation,model,occurred_at,failed)
 SELECT md5(n::text)||md5((n+1)::text), CASE WHEN n%9=0 THEN 910002 ELSE 910001 END, 920001+n%6,
  (ARRAY['logs','metrics','traces'])[1+n%3], (ARRAY['claude-code','codex-cli','opencode','pi'])[1+n%4], 'synthetic',
  CASE WHEN n%2=0 THEN 'execute_tool' ELSE 'chat' END, 'synthetic', ?::timestamptz - make_interval(secs=>n*7001), n%5=0
 FROM generate_series(1,1200) n`, end).Error)
	require.NoError(test, db.Exec("ANALYZE token_usage").Error)
	require.NoError(test, db.Exec("ANALYZE client_telemetry_events").Error)
	return end
}
