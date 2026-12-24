package runtime

import (
	"context"
	"sync/atomic"
	"testing"

	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
)

type countingPrices struct {
	model.OfferingPriceRepository
	reads atomic.Int64
}

func (c *countingPrices) OpenSells(context.Context, []uint) (map[uint][]model.SellPriceVersion, error) {
	c.reads.Add(1)
	return map[uint][]model.SellPriceVersion{}, nil
}

func (c *countingPrices) OpenCosts(context.Context, []uint) (map[uint][]model.CostVersion, error) {
	c.reads.Add(1)
	return map[uint][]model.CostVersion{}, nil
}

func TestPriceResolverReadsTheStoreOnEveryResolve(t *testing.T) {
	prices := &countingPrices{}
	resolver := offeringprice.NewResolver(prices)
	catalogID := uint(3)
	pm := &model.ProviderModel{ID: 7, ModelCatalogID: &catalogID}
	ctx := context.Background()

	if _, err := resolver.Resolve(ctx, pm); err != nil {
		t.Fatal(err)
	}
	first := prices.reads.Load()
	if _, err := resolver.Resolve(ctx, pm); err != nil {
		t.Fatal(err)
	}
	if got := prices.reads.Load(); got != 2*first {
		t.Fatalf("the second resolve made %d reads in all, want %d: something cached the first", got, 2*first)
	}
}
