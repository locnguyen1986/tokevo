package billingceiling

import (
	"encoding/json"
	"fmt"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/price"
)

type Observed struct {
	PromptTokens       int64
	CompletionTokens   int64
	CacheReadTokens    int64
	CacheWriteTokens   int64
	CacheWrite1hTokens int64

	Requests       int64
	Images         int64
	WebSearches    int64
	ReasoningUnits int64

	AudioInputTokens     int64
	AudioCacheReadTokens int64
	AudioOutputTokens    int64
	ImageInputTokens     int64
	ImageCacheReadTokens int64

	AudioInputSeconds int64
}

func (d Dialect) RatedUsage(obs Observed) Observed {
	switch d {
	case DialectImages, DialectTranscription, DialectWebTools:
		obs.PromptTokens, obs.CompletionTokens = 0, 0
		obs.CacheReadTokens, obs.CacheWriteTokens, obs.CacheWrite1hTokens = 0, 0, 0
	default:
	}
	return obs
}

func RateFromSnapshot(snapshot []byte, obs Observed) (decimal.Decimal, error) {
	if len(snapshot) == 0 {
		return decimal.Zero, fmt.Errorf(
			"billingceiling: the attempt carries no pricing snapshot, so there is nothing to rate " +
				"the observed usage against at the version it was admitted under (AT-40)")
	}
	var snap snapshotDTO
	if err := json.Unmarshal(snapshot, &snap); err != nil {
		return decimal.Zero, fmt.Errorf("billingceiling: decode the pricing snapshot: %w", err)
	}
	if snap.Version != snapshotVersion {
		return decimal.Zero, fmt.Errorf(
			"billingceiling: the pricing snapshot is at version %d and this build speaks %d; "+
				"rating it would apply a schema this build has not been taught",
			snap.Version, snapshotVersion)
	}
	if len(snap.Lines) == 0 {
		return decimal.Zero, fmt.Errorf(
			"billingceiling: the pricing snapshot carries no price lines, so the observed usage " +
				"cannot be rated at the frozen version")
	}

	return RateLines(linesFromDTO(snap.Lines), obs)
}

func RateLines(priceLines []domainmodel.PriceLine, obs Observed) (decimal.Decimal, error) {
	if _, problem := collapse(priceLines); problem != "" {
		return decimal.Zero, fmt.Errorf("billingceiling: %s", problem)
	}

	if obs.CacheWrite1hTokens < 0 || obs.CacheWrite1hTokens > obs.CacheWriteTokens {
		return decimal.Zero, fmt.Errorf(
			"billingceiling: the observed usage reports %d one-hour cache-write tokens out of %d "+
				"cache-write tokens in all; the 1h figure is part of that total, so the split "+
				"cannot be rated", obs.CacheWrite1hTokens, obs.CacheWriteTokens)
	}

	total := decimal.Zero
	for _, c := range []struct {
		unit    domainmodel.PriceUnit
		count   int64
		refused string
	}{
		{domainmodel.Per1KPromptTokens, obs.PromptTokens, ""},
		{domainmodel.Per1KCompletionTokens, obs.CompletionTokens, ""},
		{domainmodel.Per1KCacheReadTokens, obs.CacheReadTokens, ""},
		{domainmodel.Per1KCacheCreationTokens, obs.CacheWriteTokens - obs.CacheWrite1hTokens, ""},
		{domainmodel.Per1KCacheCreation1hTokens, obs.CacheWrite1hTokens, ""},
		{domainmodel.Per1KAudioInputTokens, obs.AudioInputTokens, "audio input"},
		{domainmodel.Per1KAudioCacheReadTokens, obs.AudioCacheReadTokens, "cached audio"},
		{domainmodel.Per1KAudioOutputTokens, obs.AudioOutputTokens, "audio output"},
		{domainmodel.Per1KImageInputTokens, obs.ImageInputTokens, "image input"},
		{domainmodel.Per1KImageCacheReadTokens, obs.ImageCacheReadTokens, "cached image"},
		{domainmodel.Per1KAudioInputSeconds, obs.AudioInputSeconds, ""},
		{domainmodel.PerRequest, obs.Requests, ""},
		{domainmodel.PerImage, obs.Images, ""},
		{domainmodel.PerWebSearch, obs.WebSearches, ""},
		{domainmodel.PerInternalReasoning, obs.ReasoningUnits, ""},
	} {
		if c.count <= 0 {
			continue
		}
		rate, ok := price.Rate(priceLines, c.unit)
		if !ok && c.refused != "" {
			return decimal.Zero, fmt.Errorf(
				"billingceiling: the observed usage reports %d %s tokens and the pricing snapshot "+
					"carries no line that prices them; settling them at zero would make them free",
				c.count, c.refused)
		}
		total = total.Add(price.Cost(c.unit, rate, c.count))
	}

	return atCanonicalScale(total), nil
}

func linesFromDTO(in []lineDTO) []domainmodel.PriceLine {
	out := make([]domainmodel.PriceLine, 0, len(in))
	for _, l := range in {
		out = append(out, domainmodel.PriceLine{
			Unit:     domainmodel.PriceUnit(l.Unit),
			Amount:   domainmodel.MicroUSD(l.Amount),
			Currency: l.Currency,
		})
	}
	return out
}
