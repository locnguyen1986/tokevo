# tokevo-services/services/core/internal/responses/usagecost: tests

## guard_internal_test.go

### `TestValidNumberRefusesEverythingEncodingJSONWouldRefuse`

TestValidNumberRefusesEverythingEncodingJSONWouldRefuse is the guard's whole contract: whatever it accepts, [encoding/json] must be able to marshal as a [json.Number] without erroring — because an error there fails the entire response for a generation that already happened.

It lives inside the package because the only public door into the guard takes a decimal.Decimal, and today's decimal library cannot produce these literals. The guard is defence against a future String(), so it is asserted against the grammar rather than against the library.

- `"1e5", "1E5", "1e-5",`: exponents: never emitted, so never accepted
- `_, err := json.Marshal(struct {`: And the acceptance must be sound: encoding/json has to agree.

## usagecost_test.go

The guard's own grammar is asserted from inside the package — see guard_internal_test.go. It cannot be driven from out here, because the only door into it takes a decimal.Decimal and today's decimal library cannot produce the literals the guard exists to refuse. That is the point: the guard is defence against a future String(), not against today's one.

### `TestTheZeroValueRendersNothing`

TestTheZeroValueRendersNothing is the compatibility guarantee the whole design rests on: a dialect struct that embeds Cost but is built by a code path with no settlement — a retrieval endpoint, a `message_start` frame, a fallback envelope — must serialize to exactly the bytes it did before this field existed.

### `TestAFinalChargeRendersTheExactDigits`

TestAFinalChargeRendersTheExactDigits is AT-30 plus the reason the amount is a json.Number: the customer charge is numeric(24,12) and a float64 cannot hold twelve fraction digits on a value of this size without rounding.

- `require.Contains(t, string(out), "0.000123456789")`: The digits survive as digits, not as a rounded float. Marshalling through float64 would have produced 0.00012345678899999999… or 0.000123456789 by luck; the point is that nothing here can round at all.

### `TestALargeChargeStillRendersExactly`

TestALargeChargeStillRendersExactly guards the boundary a float64 loses first — a value needing more than 17 significant digits.

### `TestPendingPublishesNoAmount`

TestPendingPublishesNoAmount is the second half of the design note: an undecided charge is not a charge of zero, and rendering one would tell the customer they were charged nothing for a generation the finalizer is about to settle.

### `TestNotBilledSeparatesTheChargeFromTheRatedEstimate`

TestNotBilledSeparatesTheChargeFromTheRatedEstimate is the SHADOW/unenrolled semantics. The charge really is zero and always will be (AT-4), so it is published as zero; the rated figure is what the generation would have cost, and it travels under its own name so nothing can read it as a debit.

### `TestAnUnknownRatedFigureIsOmittedRatherThanZeroed`

TestAnUnknownRatedFigureIsOmittedRatherThanZeroed keeps "we never priced it" distinct from "it priced to nothing" — the AT-28l distinction, applied to the public surface.

### `TestEveryRenderableDecimalMarshalsAsAValidNumber`

TestEveryRenderableDecimalMarshalsAsAValidNumber is the one hazard json.Number carries: an INVALID literal is a marshal ERROR, which would fail the entire response for a generation that already happened. The guard exists so that cannot happen, and this asserts it over the range money actually reaches — including the values a naive renderer would emit in exponent form.

### `TestMembersReturnsNilWhenThereIsNothingToSay`

TestMembersReturnsNilWhenThereIsNothingToSay is what the two byte-forwarding SSE paths branch on: nil means "leave the provider's frame exactly as it arrived".

### `TestMergeIntoAddsWithoutRemoving`

TestMergeIntoAddsWithoutRemoving is the property that makes merging safe on a frozen wire contract: members this build has never heard of survive.
