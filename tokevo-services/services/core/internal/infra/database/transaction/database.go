package transaction

import (
	"context"

	"gorm.io/gorm"
	"tokevo/core/internal/infra/database/gormgen"
)

type TransactionContextKey struct{}

func WithTx(ctx context.Context, tx *gorm.DB) context.Context {
	return context.WithValue(ctx, TransactionContextKey{}, tx)
}

type Database struct {
	db *gorm.DB
}

func (t *Database) GetTx(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(TransactionContextKey{}).(*gorm.DB); ok {
		return tx
	}
	return t.db
}

func (t *Database) GetQuery(ctx context.Context) *gormgen.Query {
	db := t.GetTx(ctx)
	return gormgen.Use(db)
}

func (t *Database) WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	if existing, ok := ctx.Value(TransactionContextKey{}).(*gorm.DB); ok && existing != nil {
		return fn(ctx)
	}
	return t.db.Transaction(func(tx *gorm.DB) error {
		return fn(WithTx(ctx, tx))
	})
}

func NewDatabase(db *gorm.DB) *Database {
	return &Database{db}
}
