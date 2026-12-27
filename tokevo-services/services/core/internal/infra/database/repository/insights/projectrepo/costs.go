package projectrepo

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/insights/projectcost"
)

const cellsSQL = `
WITH grouped AS MATERIALIZED (
	SELECT row_number() OVER () AS n, g.* FROM (
		SELECT created_at >= @middle AS is_current, tags, api_key_id, model,
		       count(*) AS requests, COALESCE(sum(estimated_cost_usd), 0) AS cost_usd,
		       count(*) FILTER (WHERE user_id = @user) AS own_requests,
		       COALESCE(sum(estimated_cost_usd) FILTER (WHERE user_id = @user), 0) AS own_cost_usd
		  FROM token_usage
		 WHERE organization_id = @org AND created_at >= @from AND created_at < @to
		 GROUP BY 1, 2, 3, 4) g),
matched AS MATERIALIZED (
	SELECT g.n, s.project_id FROM grouped g CROSS JOIN LATERAL unnest(g.tags) AS t(tag)
	  JOIN org_project_sources s ON s.organization_id = @org AND s.kind = 'tag' AND s.value = t.tag
	UNION
	SELECT g.n, s.project_id FROM grouped g
	  JOIN org_project_sources s ON s.organization_id = @org AND s.kind = 'api_key' AND s.value = g.api_key_id::text)
SELECT 'project' AS scope, p.public_id AS project_id, g.is_current, g.model, sum(g.requests) AS requests, sum(g.cost_usd) AS cost_usd,
       sum(g.own_requests) AS own_requests, sum(g.own_cost_usd) AS own_cost_usd
  FROM matched m JOIN grouped g ON g.n = m.n JOIN org_projects p ON p.id = m.project_id GROUP BY 2, 3, 4
UNION ALL
SELECT 'unassigned', '', g.is_current, g.model, sum(g.requests), sum(g.cost_usd), 0, 0
  FROM grouped g WHERE NOT EXISTS (SELECT 1 FROM matched m WHERE m.n = g.n) GROUP BY 3, 4
UNION ALL
SELECT 'total', '', g.is_current, g.model, sum(g.requests), sum(g.cost_usd), 0, 0 FROM grouped g GROUP BY 3, 4`

func (r *PostgresRepository) Cells(ctx context.Context, orgID uint, from, middle, to time.Time, userID string) ([]projectcost.Cell, error) {
	var rows []struct {
		Scope       string
		ProjectID   string
		IsCurrent   bool
		Model       string
		Requests    int64
		CostUSD     decimal.Decimal
		OwnRequests int64
		OwnCostUSD  decimal.Decimal
	}
	args := map[string]any{"org": orgID, "from": from, "middle": middle, "to": to, "user": userID}
	if err := r.db.WithContext(ctx).Raw(cellsSQL, args).Scan(&rows).Error; err != nil {
		return nil, failed(ctx, err, "failed to read cost by project", "4b1f7a60-3a0e-4c55-9b0a-6f1d0e5c1304")
	}
	out := make([]projectcost.Cell, 0, len(rows))
	for _, c := range rows {
		out = append(out, projectcost.Cell{Scope: projectcost.CellScope(c.Scope), ProjectID: c.ProjectID, Current: c.IsCurrent, Model: c.Model,
			Requests: c.Requests, CostUSD: c.CostUSD, OwnRequests: c.OwnRequests, OwnCostUSD: c.OwnCostUSD})
	}
	return out, nil
}

func (r *PostgresRepository) Teams(ctx context.Context, orgID uint, id string, from, middle, to time.Time) ([]projectcost.TeamCell, error) {
	var rows []struct {
		TeamID    uint
		Name      string
		IsCurrent bool
		Requests  int64
		CostUSD   decimal.Decimal
	}
	err := r.db.WithContext(ctx).Raw(`
		WITH sources AS (
			SELECT s.kind, s.value FROM org_project_sources s JOIN org_projects p ON p.id = s.project_id
			 WHERE p.organization_id = @org AND p.public_id = @id)
		SELECT COALESCE(u.team_id, 0) AS team_id, COALESCE(tm.name, '') AS name, u.created_at >= @middle AS is_current,
		       count(*) AS requests, COALESCE(sum(u.estimated_cost_usd), 0) AS cost_usd
		  FROM token_usage u LEFT JOIN teams tm ON tm.id = u.team_id
		 WHERE u.organization_id = @org AND u.created_at >= @from AND u.created_at < @to
		   AND (u.tags && ARRAY(SELECT value FROM sources WHERE kind = 'tag')
		        OR u.api_key_id = ANY(ARRAY(SELECT value::uuid FROM sources WHERE kind = 'api_key')))
		 GROUP BY 1, 2, 3`, map[string]any{"org": orgID, "id": id, "from": from, "middle": middle, "to": to}).Scan(&rows).Error
	if err != nil {
		return nil, failed(ctx, err, "failed to read project cost by team", "4b1f7a60-3a0e-4c55-9b0a-6f1d0e5c1305")
	}
	out := make([]projectcost.TeamCell, 0, len(rows))
	for _, c := range rows {
		out = append(out, projectcost.TeamCell{TeamID: c.TeamID, Name: c.Name, Current: c.IsCurrent, Requests: c.Requests, CostUSD: c.CostUSD})
	}
	return out, nil
}

const outcomeLookback = 31 * 24 * time.Hour

func (r *PostgresRepository) Outcomes(ctx context.Context, orgID uint, from, to time.Time) ([]projectcost.OutcomeCell, error) {
	rows := []projectcost.OutcomeCell{}
	err := r.db.WithContext(ctx).Raw(`
		WITH linked AS MATERIALIZED (
			SELECT row_number() OVER () AS n, g.* FROM (
				SELECT o.id, o.kind = 'ticket_closed' AS ticket,
				       o.acceptance_status = 'accepted' OR (o.acceptance_status = 'reported' AND o.kind <> 'pull_request') AS stands,
				       u.tags, u.api_key_id, COALESCE(sum(u.estimated_cost_usd), 0) AS cost_usd
				  FROM usage_outcomes o
				  JOIN outcome_execution_allocations a ON a.outcome_id = o.id
				  JOIN token_usage u ON u.execution_id = a.execution_id AND u.organization_id = @org
				   AND u.created_at >= @earliest AND u.created_at < @to
				 WHERE o.organization_id = @org AND o.kind IN ('pr_merged', 'pull_request', 'ticket_closed') AND o.acceptance_status <> 'pending'
				   AND o.occurred_at >= @from AND o.occurred_at < @to
				 GROUP BY 1, 2, 3, 4, 5) g),
		matched AS (
			SELECT l.n, s.project_id FROM linked l CROSS JOIN LATERAL unnest(l.tags) AS t(tag)
			  JOIN org_project_sources s ON s.organization_id = @org AND s.kind = 'tag' AND s.value = t.tag
			UNION
			SELECT l.n, s.project_id FROM linked l
			  JOIN org_project_sources s ON s.organization_id = @org AND s.kind = 'api_key' AND s.value = l.api_key_id::text)
		SELECT p.public_id AS project_id, l.ticket, count(DISTINCT l.id) FILTER (WHERE l.stands) AS results, sum(l.cost_usd) AS cost_usd
		  FROM matched m JOIN linked l ON l.n = m.n JOIN org_projects p ON p.id = m.project_id GROUP BY 1, 2`,
		map[string]any{"org": orgID, "from": from, "to": to, "earliest": from.Add(-outcomeLookback)}).Scan(&rows).Error
	return rows, failed(ctx, err, "failed to read outcomes by project", "4b1f7a60-3a0e-4c55-9b0a-6f1d0e5c1306")
}

func (r *PostgresRepository) UnassignedRepositories(ctx context.Context, orgID uint, from, to time.Time, limit int) ([]projectcost.Suggestion, error) {
	rows := []projectcost.Suggestion{}
	err := r.db.WithContext(ctx).Raw(`
		SELECT t.tag, count(*) AS requests, COALESCE(sum(u.estimated_cost_usd), 0) AS cost_usd
		  FROM token_usage u CROSS JOIN LATERAL unnest(u.tags) AS t(tag)
		 WHERE u.organization_id = ? AND u.created_at >= ? AND u.created_at < ? AND t.tag LIKE 'repo:_%'
		   AND NOT EXISTS (SELECT 1 FROM org_project_sources s WHERE s.organization_id = ? AND s.kind = 'tag' AND s.value = t.tag)
		 GROUP BY 1 ORDER BY 3 DESC, 1 LIMIT ?`, orgID, from, to, orgID, limit).Scan(&rows).Error
	return rows, failed(ctx, err, "failed to read repository tags", "4b1f7a60-3a0e-4c55-9b0a-6f1d0e5c1307")
}
