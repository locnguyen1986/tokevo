# tokevo-web/src/components/billing: tests

## billing-account-presenters.test.ts

### `billingCopy`

- `expect(isPersonalOrganization({})).toBe(false);`: A gateway that predates personal accounts never sends `is_personal`, and every existing organization must keep the copy it had.

### `cards`

- `expect(cardRow(card({ exp_month: 9, exp_year: 2026 }), new Date("2026-09-15")).expired).toBe(false);`: Valid THROUGH the expiry month.

### `auto top-up`

- `expect(validateAutoTopup("0", "50", bounds).threshold).toMatch(/above zero/);`: Zero can never fire — the available balance is never below zero.
- `expect(estimateGross("50", bounds)).toEqual({ fee: "2.75", gross: "52.75" });`: 5\.5% of $50 is $2.75, above the $0.80 minimum → $52.75.
- `expect(estimateGross("10", bounds)).toEqual({ fee: "0.80", gross: "10.80" });`: 5\.5% of $10 is $0.55, below the minimum → the minimum applies.
- `expect(estimateGross("1", bounds)).toBeNull();`: An amount the service would refuse gets no quote, nor does a schedule whose rate was zeroed as unusable.
- `expect(explainAutoTopupRefusal(err, false)?.action).toBeUndefined();`: The same 422 while DISABLING is not about cards.

### `editableAmount`

- `expect(editableAmount("0.000000000000")).toBe("");`: The bug this exists for: seeding a form field with the ledger string put "$ 0.000000000000" in the box, and typing "5" made "0.000000000005".
- `expect(editableAmount("0.123456789000")).toBe("0.123456789");`: Showing a rounded figure would put an amount in the box that the customer never chose; the validator complaining about a true value is honest.

### `estimateGross against ledger-shaped bounds`

- `const bounds: PurchaseBounds = {`: Every amount on the wire is numeric(24,12), so the fee schedule's own minimum arrives as "0.800000000000" against a scale of 2. Quoting used to return null for that — for EVERY input — and the fee-and-gross sentence silently never rendered.
- `expect(estimateGross("25", bounds)).toEqual({ fee: "1.38", gross: "26.38" });`: 5\.5% of 25.00 = 1.375 -> half-up at the minor unit -> 1.38
- `expect(estimateGross("5", bounds)).toEqual({ fee: "0.80", gross: "5.80" });`: 5\.5% of 5.00 = 0.275, under the 0.80 floor.
- `expect(estimateGross("20.005", bounds)).toBeNull();`: A non-zero digit past the scale is real precision; rounding it would put an amount the customer never chose in front of them.

### `autoTopupUpdate`

- `for (const draft of [`: The off switch must work with an unquotable schedule, a half-typed draft or stored figures a since-changed schedule would refuse; the service keeps the stored rule when none are sent.
- `expect(autoTopupUpdate("save_amounts", { threshold: " 5", amount: "20 " }, false)).toEqual({`: THE BUG THIS PINS: with the rule OFF, "Save amounts" used to route through the disable body and send empty figures — a 200, the unchanged rule back, the draft cleared, and nothing saved. Typed figures must reach the service whether or not the rule is armed.

### `explainCardAction`

- `const asRemoval = explainCardAction(err, "remove", true);`: The same error, arriving from a removal, still gets the removal copy.

## billing-presenters.test.ts

The truth-y states of the billing screen. These are the assertions a component test would make about rendered text, made against the functions that decide it — which is the house idiom (nav-visibility.test.ts, organization-switcher-utils.test.ts) and, here, the more useful place for them: what matters is WHICH answer a wallet state produces, not that React put it in a div.

The checkout return leg

The purchase bounds, as the SERVICE publishes them

E5's park indicator

The billing service now says when it has STOPPED RETRYING a purchase and handed it to a human. Before it did, and before this build read it, a parked deposit was byte-identical on screen to one that was thirty seconds old — and this page told that customer their balance would update by itself.

### `credits`

- `currency: "USD",`: The unit comes off the RESPONSE now (D2). It is in the fixture rather than in a build-time default because that is where it lives on the wire: a test whose figures were labelled by a constant would keep passing after the field went missing.

### `purchase`

purchase is the ACTIVE fee schedule as `GET /v1/billing/credits` sends it.

- `fee_rate_numerator: 55000,`: 5\.5% held as the exact rational the service publishes.

### `bounds`

bounds is what the form validates against, i.e. the parsed schedule.

### `formatAmount`

- `expect(formatAmount("12.500000000001", "USD")).toBe("$12.500000000001");`: 12\.500000000001 is not representable as a double at this magnitude; the digits must survive because the backend preserved them on purpose.
- `expect(formatAmount("10.004", "USD")).toBe("$10.004");`: Rounding to two digits showed a balance of 10.004 as "$10.00" and 10.006 as "$10.01": two false spendable figures, and the second claims money the customer does not have.
- `expect(formatAmount("140.000000000000", "USD")).toBe("$140.00");`: A trailing zero carries no information; a significant digit does.
- `expect(formatAmount("12.5", undefined)).toBe("12.50");`: The unit used to default to a build-time constant, so a call site that had not thought about it asserted one anyway — which is how a euro deployment rendered dollars. A "$" this app cannot justify is a false statement about money; bare digits are not.
- `expect(formatAmount(null, "USD")).toBe("—");`: "$0.00" for a figure we could not read is a claim; a dash is not.

### `walletState`

- `const state = walletState(`: A frozen wallet refuses inference whatever its balance is. Telling a customer with $90 of credit that everything is fine while every request 403s is the worst available answer.
- `const state = walletState(`: Debt blocks free models too, and a deposit repays it before any of it becomes spendable.
- `for (const activation_state of ["DISABLED", "SHADOW", "shadow"]) {`: An unenrolled org is served normally, so a "no credit" banner would be false as well as alarming.
- `for (const activation_state of ["SOMETHING_NEW", "", undefined]) {`: Defaulting an unknown state to "enforced" told a zero-balance org that paid requests would answer 402 and pushed them to buy credit — an enforcement claim the backend never made.
- `const state = walletState(credits({ activation_state: "SOMETHING_NEW" }));`: "Adding credit is safe either way" is a guarantee about a state this build has, by its own admission, never seen. The control stays reachable — refusing to sell on the strength of an unknown is its own wrong answer — but the reassurance goes.
- `const state = walletState(credits(), true);`: Keeping the last figures on a failed refresh is right — a stale balance beats none — but "Billing is active" and "No credit available" are statements about now, and a read that failed does not support either.
- `for (const available of ["garbage", "", null, undefined, "1e5"]) {`: `isZeroOrBelow("garbage")` was true, so a field the backend sent as null — or in a shape this build could not parse — produced "No credit available" and an HTTP 402 warning. That is a claim about money made from the absence of one.
- `for (const outstanding_debt of ["garbage", null, undefined]) {`: Only `available` used the tri-valued check, so a malformed or absent `outstanding_debt` fell through to "Billing is active" — or to "free models continue to work", which debt is precisely what stops.

### `explainRefusal`

- `expect(out?.detail).toContain("Add funds and retry");`: VERBATIM. C1 writes distinct, deliberately worded text per code, and paraphrasing it here would mean two places disagreeing about what a customer is told.
- `expect(out?.action).toBe("top_up");`: THE REMEDY IS AN IN-APP ACTION, not the pointer's URL. The envelope names `/v1/billing/deposits`, which is POST-only — rendering it as an anchor sent the browser on a GET to an endpoint that does not answer one, on this app's own origin, labelled "Add credit".
- `const out = explainRefusal({`: A "buy more credits" link on a billing outage is the accuracy failure the differentiated codes exist to prevent.
- `const out = explainRefusal({ status: 402, message: "something new", billing: undefined });`: Telling a funded customer to pay because a code this build never learned came back would be the worst kind of wrong.

### `depositRow`

- `const row = depositRow(`: "You bought $100 and hold $40" is not an explanation; "$60 repaid debt" is.
- `const row = depositRow(`: A chargeback is not a refund: the customer did not ask for it, and it may have left the wallet in debt.
- `expect(depositRow(deposit({ status: "refunded" })).tone).toBe("warning");`: A refunded purchase still carries `credited_at`, and reading that showed it green. A bare `{"status":"failed"}` carries no failure_code, and reading that showed it as a mere warning. The backend already decided what this purchase is; the aggregates explain it, they do not classify it.
- `const base = deposit();`: `credited_principal` used the quote's currency while every reduction used build configuration, so a purchase quoted in another currency rendered "€100.00 credited · $10.00 refunded" — two units in one sentence about one purchase.
- `const fresh = depositRow(deposit({ status: "credited" }));`: A purchase that has since been refunded or charged back would otherwise keep the badge it was last seen with — indistinguishable from one just confirmed.

### `checkoutLanding`

- `const out = checkoutLanding(new URLSearchParams("deposit=dep_1&status=credited"));`: The query string is attacker-editable and bookmarkable. An earlier version rendered "Credit added" straight from `status=credited`, so a customer could be shown a credit that never happened.

### `landingMessage`

- `const out = landingMessage(`: `debt_repaid_amount` names the part that went to an outstanding balance instead. Reporting the whole principal as "added to your balance" overstated what the customer can now spend, by exactly what they owed.
- `const bare = landingMessage(`: A bare `{"status": "failed"}` carries no failure_code and no manually_closed_at. The earlier version read only those, so it announced "Payment received, credit pending" — telling a customer their money had arrived when the provider had declined it.
- `for (const status of ["partially_refunded", "refunded"] as const) {`: MONEY THAT ARRIVED AND WAS THEN TAKEN BACK IS NOT A CREDIT. A return URL is bookmarkable, so this banner is read long after the payment; a green "Credit added" over a refunded or charged-back purchase tells a customer they hold money that has since been removed.
- `const out = landingMessage({ kind: "cancelled" }, undefined);`: The customer clicked back. The session is still open and still payable, and this page cannot see whether they went back and finished it.

### `purchaseBounds`

- `expect(purchaseBounds(credits())).toBeNull();`: The service omits `purchase` when no active schedule covers its currency: this deployment cannot sell credit right now, which is a different thing from a balance being unreadable. There is deliberately no fallback — the fallback IS the bug, because a form validating against numbers it invented admits purchases the service refuses.
- `expect(`: Bounds that cannot be compared, or a maximum below the minimum, would produce a rule nobody can satisfy. "Between $500 and $5" is worse than "the price list could not be read".
- `for (const scale of [-1, 13, 2.5, Number.NaN]) {`: The scale decides which amounts are WELL FORMED, so an unusable one is not something to default past.
- `expect(`: A JSON number is an IEEE-754 double, so the digits may have been lost before this code ever ran — and `String(...)` would reconstruct plausible-looking ones from the survivor. The wire contract is a decimal string precisely so this cannot happen; a response that broke it does not get a second chance at looking like it kept it.
- `expect(`: Even a number a double CAN hold exactly is refused — the rule is the type, not the value, because the values that matter are precisely the ones that cannot be written in a test literal.
- `const parsed = purchaseBounds(`: What may be bought and what it costs are two separate statements. Losing the second is no reason to stop making the first — the schedule still says what the service will accept.

### `feeNote`

- `expect(feeNote(bounds())).toBe(`: 5\.5% is 55000/1000000. Round-tripping it through a decimal on the way in would put back the lossiness the rational exists to avoid, at the last step, in the UI, where nobody would look for it.
- `const third = bounds({`: "≈33.33%" is a number the service will never charge, and a customer reconciling a receipt against it finds a discrepancy this app invented.

### `validateAmount`

- `for (const anything of ["25", "5", "0", "", "abc"]) {`: A form that validates against numbers this build carries sends a customer to a payment page to be refused there — or refuses a purchase the service would have taken. Every amount is refused, including well-formed ones: there is no valid amount when nothing has said what valid means.
- `const euros = bounds({`: The shipped defaults used to be 5 / 25,000. A deployment whose schedule says otherwise must get its own answer, or a fee-schedule change becomes a web release with a window of wrong validation in the middle.
- `const message = validateAmount("abc", bounds({ currency: "EUR" }));`: The POST carries the schedule's currency, so "dollars and cents" described a euro charge as dollars — in the one message a customer reads before typing an amount.
- `for (const bad of ["", " ", "abc", "25.555", "1e3", "-5", "$25", "25,00"]) {`: The amount stays a STRING all the way to the wire; a shape the backend would reject is caught here so the customer sees the rule before they are sent to a payment page.
- `const zeroDecimal = bounds({ minor_unit_scale: 0, min_amount: "500" });`: A hard-coded two accepted `1000.50` on a zero-decimal currency — for the service to refuse after the customer had committed — and refused a perfectly good `1.005` on a three-decimal one.
- `const b = bounds();`: `Number("25.55")` is not 25.55 — it is the nearest double, and every comparison against it inherits that error. The file's stated invariant ("the amount stays a decimal string all the way to the wire") has to hold in the validator too, or it is not an invariant.

  These are the values where a double and the decimal disagree, and the ones a long-integer comparison gets wrong if it forgets to align widths.
- `expect(validateAmount("9", b)).toBeNull();`: Digit-count ordering, not lexicographic: "9" \< "10" numerically and the other way round as strings.
- `expect(validateAmount("5.1", b)).toBeNull();`: Fraction widths are aligned before comparing: 5.1 > 5.09, and a naive lexicographic compare of "1" against "09" says otherwise.

### `a parked purchase`

- `expect(row.reductionNote).not.toContain("for ");`: No invented duration when the service gave no timestamp.
- `const older = depositRow(`: A service that predates the field must read as "not parked", never as undefined reaching a template.
- `expect(message?.detail).not.toContain("in a moment");`: The two sentences that are FALSE for a parked deposit.
- `const credited = landingMessage(`: Parked and later credited: the credit is the more important fact, and announcing "needs attention" over money that arrived is its own lie.

### `waitingLabel`

- `expect(waitingLabel("2026-08-29T14:00:00Z", NOW)).toBeNull();`: Clock skew between this browser and the service. "-4 hours" is worse than saying nothing.

### `a parked purchase that has since been resolved`

- `it("stops asking for attention once support has closed it", () => {`: The park stamp is never cleared by a manual close — only the credit path clears it — so deriving the row's badge from the flag alone appended "support has been notified" to an already-resolved purchase forever, beside the "closed by support" note in the same row. The gate was written twice (once in landingMessage, once, empty, in depositRow); it is one set now.
