package infrastructure

import (
	"context"
	"errors"
	"testing"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/catalog/catalogadmin"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
	"tokevo/core/internal/domain/platform/query"
)

type oneOffering struct{ model.ProviderModelRepository }

func (oneOffering) FindByFilter(context.Context, model.ProviderModelFilter, *query.Pagination) ([]*model.ProviderModel, error) {
	return []*model.ProviderModel{{ID: 10}}, nil
}

var errReachedWrite = errors.New("reached the cost write")

type stopAtWrite struct{}

func (stopAtWrite) Do(context.Context, func(context.Context, catalogadmin.Repos) error) error {
	return errReachedWrite
}

type noPrices struct{}

func (noPrices) ResolveMany(context.Context, []*model.ProviderModel) (map[uint]offeringprice.Resolved, error) {
	return nil, nil
}

func TestProvideCatalogAdminServiceOpensCostEditsOnlyUnderOfferings(t *testing.T) {
	t.Cleanup(func() { pricesource.Install(nil) })
	svc := ProvideCatalogAdminService(catalogadmin.Repos{Offerings: oneOffering{}}, stopAtWrite{}, nil, nil, nil, nil)
	price := model.Pricing{Lines: []model.PriceLine{
		{Unit: model.Per1KPromptTokens, Amount: 40, Currency: "USD"},
		{Unit: model.Per1KCompletionTokens, Amount: 40, Currency: "USD"},
	}}
	edit := func() error {
		_, err := svc.AppendManualCost(context.Background(), "5", 10, price, "negotiated")
		return err
	}

	for _, src := range []*pricesource.Source{nil, pricesource.New(pricesource.Legacy, noPrices{}), pricesource.New(pricesource.Shadow, noPrices{})} {
		pricesource.Install(src)
		if err := edit(); !platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict) {
			t.Fatalf("mode %s: cost edit error %v; want a conflict", src.Mode(), err)
		}
	}

	pricesource.Install(pricesource.New(pricesource.Offerings, noPrices{}))
	if err := edit(); !errors.Is(err, errReachedWrite) {
		t.Fatalf("offerings: cost edit error %v; want it to reach the write", err)
	}

	pricesource.Install(pricesource.New(pricesource.Legacy, noPrices{}))
	if err := edit(); !platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict) {
		t.Fatalf("rollback to legacy: cost edit error %v; want a conflict", err)
	}
}
