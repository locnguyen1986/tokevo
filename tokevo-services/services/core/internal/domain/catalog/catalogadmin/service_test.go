package catalogadmin

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"tokevo/contract/utils/platformerrors"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
)

type harness struct {
	svc       *Service
	s         *store
	events    *[]string
	cutover   bool
	modelID   uint
	offerings []uint
}

func prompt(amount domainmodel.MicroUSD) domainmodel.Pricing {
	return domainmodel.Pricing{Lines: []domainmodel.PriceLine{
		{Unit: domainmodel.Per1KPromptTokens, Amount: amount, Currency: "USD"},
		{Unit: domainmodel.Per1KCompletionTokens, Amount: amount, Currency: "USD"},
	}}
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	events := &[]string{}
	s := newStore(events)
	h := &harness{s: s, events: events, modelID: 1, offerings: []uint{10, 11, 12}}
	live := true
	s.models[1] = domainmodel.ModelCatalog{ID: 1, PublicID: "acme/m", ModelDisplayName: "M", Lifecycle: domainmodel.LifecycleLive, Active: &live}
	modelID := uint(1)
	for i, id := range h.offerings {
		pos := i + 1
		s.offerings[id] = domainmodel.ProviderModel{
			ID: id, ProviderID: uint(70 + i), ModelCatalogID: &modelID, ModelPublicID: "acme/m",
			ModelDisplayName: "M", ProviderOriginalModelID: "m", Active: id != 12, RoutePosition: &pos,
			PricingSource: domainmodel.PricingSourceSynced, Pricing: prompt(1),
		}
	}
	providers := fakeProviders{}
	for i := range h.offerings {
		providers[uint(70+i)] = &domainmodel.Provider{ID: uint(70 + i), Active: true, Kind: domainmodel.ProviderCustom, DisplayName: "P"}
	}
	h.svc = NewService(Deps{
		Repos: reposOf(s), UnitOfWork: fakeUoW{s}, Audit: fakeAudit{events},
		Invalidate:       func() { *events = append(*events, "invalidate") },
		Providers:        providers,
		Aliases:          fakeAliases{"taken-alias": "acme/other"},
		Previewer:        offeringprice.NewPreviewer(nil),
		CostEditsAllowed: func() bool { return h.cutover },
		NewPublicID:      func() (string, error) { return "pmdl_new", nil },
	})
	return h
}

func ctx() context.Context { return context.Background() }

func uptr(v uint) *uint { return &v }

func (h *harness) assertMirror(t *testing.T) {
	t.Helper()
	var offerings []*domainmodel.ProviderModel
	for _, pm := range h.s.offerings {
		cp := pm
		offerings = append(offerings, &cp)
	}
	resolved, err := offeringprice.Load(ctx(), reposOf(h.s).Prices, offerings)
	if err != nil {
		t.Fatal(err)
	}
	for _, pm := range offerings {
		r := resolved[pm.ID]
		if !r.SellPriced {
			continue
		}
		want := r.Sell
		if domainmodel.PricingHash(pm.Pricing.Lines) != domainmodel.PricingHash(want.Lines) {
			t.Fatalf("offering %d mirrors %+v; its resolved sell price is %+v", pm.ID, pm.Pricing, want)
		}
		if pm.PricingSource != domainmodel.PricingSourceManual {
			t.Fatalf("offering %d mirror is not marked manual", pm.ID)
		}
	}
}

func (h *harness) openLegacy(id uint) *domainmodel.CostVersion {
	for i := range h.s.costs {
		c := h.s.costs[i]
		if c.ProviderModelID == id && c.Source == domainmodel.CostSourceLegacy && c.SupersededAt == nil {
			return &c
		}
	}
	return nil
}

func requireType(t *testing.T, err error, typ platformerrors.ErrorType) {
	t.Helper()
	if !platformerrors.IsErrorType(err, typ) {
		t.Fatalf("error %v; want type %s", err, typ)
	}
}

func TestMirrorFollowsEverySellPriceWrite(t *testing.T) {
	h := newHarness(t)

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch"); err != nil {
		t.Fatal(err)
	}
	h.assertMirror(t)
	for _, id := range h.offerings {
		if got := h.s.offerings[id].Pricing; len(got.Lines) != 2 || got.Lines[0].Amount != 100 {
			t.Fatalf("offering %d mirrors %+v after the default; want 100", id, got)
		}
	}

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(300), "premium"); err != nil {
		t.Fatal(err)
	}
	h.assertMirror(t)

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(150), "reprice"); err != nil {
		t.Fatal(err)
	}
	h.assertMirror(t)
	if h.s.offerings[10].Pricing.Lines[0].Amount != 150 || h.s.offerings[12].Pricing.Lines[0].Amount != 150 ||
		h.s.offerings[11].Pricing.Lines[0].Amount != 300 {
		t.Fatalf("after the new default: 10=%v 11=%v 12=%v; want 150, 300, 150",
			h.s.offerings[10].Pricing, h.s.offerings[11].Pricing, h.s.offerings[12].Pricing)
	}

	if _, err := h.svc.CloseSellOverride(ctx(), "5", 11, "back to default"); err != nil {
		t.Fatal(err)
	}
	h.assertMirror(t)
	if h.s.offerings[11].Pricing.Lines[0].Amount != 150 {
		t.Fatalf("after closing the override offering 11 mirrors %v; want 150", h.s.offerings[11].Pricing)
	}

	if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Active: ptrBool(true)}, "enable"); err != nil {
		t.Fatal(err)
	}
	h.assertMirror(t)
}

func ptrBool(v bool) *bool { return &v }

func TestCloseSellOverrideWithNoOverrideConflicts(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.CloseSellOverride(ctx(), "5", 10, "nothing")
	requireType(t, err, platformerrors.ErrorTypeConflict)
}

func TestAppendSellPriceChecksTheExpectedOpenVersion(t *testing.T) {
	h := newHarness(t)
	def, err := h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, nil, uptr(0), nil, prompt(100), "launch")
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, nil, uptr(0), nil, prompt(110), "stale: one is open")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	_, err = h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, uptr(11), uptr(def.ID), nil, prompt(300), "wrong target")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	ov, err := h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, uptr(11), uptr(0), nil, prompt(300), "premium")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, nil, uptr(def.ID), nil, prompt(150), "reprice"); err != nil {
		t.Fatal(err)
	}
	_, err = h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, nil, uptr(def.ID), nil, prompt(120), "automated")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if h.s.offerings[10].Pricing.Lines[0].Amount != 150 {
		t.Fatalf("a refused write changed the mirror: %v", h.s.offerings[10].Pricing)
	}
	if _, err := h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, uptr(11), uptr(ov.ID), nil, prompt(310), "override"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, nil, nil, nil, prompt(160), "unchecked"); err != nil {
		t.Fatal(err)
	}
}

func TestCloseSellOverrideChecksTheExpectedOpenVersion(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch"); err != nil {
		t.Fatal(err)
	}
	a, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(300), "premium")
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(310), "premium, revised")
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.svc.CloseSellOverrideIfOpen(ctx(), "5", 11, uptr(a.ID), "back to default")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "changed since it was read") {
		t.Fatalf("got %v; want the stale-version conflict", err)
	}
	if got := h.s.offerings[11].Pricing.Lines[0].Amount; got != 310 {
		t.Fatalf("a stale close moved offering 11 to %d; want 310", got)
	}
	if id, _ := openSellVersionID(ctx(), reposOf(h.s), 1, uptr(11)); id != b.ID {
		t.Fatalf("a stale close left open version %d; want %d", id, b.ID)
	}
	if _, err := h.svc.CloseSellOverrideIfOpen(ctx(), "5", 11, uptr(b.ID), "back to default"); err != nil {
		t.Fatal(err)
	}
	if got := h.s.offerings[11].Pricing.Lines[0].Amount; got != 100 {
		t.Fatalf("after the close offering 11 mirrors %d; want 100", got)
	}
	_, err = h.svc.CloseSellOverrideIfOpen(ctx(), "5", 11, uptr(b.ID), "again")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "changed since it was read") {
		t.Fatalf("got %v; want the stale-version conflict", err)
	}
}

func TestSellPriceBeforeCutoverAppendsLegacyCosts(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch"); err != nil {
		t.Fatal(err)
	}
	for _, id := range h.offerings {
		c := h.openLegacy(id)
		if c == nil || c.Price.Lines[0].Amount != 100 || c.CreatedBy == nil || *c.CreatedBy != 5 {
			t.Fatalf("offering %d open legacy cost %+v; want 100 by user 5", id, c)
		}
	}
	before := len(h.s.costs)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(100), "same price"); err != nil {
		t.Fatal(err)
	}
	if len(h.s.costs) != before {
		t.Fatalf("an unchanged sell price appended %d cost versions", len(h.s.costs)-before)
	}

	h.cutover = true
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(500), "after cutover"); err != nil {
		t.Fatal(err)
	}
	if c := h.openLegacy(10); c.Price.Lines[0].Amount != 100 {
		t.Fatalf("after cutover the legacy cost moved to %v", c.Price)
	}
}

func TestManualCostRefusedBeforeCutover(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.AppendManualCost(ctx(), "5", 10, prompt(40), "negotiated")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	_, err = h.svc.RevertCostToSynced(ctx(), "5", 10, "revert")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if len(h.s.costs) != 0 {
		t.Fatalf("a refused cost edit wrote %d versions", len(h.s.costs))
	}

	h.cutover = true
	v, err := h.svc.AppendManualCost(ctx(), "5", 10, prompt(40), "negotiated")
	if err != nil || v.Source != domainmodel.CostSourceManual {
		t.Fatalf("after cutover AppendManualCost = %+v, %v", v, err)
	}
	if _, err := h.svc.RevertCostToSynced(ctx(), "5", 10, "revert"); err != nil {
		t.Fatal(err)
	}
	_, err = h.svc.RevertCostToSynced(ctx(), "5", 10, "again")
	requireType(t, err, platformerrors.ErrorTypeConflict)
}

func TestLastEligibleOfferingCannotBePausedOrDeactivated(t *testing.T) {
	h := newHarness(t)
	pm, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	if err != nil || pm.PausedAt == nil || pm.PausedReason != domainmodel.PausedReasonAdmin || !pm.Active {
		t.Fatalf("pausing offering 10 = %+v, %v", pm, err)
	}
	_, err = h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	_, err = h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Active: ptrBool(false)}, "off")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !h.s.offerings[11].Active || h.s.offerings[11].PausedAt != nil {
		t.Fatal("a refused change still changed offering 11")
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(false)}, "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatal(err)
	}

	m := h.s.models[1]
	off := false
	m.Lifecycle, m.Active = domainmodel.LifecycleRetired, &off
	h.s.models[1] = m
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Active: ptrBool(false)}, "off"); err != nil {
		t.Fatal(err)
	}
}

func TestLastEligibleOfferingOfEachModelKeyCannotBePaused(t *testing.T) {
	h := newHarness(t)
	pm := h.s.offerings[11]
	pm.ModelPublicID = "acme/m-legacy"
	h.s.offerings[11] = pm
	_, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	_, err = h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Active: ptrBool(false)}, "off")
	requireType(t, err, platformerrors.ErrorTypeConflict)

	twelve := h.s.offerings[12]
	twelve.ModelPublicID, twelve.Active = "acme/m-legacy", true
	h.s.offerings[12] = twelve
	if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatal(err)
	}
}

func TestPublicIDLockedAfterDraft(t *testing.T) {
	h := newHarness(t)
	newID := "acme/renamed"
	_, err := h.svc.UpdateModel(ctx(), "5", 1, ModelAttributes{PublicID: &newID}, "rename")
	requireType(t, err, platformerrors.ErrorTypeConflict)

	m := h.s.models[1]
	m.Lifecycle = domainmodel.LifecycleDraft
	h.s.models[1] = m
	got, err := h.svc.UpdateModel(ctx(), "5", 1, ModelAttributes{PublicID: &newID}, "rename")
	if err != nil || got.PublicID != newID {
		t.Fatalf("renaming a draft = %+v, %v", got, err)
	}
	for _, id := range h.offerings {
		if h.s.offerings[id].ModelPublicID != newID {
			t.Fatalf("offering %d still keyed %q after the rename", id, h.s.offerings[id].ModelPublicID)
		}
	}
	m = h.s.models[1]
	m.Lifecycle = domainmodel.LifecycleLive
	h.s.models[1] = m
	name := "Renamed"
	if _, err := h.svc.UpdateModel(ctx(), "5", 1, ModelAttributes{PublicID: &newID, DisplayName: &name}, "label"); err != nil {
		t.Fatal(err)
	}
}

func TestCacheAndAuditOnlyAfterCommit(t *testing.T) {
	h := newHarness(t)
	h.s.failMirror = true
	before := domainmodel.CatalogVersion()
	_, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch")
	if err == nil {
		t.Fatal("a failed mirror write did not fail the price write")
	}
	if !slices.Equal(*h.events, []string{"rollback"}) {
		t.Fatalf("events after a failed write: %v; want only the rollback", *h.events)
	}
	if len(h.s.sells) != 0 {
		t.Fatal("the rolled-back sell price was kept")
	}
	if domainmodel.CatalogVersion() != before {
		t.Fatal("a failed write noted a catalog write")
	}

	h.s.failMirror = false
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch"); err != nil {
		t.Fatal(err)
	}
	want := []string{"rollback", "commit", "invalidate", "audit:" + ActionSellPriceAppend}
	if !slices.Equal(*h.events, want) {
		t.Fatalf("events %v; want %v", *h.events, want)
	}
	if domainmodel.CatalogVersion() == before {
		t.Fatal("a committed write did not note a catalog write")
	}
}

func TestCreateModelIsADraftAndRefusesTakenIDs(t *testing.T) {
	h := newHarness(t)
	id := "acme/new"
	m, err := h.svc.CreateModel(ctx(), "5", CreateModelInput{
		ModelAttributes: ModelAttributes{PublicID: &id}, DefaultPrice: ptrPrice(prompt(10)), Reason: "new",
	})
	if err != nil || m.Lifecycle != domainmodel.LifecycleDraft || m.Active == nil || *m.Active {
		t.Fatalf("CreateModel = %+v, %v; want an inactive draft", m, err)
	}
	if len(h.s.sells) != 1 || h.s.sells[0].ModelCatalogID != m.ID || h.s.sells[0].ProviderModelID != nil {
		t.Fatalf("default price versions %+v", h.s.sells)
	}
	for _, taken := range []string{"acme/m", "taken-alias"} {
		taken := taken
		_, err := h.svc.CreateModel(ctx(), "5", CreateModelInput{ModelAttributes: ModelAttributes{PublicID: &taken}, Reason: "dup"})
		requireType(t, err, platformerrors.ErrorTypeConflict)
	}
	_, err = h.svc.CreateModel(ctx(), "5", CreateModelInput{ModelAttributes: ModelAttributes{PublicID: &id}})
	requireType(t, err, platformerrors.ErrorTypeValidation)
}

func ptrPrice(p domainmodel.Pricing) *domainmodel.Pricing { return &p }

func TestChangeLifecycleRunsTheGoLiveCheck(t *testing.T) {
	h := newHarness(t)
	m := h.s.models[1]
	m.Lifecycle = domainmodel.LifecycleDraft
	h.s.models[1] = m
	_, _, err := h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleLive, "launch")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	var gl *GoLiveError
	if !errorsAs(err, &gl) || len(gl.Blocks) == 0 {
		t.Fatalf("go-live refusal %v carries no blocks", err)
	}
	if h.s.models[1].Lifecycle != domainmodel.LifecycleDraft {
		t.Fatal("a refused go-live changed the lifecycle")
	}

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "price"); err != nil {
		t.Fatal(err)
	}
	got, warnings, err := h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleLive, "launch")
	if err != nil || got.Lifecycle != domainmodel.LifecycleLive || len(warnings) != 0 {
		t.Fatalf("go-live = %+v, %v, %v", got, warnings, err)
	}
	if !*h.s.models[1].Active {
		t.Fatal("a live model is not active")
	}
	_, _, err = h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleDraft, "back")
	requireType(t, err, platformerrors.ErrorTypeValidation)
}

func TestMapDiscoveredPlacesTheOfferingLast(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "price"); err != nil {
		t.Fatal(err)
	}
	limits := domainmodel.TokenLimits{ContextLength: 1000, MaxCompletionTokens: 100}
	h.s.discovered[50] = domainmodel.DiscoveredModel{ID: 50, ProviderID: 99, UpstreamModelID: "m-upstream",
		Raw: json.RawMessage(`{"id":"m-upstream","display_name":"Upstream M"}`), ReportedLimits: &limits}
	_, err := h.svc.MapDiscovered(ctx(), "5", 1, 50, true, "add")
	requireType(t, err, platformerrors.ErrorTypeNotFound)

	h.svc.providers.(fakeProviders)[99] = &domainmodel.Provider{ID: 99, Active: true, Kind: domainmodel.ProviderCustom}
	pm, err := h.svc.MapDiscovered(ctx(), "5", 1, 50, true, "add")
	if err != nil {
		t.Fatal(err)
	}
	stored := h.s.offerings[pm.ID]
	if stored.ModelPublicID != "acme/m" || stored.ProviderOriginalModelID != "m-upstream" || !stored.Active ||
		stored.RoutePosition == nil || *stored.RoutePosition != 4 || stored.TokenLimits == nil ||
		stored.TokenLimits.ContextLength != 1000 || stored.PublicID != "pmdl_new" {
		t.Fatalf("mapped offering %+v", stored)
	}
	if d := h.s.discovered[50]; d.ProviderModelID == nil || *d.ProviderModelID != pm.ID {
		t.Fatalf("discovered row not marked mapped: %+v", d)
	}
	h.assertMirror(t)
	_, err = h.svc.MapDiscovered(ctx(), "5", 1, 50, true, "again")
	requireType(t, err, platformerrors.ErrorTypeConflict)
}

func TestMapDiscoveredBoundsTheListingText(t *testing.T) {
	h := newHarness(t)
	h.svc.providers.(fakeProviders)[99] = &domainmodel.Provider{ID: 99, Active: true, Kind: domainmodel.ProviderCustom}
	long := strings.Repeat("é", 256)
	raw, err := json.Marshal(map[string]any{"id": "m-long", "display_name": long})
	if err != nil {
		t.Fatal(err)
	}
	h.s.discovered[54] = domainmodel.DiscoveredModel{ID: 54, ProviderID: 99, UpstreamModelID: "m-long", Raw: raw}
	pm, err := h.svc.MapDiscovered(ctx(), "5", 1, 54, false, "add")
	if err != nil {
		t.Fatal(err)
	}
	name := h.s.offerings[pm.ID].ModelDisplayName
	if utf8.RuneCountInString(name) != 255 || !utf8.ValidString(name) || name != strings.Repeat("é", 255) {
		t.Fatalf("display name not bounded to 255 characters: %d characters, %d bytes", utf8.RuneCountInString(name), len(name))
	}
}

func TestRemapDiscoveredReplacesTheUpstreamID(t *testing.T) {
	h := newHarness(t)
	h.svc.providers.(fakeProviders)[99] = &domainmodel.Provider{ID: 99, Active: true, Kind: domainmodel.ProviderCustom}
	before := h.s.offerings[10]
	before.MissedSyncs = 2
	h.s.offerings[10] = before
	h.s.discovered[51] = domainmodel.DiscoveredModel{ID: 51, ProviderID: 70, UpstreamModelID: "m-v2"}
	h.s.discovered[52] = domainmodel.DiscoveredModel{ID: 52, ProviderID: 99, UpstreamModelID: "m-v2"}
	h.s.discovered[53] = domainmodel.DiscoveredModel{ID: 53, ProviderID: 70, UpstreamModelID: "m", ProviderModelID: uptr(10)}

	_, err := h.svc.MapDiscovered(ctx(), "5", 1, 51, true, "add")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	_, err = h.svc.RemapDiscovered(ctx(), "5", 1, 52, 10, "renamed")
	requireType(t, err, platformerrors.ErrorTypeValidation)
	_, err = h.svc.RemapDiscovered(ctx(), "5", 1, 51, 999, "renamed")
	requireType(t, err, platformerrors.ErrorTypeNotFound)
	_, err = h.svc.RemapDiscovered(ctx(), "5", 1, 51, 10, "")
	requireType(t, err, platformerrors.ErrorTypeValidation)

	*h.events = nil
	pm, err := h.svc.RemapDiscovered(ctx(), "5", 1, 51, 10, "renamed")
	if err != nil {
		t.Fatal(err)
	}
	got := h.s.offerings[10]
	if pm.ID != 10 || got.ProviderOriginalModelID != "m-v2" || got.ModelPublicID != "acme/m" || got.MissedSyncs != 0 ||
		got.RoutePosition == nil || *got.RoutePosition != *before.RoutePosition || got.Active != before.Active ||
		domainmodel.PricingHash(got.Pricing.Lines) != domainmodel.PricingHash(before.Pricing.Lines) {
		t.Fatalf("remapped offering %+v; want only the upstream id and missed syncs changed from %+v", got, before)
	}
	if d := h.s.discovered[51]; d.ProviderModelID == nil || *d.ProviderModelID != 10 {
		t.Fatalf("discovered row not mapped to offering 10: %+v", d)
	}
	if d := h.s.discovered[53]; d.ProviderModelID != nil {
		t.Fatalf("the old upstream id's row still maps to the offering: %+v", d)
	}
	if !slices.Equal(*h.events, []string{"commit", "invalidate", "audit:" + ActionOfferingRemap}) {
		t.Fatalf("events %v", *h.events)
	}
	_, err = h.svc.RemapDiscovered(ctx(), "5", 1, 51, 11, "again")
	requireType(t, err, platformerrors.ErrorTypeConflict)
}

func TestAdminPauseTakesOverASyncPause(t *testing.T) {
	h := newHarness(t)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	pm := h.s.offerings[11]
	pm.PausedAt, pm.PausedReason, pm.MissedSyncs = &at, domainmodel.PausedReasonMissedSyncs, 2
	h.s.offerings[11] = pm

	got, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "keep it off")
	if err != nil {
		t.Fatal(err)
	}
	stored := h.s.offerings[11]
	if stored.PausedReason != domainmodel.PausedReasonAdmin || stored.PausedAt == nil || !stored.PausedAt.Equal(at) ||
		got.PausedReason != domainmodel.PausedReasonAdmin {
		t.Fatalf("stored %+v, returned %+v; want an admin pause from %v", stored, got, at)
	}
}

func TestReorderNeedsAPermutation(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(300), "p"); err != nil {
		t.Fatal(err)
	}
	_, err := h.svc.Reorder(ctx(), "5", 1, []uint{10, 11}, "short")
	requireType(t, err, platformerrors.ErrorTypeValidation)
	_, err = h.svc.Reorder(ctx(), "5", 1, []uint{10, 10, 11}, "dup")
	requireType(t, err, platformerrors.ErrorTypeValidation)

	res, err := h.svc.Reorder(ctx(), "5", 1, []uint{12, 11, 10}, "prefer 11")
	if err != nil {
		t.Fatal(err)
	}
	if res.Before.OfferingID != 10 || res.After.OfferingID != 11 || res.After.Sell.Lines[0].Amount != 300 {
		t.Fatalf("reorder before %+v after %+v", res.Before, res.After)
	}
	if *h.s.offerings[12].RoutePosition != 1 || *h.s.offerings[10].RoutePosition != 3 {
		t.Fatal("positions not written")
	}
}

func errorsAs(err error, target **GoLiveError) bool { return errors.As(err, target) }

func TestMirrorLeavesUnpricedSiblingsAlone(t *testing.T) {
	h := newHarness(t)
	legacy := prompt(77)
	pm := h.s.offerings[10]
	pm.Pricing = legacy
	h.s.offerings[10] = pm

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(300), "override only"); err != nil {
		t.Fatal(err)
	}
	got := h.s.offerings[10]
	if domainmodel.PricingHash(got.Pricing.Lines) != domainmodel.PricingHash(legacy.Lines) || got.PricingSource != domainmodel.PricingSourceSynced {
		t.Fatalf("unpriced sibling became %+v (%s); want its legacy price, synced", got.Pricing, got.PricingSource)
	}
	if h.openLegacy(10) != nil {
		t.Fatal("an unpriced sibling got a legacy cost")
	}
	if h.s.offerings[11].Pricing.Lines[0].Amount != 300 {
		t.Fatal("the overridden offering was not mirrored")
	}
}

func TestCloseOnlyOverrideOfLiveActiveOfferingConflicts(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(10), prompt(300), "override"); err != nil {
		t.Fatal(err)
	}
	*h.events = nil
	_, err := h.svc.CloseSellOverride(ctx(), "5", 10, "close")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if h.s.offerings[10].Pricing.Lines[0].Amount != 300 || len(h.s.sells) != 1 || h.s.sells[0].SupersededAt != nil {
		t.Fatal("the refused close changed the override or the mirror")
	}
	if !slices.Equal(*h.events, []string{"rollback"}) {
		t.Fatalf("events %v; want only the rollback", *h.events)
	}

	m := h.s.models[1]
	off := false
	m.Lifecycle, m.Active = domainmodel.LifecycleRetired, &off
	h.s.models[1] = m
	if _, err := h.svc.CloseSellOverride(ctx(), "5", 10, "close"); err != nil {
		t.Fatal(err)
	}
}

func TestActivateUnpricedOfferingOnLiveModelConflicts(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Active: ptrBool(true)}, "enable")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if h.s.offerings[12].Active {
		t.Fatal("the refused activation was kept")
	}
}

func TestWritesTakeTheModelLock(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Reorder(ctx(), "5", 1, []uint{11, 10, 12}, "r"); err != nil {
		t.Fatal(err)
	}
	if h.s.locks[1] != 3 {
		t.Fatalf("model locked %d times over three writes", h.s.locks[1])
	}
}

func TestMapOverDeletedOfferingConflicts(t *testing.T) {
	h := newHarness(t)
	h.svc.providers.(fakeProviders)[99] = &domainmodel.Provider{ID: 99, Active: true, Kind: domainmodel.ProviderCustom}
	h.s.discovered[50] = domainmodel.DiscoveredModel{ID: 50, ProviderID: 99, UpstreamModelID: "m", Raw: json.RawMessage(`{}`)}
	h.s.deleted["99/acme/m"] = true
	_, err := h.svc.MapDiscovered(ctx(), "5", 1, 50, false, "add")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "deleted offering") {
		t.Fatalf("error %v does not say a deleted offering exists", err)
	}
}

func TestIgnoreIsIdempotent(t *testing.T) {
	h := newHarness(t)
	h.s.discovered[50] = domainmodel.DiscoveredModel{ID: 50, ProviderID: 70, UpstreamModelID: "x"}
	first, err := h.svc.IgnoreDiscovered(ctx(), "5", 50, "noise")
	if err != nil || first.IgnoredAt == nil {
		t.Fatalf("first ignore = %+v, %v", first, err)
	}
	at := *first.IgnoredAt
	*h.events = nil
	again, err := h.svc.IgnoreDiscovered(ctx(), "5", 50, "noise")
	if err != nil || !again.IgnoredAt.Equal(at) {
		t.Fatalf("repeat ignore = %+v, %v; want the first ignored_at", again, err)
	}
	for _, e := range *h.events {
		if strings.HasPrefix(e, "audit:") || e == "invalidate" {
			t.Fatalf("a repeat ignore wrote %v", *h.events)
		}
	}
}

func TestAdminResumeResetsMissedSyncs(t *testing.T) {
	h := newHarness(t)
	pm := h.s.offerings[10]
	at := time.Now()
	pm.PausedAt, pm.PausedReason, pm.MissedSyncs = &at, domainmodel.PausedReasonMissedSyncs, 7
	h.s.offerings[10] = pm
	got, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(false)}, "provider fixed")
	if err != nil || got.PausedAt != nil || got.MissedSyncs != 0 {
		t.Fatalf("resume = %+v, %v", got, err)
	}
	if h.s.offerings[10].MissedSyncs != 0 || h.s.offerings[10].PausedAt != nil {
		t.Fatalf("stored offering = %+v", h.s.offerings[10])
	}
}

func (h *harness) priceChanged(t *testing.T) (manual, synced domainmodel.CostVersion) {
	t.Helper()
	h.s.discovered[60] = domainmodel.DiscoveredModel{ID: 60, ProviderID: 70, UpstreamModelID: "m", ProviderModelID: uptr(10)}
	p := priceRepo{h.s}
	add := func(src domainmodel.CostSource, amount domainmodel.MicroUSD) domainmodel.CostVersion {
		v, err := p.AppendCost(ctx(), domainmodel.CostVersion{ProviderModelID: 10, Price: prompt(amount), Source: src})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	add(domainmodel.CostSourceSynced, 100)
	manual = add(domainmodel.CostSourceManual, 120)
	synced = add(domainmodel.CostSourceSynced, 150)
	return manual, synced
}

func (h *harness) openCost(id uint, src domainmodel.CostSource) *domainmodel.CostVersion {
	for i := range h.s.costs {
		c := h.s.costs[i]
		if c.ProviderModelID == id && c.Source == src && c.SupersededAt == nil {
			return &c
		}
	}
	return nil
}

func (h *harness) requireLockedReread(t *testing.T) {
	t.Helper()
	if h.s.locks[h.modelID] != 1 {
		t.Fatalf("model locks = %d; want 1", h.s.locks[h.modelID])
	}
	for _, r := range h.s.viewReads {
		if r.inTx && r.locks > 0 {
			return
		}
	}
	t.Fatalf("no re-read under the lock: %+v", h.s.viewReads)
}

func TestDecideCostKeepLocksAndAcknowledges(t *testing.T) {
	h := newHarness(t)
	manual, synced := h.priceChanged(t)

	d, err := h.svc.DecideCost(ctx(), "5", 60, false, SeenCosts{}, "keep our price")
	if err != nil {
		t.Fatal(err)
	}
	if d.AcknowledgedCostVersionID == nil || *d.AcknowledgedCostVersionID != synced.ID {
		t.Fatalf("acknowledged %v; want %d", d.AcknowledgedCostVersionID, synced.ID)
	}
	if m := h.openCost(10, domainmodel.CostSourceManual); m == nil || m.ID != manual.ID {
		t.Fatalf("open manual cost = %+v; want %d kept", m, manual.ID)
	}
	h.requireLockedReread(t)
	if !slices.Contains(*h.events, "audit:"+ActionCostDecision) {
		t.Fatalf("events = %v; want the decision audited", *h.events)
	}
}

func TestDecideCostAcceptClosesManualUnderTheLock(t *testing.T) {
	h := newHarness(t)
	h.cutover = true
	_, synced := h.priceChanged(t)

	d, err := h.svc.DecideCost(ctx(), "5", 60, true, SeenCosts{}, "take the new price")
	if err != nil {
		t.Fatal(err)
	}
	if d.AcknowledgedCostVersionID == nil || *d.AcknowledgedCostVersionID != synced.ID {
		t.Fatalf("acknowledged %v; want %d", d.AcknowledgedCostVersionID, synced.ID)
	}
	if m := h.openCost(10, domainmodel.CostSourceManual); m != nil {
		t.Fatalf("manual cost %d still open", m.ID)
	}
	h.requireLockedReread(t)
}

func TestDecideCostAcceptRefusedBeforeCutover(t *testing.T) {
	h := newHarness(t)
	manual, _ := h.priceChanged(t)

	_, err := h.svc.DecideCost(ctx(), "5", 60, true, SeenCosts{}, "take the new price")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if m := h.openCost(10, domainmodel.CostSourceManual); m == nil || m.ID != manual.ID {
		t.Fatalf("open manual cost = %+v; want %d kept", m, manual.ID)
	}
	if h.s.locks[h.modelID] != 0 || h.s.discovered[60].AcknowledgedCostVersionID != nil {
		t.Fatalf("a refused accept wrote: locks=%d ack=%v", h.s.locks[h.modelID], h.s.discovered[60].AcknowledgedCostVersionID)
	}
}

func TestDecideCostRefusesWhenPricesChangedSinceTheRead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		accept bool
		write  func(s *store)
	}{
		{"newer synced cost, keep", false, func(s *store) { appendCost(s, domainmodel.CostSourceSynced, 170) }},
		{"newer synced cost, accept", true, func(s *store) { appendCost(s, domainmodel.CostSourceSynced, 170) }},
		{"new manual cost, keep", false, func(s *store) { appendCost(s, domainmodel.CostSourceManual, 130) }},
		{"manual cost closed, accept", true, func(s *store) {
			if err := (priceRepo{s}).CloseCost(ctx(), 10, domainmodel.CostSourceManual, nil, "reverted"); err != nil {
				panic(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.cutover = true
			h.priceChanged(t)
			h.s.afterViewRead = tc.write
			before := append([]domainmodel.CostVersion{}, h.s.costs...)

			_, err := h.svc.DecideCost(ctx(), "5", 60, tc.accept, SeenCosts{}, "decide")
			requireType(t, err, platformerrors.ErrorTypeConflict)
			if !strings.Contains(err.Error(), "reload") {
				t.Fatalf("error %q; want it to say reload", err)
			}
			if h.s.discovered[60].AcknowledgedCostVersionID != nil {
				t.Fatalf("a stale decision acknowledged %d", *h.s.discovered[60].AcknowledgedCostVersionID)
			}
			if len(h.s.costs) != len(before)+1 && tc.name != "manual cost closed, accept" {
				t.Fatalf("costs = %d; want only the concurrent write on top of %d", len(h.s.costs), len(before))
			}
			if slices.Contains(*h.events, "audit:"+ActionCostDecision) || !slices.Contains(*h.events, "rollback") {
				t.Fatalf("events = %v; want a rollback and no audit", *h.events)
			}
		})
	}
}

func TestDecideCostLocksAModelLessOfferingByItsModelKey(t *testing.T) {
	h := newHarness(t)
	h.priceChanged(t)
	pm := h.s.offerings[10]
	pm.ModelCatalogID = nil
	h.s.offerings[10] = pm

	if _, err := h.svc.DecideCost(ctx(), "5", 60, false, SeenCosts{}, "keep our price"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.s.keyLocks, []string{"acme/m"}) {
		t.Fatalf("model-key locks = %v; want [acme/m]", h.s.keyLocks)
	}
	if h.s.locks[h.modelID] != 1 {
		t.Fatalf("model locks = %d; want the lock of the model serving acme/m", h.s.locks[h.modelID])
	}
}

func appendCost(s *store, src domainmodel.CostSource, amount domainmodel.MicroUSD) {
	if _, err := (priceRepo{s}).AppendCost(ctx(), domainmodel.CostVersion{ProviderModelID: 10, Price: prompt(amount), Source: src}); err != nil {
		panic(err)
	}
}

func TestDecideCostChecksTheSeenVersions(t *testing.T) {
	for _, tc := range []struct {
		name string
		seen func(manual, synced domainmodel.CostVersion) SeenCosts
	}{
		{"older synced cost", func(_, synced domainmodel.CostVersion) SeenCosts {
			return SeenCosts{SyncedCostID: uptr(synced.ID - 2)}
		}},
		{"other effective cost", func(manual, synced domainmodel.CostVersion) SeenCosts {
			return SeenCosts{SyncedCostID: uptr(synced.ID), EffectiveCostID: uptr(manual.ID + 100)}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			manual, synced := h.priceChanged(t)
			_, err := h.svc.DecideCost(ctx(), "5", 60, false, tc.seen(manual, synced), "keep")
			requireType(t, err, platformerrors.ErrorTypeConflict)
			if !strings.Contains(err.Error(), "since you looked") {
				t.Fatalf("error %q", err)
			}
			if h.s.discovered[60].AcknowledgedCostVersionID != nil {
				t.Fatal("a stale decision acknowledged a version")
			}
		})
	}

	h := newHarness(t)
	manual, synced := h.priceChanged(t)
	d, err := h.svc.DecideCost(ctx(), "5", 60, false, SeenCosts{SyncedCostID: uptr(synced.ID), EffectiveCostID: uptr(manual.ID)}, "keep")
	if err != nil || d.AcknowledgedCostVersionID == nil || *d.AcknowledgedCostVersionID != synced.ID {
		t.Fatalf("matching seen ids = %+v, %v", d, err)
	}
}

func TestPriceChangedShowsSyncedCostsOverALegacyCost(t *testing.T) {
	h := newHarness(t)
	h.s.discovered[60] = domainmodel.DiscoveredModel{ID: 60, ProviderID: 70, UpstreamModelID: "m", ProviderModelID: uptr(10)}
	p := priceRepo{h.s}
	legacy, _ := p.AppendCost(ctx(), domainmodel.CostVersion{ProviderModelID: 10, Price: prompt(100), Source: domainmodel.CostSourceLegacy})
	synced, _ := p.AppendCost(ctx(), domainmodel.CostVersion{ProviderModelID: 10, Price: prompt(150), Source: domainmodel.CostSourceSynced})
	view := func() []domainmodel.InboxRow {
		rows, err := reposOf(h.s).Discovery.ListView(ctx(), domainmodel.InboxViewPriceChanged, nil)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	rows := view()
	if len(rows) != 1 || rows[0].EffectiveCost == nil || rows[0].EffectiveCost.ID != legacy.ID || rows[0].NewestSyncedCost.ID != synced.ID {
		t.Fatalf("rows = %+v; want the legacy cost as effective and the synced one as newest", rows)
	}
	if _, err := h.svc.DecideCost(ctx(), "5", 60, false, SeenCosts{SyncedCostID: uptr(synced.ID), EffectiveCostID: uptr(legacy.ID)}, "keep"); err != nil {
		t.Fatal(err)
	}
	if rows := view(); len(rows) != 0 {
		t.Fatalf("after acknowledgement rows = %+v", rows)
	}
	_, _ = p.AppendCost(ctx(), domainmodel.CostVersion{ProviderModelID: 10, Price: prompt(170), Source: domainmodel.CostSourceSynced})
	if rows := view(); len(rows) != 1 {
		t.Fatalf("a newer synced cost: rows = %+v", rows)
	}
}

func TestSellEditMirrorsOnlyTheOfferingsItAffects(t *testing.T) {
	h := newHarness(t)
	unpriced := h.s.offerings[11]
	unpriced.Pricing = domainmodel.Pricing{}
	h.s.offerings[11] = unpriced

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch"); err != nil {
		t.Fatal(err)
	}
	if got := h.s.offerings[11]; len(got.Pricing.Lines) != 0 || got.PricingSource != domainmodel.PricingSourceSynced {
		t.Fatalf("a default edit priced the legacy-unpriced offering: %+v (%s)", got.Pricing, got.PricingSource)
	}
	if h.openLegacy(11) != nil {
		t.Fatal("a default edit gave the legacy-unpriced offering a legacy cost")
	}
	for _, id := range []uint{10, 12} {
		if got := h.s.offerings[id].Pricing; len(got.Lines) != 2 || got.Lines[0].Amount != 100 {
			t.Fatalf("inheriting offering %d mirrors %+v; want 100", id, got)
		}
	}

	drifted := h.s.offerings[12]
	drifted.Pricing = prompt(5)
	h.s.offerings[12] = drifted
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(10), prompt(300), "premium"); err != nil {
		t.Fatal(err)
	}
	if h.s.offerings[10].Pricing.Lines[0].Amount != 300 {
		t.Fatal("the overridden offering was not mirrored")
	}
	if h.s.offerings[12].Pricing.Lines[0].Amount != 5 || len(h.s.offerings[11].Pricing.Lines) != 0 {
		t.Fatalf("an override of 10 wrote other offerings: 11=%+v 12=%+v", h.s.offerings[11].Pricing, h.s.offerings[12].Pricing)
	}

	if _, err := h.svc.CloseSellOverride(ctx(), "5", 10, "back"); err != nil {
		t.Fatal(err)
	}
	if h.s.offerings[10].Pricing.Lines[0].Amount != 100 || h.s.offerings[12].Pricing.Lines[0].Amount != 5 ||
		len(h.s.offerings[11].Pricing.Lines) != 0 {
		t.Fatalf("closing 10's override: 10=%+v 11=%+v 12=%+v", h.s.offerings[10].Pricing, h.s.offerings[11].Pricing, h.s.offerings[12].Pricing)
	}

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(200), "price 11"); err != nil {
		t.Fatal(err)
	}
	if got := h.s.offerings[11]; len(got.Pricing.Lines) != 2 || got.Pricing.Lines[0].Amount != 200 || got.PricingSource != domainmodel.PricingSourceManual {
		t.Fatalf("an override of 11 mirrors %+v (%s); want 200, manual", got.Pricing, got.PricingSource)
	}
}

func TestUpdateOfferingNeverWritesBackAStalePrice(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "launch"); err != nil {
		t.Fatal(err)
	}
	synced := prompt(42)
	raceOn := func(id uint) func(*store, int) {
		return func(s *store, n int) {
			if n != 2 {
				return
			}
			pm := s.offerings[id]
			pm.Pricing, pm.PricingSource = synced, domainmodel.PricingSourceSynced
			s.offerings[id] = pm
		}
	}
	limits := domainmodel.TokenLimits{ContextLength: 2000, MaxCompletionTokens: 200}
	h.s.afterOfferingRead, h.s.offeringReads = raceOn(12), 0
	returned, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{TokenLimits: &limits}, "limits")
	if err != nil {
		t.Fatal(err)
	}
	if domainmodel.PricingHash(returned.Pricing.Lines) != domainmodel.PricingHash(synced.Lines) {
		t.Fatalf("the response carries the stale price %+v", returned.Pricing)
	}
	got := h.s.offerings[12]
	if got.TokenLimits == nil || got.TokenLimits.ContextLength != 2000 {
		t.Fatalf("token limits not written: %+v", got.TokenLimits)
	}
	if domainmodel.PricingHash(got.Pricing.Lines) != domainmodel.PricingHash(synced.Lines) || got.PricingSource != domainmodel.PricingSourceSynced {
		t.Fatalf("a token-limit edit wrote back the stale price: %+v (%s)", got.Pricing, got.PricingSource)
	}

	h.s.afterOfferingRead, h.s.offeringReads = raceOn(10), 0
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Active: ptrBool(false)}, "off"); err != nil {
		t.Fatal(err)
	}
	got = h.s.offerings[10]
	if got.Active || domainmodel.PricingHash(got.Pricing.Lines) != domainmodel.PricingHash(synced.Lines) {
		t.Fatalf("deactivation: active=%v price=%+v; want inactive with the synced price", got.Active, got.Pricing)
	}
}

func TestLastEligibleNeedsABillableReplacement(t *testing.T) {
	h := newHarness(t)
	unpriced := h.s.offerings[11]
	unpriced.Pricing = domainmodel.Pricing{}
	h.s.offerings[11] = unpriced

	_, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Active: ptrBool(false)}, "off")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !h.s.offerings[10].Active || h.s.offerings[10].PausedAt != nil {
		t.Fatal("a refused change still changed offering 10")
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatalf("pause with the paused row's price still in the model-wide rate: %v", err)
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(false)}, "back"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatal(err)
	}
}

func TestLastEligibleNeedsEveryRequiredUnitPriced(t *testing.T) {
	h := newHarness(t)
	partial := h.s.offerings[11]
	partial.Pricing = domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.PerRequest, Amount: 1000, Currency: "USD"}}}
	h.s.offerings[11] = partial
	_, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	requireType(t, err, platformerrors.ErrorTypeConflict)
}

func TestGoLiveNeedsAnOfferingAdmissionCanPrice(t *testing.T) {
	h := newHarness(t)
	id := "acme/fresh"
	m, err := h.svc.CreateModel(ctx(), "5", CreateModelInput{ModelAttributes: ModelAttributes{PublicID: &id}, Reason: "new"})
	if err != nil {
		t.Fatal(err)
	}
	h.svc.providers.(fakeProviders)[99] = &domainmodel.Provider{ID: 99, Active: true, Kind: domainmodel.ProviderCustom}
	h.s.discovered[60] = domainmodel.DiscoveredModel{ID: 60, ProviderID: 99, UpstreamModelID: "fresh", Raw: json.RawMessage(`{"id":"fresh"}`)}
	pm, err := h.svc.MapDiscovered(ctx(), "5", m.ID, 60, true, "map")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", m.ID, nil, prompt(100), "default"); err != nil {
		t.Fatal(err)
	}
	if got := h.s.offerings[pm.ID].Pricing; len(got.Lines) != 0 {
		t.Fatalf("the default priced the legacy-unpriced offering: %+v", got)
	}
	_, _, err = h.svc.ChangeLifecycle(ctx(), "5", m.ID, domainmodel.LifecycleLive, "launch")
	var gl *GoLiveError
	if !errorsAs(err, &gl) || !strings.Contains(strings.Join(gl.Blocks, "\n"), "billing price") {
		t.Fatalf("go-live with no billing price = %v; want a billing price block", err)
	}

	if _, err := h.svc.AppendSellPrice(ctx(), "5", m.ID, &pm.ID, prompt(100), "seed"); err != nil {
		t.Fatal(err)
	}
	if got := h.s.offerings[pm.ID]; len(got.Pricing.Lines) != 2 || got.Pricing.Lines[0].Amount != 100 || got.PricingSource != domainmodel.PricingSourceManual {
		t.Fatalf("override mirrored %+v (%s); want 100, manual", got.Pricing, got.PricingSource)
	}
	if _, warnings, err := h.svc.ChangeLifecycle(ctx(), "5", m.ID, domainmodel.LifecycleLive, "launch"); err != nil || len(warnings) != 0 {
		t.Fatalf("go-live = %v, %v", warnings, err)
	}
}

func TestUpdateModelPersistsClears(t *testing.T) {
	h := newHarness(t)
	m := h.s.models[1]
	desc := "kept"
	m.Family, m.SupportsImages, m.Description = "acme", true, &desc
	h.s.models[1] = m

	empty, off := "", false
	got, err := h.svc.UpdateModel(ctx(), "5", 1, ModelAttributes{Family: &empty, SupportsImages: &off, DisplayName: &empty}, "clear")
	if err != nil {
		t.Fatal(err)
	}
	stored := h.s.models[1]
	if stored.Family != "" || stored.SupportsImages {
		t.Fatalf("stored %+v; want the family and images cleared", stored)
	}
	if got.Family != "" {
		t.Fatalf("response %+v disagrees with the store", got)
	}
	if stored.Description == nil || *stored.Description != "kept" || stored.ModelDisplayName != "M" {
		t.Fatalf("unsent attributes changed: %+v", stored)
	}
}

func TestPublicIDThatRoutesToAnotherModelIsReserved(t *testing.T) {
	h := newHarness(t)
	other := uint(2)
	h.s.models[2] = domainmodel.ModelCatalog{ID: 2, PublicID: "acme/canonical", Lifecycle: domainmodel.LifecycleLive}
	h.s.offerings[20] = domainmodel.ProviderModel{ID: 20, ProviderID: 70, ModelCatalogID: &other, ModelPublicID: "upstream-key",
		ProviderOriginalModelID: "upstream-key", Active: true, Pricing: prompt(1)}
	h.s.offerings[21] = domainmodel.ProviderModel{ID: 21, ProviderID: 71, ModelPublicID: "orphan-key",
		ProviderOriginalModelID: "orphan-key", Active: true, Pricing: prompt(1)}

	for _, taken := range []string{"upstream-key", "orphan-key"} {
		taken := taken
		_, err := h.svc.CreateModel(ctx(), "5", CreateModelInput{ModelAttributes: ModelAttributes{PublicID: &taken}, Reason: "dup"})
		requireType(t, err, platformerrors.ErrorTypeConflict)
		if !strings.Contains(err.Error(), "routes to an offering of another model") {
			t.Fatalf("create %q: %v", taken, err)
		}
	}

	id := "acme/draft"
	m, err := h.svc.CreateModel(ctx(), "5", CreateModelInput{ModelAttributes: ModelAttributes{PublicID: &id}, DefaultPrice: ptrPrice(prompt(10)), Reason: "new"})
	if err != nil {
		t.Fatal(err)
	}
	taken := "upstream-key"
	_, err = h.svc.UpdateModel(ctx(), "5", m.ID, ModelAttributes{PublicID: &taken}, "rename")
	requireType(t, err, platformerrors.ErrorTypeConflict)

	h.s.offerings[22] = domainmodel.ProviderModel{ID: 22, ProviderID: 72, ModelCatalogID: &other, ModelPublicID: id,
		ProviderOriginalModelID: id, Active: true, Pricing: prompt(1)}
	h.svc.providers.(fakeProviders)[99] = &domainmodel.Provider{ID: 99, Active: true, Kind: domainmodel.ProviderCustom}
	h.s.discovered[61] = domainmodel.DiscoveredModel{ID: 61, ProviderID: 99, UpstreamModelID: "d", Raw: json.RawMessage(`{"id":"d"}`)}
	_, err = h.svc.MapDiscovered(ctx(), "5", m.ID, 61, true, "map")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	_, _, err = h.svc.ChangeLifecycle(ctx(), "5", m.ID, domainmodel.LifecycleLive, "launch")
	var gl *GoLiveError
	if !errorsAs(err, &gl) || !strings.Contains(strings.Join(gl.Blocks, "\n"), "routes to an offering of another model") {
		t.Fatalf("go-live = %v; want a routing block", err)
	}
}

func TestSellPriceWriteKeepsTheLastBillableOffering(t *testing.T) {
	promptOnly := domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 5, Currency: "USD"}}}

	h := newHarness(t)
	if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatal(err)
	}
	before := h.s.offerings[10].Pricing
	_, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(10), promptOnly, "drop completion")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	_, err = h.svc.AppendSellPrice(ctx(), "5", 1, nil, promptOnly, "drop completion")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if got := h.s.offerings[10].Pricing; domainmodel.PricingHash(got.Lines) != domainmodel.PricingHash(before.Lines) {
		t.Fatalf("a refused write still mirrored %+v", got)
	}
	if open, _ := openSellVersionID(ctx(), reposOf(h.s), 1, uptr(10)); open != 0 {
		t.Fatal("a refused override write left a sell version open")
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(10), prompt(7), "reprice"); err != nil {
		t.Fatal(err)
	}

	h = newHarness(t)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(10), promptOnly, "drop completion"); err != nil {
		t.Fatal(err)
	}
}

func TestSellPriceWriteKeepsTheRoutedOfferingBillable(t *testing.T) {
	promptOnly := func(amount domainmodel.MicroUSD) domainmodel.Pricing {
		return domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: amount, Currency: "USD"}}}
	}

	h := newHarness(t)
	h.s.setPricing(11, prompt(10))
	_, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(10), promptOnly(1), "cheaper, prompt only")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "offering 10") {
		t.Fatalf("refusal %v; want it to name the routed offering", err)
	}

	h = newHarness(t)
	h.s.setPricing(10, prompt(10))
	_, err = h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), promptOnly(5), "cheaper, prompt only")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if got := h.s.offerings[11].Pricing; domainmodel.PricingHash(got.Lines) != domainmodel.PricingHash(prompt(1).Lines) {
		t.Fatalf("a refused write still mirrored %+v", got)
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), promptOnly(50), "dearer, prompt only"); err != nil {
		t.Fatal(err)
	}

	h = newHarness(t)
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(10), prompt(1), "complete"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, promptOnly(3), "default"); err != nil {
		t.Fatal(err)
	}
	_, err = h.svc.CloseSellOverride(ctx(), "5", 10, "inherit")
	requireType(t, err, platformerrors.ErrorTypeConflict)
}

func TestPauseKeepsTheRoutedOfferingBillable(t *testing.T) {
	h := newHarness(t)
	h.s.setPricing(11, domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 5, Currency: "USD"}}})
	twelve := h.s.offerings[12]
	twelve.Active, twelve.Pricing = true, prompt(9)
	h.s.offerings[12] = twelve

	_, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	_, err = h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Active: ptrBool(false)}, "off")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !h.s.offerings[10].Active || h.s.offerings[10].PausedAt != nil {
		t.Fatal("a refused change still changed offering 10")
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatal(err)
	}
}

func (s *store) setPricing(id uint, p domainmodel.Pricing) {
	pm := s.offerings[id]
	pm.Pricing = p
	s.offerings[id] = pm
}

func promptOnly(amount domainmodel.MicroUSD) domainmodel.Pricing {
	return domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: amount, Currency: "USD"}}}
}

func TestResumeKeepsTheRoutedOfferingBillable(t *testing.T) {
	h := newHarness(t)
	h.s.setPricing(10, prompt(3))
	h.s.setPricing(11, prompt(5))
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	twelve := h.s.offerings[12]
	twelve.Active, twelve.Pricing, twelve.PausedAt, twelve.PausedReason = true, promptOnly(1), &at, domainmodel.PausedReasonAdmin
	h.s.offerings[12] = twelve

	_, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Paused: ptrBool(false)}, "back")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), `resuming this offering would route "acme/m" on the live model to offering 12`) {
		t.Fatalf("refusal %v; want it to name the resume and offering 12", err)
	}
	if h.s.offerings[12].PausedAt == nil {
		t.Fatal("a refused resume still resumed offering 12")
	}

	h.s.setPricing(12, promptOnly(9))
	if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Paused: ptrBool(false)}, "back"); err != nil {
		t.Fatal(err)
	}

	h = newHarness(t)
	h.s.setPricing(10, promptOnly(3))
	h.s.setPricing(11, promptOnly(5))
	twelve = h.s.offerings[12]
	twelve.Active, twelve.Pricing, twelve.PausedAt, twelve.PausedReason = true, promptOnly(1), &at, domainmodel.PausedReasonAdmin
	h.s.offerings[12] = twelve
	if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Paused: ptrBool(false)}, "back"); err != nil {
		t.Fatalf("resume on an already unbillable key: %v", err)
	}
}

func TestActivateKeepsTheRoutedOfferingBillable(t *testing.T) {
	h := newHarness(t)
	h.s.setPricing(10, prompt(3))
	h.s.setPricing(11, prompt(5))
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(12), promptOnly(1), "cheap"); err != nil {
		t.Fatal(err)
	}
	_, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Active: ptrBool(true)}, "enable")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "activating this offering would route") || !strings.Contains(err.Error(), "offering 12") {
		t.Fatalf("refusal %v; want it to name the activation and offering 12", err)
	}
	if h.s.offerings[12].Active {
		t.Fatal("a refused activation was kept")
	}

	h = newHarness(t)
	h.s.setPricing(10, promptOnly(3))
	h.s.setPricing(11, promptOnly(5))
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(12), promptOnly(1), "cheap"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Active: ptrBool(true)}, "enable"); err != nil {
		t.Fatalf("activation on an already unbillable key: %v", err)
	}
}

func TestMapAsActiveKeepsTheRoutedOfferingBillable(t *testing.T) {
	h := newHarness(t)
	h.svc.providers.(fakeProviders)[99] = &domainmodel.Provider{ID: 99, Active: true, Kind: domainmodel.ProviderCustom}
	for id, p := range map[uint]domainmodel.Pricing{10: prompt(3), 11: prompt(5)} {
		if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(id), p, "complete"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, promptOnly(1), "default"); err != nil {
		t.Fatal(err)
	}
	h.s.discovered[50] = domainmodel.DiscoveredModel{ID: 50, ProviderID: 99, UpstreamModelID: "m-cheap"}
	offerings := len(h.s.offerings)

	_, err := h.svc.MapDiscovered(ctx(), "5", 1, 50, true, "add")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "mapping this offering as active would route") {
		t.Fatalf("refusal %v; want it to name the map", err)
	}
	if len(h.s.offerings) != offerings || h.s.discovered[50].ProviderModelID != nil {
		t.Fatal("a refused map left an offering or a mapping behind")
	}
	if _, err := h.svc.MapDiscovered(ctx(), "5", 1, 50, false, "add"); err != nil {
		t.Fatalf("map as inactive: %v", err)
	}
}

func TestRemapKeepsTheRoutedOfferingBillable(t *testing.T) {
	h := newHarness(t)
	h.s.setPricing(11, prompt(5))
	h.s.discovered[51] = domainmodel.DiscoveredModel{ID: 51, ProviderID: 70, UpstreamModelID: "whisper-1"}
	_, err := h.svc.RemapDiscovered(ctx(), "5", 1, 51, 10, "renamed")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "remapping this offering would route") {
		t.Fatalf("refusal %v; want it to name the remap", err)
	}
	if got := h.s.offerings[10].ProviderOriginalModelID; got != "m" || h.s.discovered[51].ProviderModelID != nil {
		t.Fatalf("a refused remap still changed the offering (%q) or the row", got)
	}
}

func routedUnbillable(h *harness) {
	h.s.setPricing(10, promptOnly(3))
	h.s.setPricing(11, prompt(5))
}

func whileNotServed(t *testing.T, h *harness, fn func()) {
	t.Helper()
	m := h.s.models[1]
	draft, off := m, false
	draft.Lifecycle, draft.Active = domainmodel.LifecycleDraft, &off
	h.s.models[1] = draft
	fn()
	h.s.models[1] = m
}

func TestRoutedGuardAllowsWritesOnAKeyAlreadyRoutedUnbillable(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	h := newHarness(t)
	routedUnbillable(h)
	twelve := h.s.offerings[12]
	twelve.Active, twelve.Pricing, twelve.PausedAt, twelve.PausedReason = true, promptOnly(1), &at, domainmodel.PausedReasonAdmin
	h.s.offerings[12] = twelve
	if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Paused: ptrBool(false)}, "back"); err != nil {
		t.Fatalf("resume: %v", err)
	}

	h = newHarness(t)
	whileNotServed(t, h, func() {
		for id, p := range map[uint]domainmodel.Pricing{10: promptOnly(3), 11: prompt(5), 12: promptOnly(1)} {
			if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(id), p, "setup"); err != nil {
				t.Fatal(err)
			}
		}
	})
	if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Active: ptrBool(true)}, "enable"); err != nil {
		t.Fatalf("activation: %v", err)
	}

	h = newHarness(t)
	h.svc.providers.(fakeProviders)[99] = &domainmodel.Provider{ID: 99, Active: true, Kind: domainmodel.ProviderCustom}
	whileNotServed(t, h, func() {
		for id, p := range map[uint]domainmodel.Pricing{10: promptOnly(3), 11: prompt(5)} {
			if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(id), p, "setup"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, promptOnly(1), "default"); err != nil {
			t.Fatal(err)
		}
	})
	h.s.discovered[50] = domainmodel.DiscoveredModel{ID: 50, ProviderID: 99, UpstreamModelID: "m-cheap"}
	if _, err := h.svc.MapDiscovered(ctx(), "5", 1, 50, true, "add"); err != nil {
		t.Fatalf("map as active: %v", err)
	}

	h = newHarness(t)
	routedUnbillable(h)
	h.s.discovered[51] = domainmodel.DiscoveredModel{ID: 51, ProviderID: 70, UpstreamModelID: "whisper-1"}
	if _, err := h.svc.RemapDiscovered(ctx(), "5", 1, 51, 10, "renamed"); err != nil {
		t.Fatalf("remap: %v", err)
	}

	h = newHarness(t)
	h.s.setPricing(10, promptOnly(3))
	h.s.setPricing(11, promptOnly(5))
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatalf("pause: %v", err)
	}
}

type lockedProviders struct {
	fakeProviders
	s      *store
	locked map[uint]bool
	inTx   []bool
}

func (p *lockedProviders) ActiveForShare(_ context.Context, ids []uint) (map[uint]bool, error) {
	p.inTx = append(p.inTx, p.s.inTx)
	out := map[uint]bool{}
	for _, id := range ids {
		out[id] = p.locked[id]
	}
	return out, nil
}

func TestRoutedGuardReadsProviderStateLocked(t *testing.T) {
	h := newHarness(t)
	providers := &lockedProviders{fakeProviders: h.svc.providers.(fakeProviders), s: h.s, locked: map[uint]bool{70: true, 71: false, 72: true}}
	h.svc.providers = providers
	_, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if h.s.offerings[10].PausedAt != nil {
		t.Fatal("a refused pause still paused offering 10")
	}
	if len(providers.inTx) == 0 || slices.Contains(providers.inTx, false) {
		t.Fatalf("locked provider reads in a transaction: %v; want every one", providers.inTx)
	}
}

func TestRoutedGuardChecksOnlyTheKeysTheWriteAffects(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	h := newHarness(t)
	routedUnbillable(h)
	twelve := h.s.offerings[12]
	twelve.ModelPublicID, twelve.Active, twelve.Pricing = "acme/other", true, prompt(1)
	twelve.PausedAt, twelve.PausedReason = &at, domainmodel.PausedReasonAdmin
	h.s.offerings[12] = twelve
	if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Paused: ptrBool(false)}, "back"); err != nil {
		t.Fatalf("resume under acme/other: %v", err)
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(12), prompt(2), "reprice"); err != nil {
		t.Fatalf("override under acme/other: %v", err)
	}
	_, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(12), promptOnly(2), "reprice")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), `"acme/other"`) {
		t.Fatalf("refusal %v; want it to name acme/other", err)
	}
}

type commitBetweenReads struct {
	fakeProviders
	reads  int
	commit func()
}

func (p *commitBetweenReads) ActiveForShare(ctx context.Context, ids []uint) (map[uint]bool, error) {
	p.reads++
	if p.reads == 1 {
		p.commit()
	}
	return p.fakeProviders.ActiveForShare(ctx, ids)
}

func TestRoutedGuardIgnoresAnUnaffectedKeyChangedMeanwhile(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	setup := func(t *testing.T, paused bool) *harness {
		h := newHarness(t)
		twelve := h.s.offerings[12]
		twelve.ModelPublicID, twelve.Active, twelve.Pricing = "acme/other", true, prompt(1)
		if paused {
			twelve.PausedAt, twelve.PausedReason = &at, domainmodel.PausedReasonAdmin
		}
		h.s.offerings[12] = twelve
		h.svc.providers = &commitBetweenReads{fakeProviders: h.svc.providers.(fakeProviders), commit: func() {
			h.s.setPricing(10, promptOnly(1))
			h.s.setPricing(11, promptOnly(1))
		}}
		return h
	}

	t.Run("resume", func(t *testing.T) {
		h := setup(t, true)
		if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Paused: ptrBool(false)}, "back"); err != nil {
			t.Fatalf("resume under acme/other: %v", err)
		}
		if h.s.offerings[12].PausedAt != nil {
			t.Fatal("offering 12 is still paused")
		}
	})

	t.Run("sell_price", func(t *testing.T) {
		h := setup(t, false)
		if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(12), prompt(2), "reprice"); err != nil {
			t.Fatalf("override under acme/other: %v", err)
		}
		if got := domainmodel.PricingHash(h.s.offerings[12].Pricing.Lines); got != domainmodel.PricingHash(prompt(2).Lines) {
			t.Fatal("offering 12 was not repriced")
		}
	})
}

func fallbackOnly(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.s.setPricing(10, domainmodel.Pricing{})
	h.svc.providers.(fakeProviders)[71].Active = false
	return h
}

func TestRoutedGuardJudgesTheModelKeyFallbackRate(t *testing.T) {
	h := fallbackOnly(t)
	_, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), promptOnly(5), "prompt only")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "offering 10") || !strings.Contains(err.Error(), "model-wide rate") {
		t.Fatalf("refusal %v; want it to name the routed offering 10 and the model-wide rate", err)
	}
	if got := h.s.offerings[11].Pricing; domainmodel.PricingHash(got.Lines) != domainmodel.PricingHash(prompt(1).Lines) {
		t.Fatalf("a refused write still mirrored %+v", got)
	}
	if open, _ := openSellVersionID(ctx(), reposOf(h.s), 1, uptr(11)); open != 0 {
		t.Fatal("a refused override write left a sell version open")
	}
	if len(h.s.offerings[10].Pricing.Lines) != 0 {
		t.Fatal("a refused write priced offering 10")
	}

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, uptr(11), prompt(5), "reprice"); err != nil {
		t.Fatalf("an override that keeps the model-wide rate complete: %v", err)
	}
	if got := h.s.offerings[11].Pricing; domainmodel.PricingHash(got.Lines) != domainmodel.PricingHash(prompt(5).Lines) {
		t.Fatalf("offering 11 mirrors %+v; want prompt(5)", got)
	}

	_, err = h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Active: ptrBool(false)}, "off")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !h.s.offerings[11].Active {
		t.Fatal("a refused deactivation still deactivated offering 11")
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatalf("pause of the rate's source: %v", err)
	}
}

func TestRoutedGuardFallbackIgnoresAnotherModelsCommitMeanwhile(t *testing.T) {
	h := newHarness(t)
	h.s.setPricing(10, domainmodel.Pricing{})
	h.s.setPricing(11, domainmodel.Pricing{})
	other := uint(2)
	h.s.offerings[40] = domainmodel.ProviderModel{ID: 40, ProviderID: 70, ModelCatalogID: &other, ModelPublicID: "acme/m",
		ProviderOriginalModelID: "m-other", Active: true, Pricing: prompt(1)}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	twelve := h.s.offerings[12]
	twelve.Active, twelve.Pricing, twelve.PausedAt, twelve.PausedReason = true, domainmodel.Pricing{}, &at, domainmodel.PausedReasonAdmin
	h.s.offerings[12] = twelve
	h.svc.providers = &commitBetweenReads{fakeProviders: h.svc.providers.(fakeProviders), commit: func() {
		h.s.setPricing(40, promptOnly(1))
	}}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 12, OfferingChange{Paused: ptrBool(false)}, "back"); err != nil {
		t.Fatalf("resume while another model's row changed: %v", err)
	}
}

func TestChangeLifecycleJudgesGoLiveAtTheModelKeyRate(t *testing.T) {
	h := newHarness(t)
	m := h.s.models[1]
	m.Lifecycle = domainmodel.LifecycleDraft
	h.s.models[1] = m
	if _, err := h.svc.AppendSellPrice(ctx(), "5", 1, nil, prompt(100), "price"); err != nil {
		t.Fatal(err)
	}
	h.s.setPricing(10, domainmodel.Pricing{})
	h.s.setPricing(11, promptOnly(3))
	h.svc.providers.(fakeProviders)[71].Active = false

	_, _, err := h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleLive, "launch")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "offering 10") || !strings.Contains(err.Error(), "model-wide rate") {
		t.Fatalf("refusal %v; want it to name offering 10 and the model-wide rate", err)
	}

	h.s.setPricing(11, prompt(3))
	got, warnings, err := h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleLive, "launch")
	if err != nil || got.Lifecycle != domainmodel.LifecycleLive || len(warnings) != 0 {
		t.Fatalf("complete model-wide rate: go-live = %+v, %v, %v; want live with no warning", got, warnings, err)
	}
}

func sharedKeyHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	ten, eleven := h.s.offerings[10], h.s.offerings[11]
	eleven.Pricing = prompt(9)
	h.s.offerings[11] = eleven
	h.s.offerings[10] = ten
	live := true
	h.s.models[2] = domainmodel.ModelCatalog{ID: 2, PublicID: "acme/m-alt", ModelDisplayName: "M alt", Lifecycle: domainmodel.LifecycleLive, Active: &live}
	alt := uint(2)
	h.s.offerings[20] = domainmodel.ProviderModel{
		ID: 20, ProviderID: 80, ModelCatalogID: &alt, ModelPublicID: "acme/m", ModelDisplayName: "M", ProviderOriginalModelID: "m-alt",
		Active: true, PricingSource: domainmodel.PricingSourceSynced,
		Pricing: domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 5, Currency: "USD"}}},
	}
	h.svc.providers.(fakeProviders)[80] = &domainmodel.Provider{ID: 80, Active: true, Kind: domainmodel.ProviderCustom, DisplayName: "Q"}
	return h
}

func TestRoutedGuardChecksEveryModelServingASharedKey(t *testing.T) {
	h := sharedKeyHarness(t)
	_, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "offering 20") {
		t.Fatalf("refusal %v does not name offering 20, the one routing would select", err)
	}
	if h.s.offerings[10].PausedAt != nil {
		t.Fatal("a refused pause paused the offering")
	}
	if h.s.locks[2] == 0 {
		t.Fatal("the write did not lock model 2, which serves the shared key")
	}

	m2 := h.s.models[2]
	off := false
	m2.Lifecycle, m2.Active = domainmodel.LifecycleDraft, &off
	h.s.models[2] = m2
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatalf("pausing with only a draft's offering on the key: %v", err)
	}
}

func TestRoutedGuardAfterWriteSeesOtherModelsOfTheKey(t *testing.T) {
	h := sharedKeyHarness(t)
	twenty := h.s.offerings[20]
	twenty.Active = false
	twenty.Pricing = domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.Per1KPromptTokens, Amount: 0, Currency: "USD"}}}
	h.s.offerings[20] = twenty
	_, err := h.svc.UpdateOffering(ctx(), "5", 20, OfferingChange{Active: ptrBool(true)}, "launch")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if h.s.offerings[20].Active {
		t.Fatal("a refused activation activated the offering")
	}
	if h.s.locks[1] == 0 {
		t.Fatal("the write did not lock model 1, which serves the shared key")
	}
}

func TestKeyModelLocksRefuseAModelThatJoinedTheKeyMeanwhile(t *testing.T) {
	h := sharedKeyHarness(t)
	h.s.afterLock = func(s *store) {
		live := true
		s.models[3] = domainmodel.ModelCatalog{ID: 3, PublicID: "acme/m-new", Lifecycle: domainmodel.LifecycleLive, Active: &live}
		three := uint(3)
		s.offerings[30] = domainmodel.ProviderModel{ID: 30, ProviderID: 80, ModelCatalogID: &three, ModelPublicID: "acme/m",
			ProviderOriginalModelID: "m-new", Active: true, Pricing: prompt(1)}
	}
	_, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "started serving") {
		t.Fatalf("error %v; want the retry conflict", err)
	}
	if h.s.offerings[11].PausedAt != nil {
		t.Fatal("a refused pause paused the offering")
	}
	if h.s.locks[3] != 0 {
		t.Fatal("model 3, not among the models read before the locks, was locked anyway")
	}
}

func TestRoutedGuardProtectsAnOfferingWithNoModel(t *testing.T) {
	h := sharedKeyHarness(t)
	twenty := h.s.offerings[20]
	twenty.ModelCatalogID = nil
	twenty.Pricing = prompt(0)
	h.s.offerings[20] = twenty
	at := time.Now()
	for _, id := range []uint{10, 11} {
		pm := h.s.offerings[id]
		pm.PausedAt, pm.PausedReason = &at, domainmodel.PausedReasonAdmin
		h.s.offerings[id] = pm
	}

	_, err := h.svc.UpdateOffering(ctx(), "5", 20, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	_, err = h.svc.UpdateOffering(ctx(), "5", 20, OfferingChange{Active: ptrBool(false)}, "retire")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if pm := h.s.offerings[20]; pm.PausedAt != nil || !pm.Active {
		t.Fatal("a refused write changed the unlinked offering")
	}
	if h.s.locks[1] == 0 {
		t.Fatal("the write did not lock model 1, which serves the key")
	}

	eleven := h.s.offerings[11]
	eleven.PausedAt, eleven.PausedReason = nil, ""
	h.s.offerings[11] = eleven
	if _, err := h.svc.UpdateOffering(ctx(), "5", 20, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatalf("pausing the unlinked offering with a billable route left: %v", err)
	}
}

func TestSetUnlinkedOfferingPriceIsGuardedLikeASellPrice(t *testing.T) {
	h := sharedKeyHarness(t)
	twenty := h.s.offerings[20]
	twenty.ModelCatalogID = nil
	twenty.Pricing = prompt(0)
	h.s.offerings[20] = twenty
	at := time.Now()
	for _, id := range []uint{10, 11} {
		pm := h.s.offerings[id]
		pm.PausedAt, pm.PausedReason = &at, domainmodel.PausedReasonAdmin
		h.s.offerings[id] = pm
	}

	_, err := h.svc.SetUnlinkedOfferingPrice(ctx(), "5", 20, prompt(7), nil, prompt(2), "stale")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "changed since it was read") {
		t.Fatalf("got %v; want the stale-version conflict", err)
	}
	_, err = h.svc.SetUnlinkedOfferingPrice(ctx(), "5", 20, prompt(0), nil, promptOnly(2), "prompt only")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "offering 20") {
		t.Fatalf("got %v; want the routed guard naming offering 20", err)
	}
	if got := h.s.offerings[20].Pricing; len(got.Lines) != 2 || got.Lines[0].Amount != 0 {
		t.Fatalf("a refused write changed offering 20 to %v", got)
	}

	pm, err := h.svc.SetUnlinkedOfferingPrice(ctx(), "5", 20, prompt(0), nil, prompt(2), "reprice")
	if err != nil {
		t.Fatal(err)
	}
	if pm.Pricing.Lines[0].Amount != 2 || pm.PricingSource != domainmodel.PricingSourceManual {
		t.Fatalf("offering 20 is %v (%s); want 2, manual", pm.Pricing, pm.PricingSource)
	}
	if c := h.openLegacy(20); c == nil || c.Price.Lines[0].Amount != 2 {
		t.Fatalf("offering 20's open legacy cost is %+v; want 2", c)
	}
	if h.s.locks[1] == 0 {
		t.Fatal("the write did not lock model 1, which serves the key")
	}

	_, err = h.svc.SetUnlinkedOfferingPrice(ctx(), "5", 10, prompt(1), nil, prompt(3), "linked")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "belongs to model 1") {
		t.Fatalf("got %v; want the linked-offering refusal", err)
	}
}

func TestRoutedGuardRefusesResumingAnUnlinkedOfferingThatTakesTheKey(t *testing.T) {
	h := sharedKeyHarness(t)
	twenty := h.s.offerings[20]
	twenty.ModelCatalogID = nil
	twenty.Pricing = promptOnly(0)
	at := time.Now()
	twenty.PausedAt, twenty.PausedReason = &at, domainmodel.PausedReasonAdmin
	h.s.offerings[20] = twenty
	_, err := h.svc.UpdateOffering(ctx(), "5", 20, OfferingChange{Paused: ptrBool(false)}, "back")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if h.s.offerings[20].PausedAt == nil {
		t.Fatal("a refused resume resumed the offering")
	}
}

func retiredFallback(t *testing.T) *harness {
	t.Helper()
	h := sharedKeyHarness(t)
	h.s.setPricing(10, domainmodel.Pricing{})
	h.s.setPricing(11, domainmodel.Pricing{})
	h.s.setPricing(20, prompt(5))
	m2 := h.s.models[2]
	off := false
	m2.Lifecycle, m2.Active = domainmodel.LifecycleRetired, &off
	h.s.models[2] = m2
	return h
}

func TestRoutedGuardProtectsAFallbackRateFromANonLiveModel(t *testing.T) {
	h := retiredFallback(t)
	_, err := h.svc.UpdateOffering(ctx(), "5", 20, OfferingChange{Active: ptrBool(false)}, "off")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "offering 10") {
		t.Fatalf("refusal %v; want it to name offering 10, the routed one", err)
	}
	if !h.s.offerings[20].Active {
		t.Fatal("a refused deactivation deactivated offering 20")
	}
	_, err = h.svc.AppendSellPrice(ctx(), "5", 2, uptr(20), promptOnly(5), "prompt only")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if got := h.s.offerings[20].Pricing; domainmodel.PricingHash(got.Lines) != domainmodel.PricingHash(prompt(5).Lines) {
		t.Fatalf("a refused override still mirrored %+v onto offering 20", got)
	}
	if h.s.locks[1] == 0 {
		t.Fatal("the write did not lock model 1, which serves the key")
	}

	if _, err := h.svc.AppendSellPrice(ctx(), "5", 2, uptr(20), prompt(7), "reprice"); err != nil {
		t.Fatalf("a complete override on the retired model's offering: %v", err)
	}
	if _, err := h.svc.UpdateOffering(ctx(), "5", 20, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatalf("pausing the rate's source keeps it in the rate: %v", err)
	}

	h.s.setPricing(11, prompt(9))
	if _, err := h.svc.UpdateOffering(ctx(), "5", 20, OfferingChange{Active: ptrBool(false)}, "off"); err != nil {
		t.Fatalf("deactivating with the routed offering billable on its own price: %v", err)
	}
}

func TestRetiringChecksTheRoutesThatSurviveOnOtherCatalogs(t *testing.T) {
	h := sharedKeyHarness(t)
	_, _, err := h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleRetired, "sunset")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "offering 20") {
		t.Fatalf("refusal %v; want it to name offering 20, which routing would select", err)
	}
	if h.s.models[1].Lifecycle != domainmodel.LifecycleLive {
		t.Fatal("a refused retirement retired the model")
	}
	if h.s.locks[2] == 0 {
		t.Fatal("the retirement did not lock model 2, which serves the key")
	}

	h.s.setPricing(20, prompt(5))
	if _, _, err := h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleRetired, "sunset"); err != nil {
		t.Fatalf("retiring with a billable surviving route: %v", err)
	}
}

func TestRetiringWithdrawsAKeyNothingElseServes(t *testing.T) {
	h := sharedKeyHarness(t)
	twenty := h.s.offerings[20]
	twenty.Active = false
	h.s.offerings[20] = twenty
	if _, _, err := h.svc.ChangeLifecycle(ctx(), "5", 1, domainmodel.LifecycleRetired, "sunset"); err != nil {
		t.Fatalf("retiring the only model serving the key: %v", err)
	}
	if h.s.models[1].Lifecycle != domainmodel.LifecycleRetired {
		t.Fatal("the model was not retired")
	}
}

func TestRenamingADraftKeepsTheRoutesOfItsOldKeyBillable(t *testing.T) {
	h := retiredFallback(t)
	m2 := h.s.models[2]
	m2.Lifecycle = domainmodel.LifecycleDraft
	h.s.models[2] = m2
	newID := "acme/m-renamed"
	_, err := h.svc.UpdateModel(ctx(), "5", 2, ModelAttributes{PublicID: &newID}, "rename")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "offering 10") {
		t.Fatalf("refusal %v; want it to name offering 10, the routed one", err)
	}
	if got := h.s.offerings[20].ModelPublicID; got != "acme/m" {
		t.Fatalf("a refused rename re-keyed offering 20 to %q", got)
	}
	if h.s.locks[1] == 0 {
		t.Fatal("the rename did not lock model 1, which serves the old key")
	}

	h.s.setPricing(11, prompt(9))
	got, err := h.svc.UpdateModel(ctx(), "5", 2, ModelAttributes{PublicID: &newID}, "rename")
	if err != nil || got.PublicID != newID {
		t.Fatalf("renaming with the routed offering billable on its own price = %+v, %v", got, err)
	}
	if h.s.offerings[20].ModelPublicID != newID {
		t.Fatal("the rename did not re-key offering 20")
	}
}

func TestRenamingADraftRefusesTwoOfferingsOfOneProvider(t *testing.T) {
	h := newHarness(t)
	m := h.s.models[1]
	m.Lifecycle = domainmodel.LifecycleDraft
	h.s.models[1] = m
	eleven := h.s.offerings[11]
	eleven.ProviderID = h.s.offerings[10].ProviderID
	eleven.ModelPublicID = "acme/m-legacy"
	h.s.offerings[11] = eleven

	newID := "acme/renamed"
	_, err := h.svc.UpdateModel(ctx(), "5", 1, ModelAttributes{PublicID: &newID}, "rename")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "offerings 10 (acme/m) and 11 (acme/m-legacy)") {
		t.Fatalf("refusal %v; want it to name offerings 10 and 11", err)
	}
	for _, id := range h.offerings {
		if got := h.s.offerings[id].ModelPublicID; got == newID {
			t.Fatalf("a refused rename re-keyed offering %d", id)
		}
	}
	if h.s.models[1].PublicID != "acme/m" {
		t.Fatal("a refused rename renamed the model")
	}
}

func TestALegacyRefreshKeepsARenamedDraftsID(t *testing.T) {
	h := newHarness(t)
	m := h.s.models[1]
	off := false
	m.Lifecycle, m.Active = domainmodel.LifecycleDraft, &off
	h.s.models[1] = m
	stale := m
	newID := "acme/renamed"
	if _, err := h.svc.UpdateModel(ctx(), "5", 1, ModelAttributes{PublicID: &newID}, "rename"); err != nil {
		t.Fatal(err)
	}
	if got := h.s.models[1].PublicID; got != newID {
		t.Fatalf("stored public id %q after the rename; want %q", got, newID)
	}
	if err := reposOf(h.s).Catalogs.Update(ctx(), &stale); err != nil {
		t.Fatal(err)
	}
	if got := h.s.models[1].PublicID; got != newID {
		t.Fatalf("a stale refresh put the public id back to %q", got)
	}
}

func TestRoutedGuardRefusesAReplacementPricedWithAnUnknownUnit(t *testing.T) {
	h := newHarness(t)
	unknown := prompt(9)
	unknown.Lines = append(unknown.Lines, domainmodel.PriceLine{Unit: "per_1k_future_tokens", Amount: 3, Currency: "USD"})
	h.s.setPricing(11, unknown)
	_, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance")
	requireType(t, err, platformerrors.ErrorTypeConflict)
	if !strings.Contains(err.Error(), "offering 11") {
		t.Fatalf("refusal %v; want it to name offering 11, which routing would select", err)
	}
	if h.s.offerings[10].PausedAt != nil {
		t.Fatal("a refused pause paused offering 10")
	}
	h.s.setPricing(11, prompt(9))
	if _, err := h.svc.UpdateOffering(ctx(), "5", 10, OfferingChange{Paused: ptrBool(true)}, "maintenance"); err != nil {
		t.Fatalf("pausing with a billable replacement: %v", err)
	}
}

func TestWritesConditionalOnTheUpstreamIDRefuseARemappedOffering(t *testing.T) {
	read := "m"
	remap := func(id uint) func(*store) {
		return func(s *store) {
			pm := s.offerings[id]
			pm.ProviderOriginalModelID = "m-remapped"
			s.offerings[id] = pm
		}
	}
	requireStaleUpstream := func(t *testing.T, err error) {
		t.Helper()
		requireType(t, err, platformerrors.ErrorTypeConflict)
		if !strings.Contains(err.Error(), `now forwards to upstream model "m-remapped", not "m"`) {
			t.Fatalf("got %v; want the stale-upstream conflict", err)
		}
	}

	t.Run("override", func(t *testing.T) {
		h := newHarness(t)
		h.s.afterLock = remap(11)
		_, err := h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, uptr(11), uptr(0), &read, prompt(300), "sync-model-pricing")
		requireStaleUpstream(t, err)
		if len(h.s.sells) != 0 || h.s.offerings[11].Pricing.Lines[0].Amount != 1 {
			t.Fatalf("a refused override wrote: sells %+v, pricing %+v", h.s.sells, h.s.offerings[11].Pricing)
		}
		current := "m-remapped"
		if _, err := h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, uptr(11), uptr(0), &current, prompt(300), "sync-model-pricing"); err != nil {
			t.Fatalf("the current upstream id: %v", err)
		}
	})

	t.Run("a model default takes no upstream id", func(t *testing.T) {
		h := newHarness(t)
		_, err := h.svc.AppendSellPriceIfOpen(ctx(), "5", 1, nil, uptr(0), &read, prompt(300), "default")
		requireType(t, err, platformerrors.ErrorTypeValidation)
	})

	t.Run("token limits", func(t *testing.T) {
		h := newHarness(t)
		h.s.afterLock = remap(11)
		limits := domainmodel.TokenLimits{ContextLength: 2000, MaxCompletionTokens: 200}
		_, err := h.svc.UpdateOffering(ctx(), "5", 11, OfferingChange{TokenLimits: &limits, ExpectedUpstreamModelID: &read}, "limits")
		requireStaleUpstream(t, err)
		if h.s.offerings[11].TokenLimits != nil {
			t.Fatalf("a refused edit wrote token limits %+v", h.s.offerings[11].TokenLimits)
		}
	})

	t.Run("unlinked offering price", func(t *testing.T) {
		h := sharedKeyHarness(t)
		twenty := h.s.offerings[20]
		twenty.ModelCatalogID, twenty.ProviderOriginalModelID = nil, "m"
		h.s.offerings[20] = twenty
		h.s.afterLock = remap(20)
		_, err := h.svc.SetUnlinkedOfferingPrice(ctx(), "5", 20, twenty.Pricing, &read, prompt(2), "sync-model-pricing")
		requireStaleUpstream(t, err)
		if domainmodel.PricingHash(h.s.offerings[20].Pricing.Lines) != domainmodel.PricingHash(twenty.Pricing.Lines) {
			t.Fatalf("a refused price wrote %+v", h.s.offerings[20].Pricing)
		}
	})
}
