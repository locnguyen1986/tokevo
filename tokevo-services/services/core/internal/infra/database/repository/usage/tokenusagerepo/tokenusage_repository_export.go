package tokenusagerepo

import (
	"context"

	"gorm.io/gorm"

	"tokevo/core/internal/domain/usage/tokenusage"
)

func (r *TokenUsageGormRepository) GetDailyExportRows(ctx context.Context, q tokenusage.AnalyticsQuery, limit int) ([]tokenusage.DailyExportRow, error) {
	if limit <= 0 {
		limit = tokenusage.MaxExportRows
	}
	scopeClause, scopeArgs := rawScopeSQL(q.Scope, "usage")
	args := append([]interface{}{q.StartDate.UTC(), q.EndDate.UTC()}, scopeArgs...)
	args = append(args, limit)
	identity := `COALESCE(team_id, 0) AS team_id, COALESCE(api_key_id::text, '') AS api_key_id, tags`
	if q.ExportByOrganization {
		identity = `0::bigint AS team_id, ''::text AS api_key_id, NULL::text[] AS tags`
	}
	var rows []tokenusage.DailyExportRow
	err := r.customPlanRead(ctx, func(tx *gorm.DB) error {
		return tx.Raw(`
		SELECT usage_date, organization_id, team_id, api_key_id, model, provider, own_provider_key, tags, cost_basis,
			SUM(prompt_tokens) AS prompt_tokens, SUM(completion_tokens) AS completion_tokens,
			COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens, COALESCE(SUM(cache_creation_tokens), 0) AS cache_write_tokens,
			COALESCE(SUM(cache_creation_1h_tokens), 0) AS cache_write_1h_tokens,
			COUNT(*) AS request_count, COALESCE(SUM(estimated_cost_usd), 0) AS estimated_cost_usd
		FROM (SELECT date_trunc('day', created_at, 'UTC') AS usage_date, COALESCE(organization_id, 0) AS organization_id, `+identity+`,
				model, provider, org_credential_id IS NOT NULL AS own_provider_key, cost_basis, COALESCE(pricing_version, '') AS pricing_version,
				prompt_tokens, completion_tokens, cache_read_tokens, cache_creation_tokens, cache_creation_1h_tokens, estimated_cost_usd
			FROM token_usage usage WHERE usage.created_at >= ? AND usage.created_at < ?`+scopeClause+`) facts
		GROUP BY usage_date, organization_id, team_id, api_key_id, model, provider, own_provider_key, tags, cost_basis, pricing_version
		ORDER BY usage_date, organization_id, team_id, model, provider, api_key_id, own_provider_key, tags, cost_basis, pricing_version
		LIMIT ?`, args...).Scan(&rows).Error
	})
	return rows, err
}
