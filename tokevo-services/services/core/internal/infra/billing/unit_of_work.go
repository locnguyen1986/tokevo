package billing

import (
	"context"
	"time"

	"github.com/google/uuid"

	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/infra/database/transaction"
)

type UnitOfWork struct {
	db *transaction.Database
}

var _ billingattempt.UnitOfWork = (*UnitOfWork)(nil)

func NewUnitOfWork(db *transaction.Database) *UnitOfWork {
	return &UnitOfWork{db: db}
}

func (u *UnitOfWork) Within(ctx context.Context, fn func(context.Context) error) error {
	return u.db.WithinTransaction(ctx, fn)
}

func (u *UnitOfWork) InTransaction(ctx context.Context) bool {
	if u == nil || u.db == nil {
		return false
	}
	return u.db.GetTx(ctx) != u.db.GetTx(context.Background())
}

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

type UUIDSource struct{}

func (UUIDSource) NewUUID() uuid.UUID { return uuid.New() }
