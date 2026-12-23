package offeringprice

import (
	"context"
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/billing/billingceiling"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

const PreviewWindow = 30 * 24 * time.Hour

type UsageRow struct {
	ChosenOfferingID  *uint
	ProviderID        *uint
	ModelKey          string
	AmbiguousProvider bool
	OrganizationID    *int64
	Source            string
	UsageReported     *bool

	PromptTokens       int64
	CompletionTokens   int64
	CacheReadTokens    int64
	CacheWriteTokens   int64
	CacheWrite1hTokens int64

	RecordedUSD decimal.Decimal
	Settled     bool
}

type FallbackKey struct {
	ProviderID uint
	ModelKey   string
}

type UsageReader interface {
	UsageForOfferings(ctx context.Context, offeringIDs []uint, fallbacks []FallbackKey, since time.Time) ([]UsageRow, error)
}

type PreviewOffering struct {
	OfferingID uint
	ProviderID uint
	ModelKey   string
	Old        domainmodel.Pricing
	New        domainmodel.Pricing
	Unaffected bool
}

type PreviewResult struct {
	Since                 time.Time
	Rows                  int
	ChargedTotal          decimal.Decimal
	SettledRows           int
	EstimatedTotal        decimal.Decimal
	OldTotal              decimal.Decimal
	NewTotal              decimal.Decimal
	Difference            decimal.Decimal
	Organizations         int
	FallbackRows          int
	FallbackShare         float64
	AmbiguousFallbackRows int
	VoiceRows             int
	UnrateableRows        int
	UnreportedRows        int
	UnknownDialectRows    int
	UnratedUnits          []domainmodel.PriceUnit
}

func VoiceTurnSource(source string) bool {
	return source == "realtime" || source == "speech"
}

func UsageDialect(source string) (billingceiling.Dialect, bool) {
	switch source {
	case "proxy", "":
		return billingceiling.DialectOpenAIChat, true
	case "passthrough":
		return billingceiling.DialectPassthrough, true
	case "image":
		return billingceiling.DialectImages, true
	case "transcription", "realtime_transcribe":
		return billingceiling.DialectTranscription, true
	case "web_search", "web_fetch":
		return billingceiling.DialectWebTools, true
	}
	return "", false
}

var reconstructable = map[domainmodel.PriceUnit]bool{
	domainmodel.Per1KPromptTokens:          true,
	domainmodel.Per1KCompletionTokens:      true,
	domainmodel.Per1KCacheReadTokens:       true,
	domainmodel.Per1KCacheCreationTokens:   true,
	domainmodel.Per1KCacheCreation1hTokens: true,
	domainmodel.PerRequest:                 true,
}

func unratedUnits(offerings []PreviewOffering) []domainmodel.PriceUnit {
	seen := map[domainmodel.PriceUnit]bool{}
	out := []domainmodel.PriceUnit{}
	for _, o := range offerings {
		if o.Unaffected {
			continue
		}
		for _, lines := range [][]domainmodel.PriceLine{o.Old.Lines, o.New.Lines} {
			for _, l := range lines {
				if !reconstructable[l.Unit] && !seen[l.Unit] {
					seen[l.Unit] = true
					out = append(out, l.Unit)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

type Previewer struct {
	usage UsageReader
	now   func() time.Time
}

func NewPreviewer(usage UsageReader) *Previewer {
	return &Previewer{usage: usage, now: time.Now}
}

func (p *Previewer) Preview(ctx context.Context, offerings []PreviewOffering) (PreviewResult, error) {
	since := p.now().UTC().Add(-PreviewWindow)
	res := PreviewResult{Since: since, UnratedUnits: unratedUnits(offerings)}
	first := map[FallbackKey]PreviewOffering{}
	ambiguous := map[FallbackKey]bool{}
	for _, o := range offerings {
		k := FallbackKey{ProviderID: o.ProviderID, ModelKey: o.ModelKey}
		f, seen := first[k]
		if !seen {
			first[k] = o
		} else if !samePrices(f, o) {
			ambiguous[k] = true
		}
	}
	byOffering := map[uint]PreviewOffering{}
	byPair := map[FallbackKey]PreviewOffering{}
	offeringIDs := make([]uint, 0, len(offerings))
	fallbacks := make([]FallbackKey, 0, len(offerings))
	seenFallback := map[FallbackKey]bool{}
	for _, o := range offerings {
		if o.Unaffected {
			continue
		}
		byOffering[o.OfferingID] = o
		offeringIDs = append(offeringIDs, o.OfferingID)
		if k := (FallbackKey{ProviderID: o.ProviderID, ModelKey: o.ModelKey}); !seenFallback[k] {
			seenFallback[k] = true
			byPair[k] = o
			fallbacks = append(fallbacks, k)
		}
	}
	if len(offeringIDs) == 0 {
		return res, nil
	}
	rows, err := p.usage.UsageForOfferings(ctx, offeringIDs, fallbacks, since)
	if err != nil {
		return PreviewResult{}, err
	}
	orgs := map[int64]bool{}
	for _, row := range rows {
		var o PreviewOffering
		var ok bool
		fallback := false
		switch {
		case row.ChosenOfferingID != nil:
			o, ok = byOffering[*row.ChosenOfferingID]
		case row.ProviderID != nil:
			k := FallbackKey{ProviderID: *row.ProviderID, ModelKey: row.ModelKey}
			if ambiguous[k] || row.AmbiguousProvider {
				res.AmbiguousFallbackRows++
				continue
			}
			o, ok = byPair[k]
			fallback = true
		}
		if !ok {
			continue
		}
		if row.UsageReported != nil && !*row.UsageReported {
			res.UnreportedRows++
			continue
		}
		if VoiceTurnSource(row.Source) {
			res.VoiceRows++
			continue
		}
		dialect, known := UsageDialect(row.Source)
		if !known {
			res.UnknownDialectRows++
			continue
		}
		obs := dialect.RatedUsage(billingceiling.Observed{
			PromptTokens:       row.PromptTokens,
			CompletionTokens:   row.CompletionTokens,
			CacheReadTokens:    row.CacheReadTokens,
			CacheWriteTokens:   row.CacheWriteTokens,
			CacheWrite1hTokens: row.CacheWrite1hTokens,
			Requests:           1,
		})
		oldAmount, err := billingceiling.RateLines(o.Old.Lines, obs)
		if err != nil {
			res.UnrateableRows++
			continue
		}
		newAmount, err := billingceiling.RateLines(o.New.Lines, obs)
		if err != nil {
			res.UnrateableRows++
			continue
		}
		res.Rows++
		res.OldTotal = res.OldTotal.Add(oldAmount)
		res.NewTotal = res.NewTotal.Add(newAmount)
		if row.Settled {
			res.ChargedTotal = res.ChargedTotal.Add(row.RecordedUSD)
			res.SettledRows++
		} else {
			res.EstimatedTotal = res.EstimatedTotal.Add(row.RecordedUSD)
		}
		if fallback {
			res.FallbackRows++
		}
		if row.OrganizationID != nil {
			orgs[*row.OrganizationID] = true
		}
	}
	res.Difference = res.NewTotal.Sub(res.OldTotal)
	res.Organizations = len(orgs)
	if res.Rows > 0 {
		res.FallbackShare = float64(res.FallbackRows) / float64(res.Rows)
	}
	return res, nil
}

func samePrices(a, b PreviewOffering) bool {
	return domainmodel.PricingHash(a.Old.Lines) == domainmodel.PricingHash(b.Old.Lines) &&
		domainmodel.PricingHash(a.New.Lines) == domainmodel.PricingHash(b.New.Lines)
}
