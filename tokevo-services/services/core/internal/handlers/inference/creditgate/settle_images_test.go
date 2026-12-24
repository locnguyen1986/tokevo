package creditgate

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingceiling"
	"tokevo/core/internal/domain/billing/billingsettle"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func TestRate_ImagesDialectIgnoresTokenLines(t *testing.T) {
	lines := []domainmodel.PriceLine{
		{Unit: domainmodel.PerImage, Amount: domainmodel.MicroUSD(40_000), Currency: "USD"},
		{Unit: domainmodel.PerRequest, Amount: domainmodel.MicroUSD(1_000), Currency: "USD"},
		{Unit: domainmodel.Per1KPromptTokens, Amount: domainmodel.MicroUSD(5_000), Currency: "USD"},
		{Unit: domainmodel.Per1KCompletionTokens, Amount: domainmodel.MicroUSD(40_000), Currency: "USD"},
	}
	quote := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectImages,
		Catalog: billingceiling.Catalog{Lines: lines},
		Units:   billingceiling.Units{InputTokens: 31, Images: 2, Requests: 1},
		Config:  billingceiling.Config{InputSafetyBasisPoints: billingceiling.NoInputSafetyMargin},
	})
	require.Equal(t, billingceiling.OutcomePriced, quote.Outcome)
	require.NotEmpty(t, quote.Snapshot)

	g := &Gate{log: zerolog.Nop()}
	outcome := SettleOutcome{
		Outcome: billingsettle.OutcomeProviderSuccess, UsageKnown: true,
		PromptTokens: 31, CompletionTokens: 4160, Images: 2,
	}

	images := g.rate(Ticket{Quote: quote, dialect: billingceiling.DialectImages}, outcome)
	require.True(t, images.RatedActualKnown)
	require.True(t, images.RatedActual.Equal(decimal.RequireFromString("0.081")),
		"rated %s, want the per-image lines alone", images.RatedActual)
	require.True(t, images.RatedActual.LessThanOrEqual(quote.Amount), "the rating must not exceed the ceiling")
	require.Equal(t, 31, images.PromptTokens)
	require.Equal(t, 4160, images.CompletionTokens)
	require.Equal(t, int64(2), images.Images)

	tokens := g.rate(Ticket{Quote: quote, dialect: billingceiling.DialectPassthrough}, outcome)
	require.True(t, tokens.RatedActual.GreaterThan(images.RatedActual))
}
