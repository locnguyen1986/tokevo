package price

import (
	"testing"

	"github.com/stretchr/testify/require"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func lines(amounts map[domainmodel.PriceUnit]domainmodel.MicroUSD) []domainmodel.PriceLine {
	var out []domainmodel.PriceLine
	for unit, amount := range amounts {
		out = append(out, domainmodel.PriceLine{Unit: unit, Amount: amount, Currency: "USD"})
	}
	return out
}

func TestCostIsExactPerUnitAndPerThousand(t *testing.T) {
	require.Equal(t, "0.000000001", Cost(domainmodel.Per1KPromptTokens, 1, 1).String())
	require.Equal(t, "0.003", Cost(domainmodel.Per1KAudioInputSeconds, 3000, 1000).String())
	require.Equal(t, "0.08", Cost(domainmodel.PerImage, 40_000, 2).String())
	require.True(t, Cost(domainmodel.PerRequest, 5, -1).IsZero())
}

func TestRateFallsBackToTheUncachedClass(t *testing.T) {
	prompt := lines(map[domainmodel.PriceUnit]domainmodel.MicroUSD{domainmodel.Per1KPromptTokens: 100})
	for _, unit := range []domainmodel.PriceUnit{
		domainmodel.Per1KCacheReadTokens, domainmodel.Per1KCacheCreationTokens, domainmodel.Per1KCacheCreation1hTokens,
		domainmodel.Per1KImageInputTokens, domainmodel.Per1KImageCacheReadTokens,
	} {
		rate, ok := Rate(prompt, unit)
		require.True(t, ok, unit)
		require.EqualValues(t, 100, rate, unit)
	}
	for _, unit := range []domainmodel.PriceUnit{domainmodel.Per1KCompletionTokens, domainmodel.Per1KAudioInputTokens, domainmodel.Per1KAudioCacheReadTokens} {
		_, ok := Rate(prompt, unit)
		require.False(t, ok, unit)
	}
	near := append(prompt, lines(map[domainmodel.PriceUnit]domainmodel.MicroUSD{domainmodel.Per1KCacheCreationTokens: 125, domainmodel.Per1KCacheReadTokens: 0})...)
	rate, _ := Rate(near, domainmodel.Per1KCacheCreation1hTokens)
	require.EqualValues(t, 125, rate)
	rate, ok := Rate(near, domainmodel.Per1KCacheReadTokens)
	require.True(t, ok)
	require.Zero(t, rate, "a line of zero is a decision")
}

func TestLineTakesTheHigherOfADuplicate(t *testing.T) {
	rate, _ := Line([]domainmodel.PriceLine{{Unit: domainmodel.PerImage, Amount: 5}, {Unit: domainmodel.PerImage, Amount: 3}}, domainmodel.PerImage)
	require.EqualValues(t, 5, rate)
}

func TestChargedAddsOnlyWhatIsMissing(t *testing.T) {
	p := domainmodel.Pricing{Lines: lines(map[domainmodel.PriceUnit]domainmodel.MicroUSD{domainmodel.Per1KPromptTokens: 100, domainmodel.Per1KCacheReadTokens: 10})}
	got := Charged(p)
	require.Len(t, p.Lines, 2, "the price given is left alone")
	read, _ := Line(got.Lines, domainmodel.Per1KCacheReadTokens)
	write, _ := Line(got.Lines, domainmodel.Per1KCacheCreationTokens)
	require.EqualValues(t, 10, read)
	require.EqualValues(t, 100, write)
	_, audio := Line(got.Lines, domainmodel.Per1KAudioCacheReadTokens)
	require.False(t, audio)
	request := domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel.PerRequest, Amount: 1}}}
	require.Equal(t, request, Charged(request))
}
