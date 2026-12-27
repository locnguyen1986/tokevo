package tokenusagerepo

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/usage/tokenusage"
)

const wasteFactsSQL = `WITH facts AS MATERIALIZED (
 SELECT id, created_at, organization_id, user_id, api_key_id, model, COALESCE(client_name, '') AS client_name,
 NULLIF(client_session_id, '') AS session, error_class, finish_reason, COALESCE(estimated_cost_usd, 0) AS cost,
 prompt_tokens + COALESCE(cache_read_tokens, 0) + COALESCE(cache_creation_tokens, 0) AS input
 FROM token_usage usage WHERE usage.created_at >= ? AND usage.created_at < ?%s),
 again AS (
 SELECT id, created_at, created_at - lag(created_at) OVER (
 PARTITION BY organization_id, user_id, api_key_id, session, model, input ORDER BY created_at, id) <= make_interval(secs => ?) AS repeated
 FROM facts WHERE error_class IS NULL AND session IS NOT NULL AND input >= ?),
 marked AS MATERIALIZED (
 SELECT f.*, CASE WHEN f.cost <= 0 THEN NULL
 WHEN f.error_class = 'client_cancelled' THEN 'cancelled'
 WHEN f.error_class IS NOT NULL THEN 'failed'
 WHEN a.repeated THEN 'repeated'
 WHEN f.finish_reason IN ('length', 'max_tokens', 'max_output_tokens') THEN 'cut_short' END AS reason
 FROM facts f LEFT JOIN again a ON a.id = f.id AND a.created_at = f.created_at)
 SELECT 'total' AS part, '' AS key, '' AS client_name, '' AS user_id, '' AS main_reason, count(*) AS requests,
 COALESCE(sum(cost), 0) AS cost_usd, 0::numeric AS spend_usd, NULL::timestamptz AS last_at FROM marked
 UNION ALL SELECT 'reason', reason, '', '', '', count(*), sum(cost), 0, NULL FROM marked WHERE reason IS NOT NULL GROUP BY reason
 UNION ALL (SELECT 'model', model, '', '', '', count(*), sum(cost), 0, NULL FROM marked WHERE reason IS NOT NULL GROUP BY model ORDER BY 7 DESC, 2 LIMIT ?)
 UNION ALL (SELECT 'client', client_name, '', '', '', count(*), sum(cost), 0, NULL FROM marked WHERE reason IS NOT NULL GROUP BY client_name ORDER BY 7 DESC, 2 LIMIT ?)`

const wasteSessionsSQL = `
 UNION ALL (SELECT 'session', s.session, s.client_name, s.user_id, r.reason, s.requests, s.cost, s.spend, s.last_at
 FROM (SELECT organization_id, session, user_id, max(client_name) AS client_name, count(*) FILTER (WHERE reason IS NOT NULL) AS requests,
 COALESCE(sum(cost) FILTER (WHERE reason IS NOT NULL), 0) AS cost, sum(cost) AS spend, max(created_at) FILTER (WHERE reason IS NOT NULL) AS last_at
 FROM marked WHERE session IS NOT NULL GROUP BY organization_id, session, user_id
 HAVING bool_or(reason IS NOT NULL) ORDER BY 6 DESC, session LIMIT ?) s
 JOIN LATERAL (SELECT m.reason FROM marked m WHERE m.session = s.session AND m.user_id = s.user_id
 AND m.organization_id IS NOT DISTINCT FROM s.organization_id AND m.reason IS NOT NULL
 GROUP BY m.reason ORDER BY sum(m.cost) DESC, m.reason LIMIT 1) r ON true)`

func (repository *TokenUsageGormRepository) GetAnalyticsWaste(ctx context.Context, query tokenusage.AnalyticsQuery, sessions bool) (tokenusage.AnalyticsWaste, error) {
	var out tokenusage.AnalyticsWaste
	where, scoped := rawScopeSQL(query.Scope, "usage")
	arguments := append([]interface{}{query.StartDate, query.EndDate}, scoped...)
	arguments = append(arguments, tokenusage.WasteRepeatWindow.Seconds(), tokenusage.WasteRepeatMinInput, tokenusage.WasteTopRows, tokenusage.WasteTopRows)
	statement := fmt.Sprintf(wasteFactsSQL, where)
	if sessions {
		statement += wasteSessionsSQL
		arguments = append(arguments, tokenusage.WasteTopSessions)
	}
	var rows []struct {
		Part, Key, ClientName, UserID, MainReason string
		Requests                                  int64
		CostUSD, SpendUSD                         decimal.Decimal
		LastAt                                    *time.Time
	}
	err := repository.customPlanRead(ctx, func(transaction *gorm.DB) error {
		return transaction.Raw(statement, arguments...).Scan(&rows).Error
	})
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		line := tokenusage.WasteRow{Key: row.Key, Requests: row.Requests, CostUSD: row.CostUSD}
		switch row.Part {
		case "total":
			out.Requests, out.SpendUSD = row.Requests, row.CostUSD
		case "reason":
			out.Reasons = append(out.Reasons, line)
		case "model":
			out.ByModel = append(out.ByModel, line)
		case "client":
			out.ByClient = append(out.ByClient, line)
		case "session":
			session := tokenusage.WasteSession{ClientSessionID: row.Key, ClientName: row.ClientName, UserID: row.UserID, WasteRequests: row.Requests,
				MainReason: row.MainReason, WasteUSD: row.CostUSD, SpendUSD: row.SpendUSD}
			if row.LastAt != nil {
				session.LastAt = *row.LastAt
			}
			out.Sessions = append(out.Sessions, session)
		}
	}
	return out, nil
}
