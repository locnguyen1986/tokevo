# ee/services/billing/internal/domain/money: tests

## amount_test.go

### `TestParseExact`

- `{"0.000000000001", 1},`: one unit, the smallest representable
- `{"1.5000000000000000", 1_500_000_000_000},`: trailing zeros past the scale

### `TestParseRefusesRatherThanRounds`

TestParseRefusesRatherThanRounds is the load-bearing one. There is no "round to nearest" path anywhere in this package: an amount the storage column cannot hold exactly is a caller error, because the alternative is silently adjusting a customer's charge.

### `TestStringIsCanonical`

TestStringIsCanonical pins the FIXED 12-digit rendering. It is not cosmetic: these strings are compared for equality in the ADR-0001 §6 semantic core, so "1.5" and "1.500000000000" must not be two different cores for one amount.

### `TestStringMostNegative`

TestStringHandlesMinInt64 pins the sign flip a naive abs-then-format would produce. -math.MinInt64 is not representable, so the usual shape renders the most negative value as POSITIVE — a silent sign flip is the one thing a money type must never do.

### `TestRoundTrip`

TestRoundTrip is the property that matters for storage: whatever this type can hold, it can render, and whatever it renders, it can parse back to the same value. numeric(24,12) renders in exactly this form, so this is also the database round trip.

### `TestProtocolConversionIsExact`

TestProtocolConversionIsExact pins the reinterpretation this package's doc justifies: the projection's Amount is the SAME int64 at a finer scale, so the conversion is lossless in both directions and every comparison the projection makes is scale-agnostic.

- `a, b := MustParse("0.000000000001"), MustParse("0.000000000002")`: The ORDER must survive too, since that is what the projection's guards actually rely on.
- `sum, err := billingcontract.AddAmount(a.Protocol(), b.Protocol())`: And the checked arithmetic must agree, since Add/Sub delegate to it.

### `TestProtocolStringIsInjective`

TestProtocolStringIsInjective is the property that makes it safe to compare payload equality over a core rendered by the PROJECTION's String (which claims 1e-6) while this service's amounts are 1e-12.

The rendering is injective over int64 — it emits v/1e6 then v%1e6 padded to exactly six digits, so the pair determines v uniquely. Equality of the rendered string is therefore equality of the amount, whatever unit the rendering claims. If that ever stopped holding, two DIFFERENT authorizations would compare EQUAL and the protocol would silently pick a winner between two intents, which is precisely what AZ-13 exists to prevent.

- `var probes []Amount`: A mix of adjacent small values (where a coarser rendering would collide) and wide random ones.

## minor_test.go

### `TestMinorRoundTripIsExact`

TestMinorRoundTripIsExact pins the direction that must never lose anything.

Every provider READ takes it — a Stripe `amount_total` is an int64 of cents — so a lossy conversion here would be a wrong credit for the whole purchase.

### `TestToMinorExactRefusesSubCentAmounts`

TestToMinorExactRefusesSubCentAmounts pins that the WRITE direction refuses rather than rounds.

This is the direction a customer gets charged in. A silent conversion here is how a charge becomes a number nobody computed, so there is deliberately no rounding path — the purchase endpoint requires a cent-aligned principal precisely so that this call can be exact.

### `TestRoundToMinorModes`

TestRoundToMinorModes pins the ONE rounding point.

The half cases are the ones that matter, and both signs are covered. The directional modes are defined by DIRECTION ON THE NUMBER LINE — `ceil` is an upper bound and `floor` a lower one, the same as SQL's and `math`'s — so the negative rows are not symmetric with the positive ones and that asymmetry is the property under test.

B3 only ever rounds a fee, which is non-negative, so the negative rows are about the NAME being trustworthy for the first schedule that rounds a credit, a refund or a downward correction. A `ceil` that returned a value below its input would move that money the wrong way, and the name is exactly what a finance reviewer would have relied on.

- `{"0.80", 2, 80, 80, 80},`: already aligned: every mode agrees
- `{"-0.825", 2, -83, -82, -83},`: Negatives. ceil is toward +infinity (the value nearer zero for a negative amount) and floor is toward -infinity (further from zero).
- `{"-0.805", 2, -81, -80, -81},`: exact half, away from zero
- `{"-0.80", 2, -80, -80, -80},`: aligned: no mode may move it
- `{"-1.1", 0, -1, -1, -2},`: The case the review named, at whole-unit scale: for -1.1, ceil is -1 and floor is -2. The pre-fix code returned them the other way round.
- `{"-0.0015", 3, -2, -1, -2},`: Three-decimal currency, so the scale is not silently assumed to be 2.

### `TestCeilAndFloorBracketTheInput`

TestCeilAndFloorBracketTheInput is the property the two directional modes are NAMED after, asserted rather than transcribed.

floor(x) \<= x \<= ceil(x) in minor units, for every sign, and the two differ by exactly one minor unit unless x was already aligned. A table of expected integers can be transcribed wrongly in both the code and the test; this cannot, because it re-derives the bound from the input.

- `half, err := RoundToMinor(a, scale, RoundHalfUp)`: half_up always lands on one of the two brackets, whichever is nearer, so it can never escape them.

### `TestRoundToMinorRefusesAnUnknownMode`

TestRoundToMinorRefusesAnUnknownMode pins the fail-closed behaviour. A mode this binary does not implement means the database holds a policy it cannot price against, and rounding it "somehow" would charge every customer something finance did not ratify.

### `TestUnsupportedScaleIsRefused`

TestUnsupportedScaleIsRefused pins that the scale is validated rather than assumed. A scale beyond Scale could not be represented in an Amount at all.

### `TestFromMinorRefusesRatherThanWraps`

TestFromMinorRefusesRatherThanWraps pins the overflow check.

At scale 2 the multiplier is 1e10, so a minor amount above ~9.2e8 cents ($9.2M) leaves the range. A wrapped total is the one arithmetic failure that makes an invariant checker report "balanced" on a corrupt wallet, so this must be an error and not a large negative number.

- `if _, err := FromMinor(922_337_203, 2); err != nil {`: One cent below the ceiling still works, so the check is a boundary and not a blanket refusal.
