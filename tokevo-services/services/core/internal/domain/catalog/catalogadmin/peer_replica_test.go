package catalogadmin

import (
	"testing"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
	"tokevo/core/internal/domain/catalog/pricesource"
	"tokevo/core/internal/domain/catalog/routingcost"
)

func peerSource(h *harness) *pricesource.Source {
	return pricesource.New(pricesource.Offerings, offeringprice.NewResolver(reposOf(h.s).Prices))
}

func peerServes(t *testing.T, h *harness, peer *pricesource.Source, id uint) *domainmodel.ProviderModel {
	t.Helper()
	pm := h.s.offerings[id]
	served, err := peer.Select(ctx(), []*domainmodel.ProviderModel{&pm})
	if err != nil {
		t.Fatal(err)
	}
	if served == nil || served.Offering == nil {
		t.Fatalf("the peer served %+v", served)
	}
	return served
}

func TestPeerReplicaChargesANewlyPublishedSell(t *testing.T) {
	h := pricedCutover(t)
	peer := peerSource(h)
	old := peerServes(t, h, peer, 10)
	if old.Pricing.Lines[0].Amount != 100 {
		t.Fatalf("warm: the peer charges %v; want 100", old.Pricing)
	}

	next, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(250), "repriced")
	if err != nil {
		t.Fatal(err)
	}
	got := peerServes(t, h, peer, 10)
	if got.Offering.SellVersionID == nil || *got.Offering.SellVersionID != next.ID {
		t.Fatalf("the peer serves sell version %v; want %d, the one just published", got.Offering.SellVersionID, next.ID)
	}
	if got.Pricing.Lines[0].Amount != 250 {
		t.Fatalf("the peer charges %v; want 250", got.Pricing)
	}
}

func TestPeerReplicaSeesTheCostDecideCostClosed(t *testing.T) {
	h := newHarness(t)
	h.cutover = true
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch"); err != nil {
		t.Fatal(err)
	}
	manual, synced := h.priceChanged(t)
	peer := peerSource(h)
	warm := peerServes(t, h, peer, 10)
	if warm.Offering.CostVersionID == nil || *warm.Offering.CostVersionID != manual.ID {
		t.Fatalf("warm: the peer records cost %v; want the manual %d", warm.Offering.CostVersionID, manual.ID)
	}

	if _, err := h.svc.DecideCost(ctx(), "5", 60, true, SeenCosts{}, "take the new price"); err != nil {
		t.Fatal(err)
	}
	got := peerServes(t, h, peer, 10)
	if got.Offering.CostVersionID == nil || *got.Offering.CostVersionID != synced.ID {
		t.Fatalf("the peer records cost %v; want the synced %d, not the closed manual %d", got.Offering.CostVersionID, synced.ID, manual.ID)
	}
}

func TestPeerReplicaStopsRoutingToAnOfferingWhoseOnlyCostClosed(t *testing.T) {
	h := pricedCutover(t)
	peer := peerSource(h)
	a, b := h.s.offerings[10], h.s.offerings[11]
	candidates := func() []*domainmodel.ProviderModel {
		a, b = h.s.offerings[10], h.s.offerings[11]
		return []*domainmodel.ProviderModel{&a, &b}
	}
	warm, err := peer.Select(ctx(), candidates())
	if err != nil || warm == nil || warm.ID != 10 {
		t.Fatalf("warm: the peer serves %+v, %v; want offering 10", warm, err)
	}
	if err := reposOf(h.s).Prices.CloseCost(ctx(), 10, domainmodel.CostSourceManual, nil, "closed elsewhere"); err != nil {
		t.Fatal(err)
	}
	got, err := peer.Select(ctx(), candidates())
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 11 || !pricesource.Candidate(got) {
		t.Fatalf("the peer serves offering %d (candidate %v); want 11, the priced sibling", got.ID, pricesource.Candidate(got))
	}
}

func TestOfferingsSellPublishMovesTheProjectionRealtimeCharges(t *testing.T) {
	h := pricedCutover(t)
	peer := peerSource(h)
	realtimePick := func() *domainmodel.ProviderModel {
		a, b := h.s.offerings[10], h.s.offerings[11]
		return routingcost.Select(ctx(), []*domainmodel.ProviderModel{&a, &b})
	}
	check := func(step string, wantID uint, want domainmodel.MicroUSD) {
		t.Helper()
		pick := realtimePick()
		if pick == nil || pick.ID != wantID || len(pick.Pricing.Lines) == 0 || pick.Pricing.Lines[0].Amount != want {
			t.Fatalf("%s: realtime picks %+v; want offering %d charged %d", step, pick, wantID, want)
		}
		sold := peerServes(t, h, peer, wantID)
		if domainmodel.PricingHash(sold.Pricing.Lines) != domainmodel.PricingHash(pick.Pricing.Lines) {
			t.Fatalf("%s: realtime charges %v for offering %d; offerings sells it at %v", step, pick.Pricing, wantID, sold.Pricing)
		}
	}
	check("launch", 10, 100)

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(250), "repriced"); err != nil {
		t.Fatal(err)
	}
	check("a new model default", 10, 250)

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(10), prompt(300), "premium"); err != nil {
		t.Fatal(err)
	}
	check("an override on the picked offering", 11, 250)

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(200), "discount"); err != nil {
		t.Fatal(err)
	}
	check("an override on the other offering", 11, 200)
}
