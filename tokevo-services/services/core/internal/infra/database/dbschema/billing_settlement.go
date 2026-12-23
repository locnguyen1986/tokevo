package dbschema

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/datatypes"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingsettle"
)

type BillingSettlementResolution struct {
	ExecutionID   uuid.UUID  `gorm:"column:execution_id;type:uuid;primaryKey"`
	ChargeEventID *uuid.UUID `gorm:"column:charge_event_id;type:uuid"`

	Resolution string `gorm:"column:resolution;size:24;not null"`

	RatedActualKnown bool   `gorm:"column:rated_actual_known;not null"`
	EvidenceKind     string `gorm:"column:evidence_kind;size:16;not null"`

	RatedActual      decimal.Decimal  `gorm:"column:rated_actual;type:numeric(24,12);not null"`
	CustomerCharge   decimal.Decimal  `gorm:"column:customer_charge;type:numeric(24,12);not null"`
	AuthorizedAmount decimal.Decimal  `gorm:"column:authorized_amount;type:numeric(24,12);not null"`
	LossKind         string           `gorm:"column:loss_kind;size:16;not null"`
	LossAmount       *decimal.Decimal `gorm:"column:loss_amount;type:numeric(24,12)"`
	LossEstimate     *decimal.Decimal `gorm:"column:loss_estimate;type:numeric(24,12)"`
	ExposureBound    *decimal.Decimal `gorm:"column:exposure_bound;type:numeric(24,12)"`

	ReleaseReason           string `gorm:"column:release_reason;size:64;not null"`
	Currency                string `gorm:"column:currency;size:3;not null"`
	PricingVersion          string `gorm:"column:pricing_version;size:64;not null"`
	SettlementPolicyVersion string `gorm:"column:settlement_policy_version;size:64;not null"`

	FenceToken     int64     `gorm:"column:fence_token;not null"`
	OperationEpoch time.Time `gorm:"column:operation_epoch;not null"`
	OccurredAt     time.Time `gorm:"column:occurred_at;not null"`
	CreatedAt      time.Time `gorm:"column:created_at;not null"`
}

func (BillingSettlementResolution) TableName() string { return "billing_settlement_resolutions" }

func (e *BillingSettlementResolution) EtoD() billingsettle.Resolution {
	return billingsettle.Resolution{
		ExecutionID:   e.ExecutionID,
		ChargeEventID: e.ChargeEventID,
		Kind:          billingcontract.SettlementResolution(e.Resolution),
		Money: billingsettle.Money{
			RatedActualKnown: e.RatedActualKnown,
			EvidenceKind:     billingcontract.EvidenceKind(e.EvidenceKind),
			RatedActual:      e.RatedActual,
			CustomerCharge:   e.CustomerCharge,
			AuthorizedAmount: e.AuthorizedAmount,
			LossKind:         billingcontract.LossKind(e.LossKind),
			LossAmount:       orZero(e.LossAmount),
			LossEstimate:     orZero(e.LossEstimate),
			ExposureBound:    orZero(e.ExposureBound),
		},
		ReleaseReason:           e.ReleaseReason,
		Currency:                e.Currency,
		PricingVersion:          e.PricingVersion,
		SettlementPolicyVersion: e.SettlementPolicyVersion,
		FenceToken:              e.FenceToken,
		OperationEpoch:          e.OperationEpoch,
		OccurredAt:              e.OccurredAt,
		CreatedAt:               e.CreatedAt,
	}
}

func DtoEBillingSettlementResolution(r billingsettle.Resolution) BillingSettlementResolution {
	out := BillingSettlementResolution{
		ExecutionID:             r.ExecutionID,
		ChargeEventID:           r.ChargeEventID,
		Resolution:              string(r.Kind),
		RatedActualKnown:        r.Money.RatedActualKnown,
		EvidenceKind:            string(r.Money.EvidenceKind),
		RatedActual:             r.Money.RatedActual,
		CustomerCharge:          r.Money.CustomerCharge,
		AuthorizedAmount:        r.Money.AuthorizedAmount,
		LossKind:                string(r.Money.LossKind),
		ReleaseReason:           r.ReleaseReason,
		Currency:                r.Currency,
		PricingVersion:          r.PricingVersion,
		SettlementPolicyVersion: r.SettlementPolicyVersion,
		FenceToken:              r.FenceToken,
		OperationEpoch:          r.OperationEpoch,
		OccurredAt:              r.OccurredAt,
		CreatedAt:               r.CreatedAt,
	}
	switch r.Money.LossKind {
	case billingcontract.LossRealized:
		v := r.Money.LossAmount
		out.LossAmount = &v
	case billingcontract.LossEstimated:
		v := r.Money.LossEstimate
		out.LossEstimate = &v
	case billingcontract.LossExposureOnly:
		v := r.Money.ExposureBound
		out.ExposureBound = &v
	default:
	}
	return out
}

type BillingShadowObservation struct {
	ExecutionID      uuid.UUID `gorm:"column:execution_id;type:uuid;primaryKey"`
	BillingSubjectID string    `gorm:"column:billing_subject_id;size:64;not null"`
	AdmissionKind    string    `gorm:"column:admission_kind;size:24;not null"`
	RouteProducer    string    `gorm:"column:route_producer;size:64;not null"`
	ProviderKey      string    `gorm:"column:provider_key;size:128;not null"`

	RatedActualKnown bool            `gorm:"column:rated_actual_known;not null"`
	RatedActual      decimal.Decimal `gorm:"column:rated_actual;type:numeric(24,12);not null"`
	WouldHaveCharged decimal.Decimal `gorm:"column:would_have_charged;type:numeric(24,12);not null"`

	Currency                string    `gorm:"column:currency;size:3;not null"`
	PricingVersion          string    `gorm:"column:pricing_version;size:64;not null"`
	SettlementPolicyVersion string    `gorm:"column:settlement_policy_version;size:64;not null"`
	ObservedAt              time.Time `gorm:"column:observed_at;not null"`
}

func (BillingShadowObservation) TableName() string { return "billing_shadow_observations" }

func DtoEBillingShadowObservation(o billingsettle.Observation) BillingShadowObservation {
	return BillingShadowObservation{
		ExecutionID:             o.ExecutionID,
		BillingSubjectID:        o.BillingSubjectID,
		AdmissionKind:           string(o.AdmissionKind),
		RouteProducer:           o.RouteProducer,
		ProviderKey:             o.ProviderKey,
		RatedActualKnown:        o.RatedActualKnown,
		RatedActual:             o.RatedActual,
		WouldHaveCharged:        o.WouldHaveCharged,
		Currency:                o.Currency,
		PricingVersion:          o.PricingVersion,
		SettlementPolicyVersion: o.SettlementPolicyVersion,
		ObservedAt:              o.ObservedAt,
	}
}

type BillingSettlementRepair struct {
	ID          int64          `gorm:"column:id;primaryKey;autoIncrement"`
	ExecutionID uuid.UUID      `gorm:"column:execution_id;type:uuid;not null"`
	Action      string         `gorm:"column:action;size:32;not null"`
	Actor       string         `gorm:"column:actor;size:128;not null"`
	Reason      string         `gorm:"column:reason;type:text;not null"`
	BeforeState datatypes.JSON `gorm:"column:before_state;type:jsonb;not null"`
	CreatedAt   time.Time      `gorm:"column:created_at;not null"`
}

func (BillingSettlementRepair) TableName() string { return "billing_settlement_repairs" }

type BillingReconcileWatermark struct {
	ID                   bool       `gorm:"column:id;primaryKey"`
	WatermarkSettledAt   time.Time  `gorm:"column:watermark_settled_at;not null"`
	WatermarkExecutionID *uuid.UUID `gorm:"column:watermark_execution_id;type:uuid"`
	LastRunAt            *time.Time `gorm:"column:last_run_at"`
	LastChecked          int64      `gorm:"column:last_checked;not null"`
	LastInconsistent     int64      `gorm:"column:last_inconsistent;not null"`
	UpdatedAt            time.Time  `gorm:"column:updated_at;not null"`
}

func (BillingReconcileWatermark) TableName() string { return "billing_reconcile_watermark" }

func orZero(v *decimal.Decimal) decimal.Decimal {
	if v == nil {
		return decimal.Zero
	}
	return *v
}

type BillingBreakerWork struct {
	ExecutionID uuid.UUID `gorm:"column:execution_id;type:uuid;primaryKey"`
	ChildSeq    int       `gorm:"column:child_seq;primaryKey"`

	RouteProducer  string          `gorm:"column:route_producer;size:64;not null"`
	ProviderKey    string          `gorm:"column:provider_key;size:128;not null"`
	PricingVersion string          `gorm:"column:pricing_version;size:64;not null"`
	Excess         decimal.Decimal `gorm:"column:excess;type:numeric(24,12);not null"`
	Reason         string          `gorm:"column:reason;type:text;not null"`

	Attempts      int        `gorm:"column:attempts;not null"`
	NextAttemptAt time.Time  `gorm:"column:next_attempt_at;not null"`
	LastError     string     `gorm:"column:last_error;type:text;not null"`
	CompletedAt   *time.Time `gorm:"column:completed_at"`
	CreatedAt     time.Time  `gorm:"column:created_at;not null"`
}

func (BillingBreakerWork) TableName() string { return "billing_breaker_work" }
