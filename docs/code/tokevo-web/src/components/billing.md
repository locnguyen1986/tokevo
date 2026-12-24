# tokevo-web/src/components/billing

## auto-topup-card.tsx

### `AutoTopupCard`

- `const defaultCard =`: An unsuccessful card read is not evidence of a usable default card.

### `act`

- `if (`: Turning off must work even when current amounts/card/pricing are invalid.
- `}`: The scoped store retains the error for recovery.

## balance-card.tsx

### `BalanceCardProps.stale`

A failed refresh must never present a cached balance as current.

## billing-account-presenters.ts

The truth-y states of the self-serve half of the billing screen — saved cards, auto top-up, receipts and the personal-account copy — as pure functions, in the same idiom as billing-presenters.ts: decided here, tested without a DOM, and never derived inline from a truthy check.

Whose money is it

### `BillingCopy`

BillingCopy is the handful of nouns that change when the active organization is a PERSONAL account. A self-serve user has no colleagues and no "organization" they would recognise by that name; telling them credit is "shared by everyone in the organization" describes a thing that does not exist. The org-shaped copy is the default because a gateway that predates `is_personal` never sends it.

### `BillingCopy.owner`

"your account" | "your organization"

### `BillingCopy.ownerPossessive`

"Your account's" | "Your organization's"

### `BillingCopy.thisOwner`

"this account" | "this organization"

### `isPersonalOrganization`

isPersonalOrganization reads the flag off the active organization. It is `=== true` on purpose: absent (an older gateway) and false both mean the org-shaped copy.

### `CardRow.providerId`

The card's handle at its provider (Stripe `pm_…`, Airwallex consent `cst_…`).

### `CardRow.expiry`

"Expires 12/2030", or a warning when the card has expired.

### `cardBrandName`

cardBrandName spells a provider's brand code the way a customer reads it. Stripe's codes are lowercase (`visa`, `amex`); Airwallex's arrive upper- or mixed-case and sometimes spelled out (`VISA`, `MASTERCARD`, `American Express`, `Diners Club`, `UnionPay`), so the lookup is case-insensitive and knows the spelled-out forms too. An unknown code is shown as-is.

### `paymentProviderName`

paymentProviderName spells a provider for a customer. Shown beside a saved card so that, in a deployment with two providers, two "Visa ending 4242" rows can be told apart — and a support request naming "my Airwallex card" is actionable from the screen.

### `cardLabel`

cardLabel is "Visa ending 4242" — or just the brand when last4 is missing.

### `cardRow`

cardRow flattens one saved card. `now` is a parameter so the expiry check is testable; an expired card is still LISTED — it is the customer's to remove — but is labelled, because an auto top-up that will charge it is going to fail.

- `const expired = hasExpiry && new Date(year, month, 1).getTime() <= now.getTime();`: A card is valid THROUGH its expiry month, so it expires at the start of the following month.

### `explainCardDefault`

explainCardRemoval turns the DELETE refusal into words.

The 409 is the one case with a specific meaning — auto top-up is on and this is the last card — and the remedy is a choice, not a retry: turn auto top-up off, or add another card first. Anything else is reported as itself.

- `export function explainCardDefault(error: unknown): { title: string; detail: string } | null {`: explainCardDefault explains a failed "make this the default" click. It is a separate function from explainCardRemoval on purpose: both actions used to write the same error slot and the screen ran everything through the removal copy, so a customer whose default-change failed was told the card "could not be removed" — false, and confusing about what they had just tried to do.

### `explainCardAction`

explainCardAction routes a card action's error to the explanation for the action that failed. `kind` comes from the store, which records which verb it was running when the error arrived.

### `AUTO_TOPUP_AMOUNT_NOT_PURCHASABLE`

AUTO_TOPUP_AMOUNT_NOT_PURCHASABLE is the `disabled_reason` the billing job writes when it switched a rule off because the stored amount is one the fee schedule now refuses (billing's AutoTopupDisabledAmountNotPurchasable). Every other reason is a provider decline code.

### `autoTopupState`

autoTopupState is what the rule is doing right now.

THE SERVICE'S OWN DISABLING OUTRANKS THE FLAG. A rule the service switched off after repeated failures reports `enabled: false` AND a `disabled_reason`, and rendering that as a plain "off" hides the one fact the customer needs — that it WAS on and stopped working. "No card" is the other state worth naming: the switch is going to be refused, so the screen says why before the click.

- `if (reason === AUTO_TOPUP_AMOUNT_NOT_PURCHASABLE) {`: TWO KINDS OF REASON, TWO REMEDIES. A decline code is the provider's word about the card. `amount_not_purchasable` is ours: the fee schedule was tightened after the rule was set and the stored amount can no longer be sold, so telling this customer to fix their card sends them to the wrong place — the amount is what has to change.

### `validateAutoTopup`

validateAutoTopup checks both amounts against the schedule, ON THE STRING.

The purchase amount follows the same rule as a manual purchase — it IS one. The threshold has no schedule to be checked against beyond being a plain POSITIVE decimal at the currency's scale — zero is refused because the rule fires on "available balance below threshold" and a balance is never below zero; a threshold above the top-up amount is still allowed (top up $50 whenever below $100 is a legitimate rule), so nothing compares the two.

- `thresholdError = "Enter a threshold above zero: the top-up is bought when the balance falls below it.";`: A rule at zero can never fire: the top-up is bought when the AVAILABLE balance falls below the threshold, and a balance is never below zero. The service refuses it too (400); saying so here spares the round trip.

### `editableAmount`

editableAmount renders a ledger amount for a TEXT INPUT.

Money crosses the wire as `numeric(24,12)` — "25.000000000000", "0.000000000000" — which is right for arithmetic and wrong for a form field. Seeding an input with it put "$ 0.000000000000" in front of the customer, and typing "5" into that produced "0.000000000005": an amount the validator then refused for having more than two decimals, with a disabled Save button and no explanation the customer could act on.

An unset policy (zero, empty, absent) renders EMPTY rather than "0", so the placeholder shows and the field reads as "nothing configured" instead of "you chose zero". Otherwise the trailing zeros go and the significant digits stay — trimming is lossless, so a value carrying real precision beyond the currency's scale is shown as it is rather than silently rounded into something the customer never entered.

### `estimateGross`

estimateGross reproduces the service's quote for a PRINCIPAL:

```text
fee   = max(round(principal × num/den, mode), min_fee)
gross = principal + fee            (tax, if collected, is added at charge)
```

IN MINOR UNITS, WITH BigInt, and only for a well-formed amount at the schedule's scale — so nothing here goes through a double. It answers null rather than an approximation when the schedule's rate is unusable (the bounds zero it) or the amount is not one the service would take; the caller then says "the fee is added" without naming a figure it cannot vouch for. Used to tell the customer what an auto top-up will actually charge, which is not the amount they typed.

- `if (remainder !== 0n && remainder * 2n >= den) fee += 1n;`: half_up, and the service's default: up when the remainder is at least half the denominator.

### `toMinor`

toMinor converts a decimal amount to minor units, exactly or not at all.

TRAILING ZEROS ARE NOT PRECISION. Every amount on this wire is a `numeric(24,12)` string, so the fee schedule's own minimum arrives as "0.800000000000" — twelve fractional digits against a currency whose scale is two. Refusing on digit COUNT would reject that, and the customer would choose a top-up amount with no statement of what the card will be charged.

What must still be refused is a value that genuinely does not fit — a NON-ZERO digit past the scale, like "1.005" at scale 2 — because the only ways to proceed there are to round money silently or to invent a unit, and both are worse than declining to quote.

### `explainAutoTopupRefusal`

explainAutoTopupRefusal names the one refusal the PUT can give that a customer can act on: a 422 while ENABLING means "no default card" — the service's rule — and the remedy is a link to the cards section, not a retry. Anything else is the backend's own words under a title that says what was being attempted.

### `receiptLink`

receiptLink picks the receipt a purchase row links to: the Tokevo one when the service issued it (it always does for a settled purchase, MP-14), the provider's otherwise, and none when neither exists or the URL is not one this app will open. It opens in a new tab with `rel="noopener noreferrer"`, so the check here is about not rendering a `javascript:` or `data:` link — and an `http:` receipt is still refused off loopback, because a receipt names the card and the amount.

### `safeReceiptUrl`

- `parsed = raw.startsWith("/") ? new URL(raw, apiOrigin()) : new URL(raw);`: OUR OWN receipt arrives as an API PATH ("/v1/billing/deposits/…/receipt"), not an absolute URL, because the service does not know the origin a browser reached it on. Parsed bare, that throws and the link silently disappeared — the purchase row simply had no receipt, which reads as "no receipt exists" rather than "the client dropped it". A leading-slash path is resolved against the API base; anything else is still parsed as absolute and still has to clear the scheme check below.

### `AutoTopupAction`

AutoTopupAction is what the customer just did on the card. The switch does two of them; the "Save amounts" button does the third. They are three different requests, and collapsing them into a boolean is how "Save amounts" came to discard the figures it was saving (below).

### `autoTopupUpdate`

autoTopupUpdate is the body of the PUT for one action.

TURNING SOMETHING OFF MUST NOT BE BLOCKED BY VALIDATION OF THE THING BEING TURNED OFF — the service's own rule (autotopup.go), which this form once broke one layer up: `save()` ran validateAutoTopup for both directions, so with the fee schedule unquotable, the stored figures outside a since-changed schedule, or a half-typed draft in the fields, clicking the visible, enabled "On" switch did nothing at all. A DISABLE therefore sends NO figures: the service keeps the stored ones, and nothing about the draft or the quote can stand between the customer and the off switch.

THAT SHORT-CIRCUIT IS FOR THE SWITCH ONLY. The first cut keyed it on the rule's current state, so "Save amounts" while the rule was OFF — the ordinary first-time setup — went down the disable path, sent empty figures, got a 200 back with the unchanged rule, and cleared the draft: the customer typed 5 and 20, saw no error, and had saved nothing. Saving amounts sends the trimmed draft WITH the rule's current on/off state, and the caller validates it, because figures being saved are figures being asserted whether or not the rule is armed. An ENABLE sends the trimmed draft too, validated.

## billing-actions.tsx

### `BillingActions`

Remounted on account/identity generation changes; provider work stays in the stores.

### `paymentsOff`

The deployment has no payment provider, so nothing can be bought.

### `openAnchor`

- `history.replaceState(`: Consume the entry action so switching accounts cannot reopen its form.

### `onAnchor`

Repeated clicks on the same anchor do not fire hashchange.

### `manageCards`

- `}`: Inline return still works.

## billing-banner.tsx

### `toneStyles`

One banner, three tones. The tone is DECIDED BY THE PRESENTER and passed in, so the component cannot form its own opinion about how alarming a wallet state is — which is how a "no credit" warning and a "frozen" block end up looking the same.

## billing-dialog.tsx

### `BillingDialog`

Dialog on desktop, edge-to-edge sheet on small screens.

## billing-presenters.ts

The truth-y states of the billing screen, as pure functions.

Everything a customer is told about their money is decided here rather than inside JSX, for two reasons. It is testable without a DOM — which is the house idiom (see nav-visibility.ts, organization-switcher-utils.ts) — and, more importantly, "you have no credit", "your wallet is frozen" and "billing was unreachable" are three different answers with three different remedies, and the way a UI gets that wrong is by deriving them inline from a truthy check on one field.

The unit money is denominated in

IT COMES OFF THE RESPONSE, NEVER OFF THIS BUILD.

The currency and the purchase bounds are on `GET /v1/billing/credits`. A build-time copy would show the right digits under the wrong symbol on a deployment selling in another currency — a false statement about money — and would keep validating amounts against a fee schedule that has changed.

The refusal a caller was handed

The checkout return leg

### `formatAmount`

formatAmount renders a decimal STRING exactly, without ever going through a float and WITHOUT ROUNDING.

`Number("12.500000000001")` is a double, and a double cannot hold twelve fraction digits at that magnitude. The backend renders money as a string for exactly that reason, and parsing it here would throw the precision away — silently, and only on the values large enough to matter.

IT DOES NOT ROUND EITHER, and that is the second half. An earlier version rounded to two digits and only revealed more when the whole value would otherwise show as `$0.00`. So a balance of `10.004` displayed as `$10.00` and `10.006` as `$10.01` — two false spendable figures, and the second one claims money the customer does not have. A ledger figure is shown as it is: trailing zeros are dropped, at least `minFractionDigits` are kept, and every remaining digit the backend sent survives.

`currency` HAS NO DEFAULT, deliberately. It used to default to a build-time constant, which meant every call site that had not thought about the unit silently asserted one. Now the parameter is required and nullable: a caller that knows the unit passes it, and a caller that does not gets the digits with no symbol — an amount whose unit this app cannot name is better shown unlabelled than labelled wrongly, for the same reason `currencySymbol` names an unrecognised ISO code instead of inventing a glyph for it.

The only transformation is presentational: thousands grouping and the currency symbol.

- `let fracPart = parsed.fracPart.replace(/0+$/, "");`: Trailing zeros carry no information — `140.000000000000` is $140.00 — but every significant digit does.

### `isPositiveAmount`

isPositiveAmount reports whether a decimal string is strictly above zero.

### `AmountState`

amountState is the THREE answers a money field can give: a figure above zero, a figure at or below it, or NO FIGURE AT ALL.

The two-valued version collapsed the third into the second, so a balance the backend sent as null, or as something this build could not parse, was reported to the customer as "No credit available" complete with an HTTP 402 warning. That is a statement about their money made from the absence of one.

### `isZeroOrBelow`

isZeroOrBelow reports whether a decimal string is at or below zero.

AN UNREADABLE FIGURE IS NOT ZERO — callers that need to tell those apart use `amountState`. This keeps the conservative answer for the places where the distinction genuinely does not matter (a reduction note that is simply not shown).

### `currencySymbol`

currencySymbol names the unit. EXPORTED because the purchase form needs the same answer for its input adornment: a hard-coded "$" beside a field whose value is submitted in the service's currency described a euro charge as dollars.

A MISSING unit produces nothing at all — no symbol, no placeholder. The caller renders bare digits, which is honest, where "$" would not be.

- `` return `${(currency ?? "").toUpperCase()} `; ``: An unknown unit is NAMED rather than given a plausible symbol. A wrong symbol is a wrong claim about what the customer holds.

### `WalletState.kind`

A stable id, so a test names the state rather than matching prose.

### `WalletState.canDeposit`

Whether the purchase flow is offered.

### `walletState`

walletState is the admission truth table as the customer sees it.

THE ORDER OF THE BRANCHES IS THE RULE, and each one rules out a plausible misreading:

1. FROZEN outranks everything, including debt. A frozen wallet refuses inference whatever its balance is, and telling a customer with $500 of credit that everything is fine while every request 403s is the worst of the available answers. Deposits stay allowed and the balance stays visible.
2. DEBT outranks an empty balance, because the remedy differs in kind: debt blocks FREE models too, and a deposit repays the debt before it becomes spendable credit.
3. EMPTY is only then, and only for an ENFORCED org.
4. UNENROLLED is not a problem to report. An org billing has not been switched on for is served normally, so a "no credit" banner would be alarming and false.

- `stale = false,`: True when the LAST READ FAILED and these figures are simply the last ones that arrived. Every branch below is a statement in the present tense — "billing is active", "no credit available" — and a figure nobody could re-read does not support one.
- `if (amountState(credits.outstanding_debt) === "unreadable") {`: A DEBT FIGURE NOBODY COULD READ IS NOT ZERO DEBT. Only `available` used the tri-valued check, so a malformed or absent `outstanding_debt` fell through to "Billing is active" — or to "free models continue to work", which debt is precisely what stops.
- `if (activation === "unknown") {`: A STATE THIS BUILD HAS NOT LEARNED IS NOT "ENFORCED". Treating it as enforced told a zero-balance org that paid requests would answer 402 and pushed them to buy credit — an enforcement claim the backend never made.
- `canDeposit: true,`: The purchase control stays REACHABLE, because refusing to sell to an organization on the strength of a state we do not understand is its own wrong answer. What is removed is the reassurance: an earlier version said "adding credit is safe either way", which is a guarantee about a state this build has, by its own admission, never seen.
- `if (amountState(credits.available) === "unreadable") {`: A BALANCE NOBODY COULD READ IS NOT AN EMPTY ONE. Collapsing the two told a customer their paid requests would 402 on the strength of a field the backend sent as null, or in a shape this build could not parse.

### `Activation`

activationOf reads the wallet's activation state, with THREE answers.

The vocabulary is DISABLED · SHADOW · ENFORCED. Anything else is "unknown", never "enforced": telling an org that its requests will answer 402 is a claim about money, and it must rest on what the backend said.

### `reservedNote`

reservedNote explains the gap between the ledger balance and what is spendable, and says nothing when there is no gap.

The three figures are DIFFERENT MEANINGS and the card shows all three: a customer who sees `available` alone cannot tell a hold from a spend, and one who sees `ledger_balance` alone thinks they can spend money that is reserved.

### `RefusalAction`

The remedy a refusal points at, as an IN-APP ACTION rather than a URL.

The envelope's pointers are API paths — `/v1/billing/deposits` is POST-only, and `/v1/billing/credits` is a JSON read. Rendering either as an anchor sent the customer's browser on a GET to an endpoint that does not answer one, on the SPA's own origin, and called it "Add credit". The pointer's VALUE here is that the backend said which remedy applies; which control that maps to is this app's business.

### `RefusalExplanation.code`

The stable code, so a test names the case rather than matching prose.

### `RefusalExplanation.detail`

The backend's own message, verbatim.

### `RefusalExplanation.action`

The remedy the envelope pointed at, mapped to a control on this screen.

### `explainRefusal`

explainRefusal turns a billing refusal into something a customer can act on.

IT SURFACES THE BACKEND'S MESSAGE VERBATIM. C1 writes distinct, deliberately worded text per code — including the one 422 case where the detail is the only thing that makes the answer actionable — and paraphrasing it here would mean two places disagreeing about what a customer is told. The title is ours; the explanation is theirs.

THE TOP-UP POINTER COMES FROM THE ENVELOPE, never from a constant here. Core attaches it only to the code a customer can fix by adding funds, and inventing one for a 503 would put a "buy more credits" link on a billing outage — the exact accuracy failure the differentiated codes exist to prevent.

- `if (e.billing?.top_up_url) {`: The POINTER'S PRESENCE is the signal; its value is an API path, not a page.

### `titleForRefusal`

- `if (status === 402) return "Payment required";`: Status-derived, and deliberately NOT "insufficient credit": a refusal whose code this build has not learned says nothing about the balance, and guessing that it does is how a funded customer gets told to pay.

### `DepositRow.stale`

True when the last attempt to re-read this purchase failed.

### `DepositRow.needsAttention`

True when the billing service parked this purchase — it stopped trying and handed it to a human. Rendered as its own badge rather than folded into `status`, because the backend's status vocabulary is closed and a customer still needs to know which of two identical-looking "pending" rows is the one nobody is working on automatically.

### `DepositRow.creditedLabel`

What this purchase is worth to the customer right now.

### `DepositRow.reductionNote`

A one-line explanation of anything that reduced it, or null.

### `depositRow`

depositRow flattens one purchase into a support-grade row.

THE FOUR AGGREGATES ARE NOT ADDED TOGETHER. `credited_principal`, `refunded_total`, `reversed_total` and `debt_repaid_amount` are four orthogonal facts — what we credited, what the customer asked back, what the bank took, and what went to debt instead of credit — and collapsing them into one "net" figure loses the reason a balance moved, which is the only thing this row exists to explain.

- `stale = false,`: True when the last attempt to re-read THIS purchase failed.
- `now: Date = new Date(),`: INJECTED, so "how long has this been parked" is a pure function of its inputs. A presenter that reads the clock itself cannot be tested for the boundary it is most likely to get wrong.
- `const currency = deposit.quote?.currency;`: ONE UNIT FOR THE WHOLE ROW, AND IT IS THE PURCHASE'S OWN. `credited_principal` used the quote's currency while every reduction used build configuration, so a purchase quoted in another currency rendered "€100.00 credited · $10.00 refunded" — two units in one sentence about one purchase.

  The quote is the right source even now that credits publishes a currency: the quote is what this purchase was actually priced in, and a deployment whose configured currency changed must not relabel the purchases made before it. A row with no quote renders unlabelled digits rather than borrowing a unit from elsewhere on the screen.
- `const needsAttention =`: A PARKED PURCHASE SAYS SO, AND SAYS HOW LONG. The service stopped retrying this one; without the note it is one more "pending" row, and the customer's only remaining move — contacting support — is the one the row hides.

  BUT ONLY WHILE IT IS STILL UNFINISHED, which is the same gate `landingMessage` applies to its stalled banner. A purchase that reached an outcome — credited, refunded, reversed, closed by support — has been dealt with, and the outcome is the more important fact; "support has been notified" appended to a resolved row is a second, contradictory status. The service now withholds the flag once a deposit is manually closed, and this gate covers the rest of the terminal vocabulary, and an older service that does not.
- `tone: stale ? demote(depositTone(deposit)) : depositTone(deposit),`: A ROW NOBODY COULD RE-READ IS NOT GREEN. A purchase that has since been refunded or charged back would otherwise keep the "ok" badge it was last seen with, indistinguishable from one just confirmed.

### `UNFINISHED_STATUSES`

UNFINISHED_STATUSES are the two derived statuses in which a purchase has not yet reached an outcome — the only ones in which "needs attention" is worth saying.

ONE SET, READ TWICE. The park gate was originally written twice — once in `landingMessage` and once, empty, in `depositRow` — so a purchase parked and then closed by support rendered "support has been notified" alongside "closed by support" in the same row, indefinitely. Two copies of a rule is how that happens; naming it once is the fix.

### `waitingLabel`

waitingLabel says how long a purchase has been waiting, coarsely, or null when the backend gave no timestamp or gave one this build cannot read.

COARSE ON PURPOSE. "3 days" is actionable and cannot be wrong by enough to matter; "3 days 4 hours 12 minutes" invites the reader to treat a sweep interval as a promise. A timestamp in the future — clock skew between this browser and the service — reads as absent rather than as a negative age.

### `demote`

demote turns a reassuring tone into a cautious one, never the reverse.

### `depositTone`

depositTone is derived from the CLOSED STATUS VOCABULARY, exhaustively.

Reading the aggregates instead let a refunded purchase carrying `credited_at` show green, and a bare `{"status":"failed"}` — no failure_code, no manually_closed_at — show as a mere warning. The backend already decided what this purchase is; the aggregates explain it, they do not classify it.

- `return "warning";`: A status this build has not learned says nothing reassuring.

### `CheckoutLanding.kind`

Which leg the browser came back on. NOT a payment outcome.

### `checkoutLanding`

checkoutLanding reads WHICH LEG the browser came back on, and nothing else.

IT IS NOT A SOURCE OF PAYMENT STATE. The query string is attacker-editable and bookmarkable: `?deposit=dep_1&status=credited` can be typed, replayed, or saved and re-opened a week later. An earlier version rendered "Credit added" straight from it, which meant a customer could be shown a credit that never happened and a stale tab could keep showing one that was later reversed.

So the id is taken as a POINTER — something to go and read — and the outcome comes from `GET /v1/billing/deposits/:id`, which is scoped, authoritative and cannot be forged. `status` is deliberately not read at all.

The cancel leg carries no id and asserts nothing about money: the customer clicked back, the Checkout session is still open and still payable until it expires, and the authoritative cancellation is a provider event nobody has seen yet.

### `landingMessage`

landingMessage says what to tell the customer, from the leg they returned on and the deposit AS THE BACKEND REPORTS IT.

`deposit` is undefined until the read lands — which is a state of its own ("checking"), not an excuse to believe the query string.

- `now: Date = new Date(),`: Injected for the same reason `depositRow` takes it.
- `detail:`: NO CLAIM ABOUT MONEY. A session the customer walked away from is still payable until it expires, and this page cannot see whether they went back and finished it.
- `const currency = deposit.quote?.currency;`: THE BACKEND'S DERIVED STATUS IS THE CLASSIFIER, not a guess assembled from optional fields. `status` is guaranteed and its vocabulary is closed:

  ```text
  credited · partially_refunded · refunded · charged_back ·
  partially_charged_back · paid_pending_credit · failed · cancelled ·
  closed · pending
  ```

  Reading only `failure_code` / `manually_closed_at` meant a plain `{"status": "failed"}` was announced as "Payment received, credit pending", which tells a customer their money arrived when it did not.
- `if (deposit.needs_attention === true && UNFINISHED_STATUSES.has(deposit.status)) {`: A PARKED PURCHASE IS NOT A SLOW ONE, AND THE TWO ARE OTHERWISE IDENTICAL ON THIS PAGE. Both "pending" messages below promise the balance updates by itself — "in a moment", "usually within a minute". For a deposit the service has stopped retrying, both sentences are false, and they are said to the one customer whose money has definitely left their account.

  Only the unfinished statuses are intercepted. A parked purchase that was later credited, refunded or reversed has an outcome, and the outcome is the more important fact.
- `const repaid = isPositiveAmount(deposit.debt_repaid_amount);`: NOT ALL OF IT BECOMES SPENDABLE. `debt_repaid_amount` names the part that went to an outstanding balance instead, and reporting the whole principal as "added to your balance" overstated what the customer can now spend — by exactly the amount they owed.
- `case "partially_refunded":`: MONEY THAT ARRIVED AND WAS THEN TAKEN BACK IS NOT A CREDIT. A return URL is bookmarkable and re-openable, so this banner is read long after the payment — and announcing a green "Credit added" over a refunded or charged-back purchase tells a customer they hold money that has since been removed, sometimes alongside the debt that removal created.
- `return {`: A status this build has not learned. It asserts NOTHING about the money rather than defaulting to the reassuring answer.

### `stringOr`

stringOr answers a string as itself and anything else as absent.

### `PurchaseBounds`

PurchaseBounds is the fee schedule this form may quote against, as read off `credits.purchase`.

IT IS THE SERVICE'S ROW, NOT THIS BUILD'S GUESS. The bounds used to be two Vite defines with hard-coded 5 / 25,000 fallbacks, which made a fee-schedule change a web release rather than a database row — and, in the window between the two, validated amounts the service would then refuse. Worse in the other direction: it refused amounts the service would have taken.

The amounts stay DECIMAL STRINGS because the comparison is a string comparison — see `compareDecimal`. The rate stays a pair of INTEGERS for the same reason the service publishes it that way: 5.5% is 55000/1000000, and rendering it through a decimal on the way in would put back the lossiness the rational exists to avoid.

### `PurchaseBounds.minorUnitScale`

How many fraction digits this currency actually has.

IT IS NOT ALWAYS TWO, and assuming it was is a real refusal in both directions: this form hard-coded "at most two decimal places", which lets a customer submit `1000.50` to a zero-decimal deployment for the service to refuse at the last step, and refuses a legitimate `1.005` on a three-decimal one. The scale is on the schedule precisely so a client does not have to know the currency table.

### `purchaseBounds`

purchaseBounds reads the schedule off a credits response, or answers null.

NULL HAS ONE MEANING FOR THE CALLER — "this screen cannot price a purchase right now" — and it is produced by two situations that are worth naming here even though they collapse:

- The service OMITTED `purchase`. No active fee schedule covers this deployment's currency, so it genuinely cannot sell credit; the balance is still readable, which is why the omission is not an error on the response.
- The service sent LIMITS this app cannot use — an amount that is not a plain decimal, a maximum below the minimum, a currency that is not three letters, or a minor-unit scale that is not a plausible number of fraction digits. The scale is in that list rather than defaulted because it decides which amounts are WELL FORMED, so guessing it wrong refuses purchases the service would take and accepts ones it will not.

Both are null rather than "fall back to something plausible", because the fallback IS the bug: a form that validates against numbers it invented admits purchases the service refuses and refuses purchases it would have taken, and the customer is told a rule nobody enforces.

AN UNUSABLE RATE IS NOT ONE OF THEM. What may be bought and what it costs on top are two separate statements, and a schedule whose rate this app cannot render still says exactly what the service will accept — so the bounds survive and only the fee note goes quiet. Collapsing the two would stop a deployment selling over a number that appears in one line of help text.

- `const currency = (`: A SHAPE CHECK, not a membership test. This app carries no ISO-4217 table and should not: the service names the unit and a three-letter code is all this needs to render a symbol and echo the value back on the wire. `ZZZ` would pass, and would render as "ZZZ 25.00" — the unknown-unit path, which is the correct answer for a code nobody here recognises anyway. `stringOr` guards the `.trim()` because nothing about a response at runtime is guaranteed to match its declared type.
- `const scale = raw.minor_unit_scale;`: THE SCALE DECIDES WHICH AMOUNTS ARE WELL FORMED, so an unusable one is not something to default past — 0 to 12 is the range the backend's own money type accepts, and anything outside it means this app cannot state the rule the service will enforce.
- `if (`: AN AMOUNT THAT ARRIVED AS A NUMBER IS ALREADY DAMAGED, so it is refused rather than stringified. A JSON number is an IEEE-754 double in every mainstream parser — the digits may have been lost BEFORE this code ran, and `String(...)` would reconstruct plausible-looking ones from the survivor. The wire contract is a decimal string precisely so this cannot happen; a response that broke the contract does not get a second chance at looking like it kept it.
- `if (compareDecimal(min, max) > 0) return null;`: A schedule whose maximum is below its minimum admits nothing at all, and reporting "between $500 and $5" to a customer is worse than reporting that the price list cannot be read.
- `feeRateNumerator: rateUsable ? numerator : 0,`: A rate this app cannot use is zeroed rather than guessed, and `feeNote` then says nothing about the fee instead of naming a made-up percentage. The BOUNDS are still honoured: what may be bought and what it costs are two separate statements, and losing the second is no reason to stop making the first.

### `feeNote`

feeNote publishes the fee the service will actually charge — "5.5% (min $0.80)" — or null when it cannot be stated exactly.

THE PERCENTAGE IS RECONSTRUCTED FROM THE RATIONAL, never round-tripped through a decimal string. A rate this app cannot write out EXACTLY — because its decimal does not terminate, or terminates beyond the digits this is willing to print — is refused rather than rounded to something plausible. A fee is the part of a purchase a customer did not ask for; stating it approximately as though it were exact is precisely the kind of small lie this screen exists not to tell.

The MINIMUM still gets published when the rate cannot be: "at least $0.80" is a true thing to say about a fee whose rate this app will not name.

### `ratePercent`

ratePercent renders `numerator * 100 / denominator` as an exact percentage, or null when it does not terminate within `maxDigits` fraction digits.

BigInt rather than a double, for the RANGE rather than for any one rate. The fields are int64 and a schedule is free to use them — a numerator past 2^53 loses digits the moment it becomes a `Number`, and the division then answers confidently with a percentage that is not the one finance ratified. (5.5% in particular divides out exactly in binary; the point is that this must not depend on which rate happens to be configured.)

Returning null rather than rounding is the other half: "≈33.33%" is a number the service will never charge, and a customer reconciling a receipt against it finds a discrepancy this app invented.

- `if (remainder !== 0n) return null;`: Still something left over: the decimal does not terminate at a width this app is willing to print, so it says nothing rather than something rounded.

### `compareDecimal`

compareDecimal orders two non-negative plain decimal strings WITHOUT parsing.

Returns -1, 0 or 1. `Number("25.55")` is not 25.55 — it is the nearest double, and every comparison against it inherits that error. The invariant this file states everywhere else ("the amount stays a decimal string all the way to the wire") has to hold here too, or it is not an invariant: a bound checked on a rounded value admits or refuses amounts the backend would not.

Both inputs must already match /^\d+(\.\d+)?$/.

- `const ai = aInt.replace(/^0+(?=\d)/, "");`: Integer parts: longer (after stripping leading zeros) is larger; equal length compares lexicographically, which for equal-length digit strings is exactly numeric order.
- `const width = Math.max(aFrac.length, bFrac.length);`: Fractional parts: pad to equal length so the same lexicographic rule holds.

### `CANNOT_QUOTE`

CANNOT_QUOTE is what a customer is told when there is no schedule this screen can price against.

IT DOES NOT NAME A CAUSE, deliberately. From here "the service published no schedule" and "the service published one this app cannot use" are the same fact — nobody on this screen can tell them apart, and a message that picked one would be guessing at a deployment's state in front of a customer.

It is a refusal, not a degraded mode. The alternative — validating against this build's own idea of the limits — produces a form that accepts amounts the service will reject at the last step, after the customer has committed to the purchase, and rejects amounts it would have taken. A screen that says "not right now" is worse to read and better to trust.

### `validateAmount`

validateAmount checks the shape a purchase must have, ON THE STRING, against the bounds THE SERVICE PUBLISHED.

Returns the reason it is unacceptable, or null. The amount stays a decimal string all the way to the wire — parsing it to a number, even briefly, even only to validate, would round the value the customer is about to be charged.

`bounds` is a parameter rather than a module constant because the rule is the billing service's, not this build's: it arrives on the credits response, it can change between two reads, and a validator holding its own copy is one that disagrees with the service the moment finance ratifies a new schedule.

A NULL `bounds` REFUSES EVERY AMOUNT, including ones that happen to be well formed. There is no such thing as a valid amount when nothing has said what valid means.

- `if (!fractionRule(bounds.minorUnitScale).test(trimmed)) {`: THE PRECISION RULE IS THE SCHEDULE'S, not two digits. A hard-coded two accepted `1000.50` on a zero-decimal currency — for the service to refuse it after the customer had committed — and refused a perfectly good `1.005` on a three-decimal one. Built as a string pattern rather than a numeric check, because the amount must not be parsed even to validate it.
- `return (`: "dollars and cents" was a claim about the unit, and the POST carries the service's own currency — so the example is rendered in it, to the number of digits that currency actually has.

### `fractionRule`

fractionRule is the well-formed-amount pattern for one minor-unit scale.

### `describeScale`

describeScale says the precision rule in words, so the help a customer reads before typing and the message `validateAmount` gives after are the same rule.

## billing-tab.tsx

### `ADD_CREDIT_ID`

The id the refusal banners' "Add credit" remedy points at. A same-page anchor to a control this app owns, never the envelope's API path.

### `BillingTab`

BillingTab is the org's money screen: the balance, the purchase flow, and the purchases this browser started.

SUPPORT-GRADE, NOT RICH (plan D1, r3 cut). No charts, no invoices. The bar it has to clear is that a customer who has just been refused with a 402 can find out why and fix it, and that a customer whose balance moved can find out what moved it.

EVERY READ IS SCOPED TO THE ACTIVE ORGANIZATION, and the screen renders nothing at all until it knows which one that is. A balance is the most misleading thing a UI can show for the wrong tenant.

- `const copy = billingCopy(`: WHOSE money. A personal account is told about "your balance"; an organization about "your organization's". An absent flag means organization.
- `const isSwitching = useOrganizationStore((s) => s.isSwitching);`: A switch that FAILS leaves the page alive with reads that the store refused. Subscribing to the flag gives those effects a dependency that changes when it clears, so they run again instead of leaving a spinner nothing will ever finish.
- `const creditsFresh = useBillingStore((s) => s.creditsFresh);`: `lastError` is cleared when the next read STARTS, so it cannot answer "are these figures current?" — for the whole duration of a retry it said yes about a balance nobody had managed to re-read.
- `const depositOrder = useBillingStore((s) => s.depositOrder);`: The ACCOUNT'S history and this browser's own note of it, kept apart. Which one is rendered is decided below, and the table says which it got.
- `const config = useBillingAccountStore((s) => s.config);`: How this deployment takes a card and which providers it has (MP-11). Deployment-wide, read once; each provider's adapter is loaded from the client configuration the service published for it — never one baked into this build — and the adapter a purchase drives is the one the deposit RESPONSE names.
- `const [readyFor, setReadyFor] = useState<PaymentAdapterRegistry | null>(null);`: Readiness and failure are recorded AGAINST the registry they belong to, so a new config (a new registry) resets both without an effect having to.
- `const rbacAnswered = usePlatformRbacStore((s) => s.lastCheckedAt !== null);`: Non-null once the snapshot has answered, so "not yet loaded" is distinguishable from "answered no" — the difference between a spinner and a refusal.
- `const rbacError = usePlatformRbacStore((s) => s.lastError);`: A LOAD THAT FAILED IS NOT AN ANSWER OF "NO". The snapshot store stamps `lastCheckedAt` and clears the permission set on failure alike, so an outage looked exactly like a denial — and told a customer who holds `org.billing.view` that they do not.
- `const rbacLoading = usePlatformRbacStore((s) => s.isLoading);`: A RETRY IN FLIGHT CLEARS THE ERROR while the permission set is still empty, so the screen fell through to "You cannot view" for the duration of the request — a denial asserted from a question nobody had answered yet.
- `const canView = useOrgPermission(`: SCOPED, and fail-closed until the snapshot lands. A grant held in another organization must not light up the purchase button here.
- `const [returnedFromSetup] = useState(() =>`: The `?setup=<id>` return leg: a card that needed a redirect to be saved.
- `const [dismissed, setDismissed] = useState(false);`: DISMISSAL HIDES THE BANNER, IT DOES NOT CANCEL THE WORK. Clearing `landing` instead tore down the effect mid-flight, abandoning the forced balance refresh — so a customer who dismissed "Checking your payment" was left looking at the balance from before their purchase.
- `const [adoption, setAdoption] = useState<{`: The adoption answer, TAGGED WITH THE QUESTION IT ANSWERS, and carrying whether the balance beside it has been re-read yet. Storing a bare boolean would need an effect to clear it on every organization change, and between the change and that effect the previous org's answer would still be on screen. Tagging makes a stale answer unreadable instead of racing to erase it.
- `useEffect(() => {`: Every read below waits for `canView`. Firing them without it manufactures a 403 whose banner then explains a refusal the customer did not cause.
- `useEffect(() => {`: The DEFAULT provider's adapter is preloaded for the Elements leg, from the configuration the service published for it, so the form can mount the moment a purchase is created there. Any OTHER provider a response names — a saved card's, say — is loaded on demand by the form. In Checkout mode nothing from any provider is loaded at all.
- `useEffect(() => {`: The return leg from checkout: the browser comes back with `?deposit=<id>` (success leg) or `?checkout=cancelled`. The id is a POINTER, not a payment outcome: the outcome is read from the deposit itself, which is scoped and cannot be forged by editing the address bar.

  IT IS ADOPTED, NOT ASSUMED. The id is untrusted — bookmarked, edited, or simply left in the address bar while the user switched tenant — so it is read under this organization's scope first and only written to this organization's local record if that read succeeds.

  THE ORDER MATTERS. The deposit is read, THEN the balance is refreshed, so "Credit added" is never shown beside the balance as it was before the credit landed.
- `setAdoption({`: Publish the payment and the post-payment balance together. Polling never confirms a provider payment; it only re-reads the authoritative result.
- `const paymentsOff = configLoaded && configError == null && config?.takes_payments === false;`: THE ACCOUNT'S OWN LIST, once per organization. It single-flights itself in the store, so this effect re-running is cheap; what it must not do is depend on the rows it produces, which is how the old sweep re-ran on every arrival.

  The STORE'S `orgId` is a dependency and the active one is not enough: the store refuses to work on a slice it has not adopted yet, so the first run after a switch does nothing and something has to bring it back once the slice catches up. The old sweep got that for free from the id array it watched; this list has no such array.

  A DEPLOYMENT THAT SELLS NOTHING HAS NO LIST TO READ. With no payment provider configured the billing service does not mount the purchase surface at all, so `GET /v1/billing/deposits` answered 404 on every visit and the table reported a failure that was really a configuration. The config read (issued beside the balance) says which: the list waits for it, and is skipped only on its positive answer. A config that is unread, unreadable or too old to say leaves the list read as before, so a real outage still shows.
- `const fromLocalRecord = depositsListError != null;`: The account's list is the history. This browser's local record is only what is left when that read failed, and the two are never merged: appending local ids under an authoritative answer would make every row ambiguous in order to make a few rows visible, and a row a customer cannot attribute to either source is a row they cannot reason about.
- `const unreadableHere = useMemo(`: ONLY THE MARKS THAT ARE ABOUT THIS TABLE. An id nobody could read that is not in the set being rendered says nothing about this list's completeness — typically it is the checkout-return id belonging to another organization, and counting it would announce a gap in a list that has none.
- `const ready = activeOrgId !== null && orgId === activeOrgId;`: NOTHING IS RENDERED FROM A STALE TENANT. Until the store's org matches the active one, whatever it holds belongs to somebody else.
- `const staleBalance = ready && credits !== null && !creditsFresh;`: THE FIGURES ARE ONLY CURRENT IF THE LAST READ SUCCEEDED. Keeping the previous balance on a failed refresh is right — a stale figure beats none — but every banner below it is written in the present tense ("billing is active", "no credit available"), and none of those survive a read nobody could make.
- `const landingBanner = (() => {`: A PURCHASE THIS ORGANIZATION CANNOT READ GETS NO CLAIM ABOUT MONEY. It is most likely another tenant's — the return URL was still in the address bar when the user switched — and "Checking your payment" forever would be a promise this screen cannot keep.
- `if (!currentAdoption?.settled) return landingMessage(landing, undefined);`: Not answered yet, or answered but the balance beside it not yet re-read.
- `const landedId = landing.depositId;`: A LATER READ OUTRANKS THE ADOPTION. The history sweep can bring back a refund or a chargeback — or succeed where the adoption failed — and the store only accepts a snapshot that is genuinely newer.
- `const landedStale = landedId`: A ROW WHOSE LAST READ FAILED IS NOT A FRESH ANSWER. Using it anyway let an old `credited` snapshot keep saying "Credit added" about a purchase that may since have been refunded or charged back.
- `const message = landingMessage(landing, newest ?? currentAdoption.deposit);`: THE NEWEST ACCEPTED SNAPSHOT, never the one this visit happened to read first: the banner would otherwise keep saying "Credit added" beside a row the list already shows as refunded.
- `return {`: The purchase could not be re-read just now. Its last known outcome is still reported — it is the backend's own word — but nothing here calls it current.
- `return {`: The purchase was read; the balance beside it could not be refreshed. The outcome is still reported — it is the backend's own word — but nothing here calls the figure below it current.
- `if (!canView && rbacError) {`: THE ROUTE GATES ITSELF. The nav item is hidden without `org.billing.view`, but a link, a bookmark or a typed URL reaches this component regardless, and a hidden tab is not an authorization decision. The gateway refuses the read too — this says so in words instead of rendering a screen whose every figure is an error.
- `if (!ready || !creditsLoaded) {`: A read that has not completed is LOADING, never "no wallet". Inferring absence from a null balance told every customer with a slow connection — and every customer whose read failed — that they had no wallet at all.
- `{readRefusal ? (`: A FAILED READ IS NOT AN EMPTY WALLET. A billing refusal is rendered with

  ```text
  its own code and its remedy; anything else — a transport failure, an
  unparseable body — gets a plain read-failure banner rather than being
  silently reported as "no wallet". The balance card below still shows the
  last figures we had, because a stale balance is more useful than none.
  ```
- `{readRefusal.action === "top_up" && !paymentsOff && (`: THE REMEDY IS A CONTROL ON THIS PAGE, not the pointer's URL. The

  ```text
  envelope points at `/v1/billing/deposits`, which is POST-only — an
  anchor to it sent the browser on a GET to an endpoint that does not
  answer one, on this app's own origin, labelled "Add credit". What
  the pointer tells us is WHICH remedy applies; the control is ours.
  ```
- `<button`: A REMEDY ON THE ONE BRANCH THAT HAD NONE. The refusal branch above

  ```text
  offers its own control, but a plain read failure left the customer
  looking at stale figures with nothing to do about it — and this is
  the branch a transient outage lands on, which is exactly the case a
  retry fixes. Reloading the page also works; not having to discover
  that is the point.
  ```
- `{configLoaded && configError != null && (`: A CONFIG THAT COULD NOT BE READ IS SAID, not defaulted. The purchase

  ```text
  flow still works — which leg to run is decided by the deposit RESPONSE —
  but saved cards and auto top-up need the config and are not shown.
  ```
- `hasMore={!fromLocalRecord && depositsCursor !== null}`: PAGING IS OFFERED ONLY OVER THE ACCOUNT'S LIST. The local record has no pages — it is a bounded set of ids this browser wrote down — so offering "show earlier" over it would promise history it cannot fetch.

### `deposit`

The deposit AS THIS VISIT READ IT, never a row left over from a sweep.

### `settled`

True once the forced credits refresh for this landing has finished.

### `balanceFresh`

True only if that refresh actually produced a fresh balance.

## cards-card.tsx

### `CARDS_SECTION_ID`

The anchor the auto top-up card deep-links to when there is no card.

### `CardsCardProps.adapters`

The card-entry adapters; a setup drives the one its RESPONSE names.

### `CardsCardProps.adapterReady`

True once the default provider's adapter loaded — the flow cannot start before.

### `CardsCardProps.returnedFromSetup`

True when the browser came back on a `?setup=<id>` return leg (a card that needed a redirect to be saved). The list is re-read so the row appears.

### `CardsCard`

CardsCard lists the saved cards and owns the "Add a card" and "Remove" flows.

ADDING A CARD IS THREE STEPS AND THE LAST ONE IS A WAIT. The setup intent is created by the billing service (with a caller-minted operation key, so a retried click replays it), confirmed in the browser through the adapter, and then — because the service learns about the attached card from the provider's webhook, not from this browser — the list is POLLED until the row appears. "Saved" is only said when the service's own list says it.

- `const [addFor, setAddFor] = useState<{ orgId: number; phase: AddPhase }>({`: The add-card dialog's phase is TAGGED with the organization it was opened for and read back only under that organization: after a switch, the form for the previous organization's setup intent, its verdict and its "not yet" render as closed under the next one. Nothing is abandoned — a card the provider already confirmed lands on the wallet it was started for.
- `useEffect(() => {`: A provider whose own UI carries the confirm button (the Airwallex drop-in in recurring mode): the wait for its verdict starts the moment the form is ready, and the dialog's own Save button is not shown.
- `const confirmInFlight = useRef<string | null>(null);`: Re-entrancy guard for confirmAdd, keyed by the SETUP INTENT it confirms: the auto-confirm effect reads `add` from its render's closure, so two form-handle updates landing before the "confirming" state commits could invoke it twice for one entry. Keyed rather than boolean so a confirm still pending for one organization's intent never blocks — or, when it finishes, clears the guard of — another organization's newer setup.
- `const removal = explainCardAction(`: Explained for the action that FAILED: a refused "make default" is not a refused removal, and used to be described as one.
- `{cardsError != null && (`: A LIST THAT COULD NOT BE READ IS NOT "NO CARDS". Saying so beats inviting

  ```text
  the customer to add a card they already have.
  ```
- `<AlertDialog`: Remove: a confirmation, because a saved card is what auto top-up charges.
- `<Dialog`: Add a card: setup intent → adapter confirm → wait for the row.

### `stillActingAs`

stillActingAs: the organization this dialog was opened for is still the active one.

### `openAdd`

- `if (!isPaymentProvider(created.provider)) {`: The adapter is the SETUP RESPONSE's provider's (MP-11): the deployment's default at the time the claim was written, read back rather than assumed.

### `runConfirmAdd`

- `if (!stillActingAs()) {`: Every asynchronous completion is checked against the organization the setup was opened for: after a switch, nothing about it is rendered here.
- `setAdd({ kind: "error", message: result.error, ref, adapter });`: The intent is still open at the provider; the SAME one is retried.

### `closeAdd`

- `if (`: Abandoning after the card was CONFIRMED must not forget it — the provider has it and the list will show it. Only an unconfirmed setup is dropped, so the next click starts fresh.

## deposit-form.tsx

### `PRESETS`

Amounts worth offering as one click. They are FILTERED against the schedule the service published rather than shown unconditionally: a preset button that mints an amount the service will refuse is a trap with a large target.

### `NEW_CARD`

The saved-card picker's value for "enter a new card".

### `DepositFormProps.orgId`

The organization the purchase is for. Every call is scoped to it.

### `DepositFormProps.adapters`

The card-entry adapters, one per provider the deployment published. The DEFAULT provider's is loaded when `adapterReady` is true; the one a purchase actually drives is chosen from the deposit RESPONSE's `provider` (MP-11).

### `ElementsStep`

ElementsStep is the second half of an Elements-mode purchase: the deposit exists, the intent is open at the provider, and the customer is entering a card against its client secret. It is state of THIS FORM rather than of the store because the store's job ends when the purchase exists — the pending record it wrote is what makes "cancel, then click again" replay the same intent instead of minting a second one.

### `ElementsStep.ref`

The intent the form confirms against, on the provider that minted it.

### `DepositForm`

- `const credits = useBillingStore((s) => s.credits);`: Currency and purchase bounds come from the current server response.
- `const currency = bounds?.currency ?? credits?.currency;`: The bounds' currency when there are bounds; otherwise whatever the wallet said, which is still the unit its figures are in even when nothing can be sold. Neither exists on a gateway that predates D2, and then the amounts render unlabelled rather than in an invented unit.
- `const [localError, setLocalError] = useState<string | null>(null);`: A refusal this form raised itself, distinct from the store's — an unusable checkout URL is not a billing refusal and must not be rendered as one.
- `const [confirming, setConfirming] = useState(false);`: True while the active organization is being re-confirmed with the server.
- `const pending = useBillingStore((s) => s.pendingPurchase);`: The session this browser started and has not seen finish. It survives the trip to the payment provider, which is the point: without it, "cancel, then click again" started a SECOND payable session for the same money.
- `const unverified = useBillingStore((s) => s.unverifiedPurchase);`: BROWSER-WIDE, and shown whatever organization is active: the reload that follows the switch which caused it usually lands somewhere else, and a customer who can only see "blocked" with no way to acknowledge is stuck.
- `const config = useBillingAccountStore((s) => s.config);`: D2: how this deployment takes a card, and the cards it already has.
- `const chosenCard =`: The picker's value is validated against the list on every render rather than reset by an effect: a card removed while selected falls back to "new".
- `const cannotQuote = bounds === null;`: NO SCHEDULE, NO QUOTE. The form refuses outright rather than falling back to limits this build carries: a UI that validates against numbers the service will reject sends a customer to a payment page to be refused there, and one that rejects amounts the service would have taken loses a sale for a rule nobody enforces. Saying "not right now" is the honest answer to a question this screen genuinely cannot answer.
- `const content = step ? (`: Step two: the card, against an intent that already exists
- `setStep(null);`: Back to the amount. The purchase is NOT forgotten: it is still payable, the pending record says so, and submitting the same amount replays it.
- `{cannotQuote && (`: THE SERVICE PUBLISHED NO PRICE LIST, SO THIS FORM DOES NOT PRICE

  ```text
  ANYTHING. The alternative was to fall back on limits compiled into this
  build, which is how a customer gets told a rule the service does not
  enforce — refused at the payment page for an amount this screen accepted,
  or refused here for one the service would have taken.
  ```
- `<span className="mr-1 text-muted-foreground">`: THE SERVICE'S UNIT, not a dollar sign and not a build-time

  ```text
  setting. The POST carries the fee schedule's currency, so a
  hard-coded "$" described a euro charge as dollars — right beside
  the field the customer types into. When the service named no
  currency, nothing is shown rather than a symbol nobody vouched for.
  ```
- `` `${describeScale(bounds.minorUnitScale)}. ` + ``: THE SCHEDULE'S PRECISION, not two digits. The rule a customer reads before typing has to be the rule the validator applies, or the form contradicts itself on a zero- or three-decimal currency.
- `(fee ??`: THE FEE IS PUBLISHED, not alluded to. The service sends the rate as an exact rational and the minimum as an amount, so "5.5% (minimum $0.80)" is a statement rather than the old "a processing fee is added" — which told a customer there was a cost without telling them what it was.
- `{elementsMode && cards.length > 0 && (`: WHICH CARD, in Elements mode. A saved card is charged server-side on the

  ```text
  POST; "new card" mounts the Payment Element after the purchase exists.
  The picker is hidden in Checkout mode, where the hosted page owns the
  card, and when there is nothing saved yet.
  ```
- `{unverified && (`: A PURCHASE THIS CLIENT CANNOT ATTRIBUTE. The organization changed while

  ```text
  it was being created, so it exists for a tenant nobody here can name.
  Replaying it would open a checkout for that unknown organization, so the
  only paths out are support or an explicit abandon.
  ```
- `<button`: ITS OWN ACKNOWLEDGEMENT, tied to the id shown above. Folding it into

  ```text
  "start a separate purchase" meant abandoning an ordinary session in
  one organization silently released a block about a purchase that may
  belong to another — one the customer never saw.
  ```
- `{pending && !pending.scopeUnverified && (`: AN OPEN SESSION IS STILL PAYABLE. Clicking again replays it rather than

  ```text
  starting a second one — the button below says so — and starting a
  genuinely separate purchase is a deliberate act rather than the
  accidental consequence of clicking twice.
  ```

### `finish`

finish is the ONE exit from an Elements purchase that did not error: a top-level navigation to the same URL the provider's redirect leg lands on. The landing re-reads the deposit under this organization's scope and says what the SERVICE says happened — never what this browser believes.

### `handleSubmit`

- `if (!bounds) {`: Unreachable while `validation` refuses everything without bounds, and kept anyway: the currency on the wire is the SERVICE'S, read off the schedule this amount was validated against, and there is no other value this form is entitled to send.
- `const org = useOrganizationStore.getState();`: THE ORGANIZATION STORE IS THE SOURCE OF TRUTH FOR "WHICH TENANT AM I". The billing store's `orgId` only catches up when its own fetch runs, so between a switch and that fetch it still names the PREVIOUS org — and a guard reading it would wave through exactly the purchase it exists to stop.
- `setConfirming(true);`: THE SERVER IS ASKED, not this tab's memory of it. Another tab — or another device — can have switched the active organization since this one last looked, and every in-memory flag would still say otherwise. A purchase is worth a round trip to be sure whose wallet it funds.

  IT STILL ONLY NARROWS THE WINDOW, and it is kept for that. Another tab can move the gateway's active organization after this answer arrives and before the POST is processed, so no amount of asking beforehand can establish which tenant a purchase landed in. What CAN establish it is the gateway's assertion on the response itself (`X-Tokevo-Organization-Id`), which the store now checks and refuses to file or open a purchase against when it disagrees.

  So the two do different jobs and neither replaces the other: this one catches the common case EARLY, before a purchase exists, which is much cheaper than catching it afterwards with a support ticket; and it remains the only guard at all on a gateway that predates the header.
- `useOrganizationStore.setState({ lastError: null });`: The organization store records a failure and KEEPS the previous id, so "the id still matches" is not evidence that anything was confirmed. The error slot is cleared first so what is read afterwards belongs to THIS attempt.
- `const created = await startDeposit(orgId, amount, bounds.currency, {`: THE CARD-ENTRY HALF RIDES ALONG; THE INTENT IS THE MONEY. The store keys idempotency on (org, amount, currency) exactly as before, so every double-charge guard it carries — the pre-POST record, the Web Lock, the tombstones — applies to an Elements purchase unchanged.
- `const after = useOrganizationStore.getState();`: THE ORGANIZATION MAY HAVE CHANGED WHILE THIS WAS IN FLIGHT. Navigating now would send the user to a checkout page that funds the organization they just left — a purchase made for the wrong tenant, and one they consented to for a different one. (The store raises `UnverifiedPurchaseScope` for the case where it cannot even say which tenant the purchase landed in; this covers the plain switch.)
- `if (!isPaymentProvider(created.provider)) {`: WHICH PROVIDER AND WHICH LEG ARE DECIDED BY THE RESPONSE, not by this form's belief about the deployment (MP-5, MP-11). The adapter is the response's provider's — the deployment's default for a new card, the card's own provider for a saved one — loaded from the configuration the service published for it.
- `const afterLoad = useOrganizationStore.getState();`: THE LOAD WAS AN AWAIT, and the organization can have changed under it. Nothing below — a hosted launch, a 3DS step, a mounted card form — may run for a purchase that belongs to the organization the user just left.
- `if (created.checkout_url || created.hosted_launch) {`: A hosted purchase: a server-minted URL (Stripe) or a launch the browser performs itself from the intent id and client secret (Airwallex). Either way it is a TOP-LEVEL NAVIGATION away from an authenticated origin, so the adapter validates what it is given before going — "the backend sent it" is provenance rather than an invariant.
- `setLocalError(`: NOT "nothing has been charged". The same operation key can REPLAY a purchase that already exists and may already have settled, so the create response does not license a claim about the money — only about what this page did.
- `if (created.requires_action) {`: THE SERVICE CONFIRMED THE SAVED CARD SERVER-SIDE. Either the issuer wants a step from the customer (3DS), which the adapter runs, or it is done. Either way the OUTCOME is read from the deposit on the return leg — "succeeded" from a browser is a hint, not a fact.
- `setStep({ created, ref, adapter: providerAdapter });`: A NEW CARD. The provider's form mounts against the intent and the customer confirms in place.
- `if (err instanceof UnverifiedPurchaseScope) {`: A PURCHASE WHOSE TENANT CANNOT BE ESTABLISHED gets said out loud. The store raises this when a switch overtook the POST: the deposit exists, for an organization this client cannot name, so the only honest thing is the id and an instruction not to buy again.
- `if (err instanceof PurchaseAlreadyOpen) {`: A DIFFERENT AMOUNT WHILE ONE SESSION IS OPEN. The open one is still payable, so this is a decision to make two purchases — and the store refuses to let it happen by way of editing a field.
- `if (err instanceof PurchaseProtectionUnavailable) {`: THIS BROWSER CANNOT REMEMBER THE ATTEMPT, so it cannot promise that a retry would not charge twice. Nothing was sent.
- `}`: Otherwise the store keeps the refusal whole and it is rendered below. Nothing is thrown onward: a failed purchase is a state of this form rather than an error the page should stop for.

### `handlePay`

- `setLocalError(result.error);`: THE INTENT IS STILL OPEN and the pending record still names it, so the customer can fix the card and try again against the SAME purchase.
- `finish(step.created.deposit_id);`: Whatever the provider said, the deposit is re-read on the return leg.

## deposit-history.tsx

### `DepositHistoryProps.listError`

The failure of the account's own list read, or null when it answered.

It is the difference between "this account has no purchases" and "nobody could ask", and rendering the first from the second is the single worst thing this table can do: a customer looking for a payment they made reads an empty list as proof it never happened.

### `DepositHistoryProps.fromLocalRecord`

True when the rows below came from THIS BROWSER'S local record rather than the account's list.

The two are never blended, and the label is why: a list a customer cannot attribute is a list they cannot reason about. When this is set the table says, in as many words, that it is showing what this browser happens to know and not what the account holds.

### `DepositHistoryProps.unreadableIds`

Ids that are known but could NOT be read — a 403, a 503, a transport failure. Some of them may already be ON this list from an earlier read, and those rows are marked stale: a purchase that has since been refunded or charged back would otherwise keep the green badge it was last seen with.

### `DepositHistoryProps.hasMore`

True when the service published a cursor.

That is "there may be more", not "there are more": the service publishes `next` for any page that came back FULL, so a history whose length happens to be an exact multiple of the page size ends with a cursor that leads to an empty page. Over-promising here would be a smaller lie than under-promising — a customer who is not offered the control concludes they have seen everything — so the control is shown and the copy stays vague about it.

### `DepositHistoryProps.loadMoreError`

The failure of the last "show earlier", SEPARATE from `listError`.

The pages already on screen were read successfully and are still true; only the attempt to reach further back failed. Reporting that as a list failure would tell a customer the whole history is unreadable while they are looking at it.

### `DepositHistoryProps.copy`

The nouns for whose purchases these are — "this account" or "this organization".

### `DepositHistory`

DepositHistory lists the purchases this ACCOUNT made.

`GET /v1/billing/deposits` scopes the list server-side to the caller's billing subject, so a purchase made on another device, by a colleague, or before a cache clear is here.

A purchase that could not be READ is not one that does not EXIST: an outage on the list endpoint must never render as an empty table, because "no purchases" is the claim a customer hunting a missing payment would act on.

- `const listFailed = listError != null;`: TWO INDEPENDENT REASONS THIS TABLE MAY BE SHORT, and they are reported separately because they have different remedies: the account's list failed (retry, or it is an outage), or individual purchases in the fallback record could not be read (a 403 means it is not this organization's).
- `const refusal = explainRefusal(listError);`: A refusal carries a code and a message worth quoting; anything else — a transport failure, a timeout — is reported as itself rather than dressed up as a billing decision.
- `<p className="text-sm text-muted-foreground">`: THE SUBTITLE MAY NOT CLAIM COMPLETENESS IT DOES NOT HAVE. It said

  ```text
  "every purchase for this organization", which is false the moment the
  list is paged — only the newest page is on screen. On a screen whose
  job is letting a customer rule out "you never took my money", telling
  them they are looking at everything while a cursor is outstanding is
  the one sentence that must not be there.
  ```
- `{!isLoading && listFailed && (`: What is below, if anything, is this browser's own record — a different

  ```text
  set from the account's, and one that must not be presented as it.
  ```
- `{!isLoading && incomplete && (`: A READ THAT FAILED IS NOT AN ABSENT PURCHASE. Without this, a 503 on

  ```text
  every known id rendered an empty table announcing "no purchases" — which
  is a claim, and a false one.
  ```
- `{listFailed`: "NO PURCHASES" IS ONLY SAID WHEN THE ACCOUNT'S OWN LIST SAID IT.

  ```text
  Every other empty state names what went wrong instead — an empty
  table is the answer a customer acts on, so it may only be given by
  something that actually knows.
  ```
- `{row.needsAttention ? (`: A SECOND BADGE, NOT A DIFFERENT STATUS. The backend's status

  ```text
  vocabulary is closed and this app does not get to invent a
  value in it — but a parked purchase and a merely slow one
  both say "pending", and only one of them is waiting on a
  person. The row's note says how long.
  ```
- `{row.reductionNote}`: The reductions are NAMED rather than netted off the credited

  ```text
  figure. "You bought $100 and hold $40" is not an explanation;
  "$60 repaid debt" is.
  ```
- `{row.receipt?.source === "tokevo" ? (`: THE RECEIPT IS THE SERVICE'S, preferring Tokevo's own over

  ```text
  Stripe's when both exist, in a NEW TAB with no opener: the
  receipt page must not be able to reach back into this one.
  A purchase without one — a Checkout purchase before D2, or
  one not yet paid — shows nothing rather than a dead link.
  ```
- `{expanded && hasMore && onLoadMore && (`: THE CONTROL FOLLOWS THE SERVICE'S CURSOR, never a row count this screen

  ```text
  compared against a page size it asked for and may not have got. `next`
  means the page was full, which is "there may be more" — a full LAST page
  also carries one — so the button can lead to an empty page. That is the
  right way round: a customer not offered the control concludes they have
  seen everything.
  ```
- `{loadMoreError != null && !isLoadingMore && (`: SAID ABOUT THE PAGE, not about the list. The rows above were read

  ```text
  successfully; only the attempt to reach further back failed, and
  telling a customer their history is unreadable while they are looking
  at it would be false.
  ```

### `formatDate`

- `const date = new Date(raw);`: THE CATCH WAS UNREACHABLE. `new Date("not-a-date")` returns an Invalid Date rather than throwing, so the fallback never ran and the Date column rendered the literal string "Invalid Date" — worse than showing the raw value, because it looks like a rendering bug rather than data the server sent.
