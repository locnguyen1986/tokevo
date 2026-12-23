package billingceiling_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingceiling"
	domainmodel "tokevo/core/internal/domain/catalog/model"
)

func line(unit domainmodel.PriceUnit, micro int64) domainmodel.PriceLine {
	return domainmodel.PriceLine{Unit: unit, Amount: domainmodel.MicroUSD(micro), Currency: "USD"}
}

func tokenCatalog(lines ...domainmodel.PriceLine) billingceiling.Catalog {
	if len(lines) == 0 {
		lines = []domainmodel.PriceLine{
			line(domainmodel.Per1KPromptTokens, 3000),
			line(domainmodel.Per1KCompletionTokens, 15000),
		}
	}
	return billingceiling.Catalog{Lines: lines, MaxCompletionTokens: 8192, ContextLength: 200000}
}

func tokens(v int64) *int64 { return &v }

func noSafety() billingceiling.Config {
	return billingceiling.Config{InputSafetyBasisPoints: billingceiling.NoInputSafetyMargin}
}

func TestCeiling_InjectsTheDocumentedDefaultWhenTheCallerDeclaresNoLimit(t *testing.T) {
	for _, tc := range []struct {
		dialect billingceiling.Dialect
		want    int64
		source  billingceiling.MaxOutputSource
	}{
		{billingceiling.DialectOpenAIChat, 4096, billingceiling.MaxOutputInjectedDefault},
		{billingceiling.DialectOpenAIResponses, 4096, billingceiling.MaxOutputInjectedDefault},
		{billingceiling.DialectAnthropicMessages, 4096, billingceiling.MaxOutputInjectedDefault},
		{billingceiling.DialectPassthrough, 8192, billingceiling.MaxOutputFromCatalogCap},
	} {
		q := billingceiling.Compute(billingceiling.Input{
			Dialect: tc.dialect,
			Catalog: tokenCatalog(),
			Units:   billingceiling.Units{InputTokens: 1000, Requests: 1},
			Config:  noSafety(),
		})
		require.Equal(t, billingceiling.OutcomePriced, q.Outcome, "%s", tc.dialect)
		require.Equal(t, tc.want, q.EffectiveMaxOutputTokens, "%s", tc.dialect)
		require.Equal(t, tc.source, q.MaxOutputSource, "%s", tc.dialect)
		require.False(t, q.ClampedMaxOutputTokens,
			"%s: nothing was clamped — the caller asked for nothing", tc.dialect)

		var snap struct {
			Bound struct {
				MaxOutputTokens int64  `json:"max_output_tokens"`
				MaxOutputSource string `json:"max_output_source"`
			} `json:"bound"`
		}
		require.NoError(t, json.Unmarshal(q.Snapshot, &snap))
		require.Equal(t, tc.want, snap.Bound.MaxOutputTokens, "%s", tc.dialect)
		require.Equal(t, string(tc.source), snap.Bound.MaxOutputSource, "%s", tc.dialect)
	}
}

func TestCeiling_ClampsToTheCatalogCapAndSaysSo(t *testing.T) {
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: tokenCatalog(),
		Units: billingceiling.Units{
			InputTokens:     1000,
			MaxOutputTokens: tokens(1_000_000),
			Requests:        1,
		},
		Config: noSafety(),
	})
	require.Equal(t, billingceiling.OutcomePriced, q.Outcome)
	require.Equal(t, int64(8192), q.EffectiveMaxOutputTokens)
	require.True(t, q.ClampedMaxOutputTokens)
	require.Equal(t, billingceiling.MaxOutputFromCatalogCap, q.MaxOutputSource)

	require.Equal(t, "0.125880000000", q.Amount.StringFixed(12))
}

func TestCeiling_UnboundableCases(t *testing.T) {
	for name, in := range map[string]billingceiling.Input{
		"passthrough with no declared limit and no catalog cap": {
			Dialect: billingceiling.DialectPassthrough,
			Catalog: billingceiling.Catalog{Lines: tokenCatalog().Lines},
			Units:   billingceiling.Units{InputTokens: 100, Requests: 1},
		},
		"no price lines at all": {
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: billingceiling.Catalog{MaxCompletionTokens: 4096},
			Units:   billingceiling.Units{InputTokens: 100, Requests: 1},
		},
		"a price unit this build does not know": {
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: billingceiling.Catalog{
				Lines:               []domainmodel.PriceLine{line("per_quantum_flux", 42)},
				MaxCompletionTokens: 4096,
			},
			Units: billingceiling.Units{InputTokens: 100, Requests: 1},
		},
		"a negative price": {
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: billingceiling.Catalog{
				Lines:               []domainmodel.PriceLine{line(domainmodel.Per1KPromptTokens, -1)},
				MaxCompletionTokens: 4096,
			},
			Units: billingceiling.Units{InputTokens: 100, Requests: 1},
		},
		"per_internal_reasoning with no bound": {
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: billingceiling.Catalog{
				Lines: []domainmodel.PriceLine{
					line(domainmodel.Per1KPromptTokens, 3000),
					line(domainmodel.PerInternalReasoning, 500),
				},
				MaxCompletionTokens: 4096,
			},
			Units: billingceiling.Units{InputTokens: 100, Requests: 1},
		},
		"image request against a token-only catalog": {
			Dialect: billingceiling.DialectImages,
			Catalog: tokenCatalog(),
			Units:   billingceiling.Units{Images: 2, Requests: 1},
		},
		"image request with no declared count": {
			Dialect: billingceiling.DialectImages,
			Catalog: billingceiling.Catalog{Lines: []domainmodel.PriceLine{line(domainmodel.PerImage, 40000)}},
			Units:   billingceiling.Units{Requests: 1},
		},
		"no prompt-side line for a request with a prompt": {
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: billingceiling.Catalog{
				Lines:               []domainmodel.PriceLine{line(domainmodel.Per1KCompletionTokens, 15000)},
				MaxCompletionTokens: 4096,
			},
			Units: billingceiling.Units{InputTokens: 200_000, Requests: 1},
		},
		"no completion line at all": {
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: billingceiling.Catalog{
				Lines:               []domainmodel.PriceLine{line(domainmodel.Per1KPromptTokens, 3000)},
				MaxCompletionTokens: 4096,
			},
			Units: billingceiling.Units{InputTokens: 1000, Requests: 1},
		},
		"no completion line and an explicit max_tokens of zero": {
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: billingceiling.Catalog{
				Lines:               []domainmodel.PriceLine{line(domainmodel.Per1KPromptTokens, 3000)},
				MaxCompletionTokens: 4096,
			},
			Units: billingceiling.Units{InputTokens: 1000, MaxOutputTokens: tokens(0), Requests: 1},
		},
		"only a zero per_request line on a token model": {
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: billingceiling.Catalog{
				Lines:               []domainmodel.PriceLine{line(domainmodel.PerRequest, 0)},
				MaxCompletionTokens: 4096,
			},
			Units: billingceiling.Units{InputTokens: 1000, Requests: 1},
		},
	} {
		q := billingceiling.Compute(in)
		require.Equalf(t, billingceiling.OutcomeUnboundable, q.Outcome, "%s must be 422", name)
		require.Falsef(t, q.Boundable(), "%s", name)
		require.NotEmptyf(t, q.Problem, "%s: an unactionable 422 is a support ticket", name)
		require.Truef(t, q.Amount.IsZero(), "%s", name)
	}
}

func TestCeiling_FreeIsNotTheSameAsUnpriced(t *testing.T) {
	free := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{
			Lines: []domainmodel.PriceLine{
				line(domainmodel.Per1KPromptTokens, 0),
				line(domainmodel.Per1KCompletionTokens, 0),
			},
			MaxCompletionTokens: 4096,
		},
		Units: billingceiling.Units{InputTokens: 10_000, Requests: 1},
	})
	require.Equal(t, billingceiling.OutcomeFree, free.Outcome)
	require.True(t, free.Free())
	require.True(t, free.Boundable(), "a free model IS bounded — at zero")
	require.True(t, free.Amount.IsZero())

	unpriced := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{MaxCompletionTokens: 4096},
		Units:   billingceiling.Units{InputTokens: 10_000, Requests: 1},
	})
	require.Equal(t, billingceiling.OutcomeUnboundable, unpriced.Outcome)
	require.False(t, unpriced.Free(), "an unpriced model must never read as free")
}

func TestCeiling_PromptIsPricedAtTheDearestOfPromptAndCacheRates(t *testing.T) {
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{
			Lines: []domainmodel.PriceLine{
				line(domainmodel.Per1KPromptTokens, 3000),
				line(domainmodel.Per1KCacheCreationTokens, 3750),
				line(domainmodel.Per1KCacheReadTokens, 300),
				line(domainmodel.Per1KCompletionTokens, 0),
			},
			MaxCompletionTokens: 4096,
		},
		Units:  billingceiling.Units{InputTokens: 1_000_000, Requests: 1},
		Config: noSafety(),
	})
	require.Equal(t, "3.750000000000", q.Amount.StringFixed(12))
}

func TestCeiling_TheSafetyMarginInflatesThePromptAndIsCappedByTheContext(t *testing.T) {
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{
			Lines: []domainmodel.PriceLine{
				line(domainmodel.Per1KPromptTokens, 1_000_000),
				line(domainmodel.Per1KCompletionTokens, 0),
			},
			MaxCompletionTokens: 4096,
			ContextLength:       200000,
		},
		Units:  billingceiling.Units{InputTokens: 1000, Requests: 1},
		Config: billingceiling.Config{InputSafetyBasisPoints: 2500},
	})
	require.Equal(t, int64(1250), q.EffectiveInputTokens)

	capped := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{
			Lines: []domainmodel.PriceLine{
				line(domainmodel.Per1KPromptTokens, 1_000_000),
				line(domainmodel.Per1KCompletionTokens, 0),
			},
			MaxCompletionTokens: 4096,
			ContextLength:       1100,
		},
		Units:  billingceiling.Units{InputTokens: 1000, Requests: 1},
		Config: billingceiling.Config{InputSafetyBasisPoints: 2500},
	})
	require.Equal(t, int64(1100), capped.EffectiveInputTokens)

	shrunk := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: tokenCatalog(),
		Units:   billingceiling.Units{InputTokens: 1000, Requests: 1},
		Config:  billingceiling.Config{InputSafetyBasisPoints: -9999},
	})
	require.GreaterOrEqual(t, shrunk.EffectiveInputTokens, int64(1000))
}

func TestCeiling_ImageAndPerRequestUnits(t *testing.T) {
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectImages,
		Catalog: billingceiling.Catalog{Lines: []domainmodel.PriceLine{
			line(domainmodel.PerImage, 40_000),
			line(domainmodel.PerRequest, 1_000),
		}},
		Units: billingceiling.Units{Images: 3, Requests: 1},
	})
	require.Equal(t, billingceiling.OutcomePriced, q.Outcome)
	require.Equal(t, "0.121000000000", q.Amount.StringFixed(12))
	require.Equal(t, int64(3), q.ImagesPriced(),
		"the producer needs the priced count back so it can clamp the outbound n")
}

func TestCeiling_WebSearchUnitsAreIgnoredForAModelThatDoesNotChargeForThem(t *testing.T) {
	without := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: tokenCatalog(),
		Units:   billingceiling.Units{InputTokens: 1000, Requests: 1},
		Config:  noSafety(),
	})
	with := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: tokenCatalog(),
		Units:   billingceiling.Units{InputTokens: 1000, Requests: 1, WebSearches: 5},
		Config:  noSafety(),
	})
	require.True(t, without.Amount.Equal(with.Amount),
		"a model with no per_web_search line must price identically either way")

	priced := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{
			Lines:               append(tokenCatalog().Lines, line(domainmodel.PerWebSearch, 10_000)),
			MaxCompletionTokens: 8192,
		},
		Units:  billingceiling.Units{InputTokens: 1000, Requests: 1, WebSearches: 5},
		Config: noSafety(),
	})
	require.True(t, priced.Amount.GreaterThan(with.Amount),
		"a model that charges for search must price the bound")
}

func TestPricingVersion_IsStableOverTheLinesAndBlindToTheRequest(t *testing.T) {
	cat := tokenCatalog()

	a := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat, Catalog: cat,
		Units: billingceiling.Units{InputTokens: 10, Requests: 1},
	})
	b := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat, Catalog: cat,
		Units: billingceiling.Units{InputTokens: 999_999, MaxOutputTokens: tokens(4000), Requests: 1},
	})
	require.Equal(t, a.PricingVersion, b.PricingVersion,
		"the version identifies the PRICES, not the request")
	require.NotEmpty(t, a.PricingVersion)

	reordered := billingceiling.Catalog{
		Lines:               []domainmodel.PriceLine{cat.Lines[1], cat.Lines[0]},
		MaxCompletionTokens: cat.MaxCompletionTokens,
	}
	require.Equal(t, a.PricingVersion, billingceiling.PricingVersionOf(reordered.Lines))

	dearer := billingceiling.Catalog{Lines: []domainmodel.PriceLine{
		line(domainmodel.Per1KPromptTokens, 3001),
		line(domainmodel.Per1KCompletionTokens, 15000),
	}}
	require.NotEqual(t, a.PricingVersion, billingceiling.PricingVersionOf(dearer.Lines))
}

func TestCeiling_DuplicateUnitTakesTheMaximum(t *testing.T) {
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{
			Lines: []domainmodel.PriceLine{
				line(domainmodel.Per1KPromptTokens, 1000),
				line(domainmodel.Per1KPromptTokens, 9000),
				line(domainmodel.Per1KCompletionTokens, 0),
			},
			MaxCompletionTokens: 4096,
		},
		Units:  billingceiling.Units{InputTokens: 1_000_000, Requests: 1},
		Config: noSafety(),
	})
	require.Equal(t, "9.000000000000", q.Amount.StringFixed(12))
}

func TestCeiling_AmountNeverExceedsTheCanonicalScale(t *testing.T) {
	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{
			Lines:               []domainmodel.PriceLine{line(domainmodel.Per1KPromptTokens, 7)},
			MaxCompletionTokens: 4096,
		},
		Units:  billingceiling.Units{InputTokens: 3, Requests: 1},
		Config: noSafety(),
	})
	require.GreaterOrEqual(t, q.Amount.Exponent(), int32(-billingceiling.Scale))
}

func TestCeiling_AnOutputCountOverflowCannotPriceARequestFree(t *testing.T) {
	uncapped := billingceiling.Catalog{Lines: tokenCatalog().Lines}

	for name, tc := range map[string]struct {
		dialect billingceiling.Dialect
		units   billingceiling.Units
	}{
		"wraps negative, and with no prompt the whole quote was free": {
			dialect: billingceiling.DialectPassthrough,
			units: billingceiling.Units{
				InputTokens: 0, MaxOutputTokens: tokens(int64(1) << 62), Choices: 2, Requests: 1,
			},
		},
		"wraps negative, and with a prompt the quote covered the prompt only": {
			dialect: billingceiling.DialectPassthrough,
			units: billingceiling.Units{
				InputTokens: 1000, MaxOutputTokens: tokens(int64(1) << 62), Choices: 2, Requests: 1,
			},
		},
		"wraps to a small positive count": {
			dialect: billingceiling.DialectOpenAIChat,
			units: billingceiling.Units{
				InputTokens: 0, MaxOutputTokens: tokens((int64(1) << 62) + 1), Choices: 4, Requests: 1,
			},
		},
		"overflows through the choice count rather than the token count": {
			dialect: billingceiling.DialectOpenAIChat,
			units: billingceiling.Units{
				InputTokens: 1000, MaxOutputTokens: tokens(4096), Choices: int64(1) << 52, Requests: 1,
			},
		},
	} {
		q := billingceiling.Compute(billingceiling.Input{
			Dialect: tc.dialect,
			Catalog: uncapped,
			Units:   tc.units,
			Config:  noSafety(),
		})

		require.Equal(t, billingceiling.OutcomeUnboundable, q.Outcome,
			"%s: a ceiling this large cannot be represented, so it must be refused", name)
		require.False(t, q.Free(),
			"%s: a wrapped-around zero is not a free model — FREE would be admitted "+
				"through FREE_STATUS_APPROVED with no hold at all", name)
		require.True(t, q.Amount.IsZero(), "%s: an unboundable quote carries no amount", name)
		require.NotEmpty(t, q.Problem, "%s: the 422 detail is what makes the answer actionable", name)
		require.NotEmpty(t, q.PricingVersion,
			"%s: AdmitRequest.validate requires a version even for a refusal", name)
	}
}

func TestCeiling_AFreeModelStaysFreeHoweverLargeTheCountsAre(t *testing.T) {
	free := billingceiling.Catalog{Lines: []domainmodel.PriceLine{
		line(domainmodel.Per1KPromptTokens, 0),
		line(domainmodel.Per1KCompletionTokens, 0),
	}}

	for name, units := range map[string]billingceiling.Units{
		"an ordinary request": {
			InputTokens: 1000, MaxOutputTokens: tokens(4096), Choices: 2, Requests: 1,
		},
		"counts whose int64 product would wrap": {
			InputTokens: 1000, MaxOutputTokens: tokens(int64(1) << 62), Choices: 2, Requests: 1,
		},
		"the largest counts expressible at all": {
			InputTokens: math.MaxInt64, MaxOutputTokens: tokens(math.MaxInt64),
			Choices: math.MaxInt64, Requests: 1,
		},
	} {
		q := billingceiling.Compute(billingceiling.Input{
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: free,
			Units:   units,
			Config:  noSafety(),
		})
		require.Equal(t, billingceiling.OutcomeFree, q.Outcome,
			"%s: every unit this request consumes is priced at zero", name)
		require.True(t, q.Free(), "%s", name)
		require.True(t, q.Amount.IsZero(), "%s", name)
	}
}

func TestCeiling_AnAmountTheWireCannotCarryIsRefused(t *testing.T) {
	dear := billingceiling.Catalog{Lines: []domainmodel.PriceLine{
		line(domainmodel.Per1KPromptTokens, 3000),
		line(domainmodel.Per1KCompletionTokens, 15000),
	}}

	under := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: dear,
		Units: billingceiling.Units{
			InputTokens: 1000, MaxOutputTokens: tokens(100_000_000_000), Choices: 1, Requests: 1,
		},
		Config: noSafety(),
	})
	require.Equal(t, billingceiling.OutcomePriced, under.Outcome,
		"an enormous but representable ceiling is a bound, and a bound is priced — the "+
			"caller is then refused for insufficient credit, which is the honest answer")
	require.True(t, under.Amount.IsPositive())

	unsettleable := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: dear,
		Units: billingceiling.Units{
			InputTokens: 1000, MaxOutputTokens: tokens(1_000_000_000_000_000), Choices: 1, Requests: 1,
		},
		Config: noSafety(),
	})
	require.Equal(t, billingceiling.OutcomeUnboundable, unsettleable.Outcome)
	require.Contains(t, unsettleable.Problem, "a settlement can represent",
		"between the two bounds the refusal must name the settlement, not the wire — an "+
			"operator told the wrong constraint widens the wrong column")

	over := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: dear,
		Units: billingceiling.Units{
			InputTokens: 1000, MaxOutputTokens: tokens(1_000_000_000_000_000_000), Choices: 1, Requests: 1,
		},
		Config: noSafety(),
	})
	require.Equal(t, billingceiling.OutcomeUnboundable, over.Outcome)
	require.Contains(t, over.Problem, "billing wire",
		"the detail must name the real constraint, so the answer is actionable")

	require.True(t, billingceiling.MaxSettleableAmount().LessThan(
		decimal.RequireFromString("999999999999.999999999999")),
		"the settlement bound is the binding one; a change that reversed them would "+
			"silently change which constraint every refusal names")
}

func TestCeiling_TheOverflowRefusalCannotBiteALegitimateRequest(t *testing.T) {
	uncapped := billingceiling.Catalog{Lines: tokenCatalog().Lines}

	for name, units := range map[string]billingceiling.Units{
		"the largest output bound any current model declares, x the usual n": {
			InputTokens: 200_000, MaxOutputTokens: tokens(200_000), Choices: 8, Requests: 1,
		},
		"a million output tokens across a hundred completions": {
			InputTokens: 1_000_000, MaxOutputTokens: tokens(1_000_000), Choices: 100, Requests: 1,
		},
	} {
		q := billingceiling.Compute(billingceiling.Input{
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: uncapped,
			Units:   units,
			Config:  noSafety(),
		})
		require.Equal(t, billingceiling.OutcomePriced, q.Outcome,
			"%s: this is representable, so it must be priced rather than refused", name)
		require.True(t, q.Amount.IsPositive(), "%s", name)
	}

	cheap := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{Lines: []domainmodel.PriceLine{
			line(domainmodel.Per1KPromptTokens, 1),
			line(domainmodel.Per1KCompletionTokens, 1),
		}},
		Units: billingceiling.Units{
			InputTokens: 1000, MaxOutputTokens: tokens(1_000_000_000_000_000_000),
			Choices: 100, Requests: 1,
		},
		Config: noSafety(),
	})
	require.Equal(t, billingceiling.OutcomeUnboundable, cheap.Outcome)
	require.Contains(t, cheap.Problem, "100000000000.000001",
		"1e20 tokens at 1 µUSD/1k = $1e11, plus 1000 prompt tokens at the same rate — "+
			"the refusal must name the amount it computed, or it is refusing the token "+
			"count under another name")
	require.Contains(t, cheap.Problem, "a settlement can represent")

	big := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: billingceiling.Catalog{Lines: []domainmodel.PriceLine{
			line(domainmodel.Per1KPromptTokens, 1),
			line(domainmodel.Per1KCompletionTokens, 1),
		}},
		Units: billingceiling.Units{
			InputTokens: 1000, MaxOutputTokens: tokens(1_000_000_000_000_000),
			Choices: 9, Requests: 1,
		},
		Config: noSafety(),
	})
	require.Equal(t, billingceiling.OutcomePriced, big.Outcome,
		"a product past int64 is not the same thing as a cost past what can hold it")
	require.Equal(t, "9000000.000001000000", big.Amount.StringFixed(12))

	clamped := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: tokenCatalog(),
		Units: billingceiling.Units{
			InputTokens: 1000, MaxOutputTokens: tokens(int64(1) << 62), Choices: 2, Requests: 1,
		},
		Config: noSafety(),
	})
	require.Equal(t, billingceiling.OutcomePriced, clamped.Outcome,
		"a declared cap is a clamp, and AZ-27 clamps before it refuses")
	require.Equal(t, int64(8192), clamped.EffectiveMaxOutputTokens)
	require.True(t, clamped.ClampedMaxOutputTokens)
	require.Equal(t, "0.248760000000", clamped.Amount.StringFixed(12))
}

func TestCeiling_TheSafetyMarginSurvivesCountsThatUsedToWrapIt(t *testing.T) {
	withMargin := billingceiling.Config{InputSafetyBasisPoints: 2500}

	cheap := billingceiling.Catalog{Lines: []domainmodel.PriceLine{
		line(domainmodel.Per1KPromptTokens, 1),
		line(domainmodel.Per1KCompletionTokens, 1),
	}, MaxCompletionTokens: 8192}

	q := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: cheap,
		Units:   billingceiling.Units{InputTokens: math.MaxInt64/2500 + 1, Requests: 1},
		Config:  withMargin,
	})
	require.Equal(t, billingceiling.OutcomePriced, q.Outcome,
		"the margin is representable, so this is a bound and must be priced")
	require.Equal(t, int64(4611686018427389), q.EffectiveInputTokens,
		"the full 25% margin must be applied, not dropped and not wrapped")

	for name, tc := range map[string]struct {
		in   int64
		want string
	}{
		"a count whose product wrapped to exactly zero": {
			int64(1) << 62, "5764607523.034238976",
		},
		"a count whose product wrapped to a small positive": {
			(int64(1) << 62) + 1, "5764607523.034238978",
		},
	} {
		q := billingceiling.Compute(billingceiling.Input{
			Dialect: billingceiling.DialectOpenAIChat,
			Catalog: cheap,
			Units:   billingceiling.Units{InputTokens: tc.in, Requests: 1},
			Config:  withMargin,
		})
		require.Equal(t, billingceiling.OutcomeUnboundable, q.Outcome,
			"%s: %s exceeds what a settlement can represent", name, tc.want)
		require.Contains(t, q.Problem, tc.want,
			"%s: the refusal must name the POST-MARGIN amount", name)
		require.NotContains(t, q.Problem, "4611686018.427",
			"%s: naming the PRE-margin amount is the dropped-margin bug wearing a "+
				"refusal — the 25%% is the money and it must be in the figure", name)
	}

	over := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: cheap,
		Units:   billingceiling.Units{InputTokens: math.MaxInt64 - 1000, Requests: 1},
		Config:  withMargin,
	})
	require.Equal(t, billingceiling.OutcomeUnboundable, over.Outcome,
		"a margin that cannot be applied is not a margin of zero")
	require.NotEmpty(t, over.Problem)

	normal := billingceiling.Compute(billingceiling.Input{
		Dialect: billingceiling.DialectOpenAIChat,
		Catalog: tokenCatalog(),
		Units:   billingceiling.Units{InputTokens: 1001, Requests: 1},
		Config:  withMargin,
	})
	require.Equal(t, int64(1252), normal.EffectiveInputTokens,
		"1001 + ceil(1001*2500/10000) = 1001 + 251")
}
