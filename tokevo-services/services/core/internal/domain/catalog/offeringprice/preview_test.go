package offeringprice

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type fakeUsage struct {
	rows      []UsageRow
	offerings []uint
	fallbacks []FallbackKey
	since     time.Time
	called    bool
}

func (f *fakeUsage) UsageForOfferings(_ context.Context, offeringIDs []uint, fallbacks []FallbackKey, since time.Time) ([]UsageRow, error) {
	f.offerings, f.fallbacks, f.since, f.called = offeringIDs, fallbacks, since, true
	return f.rows, nil
}

func i64(v int64) *int64 { return &v }

func promptPrice(amount domainmodel.MicroUSD) domainmodel.Pricing { return price(amount) }

func TestPreviewRatesRowsByDecisionAndFallback(t *testing.T) {
	usage := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.001")},
		{ChosenOfferingID: uptr(5), OrganizationID: i64(2), PromptTokens: 2000, Settled: true, RecordedUSD: decimal.RequireFromString("0.002")},
		{ProviderID: uptr(70), ModelKey: "acme/m-alt", OrganizationID: i64(1), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.003")},
		{ChosenOfferingID: uptr(99), OrganizationID: i64(3), PromptTokens: 1000},
	}}
	now := time.Unix(1_800_000_000, 0).UTC()
	p := NewPreviewer(usage)
	p.now = func() time.Time { return now }

	got, err := p.Preview(context.Background(), []PreviewOffering{
		{OfferingID: 5, ProviderID: 50, ModelKey: "acme/m", Old: promptPrice(1000), New: promptPrice(2000)},
		{OfferingID: 6, ProviderID: 70, ModelKey: "acme/m-alt", Old: promptPrice(3000), New: promptPrice(3000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantFallbacks := []FallbackKey{{ProviderID: 50, ModelKey: "acme/m"}, {ProviderID: 70, ModelKey: "acme/m-alt"}}
	if !usage.since.Equal(now.Add(-PreviewWindow)) || len(usage.offerings) != 2 ||
		len(usage.fallbacks) != 2 || usage.fallbacks[0] != wantFallbacks[0] || usage.fallbacks[1] != wantFallbacks[1] {
		t.Fatalf("reader asked for %v %v since %v; want each offering's own key", usage.offerings, usage.fallbacks, usage.since)
	}
	want := func(field string, got decimal.Decimal, s string) {
		t.Helper()
		if !got.Equal(decimal.RequireFromString(s)) {
			t.Fatalf("%s = %s; want %s", field, got, s)
		}
	}
	want("OldTotal", got.OldTotal, "0.006")
	want("NewTotal", got.NewTotal, "0.009")
	want("Difference", got.Difference, "0.003")
	want("ChargedTotal", got.ChargedTotal, "0.006")
	if got.Rows != 3 || got.Organizations != 2 || got.FallbackRows != 1 {
		t.Fatalf("rows %d, organizations %d, fallback rows %d; want 3, 2, 1", got.Rows, got.Organizations, got.FallbackRows)
	}
	if got.FallbackShare < 0.333 || got.FallbackShare > 0.334 {
		t.Fatalf("fallback share %v; want 1/3", got.FallbackShare)
	}
}

func TestPreviewWithNoUsage(t *testing.T) {
	p := NewPreviewer(&fakeUsage{})
	got, err := p.Preview(context.Background(), []PreviewOffering{{OfferingID: 5, ProviderID: 50, New: promptPrice(1)}})
	if err != nil || got.Rows != 0 || !got.Difference.IsZero() || got.FallbackShare != 0 {
		t.Fatalf("no usage: %+v, %v", got, err)
	}
}

func TestPreviewWithNoOfferingsReadsNothing(t *testing.T) {
	usage := &fakeUsage{}
	got, err := NewPreviewer(usage).Preview(context.Background(), nil)
	if err != nil || got.Rows != 0 || usage.called {
		t.Fatalf("no offerings: %+v, %v, reader called %v", got, err, usage.called)
	}
}

func TestPreviewExcludesAmbiguousFallbackRows(t *testing.T) {
	usage := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.001")},
		{ProviderID: uptr(50), OrganizationID: i64(2), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.5")},
		{ProviderID: uptr(50), OrganizationID: i64(3), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.5")},
		{ProviderID: uptr(70), OrganizationID: i64(1), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.003")},
	}}
	got, err := NewPreviewer(usage).Preview(context.Background(), []PreviewOffering{
		{OfferingID: 5, ProviderID: 50, Old: promptPrice(1000), New: promptPrice(2000)},
		{OfferingID: 6, ProviderID: 50, Old: promptPrice(1000), New: promptPrice(9000)},
		{OfferingID: 7, ProviderID: 70, Old: promptPrice(3000), New: promptPrice(4000)},
		{OfferingID: 8, ProviderID: 70, Old: promptPrice(3000), New: promptPrice(4000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.AmbiguousFallbackRows != 2 || got.Rows != 2 || got.FallbackRows != 1 || got.Organizations != 1 {
		t.Fatalf("ambiguous %d, rows %d, fallback %d, organizations %d; want 2, 2, 1, 1",
			got.AmbiguousFallbackRows, got.Rows, got.FallbackRows, got.Organizations)
	}
	if len(usage.fallbacks) != 2 {
		t.Fatalf("fallbacks asked for %v; want each (provider, key) once", usage.fallbacks)
	}
	for field, pair := range map[string][2]decimal.Decimal{
		"OldTotal":     {got.OldTotal, decimal.RequireFromString("0.004")},
		"NewTotal":     {got.NewTotal, decimal.RequireFromString("0.006")},
		"ChargedTotal": {got.ChargedTotal, decimal.RequireFromString("0.004")},
	} {
		if !pair[0].Equal(pair[1]) {
			t.Fatalf("%s = %s; want %s", field, pair[0], pair[1])
		}
	}
}

func TestPreviewJudgesAmbiguityAcrossUnaffectedSiblings(t *testing.T) {
	usage := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), PromptTokens: 1000},
		{ProviderID: uptr(50), PromptTokens: 1000},
	}}
	got, err := NewPreviewer(usage).Preview(context.Background(), []PreviewOffering{
		{OfferingID: 5, ProviderID: 50, Old: promptPrice(7000), New: promptPrice(9000)},
		{OfferingID: 6, ProviderID: 50, Old: promptPrice(2000), New: promptPrice(2000), Unaffected: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(usage.offerings) != 1 || usage.offerings[0] != 5 {
		t.Fatalf("usage read for %v; want the affected offering only", usage.offerings)
	}
	if got.AmbiguousFallbackRows != 1 || got.Rows != 1 || !got.NewTotal.Equal(decimal.RequireFromString("0.009")) {
		t.Fatalf("ambiguous %d, rows %d, new %s; want 1, 1, 0.009", got.AmbiguousFallbackRows, got.Rows, got.NewTotal)
	}
}

func TestPreviewJudgesAmbiguityPerProviderAndKey(t *testing.T) {
	usage := &fakeUsage{rows: []UsageRow{
		{ProviderID: uptr(50), ModelKey: "acme/m", OrganizationID: i64(1), PromptTokens: 1000},
		{ProviderID: uptr(50), ModelKey: "acme/m-alt", OrganizationID: i64(2), PromptTokens: 1000},
		{ProviderID: uptr(50), ModelKey: "acme/m-dup", OrganizationID: i64(3), PromptTokens: 1000},
	}}
	got, err := NewPreviewer(usage).Preview(context.Background(), []PreviewOffering{
		{OfferingID: 5, ProviderID: 50, ModelKey: "acme/m", Old: promptPrice(1000), New: promptPrice(2000)},
		{OfferingID: 6, ProviderID: 50, ModelKey: "acme/m-alt", Old: promptPrice(3000), New: promptPrice(3000), Unaffected: true},
		{OfferingID: 7, ProviderID: 50, ModelKey: "acme/m-dup", Old: promptPrice(1000), New: promptPrice(2000)},
		{OfferingID: 8, ProviderID: 50, ModelKey: "acme/m-dup", Old: promptPrice(5000), New: promptPrice(5000), Unaffected: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Rows != 1 || got.FallbackRows != 1 || got.AmbiguousFallbackRows != 1 ||
		!got.OldTotal.Equal(decimal.RequireFromString("0.001")) || !got.NewTotal.Equal(decimal.RequireFromString("0.002")) {
		t.Fatalf("rows %d, fallback %d, ambiguous %d, old %s, new %s; want 1, 1, 1, 0.001, 0.002",
			got.Rows, got.FallbackRows, got.AmbiguousFallbackRows, got.OldTotal, got.NewTotal)
	}
}

func TestPreviewCountsRequestsAndListsUnratedUnits(t *testing.T) {
	usage := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), PromptTokens: 1000},
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), PromptTokens: 1000},
	}}
	p := NewPreviewer(usage)
	perRequest := func(amount domainmodel.MicroUSD, extra ...domainmodel.PriceLine) domainmodel.Pricing {
		return domainmodel.Pricing{Lines: append([]domainmodel.PriceLine{{Unit: domainmodel.PerRequest, Amount: amount, Currency: "USD"}}, extra...)}
	}
	image := domainmodel.PriceLine{Unit: domainmodel.PerImage, Amount: 5000, Currency: "USD"}
	search := domainmodel.PriceLine{Unit: domainmodel.PerWebSearch, Amount: 7000, Currency: "USD"}
	got, err := p.Preview(context.Background(), []PreviewOffering{
		{OfferingID: 5, ProviderID: 50, Old: perRequest(1000, image), New: perRequest(3000, search)},
		{OfferingID: 6, ProviderID: 60, Old: domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.PerInternalReasoning, Amount: 1, Currency: "USD"}}}, Unaffected: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !got.OldTotal.Equal(decimal.RequireFromString("0.002")) || !got.NewTotal.Equal(decimal.RequireFromString("0.006")) {
		t.Fatalf("old %s, new %s; want 0.002, 0.006", got.OldTotal, got.NewTotal)
	}
	want := []domainmodel.PriceUnit{domainmodel.PerImage, domainmodel.PerWebSearch}
	if len(got.UnratedUnits) != 2 || got.UnratedUnits[0] != want[0] || got.UnratedUnits[1] != want[1] {
		t.Fatalf("unrated units %v; want %v", got.UnratedUnits, want)
	}
}

func TestPreviewExcludesRowsOfASharedProviderName(t *testing.T) {
	usage := &fakeUsage{rows: []UsageRow{
		{ProviderID: uptr(50), PromptTokens: 1000, AmbiguousProvider: true, Settled: true, RecordedUSD: decimal.RequireFromString("0.5")},
		{ProviderID: uptr(50), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.001")},
	}}
	got, err := NewPreviewer(usage).Preview(context.Background(), []PreviewOffering{
		{OfferingID: 5, ProviderID: 50, Old: promptPrice(1000), New: promptPrice(2000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.AmbiguousFallbackRows != 1 || got.Rows != 1 || !got.ChargedTotal.Equal(decimal.RequireFromString("0.001")) {
		t.Fatalf("ambiguous %d, rows %d, charged %s; want 1, 1, 0.001", got.AmbiguousFallbackRows, got.Rows, got.ChargedTotal)
	}
}

func TestPreviewLeavesOutVoiceTurns(t *testing.T) {
	usage := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), Source: "proxy", PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.001")},
		{ChosenOfferingID: uptr(5), OrganizationID: i64(2), Source: "realtime", PromptTokens: 5000, CompletionTokens: 5000, Settled: true, RecordedUSD: decimal.RequireFromString("0.9")},
		{ProviderID: uptr(50), ModelKey: "acme/m", OrganizationID: i64(3), Source: "speech", PromptTokens: 5000, Settled: true, RecordedUSD: decimal.RequireFromString("0.9")},
	}}
	got, err := NewPreviewer(usage).Preview(context.Background(), []PreviewOffering{
		{OfferingID: 5, ProviderID: 50, ModelKey: "acme/m", Old: promptPrice(1000), New: promptPrice(2000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.VoiceRows != 2 || got.Rows != 1 || got.Organizations != 1 || got.FallbackRows != 0 {
		t.Fatalf("voice %d, rows %d, organizations %d, fallback %d; want 2, 1, 1, 0", got.VoiceRows, got.Rows, got.Organizations, got.FallbackRows)
	}
	for field, pair := range map[string][2]decimal.Decimal{
		"OldTotal":     {got.OldTotal, decimal.RequireFromString("0.001")},
		"NewTotal":     {got.NewTotal, decimal.RequireFromString("0.002")},
		"ChargedTotal": {got.ChargedTotal, decimal.RequireFromString("0.001")},
	} {
		if !pair[0].Equal(pair[1]) {
			t.Fatalf("%s = %s; want %s", field, pair[0], pair[1])
		}
	}
}

func TestPreviewLeavesOutUnrateableRows(t *testing.T) {
	usage := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), Source: "proxy", PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.001")},
		{ChosenOfferingID: uptr(5), OrganizationID: i64(2), Source: "proxy", PromptTokens: 1000, CacheWriteTokens: 10, CacheWrite1hTokens: 20, Settled: true, RecordedUSD: decimal.RequireFromString("0.5")},
		{ProviderID: uptr(50), ModelKey: "acme/m", OrganizationID: i64(3), Source: "proxy", PromptTokens: 1000, CacheWrite1hTokens: -1, Settled: true, RecordedUSD: decimal.RequireFromString("0.5")},
	}}
	got, err := NewPreviewer(usage).Preview(context.Background(), []PreviewOffering{
		{OfferingID: 5, ProviderID: 50, ModelKey: "acme/m", Old: promptPrice(1000), New: promptPrice(2000)},
	})
	if err != nil {
		t.Fatalf("one unrateable row failed the preview: %v", err)
	}
	if got.UnrateableRows != 2 || got.Rows != 1 || got.Organizations != 1 || got.FallbackRows != 0 {
		t.Fatalf("unrateable %d, rows %d, organizations %d, fallback %d; want 2, 1, 1, 0", got.UnrateableRows, got.Rows, got.Organizations, got.FallbackRows)
	}
	for field, pair := range map[string][2]decimal.Decimal{
		"OldTotal":     {got.OldTotal, decimal.RequireFromString("0.001")},
		"NewTotal":     {got.NewTotal, decimal.RequireFromString("0.002")},
		"ChargedTotal": {got.ChargedTotal, decimal.RequireFromString("0.001")},
	} {
		if !pair[0].Equal(pair[1]) {
			t.Fatalf("%s = %s; want %s", field, pair[0], pair[1])
		}
	}
}

func TestPreviewKeepsEstimatesApartFromSettledCharges(t *testing.T) {
	usage := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), Source: "proxy", PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.001")},
		{ChosenOfferingID: uptr(5), OrganizationID: i64(2), Source: "proxy", PromptTokens: 1000, RecordedUSD: decimal.RequireFromString("0.25")},
	}}
	got, err := NewPreviewer(usage).Preview(context.Background(), []PreviewOffering{
		{OfferingID: 5, ProviderID: 50, ModelKey: "acme/m", Old: promptPrice(1000), New: promptPrice(2000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Rows != 2 || got.SettledRows != 1 {
		t.Fatalf("rows %d, settled rows %d; want 2, 1", got.Rows, got.SettledRows)
	}
	for field, pair := range map[string][2]decimal.Decimal{
		"ChargedTotal":   {got.ChargedTotal, decimal.RequireFromString("0.001")},
		"EstimatedTotal": {got.EstimatedTotal, decimal.RequireFromString("0.25")},
		"OldTotal":       {got.OldTotal, decimal.RequireFromString("0.002")},
		"NewTotal":       {got.NewTotal, decimal.RequireFromString("0.004")},
	} {
		if !pair[0].Equal(pair[1]) {
			t.Fatalf("%s = %s; want %s", field, pair[0], pair[1])
		}
	}
}

func boolPtr(v bool) *bool { return &v }

func requireTotals(t *testing.T, want map[string][2]decimal.Decimal) {
	t.Helper()
	for field, pair := range want {
		if !pair[0].Equal(pair[1]) {
			t.Fatalf("%s = %s; want %s", field, pair[0], pair[1])
		}
	}
}

func TestPreviewLeavesOutRowsWithoutReportedUsage(t *testing.T) {
	perRequest := func(amount domainmodel.MicroUSD) domainmodel.Pricing {
		p := promptPrice(1000)
		p.Lines = append(p.Lines, domainmodel.PriceLine{Unit: domainmodel.PerRequest, Amount: amount, Currency: "USD"})
		return p
	}
	offerings := []PreviewOffering{{OfferingID: 5, ProviderID: 50, ModelKey: "acme/m", Old: perRequest(1000), New: perRequest(5000)}}

	failed := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), Source: "passthrough", UsageReported: boolPtr(false)},
		{ProviderID: uptr(50), ModelKey: "acme/m", OrganizationID: i64(2), Source: "proxy", UsageReported: boolPtr(false)},
	}}
	got, err := NewPreviewer(failed).Preview(context.Background(), offerings)
	if err != nil {
		t.Fatal(err)
	}
	if got.UnreportedRows != 2 || got.Rows != 0 || got.Organizations != 0 || !got.Difference.IsZero() || !got.NewTotal.IsZero() {
		t.Fatalf("unreported %d, rows %d, organizations %d, new %s, difference %s; want 2, 0, 0, 0, 0",
			got.UnreportedRows, got.Rows, got.Organizations, got.NewTotal, got.Difference)
	}

	mixed := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), Source: "proxy", PromptTokens: 1000, UsageReported: boolPtr(true), Settled: true, RecordedUSD: decimal.RequireFromString("0.002")},
		{ChosenOfferingID: uptr(5), OrganizationID: i64(2), Source: "proxy", PromptTokens: 1000, Settled: true, RecordedUSD: decimal.RequireFromString("0.002")},
		{ChosenOfferingID: uptr(5), OrganizationID: i64(3), Source: "proxy", UsageReported: boolPtr(false)},
	}}
	got, err = NewPreviewer(mixed).Preview(context.Background(), offerings)
	if err != nil {
		t.Fatal(err)
	}
	if got.UnreportedRows != 1 || got.Rows != 2 || got.Organizations != 2 {
		t.Fatalf("unreported %d, rows %d, organizations %d; want 1, 2, 2", got.UnreportedRows, got.Rows, got.Organizations)
	}
	requireTotals(t, map[string][2]decimal.Decimal{
		"OldTotal": {got.OldTotal, decimal.RequireFromString("0.004")},
		"NewTotal": {got.NewTotal, decimal.RequireFromString("0.012")},
	})
}

func TestPreviewRatesARowUnderItsBillingDialect(t *testing.T) {
	tariff := func(completion domainmodel.MicroUSD) domainmodel.Pricing {
		return domainmodel.Pricing{Lines: []domainmodel.PriceLine{
			{Unit: domainmodel.PerImage, Amount: 40_000, Currency: "USD"},
			{Unit: domainmodel.PerRequest, Amount: 1000, Currency: "USD"},
			{Unit: domainmodel.Per1KPromptTokens, Amount: 1000, Currency: "USD"},
			{Unit: domainmodel.Per1KCompletionTokens, Amount: completion, Currency: "USD"},
		}}
	}
	offerings := []PreviewOffering{{OfferingID: 5, ProviderID: 50, ModelKey: "acme/img", Old: tariff(10_000), New: tariff(90_000)}}
	for _, source := range []string{"image", "transcription", "realtime_transcribe", "web_search", "web_fetch"} {
		t.Run(source, func(t *testing.T) {
			usage := &fakeUsage{rows: []UsageRow{
				{ChosenOfferingID: uptr(5), OrganizationID: i64(1), Source: source, PromptTokens: 50, CompletionTokens: 4000, CacheReadTokens: 10, UsageReported: boolPtr(true), Settled: true, RecordedUSD: decimal.RequireFromString("0.041")},
			}}
			got, err := NewPreviewer(usage).Preview(context.Background(), offerings)
			if err != nil {
				t.Fatal(err)
			}
			if got.Rows != 1 {
				t.Fatalf("rows %d; want 1", got.Rows)
			}
			requireTotals(t, map[string][2]decimal.Decimal{
				"OldTotal":   {got.OldTotal, decimal.RequireFromString("0.001")},
				"NewTotal":   {got.NewTotal, decimal.RequireFromString("0.001")},
				"Difference": {got.Difference, decimal.Zero},
			})
		})
	}
	text := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), Source: "passthrough", PromptTokens: 1000, CompletionTokens: 1000},
	}}
	got, err := NewPreviewer(text).Preview(context.Background(), offerings)
	if err != nil {
		t.Fatal(err)
	}
	requireTotals(t, map[string][2]decimal.Decimal{
		"OldTotal": {got.OldTotal, decimal.RequireFromString("0.012")},
		"NewTotal": {got.NewTotal, decimal.RequireFromString("0.092")},
	})
}

func TestPreviewLeavesOutRowsOfAnUnknownDialect(t *testing.T) {
	usage := &fakeUsage{rows: []UsageRow{
		{ChosenOfferingID: uptr(5), OrganizationID: i64(1), Source: "proxy", PromptTokens: 1000},
		{ChosenOfferingID: uptr(5), OrganizationID: i64(2), Source: "otlp", PromptTokens: 9000},
	}}
	got, err := NewPreviewer(usage).Preview(context.Background(), []PreviewOffering{
		{OfferingID: 5, ProviderID: 50, ModelKey: "acme/m", Old: promptPrice(1000), New: promptPrice(2000)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.UnknownDialectRows != 1 || got.Rows != 1 || got.Organizations != 1 {
		t.Fatalf("unknown dialect %d, rows %d, organizations %d; want 1, 1, 1", got.UnknownDialectRows, got.Rows, got.Organizations)
	}
	requireTotals(t, map[string][2]decimal.Decimal{
		"OldTotal": {got.OldTotal, decimal.RequireFromString("0.001")},
		"NewTotal": {got.NewTotal, decimal.RequireFromString("0.002")},
	})
}
