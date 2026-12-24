package tokenusagerepo

import (
	"context"
	"strconv"
	"time"

	"gorm.io/gorm"

	"tokevo/core/internal/domain/routing/modelrouter"
)

func NewEscalationSpendReader(db *gorm.DB) modelrouter.EscalationSpendReader {
	return &TokenUsageGormRepository{db: db}
}

func (r *TokenUsageGormRepository) EscalationSpend(ctx context.Context, organizationID, userID uint, since time.Time) (modelrouter.EscalationSpend, error) {
	owner, id := "organization_id", any(organizationID)
	if organizationID == 0 {
		owner, id = "organization_id IS NULL AND user_id", strconv.FormatUint(uint64(userID), 10)
	}
	var out modelrouter.EscalationSpend
	err := r.db.WithContext(ctx).Raw(`SELECT COUNT(*) AS requests, COALESCE(SUM(estimated_cost_usd), 0) AS total,
 COALESCE(SUM(estimated_cost_usd) FILTER (WHERE routing_decision->'model_route'->>'reason' = ?), 0) AS escalated
FROM token_usage WHERE `+owner+` = ? AND created_at >= ? AND routing_decision->'model_route' IS NOT NULL`,
		string(modelrouter.ReasonToolFailuresEscalated), id, since).Scan(&out).Error
	return out, err
}
