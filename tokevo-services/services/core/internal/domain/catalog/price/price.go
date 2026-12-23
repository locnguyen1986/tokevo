// Package price turns counts and price lines into money. Admission, settlement,
// the cost to serve, routing quotes and usage estimates all use it, so they
// cannot disagree on what a unit costs or on what a token class without a line
// of its own is charged at.
package price

import (
	"maps"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

// Units counts what a request used, by the unit that prices it.
type Units map[domainmodel.PriceUnit]int64

// chains lists, for a unit that may have no line, the units whose rate it is
// charged at instead, nearest first. Cached input is charged at what it would
// have cost uncached, so a price that omits a line never makes a token class
// free.
var chains = map[domainmodel.PriceUnit][]domainmodel.PriceUnit{
	domainmodel.Per1KCacheReadTokens:       {domainmodel.Per1KPromptTokens},
	domainmodel.Per1KCacheCreationTokens:   {domainmodel.Per1KPromptTokens},
	domainmodel.Per1KCacheCreation1hTokens: {domainmodel.Per1KCacheCreationTokens, domainmodel.Per1KPromptTokens},
	domainmodel.Per1KAudioCacheReadTokens:  {domainmodel.Per1KAudioInputTokens},
	domainmodel.Per1KImageInputTokens:      {domainmodel.Per1KPromptTokens},
	domainmodel.Per1KImageCacheReadTokens:  {domainmodel.Per1KImageInputTokens, domainmodel.Per1KPromptTokens},
}

// Line is the micro-USD amount of the unit's own line. A unit listed twice has
// the higher amount, so an estimate or a bound is never below the charge.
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

// Rate is the micro-USD amount the unit is charged at: its own line, or the
// first one in its chain. A line of zero is a decision and is kept.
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

// Charged is the price with a line for every token class it leaves out but
// still charges. It is for a price somebody pays. The cost to serve does not
// use it: what a provider bills for input it did not price is unknown.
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

// PerUnit is the USD price of one unit. Shift is exact where Div would round.
func PerUnit(unit domainmodel.PriceUnit, amount domainmodel.MicroUSD) decimal.Decimal {
	usd := decimal.NewFromInt(int64(amount)).Shift(-6)
	if strings.HasPrefix(string(unit), "per_1k_") {
		usd = usd.Shift(-3)
	}
	return usd
}

// Cost is the exact USD price of count units. A count of zero or less costs
// nothing.
func Cost(unit domainmodel.PriceUnit, amount domainmodel.MicroUSD, count int64) decimal.Decimal {
	if count <= 0 {
		return decimal.Zero
	}
	return PerUnit(unit, amount).Mul(decimal.NewFromInt(count))
}
