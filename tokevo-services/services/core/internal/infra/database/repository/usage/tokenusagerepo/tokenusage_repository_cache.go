package tokenusagerepo

import (
	"context"
	"encoding/json"

	"github.com/lib/pq"
	"gorm.io/gorm"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/usage/tokenusage"
)

func (repository *TokenUsageGormRepository) GetCacheGroups(ctx context.Context, query tokenusage.AnalyticsQuery) ([]tokenusage.CacheGroup, error) {
	where, scoped := rawScopeSQL(query.Scope, "usage")
	arguments := append([]interface{}{query.StartDate, query.EndDate}, scoped...)
	var rows []tokenusage.CacheGroup
	err := repository.customPlanRead(ctx, func(transaction *gorm.DB) error {
		return transaction.Raw(`SELECT model, COALESCE(client_name, '') AS client, cost_basis, count(*) AS requests,
 sum(prompt_tokens) AS prompt, sum(completion_tokens) AS completion, COALESCE(sum(cache_read_tokens), 0) AS cache_read,
 COALESCE(sum(cache_creation_tokens), 0) AS cache_write, sum(cache_creation_1h_tokens) AS cache_write1h, sum(estimated_cost_usd) AS cost_usd
 FROM token_usage usage WHERE usage.created_at >= ? AND usage.created_at < ?`+where+` AND estimated_cost_usd > 0
 GROUP BY model, COALESCE(client_name, ''), cost_basis, COALESCE(pricing_version, '')`, arguments...).Scan(&rows).Error
	})
	return rows, err
}

const priceHistorySQL = `SELECT DISTINCT lower(model) AS model, price::text AS price FROM (
 SELECT pm.model_public_id AS model, s.price FROM model_sell_prices s
 JOIN provider_models pm ON pm.id = s.provider_model_id OR (s.provider_model_id IS NULL AND pm.model_catalog_id = s.model_catalog_id)
 WHERE lower(pm.model_public_id) = ANY(?::text[])
 UNION ALL SELECT pm.model_public_id, pm.pricing FROM provider_models pm WHERE lower(pm.model_public_id) = ANY(?::text[])
 UNION ALL SELECT o.model_public_id, o.lines FROM org_model_prices o
 WHERE lower(o.model_public_id) = ANY(?::text[]) AND (?::bigint IS NULL OR o.organization_id = ?::bigint)) known`

func (repository *TokenUsageGormRepository) GetPriceHistory(ctx context.Context, organizationID *uint, models []string) (map[string][]domainmodel.Pricing, error) {
	out := map[string][]domainmodel.Pricing{}
	if len(models) == 0 {
		return out, nil
	}
	var rows []struct{ Model, Price string }
	names := pq.StringArray(models)
	if err := repository.db.WithContext(ctx).Raw(priceHistorySQL, names, names, names, organizationID, organizationID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		var pricing domainmodel.Pricing
		if err := json.Unmarshal([]byte(row.Price), &pricing); err != nil {
			return nil, err
		}
		out[row.Model] = append(out[row.Model], pricing)
	}
	return out, nil
}
