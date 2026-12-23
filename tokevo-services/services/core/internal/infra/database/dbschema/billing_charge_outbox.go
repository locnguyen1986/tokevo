package dbschema

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingcharge"
)

type BillingChargeOutbox struct {
	ExecutionID      uuid.UUID `gorm:"column:execution_id;type:uuid;primaryKey"`
	ChargeEventID    uuid.UUID `gorm:"column:charge_event_id;type:uuid;not null"`
	BillingSubjectID string    `gorm:"column:billing_subject_id;size:64;not null"`

	Resolution string `gorm:"column:resolution;size:24;not null"`

	Envelope datatypes.JSON `gorm:"column:envelope;type:jsonb;not null"`

	FenceToken int64 `gorm:"column:fence_token;not null"`

	Attempts      int       `gorm:"column:attempts;not null"`
	NextAttemptAt time.Time `gorm:"column:next_attempt_at;not null"`
	LastError     string    `gorm:"column:last_error;type:text;not null"`

	DispatchedAt *time.Time `gorm:"column:dispatched_at"`

	ClaimedBy       *string    `gorm:"column:claimed_by;size:128"`
	ClaimUntil      *time.Time `gorm:"column:claim_until"`
	ClaimGeneration int64      `gorm:"column:claim_generation;not null"`

	DeadLetteredAt   *time.Time `gorm:"column:dead_lettered_at"`
	DeadLetterReason string     `gorm:"column:dead_letter_reason;type:text;not null"`

	CreatedAt time.Time `gorm:"column:created_at;not null"`
}

func (BillingChargeOutbox) TableName() string { return "billing_charge_outbox" }

func (e *BillingChargeOutbox) EtoD() (billingcharge.Row, error) {
	env, err := billingcharge.DecodeEnvelope(e.Envelope)
	if err != nil {
		return billingcharge.Row{}, err
	}
	return billingcharge.Row{
		ExecutionID:      e.ExecutionID,
		ChargeEventID:    e.ChargeEventID,
		BillingSubjectID: e.BillingSubjectID,
		Resolution:       billingcontract.SettlementResolution(e.Resolution),
		FenceToken:       e.FenceToken,
		Envelope:         env,
		Attempts:         e.Attempts,
		NextAttemptAt:    e.NextAttemptAt,
		LastError:        e.LastError,
		DispatchedAt:     e.DispatchedAt,
		DeadLetteredAt:   e.DeadLetteredAt,
		DeadLetterReason: e.DeadLetterReason,
		ClaimedBy:        e.ClaimedBy,
		ClaimUntil:       e.ClaimUntil,
		ClaimGeneration:  e.ClaimGeneration,
		CreatedAt:        e.CreatedAt,
	}, nil
}
