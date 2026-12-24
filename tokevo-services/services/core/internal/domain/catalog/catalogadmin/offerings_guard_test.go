package catalogadmin

import (
	"strings"
	"testing"
	"time"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
)

func pricedCutover(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.cutover = true
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint{10, 11} {
		if _, err := h.svc.AppendManualCost(ctx(), "5", id, prompt(60), "negotiated"); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func requireConflictNaming(t *testing.T, err error, want string) {
	t.Helper()
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("conflict %q does not name %q", err, want)
	}
}

func TestOfferingsActivatingAnUncostedOfferingConflicts(t *testing.T) {
	h := pricedCutover(t)
	_, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Active: ptrBool(true)}, "enable")
	requireConflictNaming(t, err, "no cost version")
	if h.s.offerings[12].Active {
		t.Fatal("the refused activation was not rolled back")
	}

	if _, err := h.svc.AppendManualCost(ctx(), "5", 12, prompt(60), "negotiated"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Active: ptrBool(true)}, "enable"); err != nil {
		t.Fatalf("a costed offering activates: %v", err)
	}
}

func TestOfferingsResumingAnUncostedOfferingConflicts(t *testing.T) {
	h := pricedCutover(t)
	pm := h.s.offerings[12]
	at := time.Now()
	pm.Active, pm.PausedAt, pm.PausedReason = true, &at, domainmodel.PausedReasonAdmin
	h.s.offerings[12] = pm
	_, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Paused: ptrBool(false)}, "resume")
	requireConflictNaming(t, err, "no cost version")
	if h.s.offerings[12].PausedAt == nil {
		t.Fatal("the refused resume was not rolled back")
	}
}

func TestOfferingsRevertingTheOnlyCostConflictsAndKeepsIt(t *testing.T) {
	h := pricedCutover(t)
	_, err := h.svc.RevertCostToSynced(ctx(), "5", 10, "revert")
	requireConflictNaming(t, err, "no cost version")
	open, err := reposOf(h.s).Prices.OpenCosts(ctx(), []uint{10})
	if err != nil {
		t.Fatal(err)
	}
	if len(open[10]) != 1 || open[10][0].Source != domainmodel.CostSourceManual {
		t.Fatalf("the refused revert closed the cost: %+v", open[10])
	}

	if _, err := reposOf(h.s).Prices.AppendCost(ctx(), domainmodel.CostVersion{ProviderModelID: 10, Price: prompt(50), Source: domainmodel.CostSourceSynced}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.RevertCostToSynced(ctx(), "5", 10, "revert"); err != nil {
		t.Fatalf("a revert onto a synced cost goes through: %v", err)
	}
}

func TestOfferingsASellPriceThatDoesNotBillTheDialectConflicts(t *testing.T) {
	h := pricedCutover(t)
	promptOnly := domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 100, Currency: "USD"}}}
	_, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, promptOnly, "half a price")
	requireConflictNaming(t, err, "does not price every unit")
	if h.s.offerings[10].Pricing.Lines[0].Amount != 100 || len(h.s.offerings[10].Pricing.Lines) != 2 {
		t.Fatalf("the refused price reached the mirror: %v", h.s.offerings[10].Pricing)
	}

	for _, id := range []uint{10, 11, 12} {
		pm := h.s.offerings[id]
		pm.Pricing = promptOnly
		h.s.offerings[id] = pm
	}
	_, err = h.svc.AppendSellPrice(ctx(), "5", 1, nil, promptOnly, "half a price, mirror unchanged")
	requireConflictNaming(t, err, "does not price every unit")
}

func TestOfferingsPausingIgnoresTheLegacyColumn(t *testing.T) {
	h := pricedCutover(t)
	pm := h.s.offerings[11]
	pm.Pricing = domainmodel.Pricing{}
	h.s.offerings[11] = pm
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Active: ptrBool(false)}, "maintenance"); err != nil {
		t.Fatalf("deactivating 10 leaves 11, priced from its versions: %v", err)
	}
	_, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	requireConflictNaming(t, err, "no other eligible offering")
}

func TestOfferingsPausingOntoAnUnpricedSiblingConflicts(t *testing.T) {
	for name, change := range map[string]OfferingChange{
		"pause":      {Paused: ptrBool(true)},
		"deactivate": {Active: ptrBool(false)},
	} {
		t.Run(name, func(t *testing.T) {
			h := pricedCutover(t)
			if err := reposOf(h.s).Prices.CloseCost(ctx(), 11, domainmodel.CostSourceManual, nil, "closed elsewhere"); err != nil {
				t.Fatal(err)
			}
			_, err := h.svc.UpdateOffering(ctx(), "5", 10, change, "maintenance")
			requireConflictNaming(t, err, "sell and cost versions")
			if pm := h.s.offerings[10]; pm.PausedAt != nil || !pm.Active {
				t.Fatal("the refused change was not rolled back")
			}

			if _, err := h.svc.AppendManualCost(ctx(), "5", 11, prompt(60), "negotiated"); err != nil {
				t.Fatal(err)
			}
			if _, err := h.svc.UpdateOffering(ctx(), "5", 10, change, "maintenance"); err != nil {
				t.Fatalf("with 11 priced again, 10 can stop serving: %v", err)
			}
		})
	}
}

func TestOfferingsGoLiveNeedsACostVersion(t *testing.T) {
	h := newHarness(t)
	h.cutover = true
	m := h.s.models[1]
	m.Lifecycle = domainmodel.LifecycleDraft
	h.s.models[1] = m
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "price"); err != nil {
		t.Fatal(err)
	}
	_, _, err := h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleLive, "launch")
	var gl *GoLiveError
	if !errorsAs(err, &gl) || !strings.Contains(strings.Join(gl.Blocks, "|"), "no cost version") {
		t.Fatalf("go-live without costs = %v; want a no-cost block", err)
	}
	for _, id := range []uint{10, 11} {
		if _, err := h.svc.AppendManualCost(ctx(), "5", id, prompt(60), "negotiated"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleLive, "launch"); err != nil {
		t.Fatalf("go-live with costs: %v", err)
	}
}

func TestOfferingsDefaultSellProjectsOntoEveryInheritor(t *testing.T) {
	h := pricedCutover(t)
	pm := h.s.offerings[11]
	pm.Pricing = domainmodel.Pricing{}
	h.s.offerings[11] = pm

	h.svc.previewer = offeringprice.NewPreviewer(&previewUsage{})
	_, ids, err := h.svc.PreviewPrice(ctx(), h.modelID, nil, prompt(250))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(250), "reprice"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint{10, 11, 12} {
		if got := h.s.offerings[id].Pricing; len(got.Lines) == 0 || got.Lines[0].Amount != 250 {
			t.Fatalf("offering %d's projection is %v; want the new default 250", id, got)
		}
	}
	h.assertMirror(t)
	if len(ids) != 3 {
		t.Fatalf("the preview reprices %v; the write projected onto 10, 11 and 12", ids)
	}
}

func TestOfferingsGoLiveProjectsAVersionOnlyRowBeforeItIsRoutable(t *testing.T) {
	h := newHarness(t)
	h.cutover = true
	m := h.s.models[1]
	m.Lifecycle = domainmodel.LifecycleDraft
	h.s.models[1] = m
	for _, id := range []uint{10, 11} {
		if _, err := h.svc.AppendManualCost(ctx(), "5", id, prompt(60), "negotiated"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "price"); err != nil {
		t.Fatal(err)
	}
	pm := h.s.offerings[10]
	pm.Pricing, pm.PricingSource = domainmodel.Pricing{}, domainmodel.PricingSourceSynced
	h.s.offerings[10] = pm

	if _, _, err := h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleLive, "launch"); err != nil {
		t.Fatalf("go-live: %v", err)
	}
	if got := h.s.offerings[10]; len(got.Pricing.Lines) == 0 || got.Pricing.Lines[0].Amount != 100 || got.PricingSource != domainmodel.PricingSourceManual {
		t.Fatalf("the version-only row went live without its projection: %v (%s)", got.Pricing, got.PricingSource)
	}
	h.assertMirror(t)
}

func TestOfferingsKeepTheLegacyMirrorForRollback(t *testing.T) {
	h := pricedCutover(t)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(250), "reprice"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(400), "premium"); err != nil {
		t.Fatal(err)
	}
	h.assertMirror(t)
	if h.s.offerings[10].Pricing.Lines[0].Amount != 250 || h.s.offerings[11].Pricing.Lines[0].Amount != 400 {
		t.Fatalf("legacy column after cutover: 10=%v 11=%v; want 250 and 400", h.s.offerings[10].Pricing, h.s.offerings[11].Pricing)
	}
	h.cutover = false
	if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatalf("after the rollback the mirrored column is billable: %v", err)
	}
}
