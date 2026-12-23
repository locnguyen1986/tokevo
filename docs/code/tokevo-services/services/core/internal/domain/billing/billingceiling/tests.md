# tokevo-services/services/core/internal/domain/billing/billingceiling: tests

## cache_ttl_test.go

1h and 5m cache writes are metered separately. These tests are the epic's money gates.

### `preSplitCatalog`

preSplitCatalog is a catalog as it stands before any 1h line exists: Anthropic list ratios on a $3/M model (5m write 1.25x, read 0.1x).

### `splitCatalog`

splitCatalog adds the 1h write line at 2x base input.

### `TestRate_ASnapshotFrozenBeforeTheSplitPricesOneHourWritesAtTheCacheWriteRate`

TestRate_ASnapshotFrozenBeforeTheSplitPricesOneHourWritesAtTheCacheWriteRate: a snapshot with no 1h line, settled against usage that carries 1h tokens, charges them at the cache-creation rate and never at zero.

- `require.Equal(t, "3.750000000000", allOneHour.StringFixed(12))`: 1e6 tokens at the 5m write rate: 1e6 \* 3750 / 1e9 = 3.75.

### `TestRate_CachedInputWithoutALineCostsThePromptRate`

TestRate_CachedInputWithoutALineCostsThePromptRate: a price with only a prompt and a completion line charges every cache class as uncached input, the ceiling still covers it, and a line set to zero stays free.

- `require.Equal(t, "0.600030000000", got.StringFixed(12))`: 200010 tokens at $3 per million.

### `TestRate_OneHourWritesSettleAtTheOneHourLine`

TestRate_OneHourWritesSettleAtTheOneHourLine: with a 1h line, the 1h part settles at its own rate and the rest of the writes at the 5m rate.

- `require.Equal(t, "16.800000000000", got.StringFixed(12))`: prompt 3.00 + read 0.30 + 2e6 5m writes 7.50 + 1e6 1h writes 6.00 = 16.80

### `TestRate_AOneHourFigureOutsideTheTotalIsRefused`

TestRate_AOneHourFigureOutsideTheTotalIsRefused: 1h is a subset of the total, so a larger (or negative) 1h figure is an unratable report, not a charge.

### `TestCeiling_BoundsEverySettlementSplitOfThePrompt`

TestCeiling_BoundsEverySettlementSplitOfThePrompt is AZ-29's invariant for the new class: for every way a request's prompt can split into fresh, 5m-write, 1h-write and read tokens, the settlement never exceeds the ceiling. It is checked against a catalog with a 1h line, one without, and one whose 1h line is the only cache-write line.

- `inverted := preSplitCatalog()`: A 1h line cheaper than the 5m one is not a real price list, but the bound must not depend on the lines being in their usual order.

### `TestCeiling_TheOneHourLineRaisesThePromptRate`

TestCeiling_TheOneHourLineRaisesThePromptRate: with a 1h line, the ceiling prices the prompt side at the 1h rate, the highest of the input rates.

- `require.Equal(t, "0.615000000000", q.Amount.StringFixed(12))`: 1e5 prompt tokens at the 1h rate (0.60) + 1e3 output at $15/M (0.015).
- `q = billingceiling.Compute(billingceiling.Input{`: A 1h line alone prices the prompt side.

### `TestCeiling_AnUnknownUnitStillFailsClosed`

TestCeiling_AnUnknownUnitStillFailsClosed: adding the 1h unit did not open the closed set. A catalog with a unit this build cannot price is refused at admission, and a snapshot carrying one cannot be rated.

## ceiling_test.go

### `line`

line builds one price line at a micro-USD amount.

### `tokenCatalog`

tokenCatalog is a plausible priced text model: $3/M prompt, $15/M completion. Price lines are micro-USD per 1000 tokens, so $3/M is 3000.

### `noSafety`

noSafety turns the prompt-estimate margin off so the arithmetic in these tests is the bare formula and a reader can check it by hand. The margin has its own test below.

- `return billingceiling.Config{InputSafetyBasisPoints: billingceiling.NoInputSafetyMargin}`: The sentinel: zero means "use the default", so only an explicit negative can mean "no margin".  See billingceiling.NoInputSafetyMargin.

### `TestCeiling_InjectsTheDocumentedDefaultWhenTheCallerDeclaresNoLimit`

TestCeiling_InjectsTheDocumentedDefaultWhenTheCallerDeclaresNoLimit is AZ-27's inject half, and the value is pinned per dialect because it is a documented number that a settlement is read against.

- `{billingceiling.DialectPassthrough, 8192, billingceiling.MaxOutputFromCatalogCap},`: Passthrough may inject NOTHING — the forward is byte-for-byte — so its bound falls back to the catalog's own cap.
- `var snap struct {`: The injected figure is RECORDED on the snapshot, which is what a settlement re-reads. A bound that was applied and not recorded is a bound nobody can verify was applied.

### `TestCeiling_ClampsToTheCatalogCapAndSaysSo`

TestCeiling_ClampsToTheCatalogCapAndSaysSo is AZ-27's clamp half. The `clamped` flag is what tells the producer to reduce the OUTBOUND request: pricing the reduced figure while forwarding the original would bound less than the request can do.

- `MaxOutputTokens: tokens(1_000_000),`: far past the model's 8192
- `require.Equal(t, "0.125880000000", q.Amount.StringFixed(12))`: The arithmetic, checkable by hand: 1000 prompt tokens at 3000 µUSD/1k plus 8192 completion tokens at 15000 µUSD/1k.

  ```text
  prompt     = 1000  * 3000  / 1e9 = 0.003
  completion = 8192  * 15000 / 1e9 = 0.12288
  ```

### `TestCeiling_UnboundableCases`

TestCeiling_UnboundableCases enumerates every shape AZ-27 refuses 422, and the reason each is a refusal rather than a guess.

- `"passthrough with no declared limit and no catalog cap": {`: Nothing may be injected and the catalog declares no cap, so there is no bound left at all.
- `"no price lines at all": {`: An unpriced model. Distinct from a FREE one: see the next test.
- `"a price unit this build does not know": {`: A unit this build cannot price is not a unit that costs nothing: ignoring it would drop a real charge out of the bound.
- `"per_internal_reasoning with no bound": {`: The catalog charges per internal-reasoning unit and the request cannot bound how many it will use.
- `"image request against a token-only catalog": {`: An image model priced only for tokens prices nothing an image request consumes.
- `"no prompt-side line for a request with a prompt": {`: An ABSENT price line is not a price of zero. A catalog that prices the output side and not the input silently valued a 200k-token prompt at nothing, which for a long-context request is most of the bill.
- `"no completion line at all": {`: And the converse. The output line is required UNCONDITIONALLY, because the one value that used to slip through — an explicit max_tokens of 0 — still gets 4096 injected, and pricing that at an absent rate makes the whole output side free.
- `"only a zero per_request line on a token model": {`: A lone zero-valued per_request line used to make a TOKEN model classify as FREE — which admits through FREE_STATUS_APPROVED and AT-4 makes permanently undebitable.

### `TestCeiling_FreeIsNotTheSameAsUnpriced`

TestCeiling_FreeIsNotTheSameAsUnpriced is the distinction the whole three-way outcome exists for. Both produce a zero and they mean opposite things: a catalog that priced every unit at zero is a FREE model (admitted through FREE_STATUS_APPROVED), and a catalog with no rows is unmetered spend admitted on the strength of a missing row.

### `TestCeiling_PromptIsPricedAtTheDearestOfPromptAndCacheRates`

TestCeiling_PromptIsPricedAtTheDEAREST_OfPromptAndCacheRates.

Cache writes are dearer than ordinary prompt tokens and the split is unknowable at admission. A ceiling at the ordinary rate would be exceeded by any request that writes cache — routinely — and every one would trip AZ-29's breaker.

- `require.Equal(t, "3.750000000000", q.Amount.StringFixed(12))`: 1e6 tokens at the CACHE-CREATION rate: 1e6 \* 3750 / 1e9 = 3.75, not 3.00.

### `TestCeiling_TheSafetyMarginInflatesThePromptAndIsCappedByTheContext`

TestCeiling_TheSafetyMarginInflatesThePromptAndIsCappedByTheContext.

The prompt figure is a heuristic, and an under-estimate is the direction that trips the breaker. The margin makes that rare; the context length makes it impossible for the margin to exceed what the provider could physically accept.

- `line(domainmodel.Per1KCompletionTokens, 0),`: A completion line is REQUIRED now: an absent one is unboundable rather than free, because silently pricing the output side at zero was how a catalog omission became platform loss.
- `capped := billingceiling.Compute(billingceiling.Input{`: The same margin against a 1100-token context is capped at 1100 rather than 1375: the provider could not accept more, so a bound above it bounds nothing extra and only over-reserves.
- `line(domainmodel.Per1KCompletionTokens, 0),`: A completion line is REQUIRED now: an absent one is unboundable rather than free, because silently pricing the output side at zero was how a catalog omission became platform loss.
- `shrunk := billingceiling.Compute(billingceiling.Input{`: The margin can never SHRINK the bound below the estimate, whatever a mis-signed configuration says.

### `TestCeiling_ImageAndPerRequestUnits`

TestCeiling_ImageAndPerRequestUnits covers the unit that has no token analogue at all. An image model typically carries NO token line, which is exactly why the calculator reads raw price lines rather than the collapsed token rate.

### `TestCeiling_WebSearchUnitsAreIgnoredForAModelThatDoesNotChargeForThem`

TestCeiling_WebSearchUnitsAreIgnoredForAModelThatDoesNotChargeForThem.

The gate substitutes a configured cap when a request enables server-side search. That must not inflate the ceiling of a model with no per_web_search line, or every search-capable request against an ordinary model would reserve credit for a unit it cannot consume.

### `TestPricingVersion_IsStableOverTheLinesAndBlindToTheRequest`

TestPricingVersion_IsStableOverTheLinesAndBlindToTheRequest is what makes the version usable as the AZ-29 breaker key. A version that varied with the prompt length would give every request its own triple, and a breaker keyed on it could never trip anything a second request would notice.

- `reordered := billingceiling.Catalog{`: Line ORDER must not change it: the version is hashed over a canonical (sorted) rendering, and the catalog read returns lines in map order.
- `dearer := billingceiling.Catalog{Lines: []domainmodel.PriceLine{`: A PRICE change must change it — that is the whole mechanism by which correcting a mispriced row produces a version the breaker has not tripped.

### `TestCeiling_DuplicateUnitTakesTheMaximum`

TestCeiling_DuplicateUnitTakesTheMaximum. A duplicate is a catalog error, but the two resolutions are not equally safe: picking arbitrarily can pick the lower rate, and then the ceiling under-bounds every request.

### `TestCeiling_AmountNeverExceedsTheCanonicalScale`

TestCeiling_AmountNeverExceedsTheCanonicalScale. The coordinator refuses a ceiling with more precision than the wire can carry, with a message about the grant rather than the request — so rounding has to happen where the figure is made.

- `Lines:               []domainmodel.PriceLine{line(domainmodel.Per1KPromptTokens, 7)},`: 1 µUSD per 1k tokens is 1e-9 per token: three tokens is 3e-9, well inside scale 12, but the division is what could produce a repeating expansion.

### `TestCeiling_AnOutputCountOverflowCannotPriceARequestFree`

TestCeiling_AnOverflowingOutputCountIsRefusedRatherThanPricedFree pins the exploit that made this check exist, and it is a money test rather than an arithmetic one.

Two factors reach the completion multiply with no bound of their own. boundOutput returns the caller's `max_tokens` VERBATIM when the catalog declares no max_completion_tokens (a documented normal state), and `choices` is floored at one but never capped here. In native int64 `tokens * choices` wraps silently, and every landing place is a wrong answer that fails in the unsafe direction:

- Wrapping NEGATIVE makes perThousand read the count as nothing to charge for, so the output side — the whole cost of a generation — prices at zero.
- With no prompt tokens to carry the total, the quote then comes out FREE, which is strictly worse than a small number: FREE is admitted through FREE_STATUS_APPROVED with no hold at all, and creditgate's unboundable override only replaces a PRICED quote, so nothing downstream can catch it.
- Wrapping to a small POSITIVE number is quieter and just as wrong: the quote is priced, for a handful of tokens, on a request that can produce 2^62.

In every case MustApplyMaxOutputTokens is false — the caller's own figure was the one "priced" — so the oversized parameters are forwarded unchanged. That is unmetered spend admitted on an overflow, which is the exact thing AZ-27 exists to refuse.

- `uncapped := billingceiling.Catalog{Lines: tokenCatalog().Lines}`: No MaxCompletionTokens: the catalog declares no cap, so boundOutput has nothing to clamp the caller's figure to and passes it through as sent.
- `"wraps negative, and with no prompt the whole quote was free": {`: The headline exploit: 2^62 x 2 wraps to exactly MinInt64, the whole total is zero, and the outcome was OutcomeFree.
- `"wraps negative, and with a prompt the quote covered the prompt only": {`: The same wrap with an ordinary prompt. The outcome was priced, but for the prompt side alone: a $0.003 hold authorizing 2 x 2^62 output tokens.
- `"wraps to a small positive count": {`: (2^62+1) x 4 wraps to 4. Priced, plausible-looking, and four tokens is not a bound on 2^62.
- `"overflows through the choice count rather than the token count": {`: The other factor. A modest output bound with an absurd `n` overflows just as well, so the check cannot live on max_tokens alone.
- `require.Equal(t, billingceiling.OutcomeUnboundable, q.Outcome,`: REFUSED, not clamped and not floored at the pricing boundary. Flooring the wrapped product at perThousand would price a bound nobody stated while the original parameters still went to the provider; AZ-27 answers unboundable-and-unclampable with a 422 before any hold.

  The refusal now comes from the AMOUNT rather than from the token count — these all price in the trillions, past what numeric(24,12) can carry — which is the honest reason: what cannot be bounded is the money.

### `TestCeiling_AFreeModelStaysFreeHoweverLargeTheCountsAre`

TestCeiling_AFreeModelStaysFreeHoweverLargeTheCountsAre is the other side of the overflow fix, and getting it wrong is how a safe-looking fix refuses legitimate traffic.

A catalog whose completion rate is an EXPLICIT ZERO prices this request at zero however many output tokens it asks for — nothing times anything is nothing, and arbitrary-precision arithmetic has no intermediate to overflow. An earlier version of this fix refused on the int64 token product instead, before knowing what the tokens were worth, and turned exactly this catalog into a 422.

"Priced at zero" and "priced by nobody" must keep producing the same number and different decisions, which is why the three-way outcome exists at all.

- `"counts whose int64 product would wrap": {`: The counts that used to wrap. They cost nothing here, so they bound nothing, so there is nothing to refuse.

### `TestCeiling_AnAmountTheWireCannotCarryIsRefused`

TestCeiling_AnAmountTheWireCannotCarryIsRefused pins the magnitude half of the canonical-scale constraint, which had no guard anywhere before.

Both sides store money as numeric(24,12): twelve digits for the whole part. A ceiling past that cannot be written to the column the hold lives in, so sending it would fail on the database AFTER core had committed to the figure — a 500 naming a numeric field rather than a 422 naming the request. atCanonicalScale and the coordinator's exponent check already handle the fractional half; this is the other end of the same problem.

- `under := billingceiling.Compute(billingceiling.Input{`: 1e11 output tokens at $15/M is $1.5e6 — large, representable, settleable, priced.

  THIS FIGURE MOVED WHEN C2 LANDED, and the reason is worth stating rather than silently editing: there are now TWO magnitude bounds, and the tighter one is not this file's. The wire bound below is about the numeric(24,12) column money is stored in; the settlement bound is about the int64 at 1e-12 that a settlement's money record is validated in, and it bites two hundred thousand times earlier, at about $9.22M. A ceiling between them is representable everywhere it is stored and resolvable nowhere — see the middle case.
- `unsettleable := billingceiling.Compute(billingceiling.Input{`: 1e15 output tokens at $15/M is $1.5e10: inside the wire's twelve whole digits and far outside what a settlement can represent. Authorizing it would create a hold no settler and no finalizer pass could ever resolve — the same customer's credit held forever, deterministically.
- `over := billingceiling.Compute(billingceiling.Input{`: 1e18 output tokens at $15/M is $1.5e13, past the twelve whole digits.
- `require.True(t, billingceiling.MaxSettleableAmount().LessThan(`: AND THE TWO BOUNDS ARE ORDERED, which is what makes the two messages reachable. If the settlement's bound ever rose above the wire's, the middle case above would start reporting the wire and this assertion would say so first.

### `TestCeiling_TheOverflowRefusalCannotBiteALegitimateRequest`

TestCeiling_TheOverflowRefusalCannotBiteALegitimateRequest is the other half of the fix, and the half a bad fix fails: a refusal that also refuses real traffic is an availability regression traded for a money bug.

The threshold is 2^63 BILLABLE TOKENS, which at any real completion rate is a ceiling of billions of dollars. Nothing a model can produce approaches it.

- `cheap := billingceiling.Compute(billingceiling.Input{`: A TOKEN PRODUCT PAST int64 IS FORMED RATHER THAN WRAPPED, which is the property this test exists for and the one the old int64 threshold could not express.

  1e18 tokens on each of 100 completions is 1e20 billable tokens — ten times MaxInt64, so the old native multiply could not even produce the figure. It prices to $1e11, and with C2 merged that IS refused: the settlement's money record tops out near $9.22M, so a hold of $1e11 would have no resolver. But the refusal has to be a statement about the MONEY, and the amount in its message is the proof — a wrapped product would name a different figure or none at all.
- `big := billingceiling.Compute(billingceiling.Input{`: And the same arithmetic UNDER the settlement bound is priced, which is what keeps the paragraph above a statement about the amount rather than about size. 9e15 billable tokens at 1 µUSD/1k is $9e6 — past MaxInt64 once multiplied by the rate's 1e6, inside what a settlement can carry.
- `clamped := billingceiling.Compute(billingceiling.Input{`: And the clamp still takes precedence over the refusal. A catalog that declares a cap bounds the caller's absurd figure at the cap, which is AZ-27's own order: clamp first, refuse only what no clamp reaches.

### `TestCeiling_TheSafetyMarginSurvivesCountsThatUsedToWrapIt`

TestCeiling_TheSafetyMarginSurvivesCountsThatUsedToWrapIt is the input side of the same defect, and it pins why the old `if inflated < tokens` line was not a guard — and then why refusing on the overflow was not the fix either.

int64 wrap-around lands wherever the low 64 bits fall, not necessarily below the original value. 2500 is 625 x 4, so `tokens * 2500` for tokens = 2^62 is a whole multiple of 2^64 and wraps to exactly ZERO; for 2^62+1 it wraps to 2500. Both land at or ABOVE `tokens`, both sail past a guard that only looks downward, and both silently dropped the entire 25% margin. Under-bounding the prompt is the money-leak direction, and it travels: PricedUnits carries this pre-clamp figure into the fallback re-price.

The margin is now computed in decimal, so these counts are not refused either — they are simply CORRECT. An intermediate that does not fit in int64 says nothing about whether the result does.

- `cheap := billingceiling.Catalog{Lines: []domainmodel.PriceLine{`: Priced at 1 µUSD/1k and with no context length, so the inflated figure is visible rather than clamped, and an enormous prompt does not trip the separate wire-magnitude bound — which is a different test.
- `q := billingceiling.Compute(billingceiling.Input{`: The band the `+9999` round-up refused: the product does not fit, but the RESULT (about 4.6e15) fits with room to spare — and at 1 µUSD/1k it prices to about $4.6M, inside what a settlement can represent, so it is a priced bound and the effective count is directly observable.
- `for name, tc := range map[string]struct {`: THE TWO WRAP CASES PRICE PAST WHAT A SETTLEMENT CAN CARRY, so with C2 merged they are refused — and the refusal is where the margin is now observable, because the amount it names is the priced figure.

  That is not a weaker test. A wrap to zero would price 2^62 tokens at $4.61e9 and a correct margin prices 2^62 x 1.25 at $5.76e9: the two differ in the message, so the assertion still separates "the margin was applied" from "the margin was silently dropped", which is the entire subject of this test.

  The trailing 0.000004096 in each expected figure is the injected 4096-token default output at the same 1 µUSD/1k — priced, as it must be.
- `"a count whose product wrapped to exactly zero": {`: Used to wrap to 0, so the old guard saw inflated == tokens and allowed it, dropping the margin entirely. 2^62 is the only count under MaxInt64 whose product with 2500 is a whole multiple of 2^64.
- `"a count whose product wrapped to a small positive": {`: Used to wrap to 2500, giving inflated = tokens + 1.
- `over := billingceiling.Compute(billingceiling.Input{`: A total that genuinely cannot fit IS refused — the honest case, and the only one left. tokens x 1.25 past MaxInt64 has no representable answer.
- `normal := billingceiling.Compute(billingceiling.Input{`: And the margin is still applied exactly where it always was: +25%, rounded up.

## hold_floor_test.go

### `floorInput`

- `Config: billingceiling.Config{InputSafetyBasisPoints: billingceiling.NoInputSafetyMargin},`: No margin, so the figures below are checkable by hand.

### `TestHoldFloorRaisesTheAmountButNotTheLines`

TestHoldFloorRaisesTheAmountButNotTheLines: the hold covers the dearest offering the router may pick, while the snapshot keeps the serving lines and hash the settlement rates at, and records the serving ceiling and the price versions.

### `TestHoldFloorRaisesAFreeServingPrice`

TestHoldFloorRaisesAFreeServingPrice: the hold is independent of the serving price, so a free serving offering with a priced sibling the router may pick holds the sibling's ceiling, while the snapshot keeps the serving (zero) lines, which settle at nothing.

### `TestHoldFloorAppliesToEveryDialect`

TestHoldFloorAppliesToEveryDialect: transcription and web calls are routed over the same offerings, so their holds cover the dearest one too.

## known_units_test.go

### `TestCeiling_AgreesWithTheCatalogChecksOnUnknownUnits`

The catalog checks (domainmodel.PricesRequiredUnits) and the ceiling read one set of priceable units: a text price that carries the required rates and one unit this build cannot price is unboundable here and not billable there, and the same price without that unit is both.

### `TestCeiling_AgreesWithAdmissionBillableOnNegativeAmounts`

A complete replacement rate with a negative line is refused by the ceiling, so the pause guard's billable check (AdmissionBillable) must not count it as billable either: both read domainmodel.PriceLineRefusal.

## one_calculator_test.go

### `TestChargeEstimateAndQuoteAgree`

The charge, the usage estimate and the routing quote of one request agree, whichever cache lines the price leaves out.

## rated_usage_test.go

### `TestRatedUsageZeroesTokensOnlyForTheWholeUnitDialects`

The whole-unit dialects are rated on their whole-unit counts only: their token figures are zeroed, the request, image, search and seconds counts kept. Every token dialect rates the observed usage unchanged. Settlement and the catalog price preview both rate through RatedUsage.

## voice_test.go

### `realtimeLines`

realtimeLines is gpt-realtime-2.1 at LiteLLM's list rates, in micro-USD per 1K tokens: text $4 / $0.40 cached / $24 out, audio $32 / $0.40 / $64, image $5 / $0.50.

### `TestCeiling_RealtimePricesEachSideAtItsDearestRate`

A realtime turn's split between text, audio and image is unknown before it runs, so the ceiling prices the input bound at the dearest input rate (audio, $32/M) and the output bound at the dearest output rate (audio, $64/M): 32000 tokens x $32/M + 4096 x $64/M = $1.024 + $0.262144.

### `TestCeiling_TranscriptionPricesTheDurationBound`

gpt-transcribe: $0.000075/s is 75000 micro-USD per 1K seconds, so a 3-second bound holds $0.000225.

### `TestRate_RealtimeTurnRatesEachClassAtItsOwnRate`

The turn verified live on 2026-11-02 (gpt-realtime-2.1, turn 1): 21 text and 23 audio input tokens, 46 text and 103 audio output tokens.

### `TestRate_AbsentVoiceCacheAndImageLinesFallBackToTheInputRate`

A catalog without the cached-audio or image lines rates those tokens at the matching uncached input rate, never at zero.

- `require.True(t, rated.Equal(decimal.RequireFromString("0.04")), rated.String())`: 1000 cached audio at the audio rate ($0.032), 1000 image and 1000 cached image at the text prompt rate ($0.004 each).
