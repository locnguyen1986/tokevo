package dbschema

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"

	"tokevo/core/internal/domain/billing/billingoutbox"
)

type BillingOutbox struct {
	ID      uint      `gorm:"column:id;primarykey"`
	EventID uuid.UUID `gorm:"column:event_id;type:uuid;not null"`

	Kind             string `gorm:"column:kind;size:40;not null"`
	BillingSubjectID string `gorm:"column:billing_subject_id;size:64;not null"`
	SubjectVersion   uint64 `gorm:"column:subject_version;not null"`

	Payload datatypes.JSON `gorm:"column:payload;type:jsonb;not null"`

	Attempts      int        `gorm:"column:attempts;not null"`
	NextAttemptAt time.Time  `gorm:"column:next_attempt_at;not null"`
	LastError     string     `gorm:"column:last_error;type:text;not null"`
	CreatedAt     time.Time  `gorm:"column:created_at;not null"`
	DispatchedAt  *time.Time `gorm:"column:dispatched_at"`
}

func (BillingOutbox) TableName() string { return "billing_outbox" }

func (e *BillingOutbox) EtoD() billingoutbox.Event {
	return billingoutbox.Event{
		EventID:          e.EventID,
		Kind:             billingoutbox.EventKind(e.Kind),
		BillingSubjectID: e.BillingSubjectID,
		SubjectVersion:   e.SubjectVersion,
		Payload:          json.RawMessage(e.Payload),
		Attempts:         e.Attempts,
		NextAttemptAt:    e.NextAttemptAt,
		LastError:        e.LastError,
		CreatedAt:        e.CreatedAt,
		DispatchedAt:     e.DispatchedAt,
	}
}
