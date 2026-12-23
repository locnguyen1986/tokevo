package dbschema

import (
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billing/billingbreaker"
	"tokevo/core/internal/domain/billing/billingroute"
)

type BillingOverageBreaker struct {
	RouteProducer  string `gorm:"column:route_producer;size:64;primaryKey"`
	ProviderKey    string `gorm:"column:provider_key;size:128;primaryKey"`
	PricingVersion string `gorm:"column:pricing_version;size:64;primaryKey"`

	TrippedAt     time.Time `gorm:"column:tripped_at;not null"`
	LastOverageAt time.Time `gorm:"column:last_overage_at;not null"`
	Overages      int64     `gorm:"column:overages;not null"`

	ExcessTotal decimal.Decimal `gorm:"column:excess_total;type:numeric(24,12);not null"`
	Reason      string          `gorm:"column:reason;type:text;not null"`

	ClearedAt *time.Time `gorm:"column:cleared_at"`
	ClearedBy *string    `gorm:"column:cleared_by"`

	CreatedAt time.Time `gorm:"column:created_at;not null"`
	UpdatedAt time.Time `gorm:"column:updated_at;not null"`
}

func (BillingOverageBreaker) TableName() string { return "billing_overage_breakers" }

func (e *BillingOverageBreaker) EtoD() billingbreaker.State {
	return billingbreaker.State{
		Key: billingbreaker.Key{
			Producer:       billingroute.Producer(e.RouteProducer),
			Provider:       e.ProviderKey,
			PricingVersion: e.PricingVersion,
		},
		TrippedAt:     e.TrippedAt,
		Overages:      e.Overages,
		LastOverageAt: e.LastOverageAt,
		ExcessTotal:   e.ExcessTotal,
		Reason:        e.Reason,
		ClearedAt:     e.ClearedAt,
		ClearedBy:     e.ClearedBy,
	}
}
