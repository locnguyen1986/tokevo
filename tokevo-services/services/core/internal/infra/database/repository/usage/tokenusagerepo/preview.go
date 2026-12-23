package tokenusagerepo

import (
	"context"
	"strconv"
	"time"

	"github.com/lib/pq"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/catalog/offeringprice"
)

type OfferingUsageReader struct {
	db *gorm.DB
}

var _ offeringprice.UsageReader = (*OfferingUsageReader)(nil)

func NewOfferingUsageReader(db *gorm.DB) *OfferingUsageReader {
	return &OfferingUsageReader{db: db}
}

const offeringUsageQuery = `
SELECT (tu.routing_decision->>'chosen_provider_model_id')::bigint AS chosen_offering_id,
       NULL::bigint AS provider_id, NULL::text AS model_key, false AS ambiguous,
       tu.organization_id, COALESCE(tu.source, '') AS source, tu.prompt_tokens, tu.completion_tokens, tu.cache_read_tokens,
       tu.cache_creation_tokens, tu.cache_creation_1h_tokens, tu.estimated_cost_usd, tu.settled_at IS NOT NULL AS settled,
       tu.usage_reported
  FROM token_usage tu
 WHERE tu.created_at >= ?
   AND tu.org_credential_id IS NULL
   AND tu.routing_decision->>'chosen_provider_model_id' IN ?
UNION ALL
SELECT NULL::bigint, p.id, p.model_key, p.sharers > 1,
       tu.organization_id, COALESCE(tu.source, '') AS source, tu.prompt_tokens, tu.completion_tokens, tu.cache_read_tokens,
       tu.cache_creation_tokens, tu.cache_creation_1h_tokens, tu.estimated_cost_usd, tu.settled_at IS NOT NULL AS settled,
       tu.usage_reported
  FROM token_usage tu
  JOIN (SELECT pr.display_name, f.model_key, min(pr.id) AS id,
               (SELECT count(DISTINCT o.id)
                  FROM providers o
                  JOIN provider_models om ON om.provider_id = o.id
                 WHERE o.deleted_at IS NULL AND om.deleted_at IS NULL
                   AND o.display_name = pr.display_name AND om.model_public_id = f.model_key) AS sharers
          FROM providers pr
          JOIN unnest(?::bigint[], ?::text[]) AS f(provider_id, model_key) ON f.provider_id = pr.id
         WHERE pr.deleted_at IS NULL
         GROUP BY pr.display_name, f.model_key) p ON p.display_name = tu.provider AND p.model_key = tu.model
 WHERE tu.created_at >= ?
   AND tu.org_credential_id IS NULL
   AND tu.routing_decision->>'chosen_provider_model_id' IS NULL`

type offeringUsageScan struct {
	ChosenOfferingID      *int64              `gorm:"column:chosen_offering_id"`
	ProviderID            *int64              `gorm:"column:provider_id"`
	ModelKey              *string             `gorm:"column:model_key"`
	Ambiguous             bool                `gorm:"column:ambiguous"`
	OrganizationID        *int64              `gorm:"column:organization_id"`
	Source                string              `gorm:"column:source"`
	PromptTokens          int64               `gorm:"column:prompt_tokens"`
	CompletionTokens      int64               `gorm:"column:completion_tokens"`
	CacheReadTokens       int64               `gorm:"column:cache_read_tokens"`
	CacheCreationTokens   int64               `gorm:"column:cache_creation_tokens"`
	CacheCreation1hTokens int64               `gorm:"column:cache_creation_1h_tokens"`
	EstimatedCostUSD      decimal.NullDecimal `gorm:"column:estimated_cost_usd"`
	Settled               bool                `gorm:"column:settled"`
	UsageReported         *bool               `gorm:"column:usage_reported"`
}

func (r *OfferingUsageReader) UsageForOfferings(ctx context.Context, offeringIDs []uint, fallbacks []offeringprice.FallbackKey, since time.Time) ([]offeringprice.UsageRow, error) {
	if len(offeringIDs) == 0 {
		return nil, nil
	}
	chosen := make([]string, 0, len(offeringIDs))
	for _, id := range offeringIDs {
		chosen = append(chosen, strconv.FormatUint(uint64(id), 10))
	}
	providers := make(pq.Int64Array, 0, len(fallbacks))
	keys := make(pq.StringArray, 0, len(fallbacks))
	for _, f := range fallbacks {
		providers = append(providers, int64(f.ProviderID)) //nolint:gosec // G115: database IDs are positive identity values far below 2^63
		keys = append(keys, f.ModelKey)
	}
	var scans []offeringUsageScan
	if err := r.db.WithContext(ctx).Raw(offeringUsageQuery, since, chosen, providers, keys, since).Scan(&scans).Error; err != nil {
		return nil, platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeDatabaseError, "failed to read usage for the price preview", err, "7618f47c-6866-4d7e-968e-a0ccabd9aec6")
	}
	out := make([]offeringprice.UsageRow, 0, len(scans))
	for _, s := range scans {
		row := offeringprice.UsageRow{
			OrganizationID:     s.OrganizationID,
			Source:             s.Source,
			PromptTokens:       s.PromptTokens,
			CompletionTokens:   s.CompletionTokens,
			CacheReadTokens:    s.CacheReadTokens,
			CacheWriteTokens:   s.CacheCreationTokens,
			CacheWrite1hTokens: s.CacheCreation1hTokens,
			AmbiguousProvider:  s.Ambiguous,
			Settled:            s.Settled,
			UsageReported:      s.UsageReported,
		}
		if s.EstimatedCostUSD.Valid {
			row.RecordedUSD = s.EstimatedCostUSD.Decimal
		}
		if s.ChosenOfferingID != nil {
			id := uint(*s.ChosenOfferingID) //nolint:gosec // G115: database IDs are non-negative identity values
			row.ChosenOfferingID = &id
		}
		if s.ProviderID != nil {
			id := uint(*s.ProviderID) //nolint:gosec // G115: database IDs are non-negative identity values
			row.ProviderID = &id
		}
		if s.ModelKey != nil {
			row.ModelKey = *s.ModelKey
		}
		out = append(out, row)
	}
	return out, nil
}
