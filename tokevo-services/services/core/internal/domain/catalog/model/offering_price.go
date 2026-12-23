package model

import (
	"context"
	"errors"
	"time"
)

type CostSource string

const (
	CostSourceLegacy CostSource = "legacy"
	CostSourceSynced CostSource = "synced"
	CostSourceManual CostSource = "manual"
)

func (s CostSource) Valid() bool {
	return s == CostSourceLegacy || s == CostSourceSynced || s == CostSourceManual
}

type CostVersion struct {
	ID              uint
	ProviderModelID uint
	Price           Pricing
	Source          CostSource
	EffectiveFrom   time.Time
	SupersededAt    *time.Time
	CreatedBy       *uint
	Reason          string
}

type SellPriceVersion struct {
	ID              uint
	ModelCatalogID  uint
	ProviderModelID *uint
	Price           Pricing
	EffectiveFrom   time.Time
	SupersededAt    *time.Time
	CreatedBy       *uint
	Reason          string
}

var ErrNoOpenVersion = errors.New("no open price version")

var ErrPriceVersionConflict = errors.New("price version changed concurrently")

var ErrPriceVersionIsolation = errors.New("price versions need a READ COMMITTED transaction")

type OfferingPriceRepository interface {
	AppendCost(ctx context.Context, v CostVersion) (CostVersion, error)
	CloseCost(ctx context.Context, providerModelID uint, source CostSource, by *uint, reason string) error
	OpenCosts(ctx context.Context, providerModelIDs []uint) (map[uint][]CostVersion, error)
	CostHistory(ctx context.Context, providerModelID uint) ([]CostVersion, error)

	AppendSell(ctx context.Context, v SellPriceVersion) (SellPriceVersion, error)
	CloseSell(ctx context.Context, modelCatalogID uint, providerModelID *uint, by *uint, reason string) error
	OpenSells(ctx context.Context, modelCatalogIDs []uint) (map[uint][]SellPriceVersion, error)
	SellHistory(ctx context.Context, modelCatalogID uint) ([]SellPriceVersion, error)
}
