# ee/services/billing/internal/domain/money

## amount.go

Package money is the billing service's money type.

\# Why a fixed-point integer and not a decimal library

Storage is numeric(24,12) (ADR-0003 preamble), the wire is decimal strings, and neither may ever be a float64. [Amount] is an int64 counting units of 1e-12 USD — the exact scale of the storage column — so every value that round-trips through Postgres round-trips through Go without a rounding step to argue about. A decimal library would add a dependency and a second representation for the same number; a scaled int64 is exact by construction and its overflow is a checked error rather than a wrapped total.

\# The relationship to billingcontract.Amount

The protocol projection in services/contract/billingcontract carries its own Amount, documented as micro-USD (1e-6). This package's Amount is the SAME underlying int64 at a FINER scale (1e-12), and [Amount.Protocol] converts by reinterpretation, not by scaling.

That is sound because every validator this service reuses from the projection — the AT-28d money equations, the AT-37h correction algebra, the payload-equality comparison — is composed exclusively of comparisons and checked additions/subtractions. None of them multiplies, divides, or converts to a unit, so none of them can observe the scale. Verified rather than assumed: the projection's only scale-dependent code (`microPerUSD`, `microPerCent`) is confined to its own amount.go, in the `USD`/`Cents` constructors — which this service never calls — and in `String`.

`String` therefore needs its own argument, because it appears in two places:

- the projection's diagnostic `problem` strings, whose figures WOULD be a million times too large. This service never returns one on the wire (the wire carries the stable protocol code plus a message rendered from THIS package's amounts, see internal/http/errors.go) and labels them in logs as `problem_scaled_1e12` so an operator knows what the numbers are.
- `ResolutionPayload.SemanticCore`, the field map ADR-0001 §6 compares for payload equality. That one is SAFE, and for a specific reason: `String` is INJECTIVE over int64. It renders `v/1e6` then `v%1e6` zero-padded to exactly six digits, so the pair determines v uniquely and two DIFFERENT amounts can never render to the same string. Equality of the rendered core is therefore equality of the amounts, whatever unit the rendering claims — and both sides of every comparison go through the same renderer. TestSubMicroDivergenceIsDetected pins the consequence that actually matters: two authorizations differing by ONE unit of 1e-12 are detected as divergent, where a genuinely micro-USD core would have compared them equal and silently picked a winner between two intents.

A micro-USD money type was rejected: a charge for a small request is routinely sub-micro-dollar (a 1k-token completion at $0.15/1M is 1.5e-7 USD), so micro-USD would force either a refusal or an implicit rounding of the customer's charge — and the design widens the hot usage column to numeric(24,12) precisely because sub-micro precision is intended.

\# Range

int64 at 1e-12 spans ±9,223,372.036854775807 USD. That comfortably bounds every PER-OPERATION amount (an authorization ceiling, a charge, a deposit — plan D4 caps a purchase at $25k). It does NOT bound a wallet's lifetime aggregates, so those are computed and rendered in SQL `numeric(24,12)`, which is exact and unbounded, and never funnelled through this type. Where an aggregate does reach Go, [Parse] and [Add] return an explicit error rather than wrapping: a wrapped money total is the one arithmetic failure that makes an invariant checker report "balanced" on a corrupt wallet.

### `Amount`

Amount is a signed money value in units of 1e-12 USD.

### `Scale`

Scale is the number of fraction digits Amount and numeric(24,12) share.

### `Zero`

Zero is the additive identity, named so call sites read as money.

### `ErrOverflow`

Errors are values because every caller here is on a money path and must be able to refuse rather than continue with a wrong number.

ErrOverflow means an addition or subtraction left the representable range. Never silently wrapped.

### `ErrMalformed`

ErrMalformed means the input was not a decimal string at all.

### `ErrPrecision`

ErrPrecision means the input carried more than Scale fraction digits, so storing it would require rounding the customer's money.

### `ErrRange`

ErrRange means the input is a well-formed decimal outside the representable range.

### `ErrNegative`

ErrNegative means a non-negative amount was required.

### `Parse`

Parse converts a decimal string to an Amount, exactly or not at all.

Accepted: an optional sign, at least one integer digit, an optional fractional part of at most [Scale] digits. Rejected: exponents, thousands separators, currency symbols, whitespace inside the number, an empty fractional part after the point, and anything needing more than Scale digits. There is deliberately no "round to nearest" path — a wire amount that cannot be represented exactly is a caller error, not something to silently adjust.

- `for _, c := range fracPart[Scale:] {`: Trailing zeros beyond the scale are not a precision loss, so accept "1.0000000000000" (13 digits, all zero past 12) while refusing "1.0000000000001".
- `magnitude, err := parseDigitsU(intPart)`: Accumulated as an UNSIGNED magnitude, because the negative range is one wider than the positive one. Capping the magnitude at MaxInt64 rejected exactly one valid value — the most negative Amount — so `Parse(a.String())` failed for it while String rendered it correctly. A money type whose round trip has a hole is a money type with a value nobody can persist.

### `MustParse`

MustParse is for fixtures and constants only. It panics, because a wrapped or truncated constant would poison every assertion built on it.

### `parseDigitsU`

parseDigitsU accumulates an unsigned decimal with an overflow check at every step. strconv.ParseUint would do this too, but it would also accept forms (leading whitespace, underscores, sign) this grammar deliberately refuses.

The accumulator is uint64 rather than int64 so the magnitude of the most negative Amount is representable during parsing; Parse converts back to a signed value once it knows the sign.

### `Amount.String`

String renders the amount as a signed decimal with exactly [Scale] fraction digits — the same textual form Postgres gives numeric(24,12).

A FIXED number of digits, not a trimmed one, because these strings are compared for equality in the ADR-0001 §6 semantic core. "1.5" and "1.500000000000" are the same money and must not be two different cores, and pinning the rendering is cheaper than normalising at every comparison site.

- `u = uint64(-(int64(a) + 1)) + 1 //nolint:gosec // G115: a is negative here, so -(a+1) is non-negative and f...`: \-math.MinInt64 is not representable; go via uint64.

### `Add`

Add returns a+b, or ErrOverflow. It delegates to the projection's checked arithmetic so the two cannot disagree about what overflow means.

### `Sub`

Sub returns a-b, or ErrOverflow.

### `Sum`

Sum adds a slice with an overflow check at every step.

### `Min`

Min returns the smaller of two amounts. Named because `min(rated, ceiling)` is a normative expression (AT-28d) and reads better than an inline conditional at the call sites that must implement it exactly.

### `Max`

Max returns the larger of two amounts.

### `Amount.IsZero`

IsZero, IsPositive and IsNegative exist so sign checks read as money rather than as integer comparisons.

### `Amount.Neg`

Neg returns -a, or ErrOverflow for the single unrepresentable value.

### `Amount.Protocol`

Protocol reinterprets the amount as a billingcontract.Amount so the projection's validators can be reused. See the package doc: the conversion is a reinterpretation of the same int64 at a finer scale, and it is sound because every reused validator is scale-agnostic.

### `FromProtocol`

FromProtocol is Protocol's inverse.

## minor.go

The provider bridge.

Stripe speaks integer minor units — cents for USD — and this service speaks [Amount], an int64 at 1e-12. The design fixes where the two meet: "Stripe's integer minor units are bridged exactly once, at the provider boundary". This file is that boundary, and it is the ONLY place in the service that converts between the two, so there is exactly one conversion to review and exactly one place a rounding decision can hide.

The asymmetry is deliberate:

- minor → Amount is EXACT and cannot fail except on overflow. A cent is 10^10 units of 1e-12, so the conversion is a multiplication.
- Amount → minor is LOSSY in general and therefore refuses rather than rounds ([ToMinorExact]). The one caller that legitimately needs to round a computed fee says so at the call site, with an explicit mode ([RoundToMinor]).

There is deliberately no `ToMinor(a)` that rounds silently. A silent Amount→cents conversion is how a customer gets charged a number nobody computed.

The two directional modes are defined by DIRECTION ON THE NUMBER LINE, which is what their names mean everywhere else — in SQL, in `math`, and in the spreadsheet a finance reviewer checks a schedule against.

An earlier version defined them by MAGNITUDE (away from / toward zero). For the only quantity this bridge rounds today — a fee, non-negative by construction — the two readings coincide, so nothing was mispriced. They diverge on negatives, and there the magnitude reading is actively wrong: `ceil(-1.1)` returned -2, which is BELOW -1.1, so a mode named after an upper bound produced a lower one. A schedule that ever rounds a credit, a refund or a negative correction would then move money the wrong way, and the name is precisely what a reviewer would have trusted.

`half_up` keeps the away-from-zero reading of the half, because that is what commercial half-up rounding means and what SQL `round()` does. The two are separate decisions and only the directional pair changed.

### `ErrNotMinorAligned`

ErrNotMinorAligned means an amount carries fractions of a minor unit, so converting it to the provider's integer would change the money.

### `ErrScaleUnsupported`

ErrScaleUnsupported means the requested minor-unit scale is outside the range this bridge can represent exactly.

### `RoundingMode`

RoundingMode names how a fractional minor unit is resolved. The mode is DATA (a `fee_schedules` column, plan D4), never a compiled-in default: D4 makes rounding a finance-ratified line item, and a mode baked into Go could not be ratified without a release.

### `RoundHalfUp`

RoundHalfUp is conventional commercial rounding: a remainder of exactly half a minor unit goes AWAY FROM ZERO. The launch schedule's value, and the rule Postgres's own `round(numeric)` applies — which is what keeps a finance spreadsheet's recomputation agreeing with the ledger.

### `RoundCeil`

RoundCeil rounds toward +INFINITY, exactly like SQL `ceil()` and [math.Ceil]: 0.001 → 0.01 and -1.1 → -1.

### `RoundFloor`

RoundFloor rounds toward -INFINITY, exactly like SQL `floor()`: 0.009 → 0 and -1.1 → -2.

### `RoundingMode.Valid`

Valid reports whether the mode is one this bridge implements. A schedule row carrying an unknown mode must fail closed rather than fall back to a default, because the fallback would silently price every purchase differently from what finance ratified.

### `maxMinorScale`

maxMinorScale bounds the supported minor-unit scale. [Scale] is 12, so a scale beyond it could not be represented in an Amount at all; 6 is well past every ISO-4217 currency (the largest real exponent is 3) and leaves six decimal digits of headroom below an Amount unit.

### `unitsPerMinor`

unitsPerMinor returns how many Amount units make one minor unit at `scale`.

### `FromMinor`

FromMinor converts an integer minor-unit amount to an exact Amount.

This is the direction every provider READ takes: a Stripe `amount_total` is an int64 of cents, and turning it into ledger money must not lose anything.

- `if minor > math.MaxInt64/per || minor < math.MinInt64/per {`: Checked rather than assumed: at scale 2 the multiplier is 1e10, so a minor amount above ~9.2e8 cents ($9.2M) overflows. That is above the $25k purchase cap, but the check is what makes the bound a refusal instead of a wrapped total.

### `ToMinorExact`

ToMinorExact converts an Amount to integer minor units, or refuses.

It refuses on anything that would need rounding, which is the point: this is the direction a provider WRITE takes, and a write is the moment a customer is charged. An amount that is not minor-aligned at this boundary is a bug upstream — the purchase endpoint requires a cent-aligned principal (plan D4) precisely so that this conversion can be exact.

### `IsMinorAligned`

IsMinorAligned reports whether the amount can be expressed exactly in the currency's minor units. Used by the request validator so a misaligned amount is a 422 naming the rule rather than a refusal deep in the Stripe bridge.

### `RoundToMinor`

RoundToMinor resolves a fractional Amount to integer minor units under an explicit mode. It is the ONE rounding point the design asks for.

Its only caller is the fee computation: `rate · C` is fractional in cents for most C (5.5% of $14.55 is 80.025 cents), so a mode has to be chosen and it has to be visible. Nothing else in the service rounds money.

- `return q, nil`: Already aligned. Every mode agrees, including on a negative amount — which is why the sign handling below only has to reason about a real remainder.
- `negative := r < 0`: Go's integer division truncates TOWARD ZERO, so `q` is the magnitude-floor of `a` and `r` carries the sign of `a`. Concretely, for a = -1.1 at scale 0: q = -1 and r = -0.1. So `q` is the value nearer +infinity for a negative amount and nearer -infinity for a positive one, and each named direction is either "keep q" or "step q by one".
- `mag := r`: magnitude of the remainder, for the half comparison. |r| \< per \<= 1e12, so the negation cannot overflow.
- `return q, nil`: truncation already rounded up
- `return q, nil`: truncation already rounded down
- `if mag < per-mag {`: `2*mag >= per` written without the multiplication, so a large remainder cannot overflow the comparison. mag \< per and per \<= 1e12, so 2\*mag would in fact fit — but writing it this way means the check stays correct if maxMinorScale ever changes.
- `return q, nil`: nearer to zero: truncation is the nearest value
- `if negative {`: A half or more, resolved AWAY FROM ZERO.
- `return 0, errors.New("money: unknown rounding mode " + string(mode))`: Unreachable: mode.Valid() was checked above.
