package price

import (
	"maps"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

type Units map[domainmodel.PriceUnit]int64

var chains = map[domainmodel.PriceUnit][]domainmodel.PriceUnit{
	domainmodel.Per1KCacheReadTokens:       {domainmodel.Per1KPromptTokens},
	domainmodel.Per1KCacheCreationTokens:   {domainmodel.Per1KPromptTokens},
	domainmodel.Per1KCacheCreation1hTokens: {domainmodel.Per1KCacheCreationTokens, domainmodel.Per1KPromptTokens},
	domainmodel.Per1KAudioCacheReadTokens:  {domainmodel.Per1KAudioInputTokens},
	domainmodel.Per1KImageInputTokens:      {domainmodel.Per1KPromptTokens},
	domainmodel.Per1KImageCacheReadTokens:  {domainmodel.Per1KImageInputTokens, domainmodel.Per1KPromptTokens},
}

func Line(lines []domainmodel.PriceLine, unit domainmodel.PriceUnit) (domainmodel.MicroUSD, bool) {
	var best domainmodel.MicroUSD
	found := false
	for _, l := range lines {
		if l.Unit == unit && (!found || l.Amount > best) {
			best, found = l.Amount, true
		}
	}
	return best, found
}

func Rate(lines []domainmodel.PriceLine, unit domainmodel.PriceUnit) (domainmodel.MicroUSD, bool) {
	if amount, ok := Line(lines, unit); ok {
		return amount, true
	}
	for _, u := range chains[unit] {
		if amount, ok := Line(lines, u); ok {
			return amount, true
		}
	}
	return 0, false
}

func Charged(p domainmodel.Pricing) domainmodel.Pricing {
	lines := append([]domainmodel.PriceLine(nil), p.Lines...)
	for _, unit := range slices.Sorted(maps.Keys(chains)) {
		if _, ok := Line(p.Lines, unit); ok {
			continue
		}
		if amount, ok := Rate(p.Lines, unit); ok {
			lines = append(lines, domainmodel.PriceLine{Unit: unit, Amount: amount, Currency: "USD"})
		}
	}
	p.Lines = lines
	return p
}

func PerUnit(unit domainmodel.PriceUnit, amount domainmodel.MicroUSD) decimal.Decimal {
	usd := decimal.NewFromInt(int64(amount)).Shift(-6)
	if strings.HasPrefix(string(unit), "per_1k_") {
		usd = usd.Shift(-3)
	}
	return usd
}

func Cost(unit domainmodel.PriceUnit, amount domainmodel.MicroUSD, count int64) decimal.Decimal {
	if count <= 0 {
		return decimal.Zero
	}
	return PerUnit(unit, amount).Mul(decimal.NewFromInt(count))
}
