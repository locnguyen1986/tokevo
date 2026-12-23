package billingceiling_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingceiling"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func preSplitCatalog() billingceiling.Catalog {
	return billingceiling.Catalog{
		Lines: []domainmodel.PriceLine{
			line(domainmodel.Per1KPromptTokens, 3000),
			line(domainmodel.Per1KCompletionTokens, 15000),
			line(domainmodel.Per1KCacheCreationTokens, 3750),
			line(domainmodel.Per1KCacheReadTokens, 300),
		},
		MaxCompletionTokens: 8192,
		ContextLength:       200000,
	}
}

func splitCatalog() billingceiling.Catalog {
	c := preSplitCatalog()
	c.Lines = append(c.Lines, line(domainmodel.Per1KCacheCreation1hTokens, 6000))
	return c
}

func TestRate_ASnapshotFrozenBeforeTheSplitPricesOneHourWritesAtTheCacheWriteRate(t *testing.T) {
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectPassthrough,
		Catalog: preSplitCatalog(),
		Units:   billingceiling.Units{InputTokens: 10_000, MaxOutputTokens: tokens(0), Requests: 1},
		Config:  noSafety(),
	})
	require.True(t, q.Boundable(), q.Problem)

	allOneHour, err := billingceiling.RateFromSnapshot(q.Snapshot, billingceiling.Observed{
		CacheWriteTokens: 1_000_000, CacheWrite1hTokens: 1_000_000,
	})
	require.NoError(t, err)
	require.Equal(t, "3.750000000000", allOneHour.StringFixed(12))

	allFiveMinute, err := billingceiling.RateFromSnapshot(q.Snapshot, billingceiling.Observed{
		CacheWriteTokens: 1_000_000,
	})
	require.NoError(t, err)
	require.True(t, allOneHour.Equal(allFiveMinute),
		"with no 1h line, a 1h write costs exactly what a 5m write does")
}

func TestRate_CachedInputWithoutALineCostsThePromptRate(t *testing.T) {
	catalog := billingceiling.Catalog{
		Lines: []domainmodel.PriceLine{
			line(domainmodel.Per1KPromptTokens, 3000),
			line(domainmodel.Per1KCompletionTokens, 15000),
		},
		MaxCompletionTokens: 8192,
		ContextLength:       200000,
	}
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectPassthrough,
		Catalog: catalog,
		Units:   billingceiling.Units{InputTokens: 200_010, MaxOutputTokens: tokens(0), Requests: 1},
		Config:  noSafety(),
	})
	require.True(t, q.Boundable(), q.Problem)

	obs := billingceiling.Observed{
		PromptTokens: 10, CacheReadTokens: 100_000, CacheWriteTokens: 100_000, CacheWrite1hTokens: 40_000,
	}
	got, err := billingceiling.RateFromSnapshot(q.Snapshot, obs)
	require.NoError(t, err)
	require.Equal(t, "0.600030000000", got.StringFixed(12))
	require.False(t, got.GreaterThan(q.Amount), "settlement %s is above the ceiling %s", got, q.Amount)

	free, err := billingceiling.RateLines(append(catalog.Lines,
		line(domainmodel.Per1KCacheReadTokens, 0), line(domainmodel.Per1KCacheCreationTokens, 0)), obs)
	require.NoError(t, err)
	require.Equal(t, "0.000030000000", free.StringFixed(12), "a cache line set to zero is a decision")
}

func TestRate_OneHourWritesSettleAtTheOneHourLine(t *testing.T) {
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectPassthrough,
		Catalog: splitCatalog(),
		Units:   billingceiling.Units{InputTokens: 10_000, MaxOutputTokens: tokens(0), Requests: 1},
		Config:  noSafety(),
	})
	require.True(t, q.Boundable(), q.Problem)

	got, err := billingceiling.RateFromSnapshot(q.Snapshot, billingceiling.Observed{
		PromptTokens:       1_000_000,
		CacheReadTokens:    1_000_000,
		CacheWriteTokens:   3_000_000,
		CacheWrite1hTokens: 1_000_000,
	})
	require.NoError(t, err)
	require.Equal(t, "16.800000000000", got.StringFixed(12))
}

func TestRate_AOneHourFigureOutsideTheTotalIsRefused(t *testing.T) {
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectPassthrough,
		Catalog: splitCatalog(),
		Units:   billingceiling.Units{InputTokens: 10, MaxOutputTokens: tokens(0), Requests: 1},
		Config:  noSafety(),
	})
	for _, obs := range []billingceiling.Observed{
		{CacheWriteTokens: 10, CacheWrite1hTokens: 11},
		{CacheWriteTokens: 10, CacheWrite1hTokens: -1},
	} {
		_, err := billingceiling.RateFromSnapshot(q.Snapshot, obs)
		require.Error(t, err, "%+v", obs)
	}
}

func TestCeiling_BoundsEverySettlementSplitOfThePrompt(t *testing.T) {
	only1h := billingceiling.Catalog{
		Lines: []domainmodel.PriceLine{
			line(domainmodel.Per1KPromptTokens, 3000),
			line(domainmodel.Per1KCompletionTokens, 15000),
			line(domainmodel.Per1KCacheCreation1hTokens, 6000),
			line(domainmodel.Per1KCacheReadTokens, 300),
		},
		MaxCompletionTokens: 8192,
		ContextLength:       200000,
	}
	inverted := preSplitCatalog()
	inverted.Lines = append(inverted.Lines, line(domainmodel.Per1KCacheCreation1hTokens, 1000))

	const prompt = int64(12_000)
	const output = int64(2_000)
	for name, cat := range map[string]billingceiling.Catalog{
		"pre-split": preSplitCatalog(), "split": splitCatalog(), "1h-only": only1h, "inverted": inverted,
	} {
		t.Run(name, func(t *testing.T) {
			q := billingceiling.Compute(billingceiling.Input{
				Dialect: billingceiling.DialectPassthrough,
				Catalog: cat,
				Units:   billingceiling.Units{InputTokens: prompt, MaxOutputTokens: tokens(output), Requests: 1},
				Config:  noSafety(),
			})
			require.True(t, q.Boundable(), q.Problem)

			const step = prompt / 6
			for oneHour := int64(0); oneHour <= prompt; oneHour += step {
				for fiveMin := int64(0); oneHour+fiveMin <= prompt; fiveMin += step {
					for read := int64(0); oneHour+fiveMin+read <= prompt; read += step {
						obs := billingceiling.Observed{
							PromptTokens:       prompt - oneHour - fiveMin - read,
							CompletionTokens:   output,
							CacheReadTokens:    read,
							CacheWriteTokens:   fiveMin + oneHour,
							CacheWrite1hTokens: oneHour,
							Requests:           1,
						}
						rated, err := billingceiling.RateFromSnapshot(q.Snapshot, obs)
						require.NoError(t, err)
						require.Truef(t, rated.LessThanOrEqual(q.Amount),
							"split %+v settles at %s over the ceiling %s", obs, rated, q.Amount)
					}
				}
			}
		})
	}
}

func TestCeiling_TheOneHourLineRaisesThePromptRate(t *testing.T) {
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectPassthrough,
		Catalog: splitCatalog(),
		Units:   billingceiling.Units{InputTokens: 100_000, MaxOutputTokens: tokens(1_000), Requests: 1},
		Config:  noSafety(),
	})
	require.True(t, q.Boundable(), q.Problem)
	require.Equal(t, "0.615000000000", q.Amount.StringFixed(12))

	q = billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectPassthrough,
		Catalog: billingceiling.Catalog{Lines: []domainmodel.PriceLine{
			line(domainmodel.Per1KCacheCreation1hTokens, 6000),
			line(domainmodel.Per1KCompletionTokens, 0),
		}},
		Units:  billingceiling.Units{InputTokens: 1_000, MaxOutputTokens: tokens(100), Requests: 1},
		Config: noSafety(),
	})
	require.True(t, q.Boundable(), q.Problem)
}

func TestCeiling_AnUnknownUnitStillFailsClosed(t *testing.T) {
	cat := splitCatalog()
	cat.Lines = append(cat.Lines, line(domainmodel.PriceUnit("per_1k_cache_creation_24h_tokens"), 9000))
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectPassthrough,
		Catalog: cat,
		Units:   billingceiling.Units{InputTokens: 10, MaxOutputTokens: tokens(0), Requests: 1},
		Config:  noSafety(),
	})
	require.False(t, q.Boundable())
	require.Contains(t, q.Problem, "per_1k_cache_creation_24h_tokens")

	snapshot := []byte(`{"v":1,"lines":[{"unit":"per_1k_prompt_tokens","amount_micro_usd":3000,"currency":"USD"},` +
		`{"unit":"per_1k_cache_creation_24h_tokens","amount_micro_usd":9000,"currency":"USD"}]}`)
	_, err := billingceiling.RateFromSnapshot(snapshot, billingceiling.Observed{PromptTokens: 10})
	require.Error(t, err)
	require.Contains(t, err.Error(), "per_1k_cache_creation_24h_tokens")
}
