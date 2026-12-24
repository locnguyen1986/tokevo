package main

import (
	"context"
	"database/sql"
	"fmt"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/infra/database/repository/catalog/modelrepo"
	"tokevo/core/internal/infra/database/transaction"
)

type priceWriter struct {
	t    tables
	tx   *sql.Tx
	ctx  context.Context
	repo *modelrepo.OfferingPriceRepository
}

func newPriceWriter(ctx context.Context, tx *sql.Tx, t tables) (*priceWriter, error) {
	if _, err := tx.ExecContext(ctx, "SET LOCAL search_path TO "+t.schema); err != nil {
		return nil, fmt.Errorf("set search_path: %w", err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: tx}),
		&gorm.Config{SkipDefaultTransaction: true, Logger: logger.Discard})
	if err != nil {
		return nil, err
	}
	return &priceWriter{
		t:    t,
		tx:   tx,
		ctx:  transaction.WithTx(ctx, gdb),
		repo: modelrepo.NewOfferingPriceRepository(transaction.NewDatabase(gdb)),
	}, nil
}

func (w *priceWriter) catalogID(ref catalogRef) (uint, error) {
	if ref.id != 0 {
		return ref.id, nil
	}
	var id uint
	err := w.tx.QueryRowContext(w.ctx, fmt.Sprintf(`SELECT id FROM %s WHERE public_id = $1`, w.t.mc()), ref.publicID).Scan(&id)
	return id, err
}

func versionPrice(p domainmodel.Pricing) domainmodel.Pricing {
	if p.Lines == nil {
		p.Lines = []domainmodel.PriceLine{}
	}
	return p
}

func costOp(r row, source domainmodel.CostSource, reason string) op {
	p := versionPrice(r.pricing)
	return op{
		desc: fmt.Sprintf("cost %s for offering %d: %s", source, r.id, priceJSON(p)),
		price: func(w *priceWriter) error {
			_, err := w.repo.AppendCost(w.ctx, domainmodel.CostVersion{
				ProviderModelID: r.id, Price: p, Source: source, Reason: reason,
			})
			return err
		},
	}
}

func sellOps(ref catalogRef, offering *uint, p domainmodel.Pricing, reason string) []op {
	target := "default"
	if offering != nil {
		target = fmt.Sprintf("override for offering %d", *offering)
	}
	p = versionPrice(p)
	return []op{{
		desc: fmt.Sprintf("sell %s of %s: %s", target, ref, priceJSON(p)),
		price: func(w *priceWriter) error {
			id, err := w.catalogID(ref)
			if err != nil {
				return err
			}
			_, err = w.repo.AppendSell(w.ctx, domainmodel.SellPriceVersion{
				ModelCatalogID: id, ProviderModelID: offering, Price: p, Reason: reason,
			})
			return err
		},
	}}
}

func closeSellOp(ref catalogRef, offering uint, reason string) op {
	return op{
		desc: fmt.Sprintf("close sell override for offering %d of %s (%s)", offering, ref, reason),
		price: func(w *priceWriter) error {
			id, err := w.catalogID(ref)
			if err != nil {
				return err
			}
			return w.repo.CloseSell(w.ctx, id, &offering, nil, reason)
		},
	}
}
