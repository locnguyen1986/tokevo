package tokenusage

import (
	"context"
	"time"

	"github.com/lib/pq"
	"github.com/shopspring/decimal"
)

type DailyExportRow struct {
	Day              time.Time       `gorm:"column:usage_date"`
	OrganizationID   int64           `gorm:"column:organization_id"`
	TeamID           int64           `gorm:"column:team_id"`
	APIKeyID         string          `gorm:"column:api_key_id"`
	Model            string          `gorm:"column:model"`
	Provider         string          `gorm:"column:provider"`
	OwnProviderKey   bool            `gorm:"column:own_provider_key"`
	Tags             pq.StringArray  `gorm:"column:tags;type:text[]"`
	CostBasis        string          `gorm:"column:cost_basis"`
	PromptTokens     int64           `gorm:"column:prompt_tokens"`
	CompletionTokens int64           `gorm:"column:completion_tokens"`
	CacheReadTokens  int64           `gorm:"column:cache_read_tokens"`
	CacheWriteTokens int64           `gorm:"column:cache_write_tokens"`
	CacheWrite1h     int64           `gorm:"column:cache_write_1h_tokens"`
	RequestCount     int64           `gorm:"column:request_count"`
	EstimatedCostUSD decimal.Decimal `gorm:"column:estimated_cost_usd"`
	Price            *ModelPrice     `gorm:"-"`
}

const MaxExportRows = 100000

var exportRoundingPerRequest = decimal.New(1, -6)

func (s *Service) GetDailyExportRows(ctx context.Context, q AnalyticsQuery) ([]DailyExportRow, error) {
	rows, err := s.repo.GetDailyExportRows(ctx, q, MaxExportRows)
	if err != nil {
		return nil, err
	}
	models := make([]string, 0, len(rows))
	for _, row := range rows {
		models = append(models, row.Model)
	}
	prices, err := s.knownPrices(ctx, q, models)
	if err != nil {
		return nil, err
	}
	for i, row := range rows {
		group := CacheGroup{
			CostBasis: row.CostBasis, Prompt: row.PromptTokens, Completion: row.CompletionTokens,
			CacheRead: row.CacheReadTokens, CacheWrite: row.CacheWriteTokens, CacheWrite1h: row.CacheWrite1h, CostUSD: row.EstimatedCostUSD,
		}
		tolerance := decimal.Min(row.EstimatedCostUSD.Mul(cachePriceTolerance), exportRoundingPerRequest.Mul(decimal.NewFromInt(row.RequestCount)))
		if p, found := group.priceWithin(prices[row.Model], tolerance); found {
			rows[i].Price = &p
		}
	}
	return rows, nil
}
