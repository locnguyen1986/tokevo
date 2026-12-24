package modelrepo

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/database/transaction"
)

type priceWriter struct {
	name   string
	append func(ctx context.Context, repo *OfferingPriceRepository, f *offeringFixture, from time.Time) error
	close  func(ctx context.Context, repo *OfferingPriceRepository, f *offeringFixture) error
	table  string
}

var priceWriters = []priceWriter{
	{
		name: "cost",
		append: func(ctx context.Context, repo *OfferingPriceRepository, f *offeringFixture, from time.Time) error {
			_, err := repo.AppendCost(ctx, domainmodel.CostVersion{ProviderModelID: f.pm1.ID, Price: priceOf(10), Source: domainmodel.CostSourceManual, EffectiveFrom: from})
			return err
		},
		close: func(ctx context.Context, repo *OfferingPriceRepository, f *offeringFixture) error {
			return repo.CloseCost(ctx, f.pm1.ID, domainmodel.CostSourceManual, nil, "test")
		},
		table: "offering_costs",
	},
	{
		name: "sell",
		append: func(ctx context.Context, repo *OfferingPriceRepository, f *offeringFixture, from time.Time) error {
			_, err := repo.AppendSell(ctx, domainmodel.SellPriceVersion{ModelCatalogID: f.catalog.ID, Price: priceOf(10), EffectiveFrom: from})
			return err
		},
		close: func(ctx context.Context, repo *OfferingPriceRepository, f *offeringFixture) error {
			return repo.CloseSell(ctx, f.catalog.ID, nil, nil, "test")
		},
		table: "model_sell_prices",
	},
}

func errorType(t *testing.T, err error) platformerrors.ErrorType {
	t.Helper()
	var pe *platformerrors.PlatformError
	require.True(t, errors.As(err, &pe), "want a platform error, got %v", err)
	return pe.Type
}

func requireNoInvertedOrOverlapping(t *testing.T, db *gorm.DB, table string) {
	t.Helper()
	var rows []struct {
		EffectiveFrom time.Time
		SupersededAt  *time.Time
	}
	require.NoError(t, db.Raw(`SELECT effective_from, superseded_at FROM `+table+` ORDER BY effective_from, id`).Scan(&rows).Error)
	open := 0
	for i, r := range rows {
		if r.SupersededAt == nil {
			open++
		} else {
			require.False(t, r.SupersededAt.Before(r.EffectiveFrom), "%s version %d ends before it starts", table, i)
		}
		if i > 0 {
			prev := rows[i-1]
			require.NotNil(t, prev.SupersededAt, "%s: an earlier version is still open", table)
			require.False(t, r.EffectiveFrom.Before(*prev.SupersededAt), "%s version %d starts before the previous one ends", table, i)
		}
	}
	require.LessOrEqual(t, open, 1, table)
}

func runHolding(t *testing.T, ctx context.Context, tx *transaction.Database, write func(ctx context.Context) error) (release func(), done <-chan error) {
	t.Helper()
	wrote := make(chan error, 1)
	rel := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		finished <- tx.WithinTransaction(ctx, func(ctx context.Context) error {
			err := write(ctx)
			wrote <- err
			if err != nil {
				return err
			}
			<-rel
			return nil
		})
	}()
	select {
	case err := <-wrote:
		require.NoError(t, err)
	case <-time.After(30 * time.Second):
		t.Fatal("the holding write did not run")
	}
	return func() { close(rel) }, finished
}

func await(t *testing.T, ch <-chan error) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(30 * time.Second):
		t.Fatal("timed out")
		return nil
	}
}

func TestOfferingPriceAppendRechecksAfterWaitingPostgres(t *testing.T) {
	for _, w := range priceWriters {
		t.Run(w.name, func(t *testing.T) {
			f := newOfferingFixture(t)
			pool := extraPool(t, f.db, 4)
			tx := transaction.NewDatabase(pool)
			repo := NewOfferingPriceRepository(tx)
			ctx := context.Background()
			now := time.Now().UTC()
			require.NoError(t, w.append(ctx, repo, f, now.Add(-2*time.Hour)))

			release, holderDone := runHolding(t, ctx, tx, func(ctx context.Context) error {
				return w.append(ctx, repo, f, now.Add(-time.Hour))
			})
			late := make(chan error, 1)
			go func() { late <- w.append(ctx, repo, f, now.Add(-90*time.Minute)) }()
			waitForLockWaiters(t, f.db, 1, "")
			release()
			require.NoError(t, await(t, holderDone))

			err := await(t, late)
			require.Error(t, err)
			require.Equal(t, platformerrors.ErrorTypeValidation, errorType(t, err), "refused as too early: %v", err)
			requireNoInvertedOrOverlapping(t, f.db, w.table)
		})
	}
}

func TestOfferingPriceAppendConflictIsTypedPostgres(t *testing.T) {
	for _, w := range priceWriters {
		for _, withOpen := range []bool{true, false} {
			name := w.name + "/no-open-version"
			if withOpen {
				name = w.name + "/open-version"
			}
			for _, level := range []sql.IsolationLevel{sql.LevelRepeatableRead, sql.LevelSerializable} {
				t.Run(name+"/"+level.String(), func(t *testing.T) {
					f := newOfferingFixture(t)
					pool := extraPool(t, f.db, 4)
					tx := transaction.NewDatabase(pool)
					repo := NewOfferingPriceRepository(tx)
					ctx := context.Background()
					now := time.Now().UTC()
					if withOpen {
						require.NoError(t, w.append(ctx, repo, f, now.Add(-2*time.Hour)))
					}
					var before int
					require.NoError(t, f.db.Raw(`SELECT count(*) FROM `+w.table).Scan(&before).Error)
					err := pool.WithContext(ctx).Transaction(func(stale *gorm.DB) error {
						var n int
						if err := stale.Raw(`SELECT count(*) FROM ` + w.table).Scan(&n).Error; err != nil {
							return err
						}
						if err := w.append(ctx, repo, f, now.Add(-time.Hour)); err != nil {
							return err
						}
						return w.append(transaction.WithTx(ctx, stale), repo, f, now)
					}, &sql.TxOptions{Isolation: level})
					require.Error(t, err)
					require.ErrorIs(t, err, domainmodel.ErrPriceVersionIsolation)
					require.Equal(t, platformerrors.ErrorTypeInternal, errorType(t, err))
					var after int
					require.NoError(t, f.db.Raw(`SELECT count(*) FROM `+w.table).Scan(&after).Error)
					require.Equal(t, before+1, after, "only the other writer's version was written")
					requireNoInvertedOrOverlapping(t, f.db, w.table)
				})
			}
		}
	}
}

func TestOfferingPriceClosedVersionBoundsTheNextPostgres(t *testing.T) {
	for _, w := range priceWriters {
		t.Run(w.name, func(t *testing.T) {
			f := newOfferingFixture(t)
			repo := NewOfferingPriceRepository(f.tx)
			ctx := context.Background()
			now := time.Now().UTC()
			require.NoError(t, w.append(ctx, repo, f, now.Add(-2*time.Hour)))
			require.NoError(t, w.close(ctx, repo, f))

			err := w.append(ctx, repo, f, now.Add(-time.Hour))
			require.Error(t, err, "starts inside the closed version")
			require.Equal(t, platformerrors.ErrorTypeValidation, errorType(t, err))
			require.NoError(t, w.append(ctx, repo, f, time.Now().UTC().Add(time.Hour)), "starts after it ends")

			err = w.close(ctx, repo, f)
			require.Error(t, err, "the open version starts in an hour")
			require.Equal(t, platformerrors.ErrorTypeValidation, errorType(t, err))
			requireNoInvertedOrOverlapping(t, f.db, w.table)
		})
	}
}

func TestOfferingPriceAppendWaitsForCloseAndRechecksPostgres(t *testing.T) {
	for _, w := range priceWriters {
		t.Run(w.name, func(t *testing.T) {
			f := newOfferingFixture(t)
			pool := extraPool(t, f.db, 4)
			tx := transaction.NewDatabase(pool)
			repo := NewOfferingPriceRepository(tx)
			ctx := context.Background()
			now := time.Now().UTC()
			require.NoError(t, w.append(ctx, repo, f, now.Add(-2*time.Hour)))

			release, holderDone := runHolding(t, ctx, tx, func(ctx context.Context) error {
				return w.close(ctx, repo, f)
			})
			late := make(chan error, 1)
			go func() { late <- w.append(ctx, repo, f, now.Add(-time.Hour)) }()
			waitForLockWaiters(t, f.db, 1, "")
			release()
			require.NoError(t, await(t, holderDone))

			err := await(t, late)
			require.Error(t, err)
			require.Equal(t, platformerrors.ErrorTypeValidation, errorType(t, err))
			requireNoInvertedOrOverlapping(t, f.db, w.table)
		})
	}
}

func TestOfferingPriceOwnTransactionHasALockBudgetPostgres(t *testing.T) {
	f := newOfferingFixture(t)
	pool := extraPool(t, f.db, 4)
	tx := transaction.NewDatabase(pool)
	repo := NewOfferingPriceRepository(tx)
	ctx := context.Background()
	w := priceWriters[0]
	now := time.Now().UTC()

	release, holderDone := runHolding(t, ctx, tx, func(ctx context.Context) error {
		return w.append(ctx, repo, f, now.Add(-time.Hour))
	})
	defer func() {
		release()
		require.NoError(t, await(t, holderDone))
	}()
	blocked := make(chan error, 1)
	start := time.Now()
	go func() { blocked <- w.append(ctx, repo, f, now) }()
	err := await(t, blocked)
	require.Error(t, err)
	var pgErr *pgconn.PgError
	require.True(t, errors.As(err, &pgErr), "got %v", err)
	require.Equal(t, "55P03", pgErr.Code)
	require.Less(t, time.Since(start), 20*time.Second)
	var n int
	require.NoError(t, f.db.Raw(`SELECT count(*) FROM offering_costs`).Scan(&n).Error)
	require.Zero(t, n, "only the holder's uncommitted version exists")
}
