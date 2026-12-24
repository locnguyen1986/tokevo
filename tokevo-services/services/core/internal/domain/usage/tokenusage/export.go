package tokenusage

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
)

type DailyExportRow struct {
	Day              time.Time       `gorm:"column:usage_date"`
	OrganizationID   int64           `gorm:"column:organization_id"`
	TeamID           int64           `gorm:"column:team_id"`
	APIKeyID         string          `gorm:"column:api_key_id"`
	Model            string          `gorm:"column:model"`
	Provider         string          `gorm:"column:provider"`
	PromptTokens     int64           `gorm:"column:total_prompt_tokens"`
	CompletionTokens int64           `gorm:"column:total_completion_tokens"`
	TotalTokens      int64           `gorm:"column:total_tokens"`
	RequestCount     int64           `gorm:"column:request_count"`
	EstimatedCostUSD decimal.Decimal `gorm:"column:estimated_cost_usd"`
}

const MaxExportRows = 100000

func (s *Service) GetDailyExportRows(ctx context.Context, q AnalyticsQuery) ([]DailyExportRow, error) {
	return s.repo.GetDailyExportRows(ctx, q, MaxExportRows)
}
