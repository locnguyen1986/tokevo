package creditgate

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingceiling"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/inferencemetrics"
)

func shadowSnapshotOf(t *testing.T, lines ...domainmodel.PriceLine) []byte {
	t.Helper()
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{Lines: lines, MaxCompletionTokens: 8192, ContextLength: 200000},
		Units:   billingceiling.Units{InputTokens: 1000, Requests: 1},
	})
	require.NotEmpty(t, q.Snapshot)
	return q.Snapshot
}

func priceLine(unit domainmodel.PriceUnit, micro int64) domainmodel.PriceLine {
	return domainmodel.PriceLine{Unit: unit, Amount: domainmodel.MicroUSD(micro), Currency: "USD"}
}

func TestShadowSettleRatesTheUsageAtTheOfferingSnapshot(t *testing.T) {
	obs := billingceiling.Observed{PromptTokens: 1000, CompletionTokens: 1000, Requests: 1}
	offering := shadowSnapshotOf(t, priceLine(domainmodel.Per1KPromptTokens, 3000), priceLine(domainmodel.Per1KCompletionTokens, 15000))
	stage := inferencemetrics.PriceStageSettle

	match := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultMatch)
	observeShadowSettle(Ticket{shadow: true, shadowSnapshot: offering}, obs, decimal.RequireFromString("0.018"))
	require.Equal(t, match+1, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultMatch))

	differs := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultDiffers)
	diff := inferencemetrics.PriceShadowDiffUSD(stage)
	observeShadowSettle(Ticket{shadow: true, shadowSnapshot: offering}, obs, decimal.RequireFromString("0.020"))
	require.Equal(t, differs+1, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultDiffers))
	require.InDelta(t, diff+0.002, inferencemetrics.PriceShadowDiffUSD(stage), 1e-12)

	unpriced := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultOfferingUnpriced)
	observeShadowSettle(Ticket{shadow: true}, obs, decimal.RequireFromString("0.018"))
	require.Equal(t, unpriced+1, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultOfferingUnpriced))

	before := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultMatch) +
		inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultDiffers)
	observeShadowSettle(Ticket{}, obs, decimal.RequireFromString("0.018"))
	observeShadowSettle(Ticket{shadow: true, shadowSnapshot: offering, servedSnapshot: offering}, obs, decimal.RequireFromString("0.018"))
	require.Equal(t, before, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultMatch)+
		inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultDiffers))
}

func TestShadowSettleCountsWhatItCannotCompare(t *testing.T) {
	stage := inferencemetrics.PriceStageSettle
	offering := shadowSnapshotOf(t, priceLine(domainmodel.Per1KPromptTokens, 3000), priceLine(domainmodel.Per1KCompletionTokens, 15000))
	obs := SettleOutcome{UsageKnown: true, PromptTokens: 1000, CompletionTokens: 1000}

	unavailable := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultUnavailable)
	g := &Gate{}
	out := g.rate(Ticket{shadow: true, shadowSnapshot: offering, dialect: billingceiling.DialectOpenAIChat}, obs)
	require.False(t, out.RatedActualKnown, "no legacy snapshot: no rated figure")
	require.Equal(t, unavailable+1, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultUnavailable),
		"a missing legacy snapshot is an explicit unavailable")

	observeShadowSettle(Ticket{shadow: true, shadowSnapshot: offering, servedSnapshot: offering}, billingceiling.Observed{}, decimal.Zero)
	require.Equal(t, unavailable+2, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultUnavailable),
		"a fallback's settlement is counted unavailable too")

	g.rate(Ticket{dialect: billingceiling.DialectOpenAIChat}, obs)
	require.Equal(t, unavailable+2, inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultUnavailable),
		"an unshadowed request counts nothing")
}
