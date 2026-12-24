package dbschema

import (
	"encoding/json"
	"time"

	"gorm.io/datatypes"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/database"
)

func init() {
	database.RegisterSchemaForAutoMigrate(ProviderDiscoveredModel{})
}

type ProviderDiscoveredModel struct {
	ID                        uint           `gorm:"column:id;primaryKey"`
	ProviderID                uint           `gorm:"column:provider_id;not null"`
	UpstreamModelID           string         `gorm:"column:upstream_model_id;size:255;not null"`
	Raw                       datatypes.JSON `gorm:"column:raw;type:jsonb;not null"`
	ReportedPrice             datatypes.JSON `gorm:"column:reported_price;type:jsonb"`
	ReportedLimits            datatypes.JSON `gorm:"column:reported_limits;type:jsonb"`
	SuggestedModelPublicID    *string        `gorm:"column:suggested_model_public_id;size:128"`
	ProviderModelID           *uint          `gorm:"column:provider_model_id"`
	FirstSeenAt               time.Time      `gorm:"column:first_seen_at;not null"`
	LastSeenAt                time.Time      `gorm:"column:last_seen_at;not null"`
	IgnoredAt                 *time.Time     `gorm:"column:ignored_at"`
	AcknowledgedCostVersionID *uint          `gorm:"column:acknowledged_cost_version_id"`
}

func (ProviderDiscoveredModel) TableName() string { return "provider_discovered_models" }

func NewSchemaProviderDiscoveredModel(m domainmodel.DiscoveredModel) (*ProviderDiscoveredModel, error) {
	price, err := nullableJSON(m.ReportedPrice)
	if err != nil {
		return nil, err
	}
	limits, err := nullableJSON(m.ReportedLimits)
	if err != nil {
		return nil, err
	}
	return &ProviderDiscoveredModel{
		ID:                        m.ID,
		ProviderID:                m.ProviderID,
		UpstreamModelID:           m.UpstreamModelID,
		Raw:                       datatypes.JSON(m.Raw),
		ReportedPrice:             price,
		ReportedLimits:            limits,
		SuggestedModelPublicID:    m.SuggestedModelPublicID,
		ProviderModelID:           m.ProviderModelID,
		FirstSeenAt:               m.FirstSeenAt,
		LastSeenAt:                m.LastSeenAt,
		IgnoredAt:                 m.IgnoredAt,
		AcknowledgedCostVersionID: m.AcknowledgedCostVersionID,
	}, nil
}

func (m *ProviderDiscoveredModel) EtoD() (domainmodel.DiscoveredModel, error) {
	out := domainmodel.DiscoveredModel{
		ID:                        m.ID,
		ProviderID:                m.ProviderID,
		UpstreamModelID:           m.UpstreamModelID,
		Raw:                       json.RawMessage(m.Raw),
		SuggestedModelPublicID:    m.SuggestedModelPublicID,
		ProviderModelID:           m.ProviderModelID,
		FirstSeenAt:               m.FirstSeenAt,
		LastSeenAt:                m.LastSeenAt,
		IgnoredAt:                 m.IgnoredAt,
		AcknowledgedCostVersionID: m.AcknowledgedCostVersionID,
	}
	if isJSONValue(m.ReportedPrice) {
		var p domainmodel.Pricing
		if err := json.Unmarshal(m.ReportedPrice, &p); err != nil {
			return domainmodel.DiscoveredModel{}, err
		}
		out.ReportedPrice = &p
	}
	if isJSONValue(m.ReportedLimits) {
		var l domainmodel.TokenLimits
		if err := json.Unmarshal(m.ReportedLimits, &l); err != nil {
			return domainmodel.DiscoveredModel{}, err
		}
		out.ReportedLimits = &l
	}
	return out, nil
}

func nullableJSON[T any](v *T) (datatypes.JSON, error) {
	if v == nil {
		return nil, nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return datatypes.JSON(raw), nil
}

func isJSONValue(raw datatypes.JSON) bool {
	return len(raw) > 0 && string(raw) != "null"
}
