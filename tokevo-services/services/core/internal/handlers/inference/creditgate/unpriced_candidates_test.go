package creditgate_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/billing"
)

type stateResolver map[uint]offeringprice.Resolved

func (s stateResolver) ResolveMany(_ context.Context, rows []*domainmodel.ProviderModel) (map[uint]offeringprice.Resolved, error) {
	out := map[uint]offeringprice.Resolved{}
	for _, pm := range rows {
		out[pm.ID] = s[pm.ID]
	}
	return out, nil
}

func textSell(micro domainmodel.MicroUSD) domainmodel.Pricing {
	return domainmodel.Pricing{Lines: []domainmodel.PriceLine{
		{Unit: domainmodel.Per1KPromptTokens, Amount: micro, Currency: "USD"},
		{Unit: domainmodel.Per1KCompletionTokens, Amount: micro, Currency: "USD"},
	}}
}

func TestOfferingsRoutesAroundAnOfferingAWriterLeftUnpriced(t *testing.T) {
	t.Cleanup(func() { pricesource.Install(nil) })
	sv, cv := uint(7), uint(9)
	priced := offeringprice.Resolved{Sell: textSell(3000), SellPriced: true, SellVersionID: &sv, Cost: textSell(1000), CostPriced: true, CostVersionID: &cv}
	first, second := 1, 2
	for name, tc := range map[string]struct {
		row      domainmodel.ProviderModel
		resolved offeringprice.Resolved
	}{
		"provider activated":       {row: domainmodel.ProviderModel{}, resolved: offeringprice.Resolved{}},
		"category changed":         {row: domainmodel.ProviderModel{Category: "image"}, resolved: priced},
		"historical cost accepted": {row: domainmodel.ProviderModel{}, resolved: offeringprice.Resolved{Sell: textSell(3000), SellPriced: true, SellVersionID: &sv}},
	} {
		t.Run(name, func(t *testing.T) {
			unpricedRow := tc.row
			unpricedRow.ID, unpricedRow.ModelPublicID, unpricedRow.Active, unpricedRow.RoutePosition = 1, paidModel, true, &first
			sibling := domainmodel.ProviderModel{ID: 2, ModelPublicID: paidModel, Active: true, RoutePosition: &second}
			pricesource.Install(pricesource.New(pricesource.Offerings, stateResolver{1: tc.resolved, 2: priced}))

			pm, err := pricesource.Current().Select(context.Background(), []*domainmodel.ProviderModel{&unpricedRow, &sibling})
			require.NoError(t, err)
			require.Equal(t, uint(2), pm.ID, "the unpriced first position is not a candidate; its priced sibling serves")
			r := buildRig(t, newPeer(), billing.CeilingAuthority)
			probe := &admitProbe{}
			r.mountProbe("/chat", servedBy(pm), probe)
			rec := r.post(t, "/chat")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			snap, _ := childSnapshot(t, r)
			require.Equal(t, uint(2), snap.PriceRef.OfferingID, "admitted at the sibling's versions")

			alone, err := pricesource.Current().Select(context.Background(), []*domainmodel.ProviderModel{&unpricedRow})
			require.NoError(t, err)
			require.Equal(t, uint(1), alone.ID)
			r = buildRig(t, newPeer(), billing.CeilingAuthority)
			probe = &admitProbe{}
			r.mountProbe("/chat", servedBy(alone), probe)
			rec = r.post(t, "/chat")
			require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "no priced sibling: the standard unpriced refusal; body %s", rec.Body.String())
			require.Empty(t, r.attempts.providers(), "no provider is contacted")
		})
	}
}

func servedBy(pm *domainmodel.ProviderModel) func(*gin.Context) creditgate.Request {
	return withPrices(paidModel, creditgate.OfferingPricesOf(pm))
}
