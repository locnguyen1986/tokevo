package outcomerepo

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/insights/outcome"
	"tokevo/core/internal/domain/usage/tokenusage"
)

type statusSplit struct {
	all    []outcome.StatusCost
	kind   map[string][]outcome.StatusCost
	class  map[string][]outcome.StatusCost
	team   map[int64][]outcome.StatusCost
	labels map[int64]string
}

func (s statusSplit) teams() []outcome.TeamRow {
	out := make([]outcome.TeamRow, 0, len(s.team))
	for id, rows := range s.team {
		row := outcome.TeamRow{Name: s.labels[id], Results: outcome.ResultsOf(rows, decimal.Zero)}
		if id != 0 {
			row.TeamID = &id
		}
		out = append(out, row)
	}
	return out
}

func (r *Repository) statusCosts(ctx context.Context, scope tokenusage.AnalyticsScope, start, end time.Time) (statusSplit, error) {
	where, args := scopeSQL(scope, "o", start, end)
	var rows []struct {
		Kind, Class, Status, TeamName string
		TeamID                        int64
		Count                         int64
		CostUSD                       decimal.Decimal
	}
	split := statusSplit{kind: map[string][]outcome.StatusCost{}, class: map[string][]outcome.StatusCost{}, team: map[int64][]outcome.StatusCost{}, labels: map[int64]string{}}
	err := r.db.WithContext(ctx).Raw(`
SELECT o.kind, coalesce(o.workload_class, '') AS class, o.acceptance_status AS status,
       coalesce(o.team_id, 0) AS team_id, coalesce(max(t.name), '') AS team_name,
       count(*) AS count, coalesce(sum(o.attributed_cost_usd), 0) AS cost_usd
  FROM usage_outcomes o LEFT JOIN teams t ON t.id = o.team_id
 WHERE `+where+` AND o.attribution_state IN ('complete', 'pending')
 GROUP BY 1, 2, 3, 4`, args...).Scan(&rows).Error
	if err != nil {
		return split, err
	}
	for _, row := range rows {
		cost := outcome.StatusCost{Status: row.Status, Count: row.Count, CostUSD: row.CostUSD}
		split.all = append(split.all, cost)
		split.kind[row.Kind] = append(split.kind[row.Kind], cost)
		split.class[row.Class] = append(split.class[row.Class], cost)
		split.team[row.TeamID] = append(split.team[row.TeamID], cost)
		split.labels[row.TeamID] = row.TeamName
	}
	return split, nil
}

type failedRunCost struct {
	Runs    int64
	CostUSD decimal.Decimal
}

func (r *Repository) failedRuns(ctx context.Context, scope tokenusage.AnalyticsScope, start, end time.Time) (failedRunCost, error) {
	q := r.db.WithContext(ctx).Table("workload_runs r").
		Select("count(DISTINCT r.id) AS runs, coalesce(sum(u.estimated_cost_usd), 0) AS cost_usd").
		Joins("JOIN workload_run_executions e ON e.run_id = r.id").
		Joins("JOIN token_usage u ON u.execution_id = e.execution_id AND u.created_at >= ? AND u.created_at <= ?", start.Add(-outcome.ExecutionLookback), end.Add(24*time.Hour)).
		Where("r.state = 'failed' AND r.ended_at >= ? AND r.ended_at <= ?", start, end).
		Where("NOT EXISTS (SELECT 1 FROM outcome_run_allocations a WHERE a.run_id = r.id)").
		Where("NOT EXISTS (SELECT 1 FROM outcome_execution_allocations a WHERE a.execution_id = e.execution_id)")
	if scope.OrganizationID != nil {
		q = q.Where("r.organization_id = ? AND u.organization_id = r.organization_id", *scope.OrganizationID)
	}
	if scope.UserID != "" {
		q = q.Where("u.user_id = ?", scope.UserID)
	}
	if len(scope.TeamIDs) > 0 {
		q = q.Where("u.team_id IN ?", scope.TeamIDs)
	} else if scope.TeamID != nil {
		q = q.Where("coalesce(u.team_id, 0) = ?", *scope.TeamID)
	}
	switch scope.APIKeyID {
	case "":
	case tokenusage.KeyFilterUnattributed:
		q = q.Where("u.api_key_id IS NULL")
	default:
		q = q.Where("u.api_key_id = ?", scope.APIKeyID)
	}
	var out failedRunCost
	err := q.Scan(&out).Error
	return out, err
}
