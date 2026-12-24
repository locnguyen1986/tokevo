package pricesource_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
)

func shadowRows() []*domainmodel.ProviderModel {
	link := uint(7)
	return []*domainmodel.ProviderModel{
		{ID: 1, ModelCatalogID: uintp(link), ModelPublicID: "acme/x", ProviderOriginalModelID: "x-one", Active: true,
			RoutePosition: intp(2), Pricing: price(1, 2), TokenLimits: &domainmodel.TokenLimits{MaxCompletionTokens: 100}},
		{ID: 2, ModelCatalogID: uintp(link), ModelPublicID: "acme/x", ProviderOriginalModelID: "x-two", Active: true,
			RoutePosition: intp(1), Pricing: price(5, 6), TokenLimits: &domainmodel.TokenLimits{MaxCompletionTokens: 900}},
	}
}

func identityOf(pm *domainmodel.ProviderModel, upstream string) *domainmodel.OfferingIdentity {
	return &domainmodel.OfferingIdentity{Found: true, ModelCatalogID: pm.ModelCatalogID, ModelPublicID: pm.ModelPublicID,
		Upstream: upstream, Active: true, ProviderActive: true, RoutePosition: pm.RoutePosition}
}

func TestShadowCarriesTheProspectiveWinnerForTheHold(t *testing.T) {
	rows := shadowRows()
	one, two := sold(11, price(100, 200), 12, price(50, 60)), sold(21, price(300, 400), 22, price(70, 80))
	src := pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: one, 2: two}})
	got, err := src.Select(context.Background(), rows)
	require.NoError(t, err)
	require.Equal(t, uint(1), got.ID, "legacy serves the cheaper row")
	require.Equal(t, price(1, 2), got.Pricing, "at its legacy price")
	require.Equal(t, uint(11), *got.Offering.SellVersionID, "the producer's own sell version, for the usage comparisons")
	require.Equal(t, price(100, 200), got.Offering.Sell)
	require.Equal(t, uint(12), *got.Offering.CostVersionID, "the producer's own cost version")
	require.NotNil(t, got.Offering.Route, "the route offerings would serve")
	require.Equal(t, uint(2), got.Offering.Route.OfferingID)
	require.Equal(t, price(300, 400), got.Offering.Route.Sell, "at its own sell price")
	require.True(t, got.Offering.Route.SellPriced)
	require.Equal(t, 900, got.Offering.Route.TokenLimits.MaxCompletionTokens, "with its own limits")
	require.Len(t, got.Offering.Holds, 2)

	uncosted := one
	uncosted.CostPriced, uncosted.CostVersionID = false, nil
	src = pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: uncosted, 2: two}})
	got, err = src.Select(context.Background(), shadowRows())
	require.NoError(t, err)
	require.Equal(t, uint(1), got.ID)
	require.False(t, got.Offering.SellPriced, "offerings would not route to the producer: its own side is unpriced")
	require.NotNil(t, got.Offering.Route)
	require.Equal(t, uint(2), got.Offering.Route.OfferingID, "the hold is still quoted at the priced offering offerings would serve")
	require.Equal(t, price(300, 400), got.Offering.Route.Sell)
	require.Len(t, got.Offering.Holds, 1)

	none := two
	none.CostPriced, none.CostVersionID = false, nil
	src = pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: uncosted, 2: none}})
	got, err = src.Select(context.Background(), shadowRows())
	require.NoError(t, err)
	require.Nil(t, got.Offering.Route, "offerings would serve no priced offering: no route to hold at")
}

func TestShadowRouteComparesTheUpstreamToo(t *testing.T) {
	row := func() []*domainmodel.ProviderModel { return shadowRows()[:1] }
	one := sold(11, price(100, 200), 12, price(50, 60))
	one.Identity = identityOf(row()[0], "x-one")
	src := pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: one}})
	before := routeDiffers()
	got, err := src.Select(context.Background(), row())
	require.NoError(t, err)
	require.Equal(t, uint(1), got.ID)
	require.Equal(t, before, routeDiffers(), "same offering, same upstream: a match")

	one.Identity = identityOf(row()[0], "x-one-remapped")
	src = pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: one}})
	got, err = src.Select(context.Background(), row())
	require.NoError(t, err)
	require.Equal(t, uint(1), got.ID)
	require.Equal(t, "x-one", got.ProviderOriginalModelID, "legacy still forwards to the cached upstream")
	require.Equal(t, before+1, routeDiffers(), "offerings would forward to another upstream: differs")
}

func TestShadowSameOfferingRemapLeavesTheUsageComparisonsUnavailable(t *testing.T) {
	row := func() []*domainmodel.ProviderModel { return shadowRows()[:1] }
	repriced := sold(21, price(300, 400), 22, price(70, 80))
	repriced.Identity = identityOf(row()[0], "x-one-v2")
	src := pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: repriced}})
	got, err := src.Select(context.Background(), row())
	require.NoError(t, err)
	require.Equal(t, uint(1), got.ID)
	require.Equal(t, "x-one", got.ProviderOriginalModelID, "legacy forwards to the cached upstream")
	require.NotNil(t, got.Offering.Route, "the prospective hold stays at the fresh route")
	require.Equal(t, uint(1), got.Offering.Route.OfferingID)
	require.Equal(t, price(300, 400), got.Offering.Route.Sell, "at the price offerings would charge after the remap")
	require.Len(t, got.Offering.Holds, 1)
	require.True(t, got.Offering.ProducerChanged, "the read versions are the replacement upstream's, not the producer's")

	same := sold(11, price(100, 200), 12, price(50, 60))
	same.Identity = identityOf(row()[0], "x-one")
	src = pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: same}})
	got, err = src.Select(context.Background(), row())
	require.NoError(t, err)
	require.False(t, got.Offering.ProducerChanged, "same upstream and binding: the producer's own versions")

	same.Identity = nil
	src = pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: same}})
	got, err = src.Select(context.Background(), row())
	require.NoError(t, err)
	require.False(t, got.Offering.ProducerChanged, "no identity read: nothing to compare")

	rebound := sold(11, price(100, 200), 12, price(50, 60))
	rebound.Identity = identityOf(row()[0], "x-one")
	rebound.Identity.ModelPublicID = "acme/other"
	src = pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: rebound}})
	got, err = src.Select(context.Background(), row())
	require.NoError(t, err)
	require.True(t, got.Offering.ProducerChanged, "bound to another key: not the producer's versions")

	gone := sold(11, price(100, 200), 12, price(50, 60))
	gone.Identity = &domainmodel.OfferingIdentity{}
	src = pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: gone}})
	got, err = src.Select(context.Background(), row())
	require.NoError(t, err)
	require.True(t, got.Offering.ProducerChanged, "the offering is gone: the producer's versions are unavailable")

	gone.Identity = identityOf(row()[0], "x-one")
	gone.Identity.Found = false
	src = pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: gone}})
	got, err = src.Select(context.Background(), row())
	require.NoError(t, err)
	require.True(t, got.Offering.ProducerChanged, "not found: the producer's versions are unavailable")
}

func TestShadowRelinkedProducerLeavesTheUsageComparisonsUnavailable(t *testing.T) {
	row := func() []*domainmodel.ProviderModel { return shadowRows()[:1] }
	for name, link := range map[string]*uint{"another model": uintp(8), "no model": nil} {
		relinked := sold(11, price(100, 200), 12, price(50, 60))
		relinked.Identity = identityOf(row()[0], "x-one")
		relinked.Identity.ModelCatalogID = link
		src := pricesource.New(pricesource.Shadow, &fakeResolver{resolved: map[uint]offeringprice.Resolved{1: relinked}})
		got, err := src.Select(context.Background(), row())
		require.NoError(t, err, name)
		require.Equal(t, uint(1), got.ID, name)
		require.Equal(t, "x-one", got.ProviderOriginalModelID, name)
		require.Equal(t, "acme/x", relinked.Identity.ModelPublicID, "%s: the public key is unchanged", name)
		require.True(t, got.Offering.ProducerChanged, "%s: linked to another model, not the producer's versions", name)
	}
}
