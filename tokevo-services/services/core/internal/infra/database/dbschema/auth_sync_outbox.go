package dbschema

import (
	"encoding/json"
	"time"

	"gorm.io/datatypes"

	"tokevo/core/internal/domain/people/authsync"
	"tokevo/core/internal/infra/database"
)

func init() {
	database.RegisterSchemaForAutoMigrate(AuthSyncOutbox{})
}

type AuthSyncOutbox struct {
	ID            uint           `gorm:"primarykey"`
	Kind          string         `gorm:"size:40;not null"`
	Payload       datatypes.JSON `gorm:"type:jsonb;not null;default:'{}'::jsonb"`
	Attempts      int            `gorm:"not null;default:0"`
	NextAttemptAt time.Time      `gorm:"not null;default:now();index:idx_auth_sync_outbox_pending,where:dispatched_at IS NULL"`
	LastError     string         `gorm:"type:text;not null;default:''"`
	CreatedAt     time.Time      `gorm:"not null;default:now()"`
	DispatchedAt  *time.Time
}

func (AuthSyncOutbox) TableName() string {
	return "auth_sync_outbox"
}

func (e *AuthSyncOutbox) EtoD() authsync.Event {
	return authsync.Event{
		ID:            e.ID,
		Kind:          authsync.EventKind(e.Kind),
		Payload:       json.RawMessage(e.Payload),
		Attempts:      e.Attempts,
		NextAttemptAt: e.NextAttemptAt,
		LastError:     e.LastError,
		CreatedAt:     e.CreatedAt,
		DispatchedAt:  e.DispatchedAt,
	}
}
