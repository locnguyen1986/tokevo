package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/database/transaction"
)

const (
	syncLockTimeout      = "5s"
	syncStatementTimeout = "30s"
)

type SyncTx struct {
	db *transaction.Database
}

var _ model.CatalogTx = (*SyncTx)(nil)

func NewSyncTx(db *transaction.Database) *SyncTx {
	return &SyncTx{db: db}
}

func (t *SyncTx) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	return readCommitted(ctx, t.db, fn)
}

func readCommitted(ctx context.Context, db *transaction.Database, fn func(ctx context.Context) error) error {
	if outer, ok := ctx.Value(transaction.TransactionContextKey{}).(*gorm.DB); ok && outer != nil {
		var level string
		if err := outer.WithContext(ctx).Raw("SHOW transaction_isolation").Scan(&level).Error; err != nil {
			return fmt.Errorf("catalog sync: read the transaction isolation: %w", err)
		}
		if level != "read committed" {
			return fmt.Errorf("%w (the outer transaction is %s)", model.ErrCatalogTxIsolation, level)
		}
		return busy(ctx, fn(ctx))
	}
	err := db.GetTx(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, stmt := range []string{
			"SET LOCAL lock_timeout = '" + syncLockTimeout + "'",
			"SET LOCAL statement_timeout = '" + syncStatementTimeout + "'",
		} {
			if err := tx.Exec(stmt).Error; err != nil {
				return fmt.Errorf("catalog sync: bound the transaction: %w", err)
			}
		}
		return fn(transaction.WithTx(ctx, tx))
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return busy(ctx, err)
}

func busy(ctx context.Context, err error) error {
	if err == nil || ctx.Err() != nil {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "55P03" || pgErr.Code == "57014") {
		return fmt.Errorf("%w: %w", model.ErrCatalogBusy, err)
	}
	return err
}
