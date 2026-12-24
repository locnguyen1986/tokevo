package catalog

import (
	"context"
	"errors"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/catalog/catalogadmin"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/database/transaction"
)

type UnitOfWork struct {
	db    *transaction.Database
	repos catalogadmin.Repos
}

var _ catalogadmin.UnitOfWork = (*UnitOfWork)(nil)

func NewUnitOfWork(db *transaction.Database, repos catalogadmin.Repos) *UnitOfWork {
	return &UnitOfWork{db: db, repos: repos}
}

func (u *UnitOfWork) Do(ctx context.Context, fn func(context.Context, catalogadmin.Repos) error) error {
	err := readCommitted(ctx, u.db, func(ctx context.Context) error {
		return fn(ctx, u.repos)
	})
	switch {
	case errors.Is(err, model.ErrCatalogBusy):
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeConflict,
			"the catalog is busy with another change; retry", err, "6d2b8f41-a7c3-4e95-8b10-f3c9e2d4a576")
	case errors.Is(err, model.ErrCatalogTxIsolation):
		return platformerrors.NewError(ctx, platformerrors.LayerRepository, platformerrors.ErrorTypeInternal,
			"catalog admin writes need a READ COMMITTED transaction", err, "a1e7c3d9-5f20-4b86-9c4e-0d8b2a6f1e37")
	}
	return err
}
