package catalogadmin

import (
	"strings"
	"testing"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func TestPublishPricesAndPublishesEveryModel(t *testing.T) {
	h := newHarness(t)
	suggested := "acme/new"
	h.s.discovered[50] = domainmodel.DiscoveredModel{ID: 50, ProviderID: 72, UpstreamModelID: "new", SuggestedModelPublicID: &suggested}

	models := []PricedModel{{"m", prompt(100)}, {"nowhere", prompt(5)}, {"new", prompt(7)}}
	got, err := h.svc.Publish(ctx(), "5", 72, models, "setup")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Err != nil || got[0].PublicID != "acme/m" || got[2].Err != nil || got[2].PublicID != "acme/new" {
		t.Fatalf("published %+v", got)
	}
	if got[1].Err == nil {
		t.Fatal("a model the provider does not list was published")
	}
	if pm := h.s.offerings[12]; !pm.Active || !samePrice(pm.Pricing, prompt(100)) {
		t.Fatalf("the offering is %+v", pm)
	}
	if pm := h.s.offerings[10]; !samePrice(pm.Pricing, prompt(1)) {
		t.Fatalf("another provider's price changed: %+v", pm.Pricing)
	}
	for _, m := range h.s.models {
		if m.Lifecycle != domainmodel.LifecycleLive {
			t.Fatalf("%s is %s", m.PublicID, m.Lifecycle)
		}
	}
	h.assertMirror(t)

	before := len(*h.events)
	if _, err := h.svc.Publish(ctx(), "5", 72, []PricedModel{models[0], models[2]}, "again"); err != nil {
		t.Fatal(err)
	}
	if again := (*h.events)[before:]; strings.Contains(strings.Join(again, " "), "audit:") {
		t.Fatalf("publishing the same again changed %v", again)
	}
}

func TestPublishChecksEveryPriceFirst(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.Publish(ctx(), "5", 72, []PricedModel{{"m", prompt(100)}, {"m", domainmodel.Pricing{}}}, "setup"); err == nil {
		t.Fatal("a model without a price was accepted")
	}
	if len(*h.events) != 0 {
		t.Fatalf("something was saved: %v", *h.events)
	}
}
