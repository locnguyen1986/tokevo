package catalogadmin

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/offeringprice"
)

type previewUsage struct {
	rows      []offeringprice.UsageRow
	offerings []uint
	fallbacks []offeringprice.FallbackKey
}

func (u *previewUsage) UsageForOfferings(_ context.Context, offeringIDs []uint, fallbacks []offeringprice.FallbackKey, _ time.Time) ([]offeringprice.UsageRow, error) {
	u.offerings, u.fallbacks = offeringIDs, fallbacks
	return u.rows, nil
}

func TestPreviewPriceExcludesAmbiguousFallbackRows(t *testing.T) {
	h := newHarness(t)
	sibling := h.s.offerings[11]
	sibling.ProviderID = 70
	h.s.offerings[11] = sibling
	if _, err := h.svc.AppendSellPrice(ctx(), "5", h.modelID, nil, prompt(2000), "default"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", h.modelID, uptr(11), prompt(7000), "override"); err != nil {
		t.Fatal(err)
	}
	usage := &previewUsage{rows: []offeringprice.UsageRow{
		{ChosenOfferingID: uptr(11), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.007")},
		{ProviderID: uptr(70), ModelKey: "acme/m", PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.5")},
		{ProviderID: uptr(70), ModelKey: "acme/m", PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.5")},
		{ProviderID: uptr(70), ModelKey: "acme/m", PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.5")},
	}}
	h.svc.previewer = offeringprice.NewPreviewer(usage)

	res, ids, err := h.svc.PreviewPrice(ctx(), h.modelID, uptr(11), prompt(9000))
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != 11 || len(usage.offerings) != 1 || usage.offerings[0] != 11 {
		t.Fatalf("affected %v, usage read for %v; want offering 11 only", ids, usage.offerings)
	}
	if res.AmbiguousFallbackRows != 3 || res.Rows != 1 || res.FallbackRows != 0 {
		t.Fatalf("ambiguous %d, rows %d, fallback %d; want 3, 1, 0", res.AmbiguousFallbackRows, res.Rows, res.FallbackRows)
	}
	for name, pair := range map[string][2]decimal.Decimal{
		"OldTotal":     {res.OldTotal, decimal.RequireFromString("0.007")},
		"NewTotal":     {res.NewTotal, decimal.RequireFromString("0.009")},
		"ChargedTotal": {res.ChargedTotal, decimal.RequireFromString("0.007")},
	} {
		if !pair[0].Equal(pair[1]) {
			t.Fatalf("%s = %s; want %s", name, pair[0], pair[1])
		}
	}

	usage.rows = usage.rows[1:]
	res, _, err = h.svc.PreviewPrice(ctx(), h.modelID, nil, prompt(3000))
	if err != nil {
		t.Fatal(err)
	}
	if res.AmbiguousFallbackRows != 3 || res.Rows != 0 || !res.OldTotal.IsZero() {
		t.Fatalf("default preview: ambiguous %d, rows %d, old %s; want 3, 0, 0", res.AmbiguousFallbackRows, res.Rows, res.OldTotal)
	}
}

func TestPreviewPriceKeepsFallbackRowsAtOnePrice(t *testing.T) {
	h := newHarness(t)
	sibling := h.s.offerings[11]
	sibling.ProviderID = 70
	h.s.offerings[11] = sibling
	if _, err := h.svc.AppendSellPrice(ctx(), "5", h.modelID, nil, prompt(2000), "default"); err != nil {
		t.Fatal(err)
	}
	usage := &previewUsage{rows: []offeringprice.UsageRow{{ProviderID: uptr(70), ModelKey: "acme/m", PromptTokens: 1000}}}
	h.svc.previewer = offeringprice.NewPreviewer(usage)

	res, _, err := h.svc.PreviewPrice(ctx(), h.modelID, nil, prompt(3000))
	if err != nil {
		t.Fatal(err)
	}
	if res.AmbiguousFallbackRows != 0 || res.Rows != 1 || res.FallbackRows != 1 || !res.NewTotal.Equal(decimal.RequireFromString("0.003")) {
		t.Fatalf("ambiguous %d, rows %d, fallback %d, new %s; want 0, 1, 1, 0.003", res.AmbiguousFallbackRows, res.Rows, res.FallbackRows, res.NewTotal)
	}
}

func TestPreviewPricePassesEachOfferingsKey(t *testing.T) {
	h := newHarness(t)
	alt := h.s.offerings[11]
	alt.ModelPublicID = "acme/m-legacy"
	h.s.offerings[11] = alt
	if _, err := h.svc.AppendSellPrice(ctx(), "5", h.modelID, nil, prompt(2000), "default"); err != nil {
		t.Fatal(err)
	}
	usage := &previewUsage{}
	h.svc.previewer = offeringprice.NewPreviewer(usage)
	if _, _, err := h.svc.PreviewPrice(ctx(), h.modelID, nil, prompt(3000)); err != nil {
		t.Fatal(err)
	}
	want := map[offeringprice.FallbackKey]bool{
		{ProviderID: 70, ModelKey: "acme/m"}: true, {ProviderID: 71, ModelKey: "acme/m-legacy"}: true, {ProviderID: 72, ModelKey: "acme/m"}: true,
	}
	if len(usage.fallbacks) != len(want) {
		t.Fatalf("fallbacks %v; want %v", usage.fallbacks, want)
	}
	for _, f := range usage.fallbacks {
		if !want[f] {
			t.Fatalf("fallbacks %v; want %v", usage.fallbacks, want)
		}
	}
}

func TestPreviewPriceAffectsWhatTheWriteMirrors(t *testing.T) {
	h := newHarness(t)
	unpriced := h.s.offerings[11]
	unpriced.Pricing = domainmodel.Pricing{}
	h.s.offerings[11] = unpriced
	h.svc.previewer = offeringprice.NewPreviewer(&previewUsage{})

	_, ids, err := h.svc.PreviewPrice(ctx(), h.modelID, nil, prompt(100))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []uint{10, 12}) {
		t.Fatalf("default preview affects %v; want [10 12]", ids)
	}
	before := map[uint]domainmodel.Pricing{}
	for id, pm := range h.s.offerings {
		before[id] = pm.Pricing
	}
	if _, err := h.svc.AppendSellPrice(ctx(), "5", h.modelID, nil, prompt(100), "default"); err != nil {
		t.Fatal(err)
	}
	written := []uint{}
	for _, id := range h.offerings {
		if domainmodel.PricingHash(h.s.offerings[id].Pricing.Lines) != domainmodel.PricingHash(before[id].Lines) {
			written = append(written, id)
		}
	}
	if !slices.Equal(written, ids) {
		t.Fatalf("the default wrote %v; the preview showed %v", written, ids)
	}

	_, ids, err = h.svc.PreviewPrice(ctx(), h.modelID, uptr(11), prompt(200))
	if err != nil || !slices.Equal(ids, []uint{11}) {
		t.Fatalf("override preview affects %v, %v; want [11]", ids, err)
	}
}

func TestPreviewPriceBaselineIsWhatAdmissionCharges(t *testing.T) {
	h := newHarness(t)
	legacy := h.s.offerings[10]
	legacy.Pricing = prompt(4000)
	h.s.offerings[10] = legacy
	usage := &previewUsage{rows: []offeringprice.UsageRow{{ChosenOfferingID: uptr(10), PromptTokens: 1000}}}
	h.svc.previewer = offeringprice.NewPreviewer(usage)

	res, _, err := h.svc.PreviewPrice(ctx(), h.modelID, uptr(10), prompt(4000))
	if err != nil {
		t.Fatal(err)
	}
	if !res.OldTotal.Equal(decimal.RequireFromString("0.004")) || !res.Difference.IsZero() {
		t.Fatalf("pre-cutover: old %s, difference %s; want 0.004, 0", res.OldTotal, res.Difference)
	}

	h.s.sells = append(h.s.sells, domainmodel.SellPriceVersion{ID: 900, ModelCatalogID: h.modelID, ProviderModelID: uptr(10), Price: prompt(6000)})
	if res, _, err = h.svc.PreviewPrice(ctx(), h.modelID, uptr(10), prompt(5000)); err != nil {
		t.Fatal(err)
	}
	if !res.OldTotal.Equal(decimal.RequireFromString("0.004")) || !res.Difference.Equal(decimal.RequireFromString("0.001")) {
		t.Fatalf("pre-cutover with a sell version: old %s, difference %s; want 0.004, 0.001", res.OldTotal, res.Difference)
	}

	h.cutover = true
	if res, _, err = h.svc.PreviewPrice(ctx(), h.modelID, uptr(10), prompt(5000)); err != nil {
		t.Fatal(err)
	}
	if !res.OldTotal.Equal(decimal.RequireFromString("0.006")) || !res.Difference.Equal(decimal.RequireFromString("-0.001")) {
		t.Fatalf("after cutover: old %s, difference %s; want 0.006, -0.001", res.OldTotal, res.Difference)
	}
}

func TestPreviewPriceUnpricedRowUsesModelWideRate(t *testing.T) {
	h := newHarness(t)
	set := func(id uint, p domainmodel.Pricing, active bool) {
		pm := h.s.offerings[id]
		pm.Pricing, pm.Active = p, active
		h.s.offerings[id] = pm
	}
	set(10, prompt(1000), true)
	set(11, domainmodel.Pricing{}, true)
	set(12, prompt(3000), true)
	usage := &previewUsage{rows: []offeringprice.UsageRow{{ChosenOfferingID: uptr(11), PromptTokens: 1000}}}
	h.svc.previewer = offeringprice.NewPreviewer(usage)

	res, ids, err := h.svc.PreviewPrice(ctx(), h.modelID, uptr(10), prompt(2000))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []uint{10}) || slices.Contains(usage.offerings, 11) {
		t.Fatalf("affected %v, usage read for %v; offering 11's rate does not move", ids, usage.offerings)
	}
	if res.Rows != 0 || !res.Difference.IsZero() {
		t.Fatalf("rows %d, difference %s; want 0, 0", res.Rows, res.Difference)
	}

	res, ids, err = h.svc.PreviewPrice(ctx(), h.modelID, uptr(12), prompt(5000))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []uint{12}) || !slices.Contains(usage.offerings, 11) {
		t.Fatalf("affected %v, usage read for %v; want 11's traffic re-rated", ids, usage.offerings)
	}
	if res.Rows != 1 || !res.OldTotal.Equal(decimal.RequireFromString("0.003")) || !res.NewTotal.Equal(decimal.RequireFromString("0.005")) {
		t.Fatalf("rows %d, old %s, new %s; want 1, 0.003, 0.005", res.Rows, res.OldTotal, res.NewTotal)
	}

	if res, _, err = h.svc.PreviewPrice(ctx(), h.modelID, uptr(12), prompt(500)); err != nil {
		t.Fatal(err)
	}
	if !res.NewTotal.Equal(decimal.RequireFromString("0.001")) {
		t.Fatalf("new %s; want 0.001, 10's rate", res.NewTotal)
	}
}

func TestPreviewPriceReratesUnpricedRowsOutsideTheModel(t *testing.T) {
	h := newHarness(t)
	set := func(id uint, p domainmodel.Pricing, active bool) {
		pm := h.s.offerings[id]
		pm.Pricing, pm.Active = p, active
		h.s.offerings[id] = pm
	}
	set(10, prompt(1000), true)
	set(11, prompt(3000), true)
	set(12, prompt(1000), false)
	h.svc.providers.(fakeProviders)[71].Active = false
	other := uint(2)
	h.s.offerings[40] = domainmodel.ProviderModel{ID: 40, ProviderID: 70, ModelCatalogID: &other, ModelPublicID: "acme/m",
		ProviderOriginalModelID: "m-other", Active: true}
	h.s.offerings[41] = domainmodel.ProviderModel{ID: 41, ProviderID: 72, ModelPublicID: "acme/m",
		ProviderOriginalModelID: "m-loose", Active: true}
	h.s.offerings[42] = domainmodel.ProviderModel{ID: 42, ProviderID: 72, ModelPublicID: "acme/other",
		ProviderOriginalModelID: "other", Active: true}
	usage := &previewUsage{rows: []offeringprice.UsageRow{
		{ChosenOfferingID: uptr(40), PromptTokens: 1000}, {ChosenOfferingID: uptr(41), PromptTokens: 1000}}}
	h.svc.previewer = offeringprice.NewPreviewer(usage)

	res, ids, err := h.svc.PreviewPrice(ctx(), h.modelID, uptr(11), prompt(5000))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []uint{11}) {
		t.Fatalf("affected %v; want only the priced offering 11", ids)
	}
	if !slices.Contains(usage.offerings, 40) || !slices.Contains(usage.offerings, 41) || slices.Contains(usage.offerings, 42) {
		t.Fatalf("usage read for %v; want the unpriced rows 40 and 41 of acme/m, not 42 of another key", usage.offerings)
	}
	if res.Rows != 2 || !res.OldTotal.Equal(decimal.RequireFromString("0.006")) || !res.NewTotal.Equal(decimal.RequireFromString("0.01")) {
		t.Fatalf("rows %d, old %s, new %s; want 2, 0.006, 0.01", res.Rows, res.OldTotal, res.NewTotal)
	}

	if _, _, err := h.svc.PreviewPrice(ctx(), h.modelID, uptr(10), prompt(2000)); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(usage.offerings, 40) || slices.Contains(usage.offerings, 41) {
		t.Fatalf("usage read for %v; the rate of acme/m does not move", usage.offerings)
	}
}
