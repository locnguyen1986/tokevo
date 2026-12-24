# ee/services/billing/internal/domain/billing

## authorization.go

### `Authorization`

Authorization is the durable credit authorization. `charge_event_id` is its primary key and is minted by CORE, once, in the attempt's opening transaction (AZ-6) — billing never mints it, so a lost Authorize response always leaves core holding the key it needs to compensate.

### `Authorization.ExecutionID`

ExecutionID and ClientRequestID are the attribution fields of the stored resolution, kept on the row as well because AT-35 makes execution_id the uniqueness key for a settlement resolution and EX-3 makes it the join between the metering half and the money half. Empty until resolved.

### `Authorization.OperationEpoch`

OperationEpoch is the instant core CREATED the operation (AZ-17), not the instant it was sent and not a retry timestamp.

### `Authorization.HighestFenceSeen`

HighestFenceSeen is billing-side durable state per charge_event_id (AZ-22b). It survives the terminal transition, so a fenced-out resolution arriving after the row is already CAPTURED is still refused on FENCE grounds and the alert names the real fault.

### `Authorization.DeadlineAt`

DeadlineAt is informational only (AZ-23). Billing has no timer that releases a hold.

### `Authorization.StoredResolution`

StoredResolution is the terminal resolution, present exactly when the row reached CAPTURED or RELEASED. It is what AZ-12's stored-result comparison is made against.

### `Authorization.Obligations`

Obligations the stored resolution returned (AZ-29a / AT-28e).

### `Authorization.Allocations`

Allocations is the grant-allocated hold. AZ-3: a row in ACTIVE with no allocations, or allocations with no row, must not be observable.

### `Authorization.HoldTotal`

HoldTotal is the reserved amount this authorization accounts for while it is ACTIVE or STRANDED. A hold is grant-allocated, so the total is the sum of its allocations rather than the ceiling.

### `Obligations`

Obligations mirrors billingcontract.SettlementObligations with this service's money type. They are RETURNED to the caller as data (AZ-29a / AT-28e), never exposed as a predicate a caller may forget to consult: a boolean nobody calls is a breaker that never trips.

### `Obligations.Any`

Any reports whether the caller has anything to discharge.

### `Resolution`

Resolution is the settlement resolution envelope (AZ §2's "resolution envelope, defined once" / AT-19c), carried with this service's money type.

Both resolutions carry the SAME field set. `ReleaseReason` and `EvidenceKind` are present in both shapes — required on a RELEASE and EMPTY, not absent, on a CAPTURE (AZ-6b) — because a nullable field that is sometimes absent and sometimes empty is two shapes wearing one name, and a consumer cannot tell a malformed capture from a well-formed one. `CustomerCharge` is carried explicitly as zero on a RELEASE (AZ-6c) rather than omitted: a release asserts a money record too, and that record is validated.

### `Resolution.OccurredAt`

OccurredAt is the envelope's own timestamp (AT-19c). AZ-20d lists it on the NON-semantic exclusion list — clock skew between core replicas must not make an identical resolution look divergent — so it is stored for audit and never compared.

### `Resolution.payload`

payload projects onto the contract's single typed payload, from which BOTH the semantic core and the money record are derived (AZ-20e). Carrying them as independent inputs would let them contradict each other — the comparison map could say the charge is 0.40 while the money struct says 3.00, and each check would pass on its own view.

### `Resolution.SemanticCore`

SemanticCore renders the fields ADR-0001 §6 compares on retry. Exposed so a test can assert the core is what the projection says it is, and so an audit can see exactly what was compared.

### `OperationInput`

OperationInput is everything the ADR-0001 §6a guards read for one operation. It is a single struct so precedence is evaluated as one pure call rather than as scattered early returns whose order is an accident of the code.

### `OperationInput.Existing`

Existing is the row billing durably holds, or nil when there is none.

### `OperationInput.Incoming`

Incoming carries the typed resolution for Capture/Release.

### `OperationInput.AuthorizeCore`

AuthorizeCore is the Authorize operation's semantic core: (billing_subject_id, max_amount, currency, pricing_version).

### `Verdict`

Verdict is the guard outcome plus the obligations the caller MUST discharge.

### `AuthorizeSemanticCore`

AuthorizeSemanticCore builds the Authorize core. It lives here rather than at the HTTP boundary because the amount rendering has to match the rendering used for the STORED core, and one function guarantees that.

### `storedAuthorizeCore`

storedAuthorizeCore rebuilds the core of the Authorize that created a row, so a retry can be compared against it. Rebuilding from the persisted columns rather than storing a serialized blob is deliberate: a blob can drift out of step with the columns the rest of the system reads, and then the comparison answers a question about the blob instead of about the authorization.

- `return nil`: A tombstone has no Authorize core: no Authorize ever created it. Returning nil makes ComparePayloads answer PayloadNA, and the CANCELLED row's transition entry (AZ-8) is payload-insensitive.

### `EvaluateOperation`

EvaluateOperation applies ADR-0001 §6a's guard precedence in the one normative order, by delegating to the projection's ResolveOperation.

Delegating rather than reimplementing is the whole point: the order is contract, not implementation detail — steps 2 and 4 in the wrong order break disaster recovery, steps 3 and 4 in the wrong order bury a settlement bug in retention noise, and steps 5 and 6 in the wrong order let a fenced-out writer's coincidentally-equal payload win. A second implementation of that order is a second thing to keep right.

- `AgeSeconds:       int64(in.Now.Sub(in.OperationEpoch) / time.Second),`: AgeSeconds is now - operation_epoch; negative means a future epoch.

### `ResolveOperation`

ResolveOperation is a thin alias kept package-local so the delegation above reads as one call and the projection import stays in one place.

### `Verdict.Obligations`

Obligations projects the verdict's obligations onto this service's money type.

### `Verdict.Refused`

Refused reports whether the verdict is a refusal. AZ-6b: a refusal MUST NOT mutate state — every 4xx cell of the §2a table leaves the row exactly as it was — with the single exception of the highest-seen fence, which AZ-22d requires to advance even on a refused fenced operation.

### `RetentionPolicy`

RetentionPolicy is AZ-11's pair of retention windows, validated at boot.

### `DefaultRetentionPolicy`

DefaultRetentionPolicy is ADR-0001 AZ-11's recommended setting. The values are config, not contract; the INEQUALITIES between them are contract.

### `RetentionPolicy.Validate`

Validate enforces AZ-I10 at boot: lowering tombstone_retention below replay_horizon MUST be rejected.

The first inequality is load-bearing and easy to get wrong. If a tombstone is reaped while its charge_event_id is still inside the replay horizon, a delayed Authorize creates a NEW authorization over an operation that was already compensated — so the compensation silently stops being complete.

## binding.go

The product binding: an unforgeable claim that a provider object belongs to THIS product, THIS subject and THIS quote.

\# The hole it closes

A settlement resolves its deposit through our own UNIQUE provider-id columns whenever it can, and those are unforgeable by construction: a row holds the session id we created. But a `payment_intent.*` event whose intent we have not bound yet carries no id we know, so the command falls back to the `tokevo_deposit_id` METADATA and reads the deposit directly. Everything after that fallback compared the payload against the row it had just selected using the payload — so the checks that remained were amount, currency and livemode, and all three are values an attacker chooses.

Concretely: another product on the same Stripe account — or a webhook secret paired with an API key from a DIFFERENT account, which the boot band check cannot detect because a band is not an account identity — can put our deposit id in its own object's metadata, charge the matching amount in the matching currency in the matching band, and have us credit a payment we will never receive.

\# Why an HMAC and not a lookup

There is nothing to look up. The premise of the fallback is that we hold no provider id for this object, so the only evidence available is what the object itself carries — and evidence a caller can write is not evidence. An HMAC over the tuple, keyed by a server secret, is a value only this service can produce and any holder of the secret can check, with no round trip and no new table.

The tuple is (deposit id, subject id, gross minor, quote version). Every member is immutable on the deposit, so the tag is DETERMINISTIC — which is required, not merely convenient: a Stripe idempotency key is bound to the request BODY, so a re-drive of a crashed session create must produce a byte-identical body, and a random or time-dependent tag would make every recovery fail with an idempotency error.

Including the gross and the quote version is what makes the tag say more than "this deposit exists": a tag minted for a $5 purchase does not authenticate a $500 one, and a tag minted under one fee schedule does not authenticate a re-quote under another.

\# It is a SECOND line, never the first

A verified binding does not by itself authorise a credit. The metadata-only path also re-reads the object through the configured Stripe credential — which is what proves the money is in OUR account rather than in a lookalike one — and only then applies the ordinary exact-equality verification. The binding answers "was this object created by us for this deposit"; the re-read answers "is the money really here"; neither answers the other.

### `DepositBindingVersion`

DepositBindingVersion namespaces the tag so a future change to the tuple is a new version rather than a silent reinterpretation of old tags.

### `BindingMetadataKey`

BindingMetadataKey is the provider-metadata key the tag travels in.

### `minBindingSecretLen`

minBindingSecretLen is the floor for a binding secret. 32 characters, the same floor the service tokens use: below that a secret is guessable, and on this surface the secret is the only thing standing between a foreign object and a credit.

### `DepositBinding`

DepositBinding is the tuple a tag authenticates. Every field comes from the deposit row, never from a payload.

### `DepositBinding.QuoteVersion`

QuoteVersion is the fee schedule the quote came from. It is the "quote version" the review asked for: re-rating a deposit under a different schedule is exactly what LG-27's snapshot forbids, and a tag that ignored the schedule would authenticate a re-quote.

### `DepositBinding.Message`

Message is the canonical, length-prefixed encoding the HMAC covers.

Length-prefixed rather than delimiter-joined for the reason [HashPurchaseRequest] gives: a delimiter lets two different field splits produce one string, which for a MAC means one tag authenticating two tuples.

### `DepositBinder`

DepositBinder mints and verifies binding tags.

The zero value is DISABLED and says so, which is what a deployment with no configured secret gets: metadata-only recovery is refused, and every other path — resolution through our own unique provider ids, the reconcile read — keeps working. That is the same presence-gates-the-surface shape the webhook secret has, applied to a narrower surface: no secret, no metadata-only recovery, rather than no deposits at all.

### `DepositBinder.secrets`

secrets[0] mints; every entry verifies. A list rather than one value so a rotation can be deployed in two steps — add the new secret second, promote it to first, drop the old one — instead of atomically, which is not a thing a fleet can do.

### `NewDepositBinder`

NewDepositBinder builds a binder from the configured secrets. An empty list is a disabled binder and NOT an error; a short secret is an error, because a secret nobody can rely on is worse than none at all (it looks configured).

### `DepositBinder.Enabled`

Enabled reports whether a tag can be minted and verified.

### `DepositBinder.Sign`

Sign returns the tag for a binding, or "" when the binder is disabled.

An empty tag is written to the provider as an absent metadata key rather than as an empty value, so a deployment that later enables binding can tell "minted before binding existed" from "minted with a tag".

### `DepositBinder.Verify`

Verify checks a presented tag against every configured secret, in constant time per candidate.

It fails closed on a disabled binder and on an empty presented tag. The second case is the one that matters: an object carrying no tag at all is exactly what a foreign product's object looks like, and "absent" must not read as "not required" the way an absent provider id legitimately does elsewhere.

### `BindingOf`

BindingOf is the tuple for a deposit, so the mint site and the verify site cannot disagree about which fields go in.

### `ErrUnboundProviderObject`

ErrUnboundProviderObject is the refusal a metadata-only recovery gets when it cannot prove the object is ours.

It is TERMINAL: the payload will carry the same (missing or wrong) tag on every redelivery, so retrying is not a recovery path. It pages, because the two ways to reach it are a genuine cross-product attempt and a misconfigured secret, and both need a human — the first immediately, the second before the next legitimate late payment is refused.

## capability.go

Capability tokens for the redirect leg — the donor's `confirmtoken.go` pattern, with the one thing it was missing.

\# What the donor does, and why it is right

The donor mints 32 random bytes, returns them once, and stores only a SHA-256 hash on the row (confirmtoken.go:32-44). There is no HMAC, no JWT and no claims. That looks under-engineered and is not:

- 256 bits of entropy means there is no dictionary or brute-force surface, so an unkeyed hash is sufficient. A keyed MAC would add a secret to rotate for no gain.
- a token that carries no claims cannot be trusted to describe itself. Verification reads the ROW, so the authority is always the database — a self-describing token is authoritative about its own subject, which is precisely what you do not want on a link a customer's browser follows.
- hash-at-rest means a database dump does not hand out live capabilities.

\# The one thing added

An explicit EXPIRY. The donor's token is valid for the lifetime of the row (its own doc admits the practical window closes on settlement rather than on time), so a link mailed to a customer stays live indefinitely. A capability with no time bound is one that outlives every reason it existed, and the fix is one column.

\# Why the redirect leg needs a capability at all

Stripe sends the customer's BROWSER back to us as a top-level navigation, so there is no Authorization header and no delegation JWT — the route is outside the identity group by necessity, not by preference. Without a capability the only alternative is an unauthenticated route keyed on the deposit id, which would let anyone enumerate deposits. The capability makes "you were sent here by the checkout we created" the credential.

### `CapabilityTokenBytes`

CapabilityTokenBytes is the entropy of a minted token. 32 bytes, matching the donor, which is well past any brute-force horizon for a value that is also time-bounded.

### `NewCapabilityToken`

NewCapabilityToken mints a token and returns (plaintext, hash).

The plaintext is returned exactly once, to be embedded in the checkout return URL; only the hash is ever persisted.

- `token = base64.RawURLEncoding.EncodeToString(b)`: RawURLEncoding: the token travels in a query parameter, so it must survive URL encoding unchanged. Padding would be percent-encoded by some clients and not others, which turns a comparison failure into an intermittent one.

### `HashCapabilityToken`

HashCapabilityToken is the at-rest form: lowercase hex SHA-256, 64 chars, matching the column's length CHECK.

### `VerifyCapabilityToken`

VerifyCapabilityToken checks a presented token against a stored hash and an expiry.

It FAILS CLOSED on an empty stored hash, an empty presented token and an absent expiry. The donor's version fails closed on the first two (confirmtoken.go:52-54) for a concrete reason: a row whose token was never minted, or whose mint failed, has an empty hash, and a comparison that accepted it would accept anything. The absent expiry is the same argument applied to the column this version adds.

The comparison is constant-time over fixed-length digests, so neither the stored hash nor its length leaks through timing.

### `errInvalidCapability`

errInvalidCapability is ONE refusal for every failure mode: no token, wrong token, expired token, no deposit.

Distinguishing them would build an existence oracle over deposit ids on an unauthenticated route — the donor makes the same choice explicitly (addfunds.go:304-313 returns an identical "Transaction not found" for a missing row and a bad token).

## correction.go

### `CorrectionState`

CorrectionState is the durable, billing-OWNED baseline for one charge's correction history (AT-37f).

Every figure the direction and the deltas depend on lives here and is read inside the transaction that applies the evidence. None of it is accepted from the caller: a caller that under-reports the prior booked loss gets the loss booked twice, one that over-reports it suppresses a real loss, and a "replay" test that varies the prior fields is not exercising a replay at all — it is describing two different corrections.

### `CorrectionState.Version`

Version is the compare-and-set token (AT-37j rule 3). A fresh result may only be committed against the exact version it was derived from; two workers deriving from the same state otherwise both compute deltas against the same baseline, and the second commit silently overwrites the first — booking one of the two losses and discarding the other, while both obligations were already emitted.

### `CorrectionState.Applied`

Applied is the stored result per evidence id, WITHIN this charge (AT-37g). The normative idempotency key is the PAIR (charge_event_id, evidence_id), which is why this is per-charge: demanding global evidence-id uniqueness would make two providers numbering evidence independently collide across unrelated charges, and every such collision would surface as a spurious conflict on a perfectly valid correction.

### `CorrectionResult`

CorrectionResult is the stored, immutable outcome of applying one piece of evidence, written atomically with its obligations.

### `CorrectionResult.StateVersion`

StateVersion is the CorrectionState.Version this result was derived FROM.

### `LateEvidence`

LateEvidence is the ASSERTION a correction makes: which charge, and what the rated cost really was. It deliberately carries no baselines and no prior state (AT-37f).

### `LateEvidence.EvidenceID`

EvidenceID is the immutable idempotency key. Evidence arrives more than once; without a key a redelivery books its loss or credit a second time.

### `LateEvidence.LossKind`

LossKind and LossAmount classify the CUMULATIVE loss the record asserts. They are checked against the figure derived from owned state, so a caller cannot assert a classification the arithmetic does not support.

### `CorrectionOutcome`

CorrectionOutcome is the protocol answer for one submission.

### `CorrectionOutcome.Stored`

Stored is true when the answer came from the applied-evidence store rather than from a fresh computation.

### `ApplyLateEvidence`

ApplyLateEvidence derives and commits one piece of evidence under ONE read of the state, which is how AT-37j's five rules are satisfied together:

1. an already-applied result is an unconditional NO-OP (a replay must not rewind the cumulative totals from a later correction back to an earlier one, which is real un-booking of real platform loss with no ReduceBookedLoss effect to account for it);
2. a divergent overwrite of a stored evidence id is refused;
3. a fresh result may only commit against the version it was derived from;
4. the committed totals are RE-DERIVED, not trusted (a fabricated total paired with a matching fabricated obligation is self-consistent and would otherwise pass every delta check);
5. the change in totals must equal the emitted obligations exactly, INCLUDING the non-monetary ones — a dropped breaker trip leaves a mispriced route serving, and a dropped alert books a loss no human is told about.

It delegates to the projection rather than reimplementing AT-37h's four equations, because the direction of a revision on a CAPPED settlement is the exact place this arithmetic is easy to get wrong (AT-37a: direction is measured against the settled RATED amount, not the settled charge).

- `applied := make(map[string]CorrectionResult, len(next.Applied))`: Only the committed halves of the state are projected back. The Applied map is rebuilt from the same source so a caller cannot end up holding a state whose map and whose totals came from different reads.

### `PlanDownwardCorrection`

PlanDownwardCorrection allocates a customer credit back across the lots the original charge consumed, in REVERSE of the STORED allocation order, capped per lot at that lot's uncorrected allocation for this charge (LG-18, LG-19).

The cap is CUMULATIVE: prior corrections against the same charge are subtracted per lot and in total before this one allocates. Evidence genuinely does arrive twice, so two successive downward corrections restoring more than was ever charged is a reachable bug rather than a theoretical one.

`unavailable` is LG-14a's explicit availability input. Which lots are still available is a fact about CURRENT wallet state, so the planner cannot infer it — an unavailable lot's share is redirected to a replacement grant, and per-lot exactness (LG-I9) survives the redirect because it is asserted over `restored_in_place + redirected_to_replacement`.

### `ChargeAllocation`

ChargeAllocation is one lot's share of an original charge, in the order the charge actually consumed the lots (LG-18a: STORED with the charge, never recomputed).

### `CorrectionAllocation`

CorrectionAllocation is one lot's share of a downward correction.

### `CorrectionAllocation.ToReplacementGrant`

ToReplacementGrant is LG-14's redirect: the original lot is expired, refunded or revoked, so the restoration becomes a correction_credit grant. The customer must not lose money because our correction was late.

## debt.go

### `DebtSource`

DebtSource is one OBLIGATION. Debt is an explicit account with provenance (LG-5), not a recomputation from a negative balance: a derivation cannot tell "a chargeback created a debt of $30" from "an accounting artefact made the balance negative", so it cannot tell a won dispute what to reverse, and it loses the repayment provenance LG-13 needs.

### `DebtSource.IncurredAt`

IncurredAt drives LG-11a's repayment order. The oldest obligation is repaid first because it is closest to a write-off deadline and is the one a dispute timeline is measured from.

### `DebtMovementKind`

DebtMovementKind carries the DIRECTION; the amount is always positive (LG-I7). A signed amount plus an unsigned kind would be two encodings of one fact, and a row where they disagreed would be unreconcilable.

### `DebtIncrease`

Re-exported so call sites read one vocabulary.

### `DebtMovement`

DebtMovement is one append-only history row.

### `DebtMovement.DepositID`

DepositID is mandatory on a repayment and forbidden elsewhere (LG-11b): LG-13 must know how much of an obligation was repaid and BY WHICH deposit, and an aggregate cannot answer either question.

### `ErrMalformedDebtMovement`

ErrMalformedDebtMovement is LG-6a: a movement with an unknown or empty kind, a non-positive amount, or a missing source id is REFUSED, not tolerated. The per-source reconciliation is keyed on debt_source_id, so a row missing it cannot be attributed to any obligation and disappears from the only check that would have caught it — the malformed row makes itself invisible.

### `DebtMovement.Validate`

Validate enforces LG-6a by delegating to the projection's own checker, so the two cannot disagree about what "malformed" means.

### `SortRepaymentOrder`

SortRepaymentOrder puts obligations in LG-11a's total order:

```text
(incurred_at ASC, debt_source_id ASC)
```

"Repay debt first" is not a single subtraction, because a wallet can owe against more than one dispute at a time. debt_source_id makes the order total so two concurrent deposits under the wallet lock produce identical plans (LG-I13).

### `RepaymentAllocation`

RepaymentAllocation is one obligation's share of a deposit.

### `DepositSplit`

DepositSplit is LG-11's split of a deposit principal.

### `DepositSplit.DebtRepaid`

DebtRepaid is `r = min(P, D)`, applied FIRST. It is also the trigger for the refund-after-debt rule (LG-22 R8 / LG-23).

### `DepositSplit.Spendable`

Spendable is `g = P - r`, the portion that becomes a grant lot.

### `DepositSplit.PerSource`

PerSource is the repayment recorded PER OBLIGATION (LG-11b), never as one aggregate against "the debt".

### `SplitDeposit`

SplitDeposit applies LG-11 and LG-11a: debt is always repaid before credit is created, oldest obligation first.

### `DebtHistory`

DebtHistory is one obligation's movement totals, for the LG-I7 / LG-I7a check.

### `DebtHistory.Net`

Net is LG-I7's `D = I - P - C`, with the two merge directions folded in: merge_in raises an obligation on the receiving wallet, merge_out clears it on the losing one.

A compensation REDUCES debt, so it belongs on the same side as a repayment. An earlier ADR draft wrote `P - C = I - D`, which is sign-wrong: it makes a compensated dispute appear to leave the account short by twice the compensation, and the natural "fix" for that failure is to stop reversing the debt — which is the actual money bug.

### `CheckDebtReconciliation`

CheckDebtReconciliation is LG-I7a: reconciliation is PER SOURCE, not only in aggregate.

An aggregate-only check is insufficient because errors cancel — two obligations recorded as 40 and 10 when the history says 30 and 20 still total 50, the aggregate passes, and LG-13 then computes the wrong compensation for BOTH disputes with the ledger identity intact throughout. The per-source check also catches an obligation repaid past zero and one declared with no history at all, neither of which is visible in a total.

- `if !h.Increases.IsPositive() && !h.MergeIn.IsPositive() {`: LG-I6: every obligation has a recorded CAUSE. A source with no increase at all nets to zero and therefore matches a zero declared balance — so the equality check alone cannot see it, and an obligation that exists with no reason is exactly what LG-13 would later try to compensate.

### `RevocationPlan`

RevocationPlan is LG-12's scoped revocation.

### `RevocationPlan.PerLot`

PerLot allocates against the lots created by the REVERSED DEPOSIT ONLY, in reverse creation order within that deposit.

### `RevocationPlan.DebtResidue`

DebtResidue is `A - Σ revoked`, which becomes outstanding_debt.

### `PlanRevocation`

PlanRevocation applies LG-12: a reversal of `amount` against a deposit allocates revocation_allocations only against that deposit's own lots, in REVERSE creation order, and the residue becomes debt.

`depositLots` MUST already be scoped to the reversed deposit. A reversal that reached another deposit's lots would destroy the provenance a won dispute needs, and would let one chargeback consume an unrelated, healthy purchase.

- `sort.SliceStable(ordered, func(i, j int) bool {`: Reverse creation order within the deposit: the newest lot the deposit created is revoked first.

## deposit.go

### `PaymentStatus`

PaymentStatus is a deposit's provider-payment aggregate.

It is ONE of four orthogonal aggregates on a deposit — the other three being the credited principal, the refunded total and the reversible exposure — and keeping them apart is what makes an out-of-order provider world representable. A single collapsed "status" column cannot say "the provider told us the session expired AND the money later settled through an async method", and that is a state Stripe can genuinely produce.

### `PaymentCreated`

PaymentCreated is the row that exists before any provider call. Plan §4.5's PENDING-before-provider: the deposit is durable before Stripe is contacted, so a crash mid-call leaves something to reconcile rather than a charge nobody recorded.

### `PaymentCheckoutCreated`

PaymentCheckoutCreated means a hosted Checkout session exists.

### `PaymentProcessing`

PaymentProcessing means the provider has the money in flight.

### `PaymentRequiresAction`

PaymentRequiresAction means the provider is waiting on the customer.

### `PaymentSucceeded`

PaymentSucceeded is terminal and ABSORBING.

### `PaymentFailed`

PaymentFailed is terminal-negative.

### `PaymentCancelled`

PaymentCancelled is terminal-negative and distinct from FAILED — the donor kept them separate (registry.go's status map) and so do we: a customer who abandoned a checkout and a card that was declined need different answers.

### `paymentStatusRank`

paymentStatusRank mirrors the SQL function of the schema exactly.

Two implementations of one ordering is deliberate, and it is the same bet ADR-0003 makes about the ledger identity: the Go copy names the rule when it refuses, the SQL copy is the one no code path can bypass, and a divergence between them is caught by a property test rather than by a customer.

- `case PaymentProcessing, PaymentRequiresAction:`: One rank, two members: Stripe moves a payment between "waiting on the customer" and "waiting on the bank" in BOTH directions, so ranking them against each other would refuse a legitimate transition about half the time.

### `PaymentStatus.IsTerminal`

IsTerminal reports whether the provider will send nothing further that could change this status. It is what stops the reconcile-until-terminal sweep.

### `PaymentStatus.Valid`

Valid reports whether the status is one this binary knows. A row carrying an unknown status is a schema newer than the code, and it must not be treated as nonterminal (which would sweep it forever) or terminal (which would abandon it).

### `CanTransition`

CanTransition reports whether `from -> to` is monotone.

Three shapes are legal and nothing else:

- a no-op. Every idempotent replay takes this branch, and it must be a legal transition rather than an error: a redelivered webhook re-asserting SUCCEEDED is the normal case, not a conflict.
- a strict rank increase.
- a swap inside the PROCESSING / REQUIRES_ACTION pair.

The consequence that matters most: SUCCEEDED (rank 4) is above the negative terminals (rank 3), so a late `payment_intent.payment_failed` arriving after a settled payment CANNOT regress it — the "no status regression" gate. The reverse direction is deliberately OPEN: a session Stripe reported as expired, which then settles through an async payment method, must be able to reach SUCCEEDED, because the money is real whatever the row said a minute ago.

### `Deposit`

Deposit is the aggregate row. Field groups match the four orthogonal aggregates plus the immutable quote snapshot.

### `Deposit.DebtRepaidAmount`

DebtRepaidAmount is LG-23's authoritative snapshot. A deposit that repaid any debt is permanently refund-ineligible, and this is the column B4b's eligibility check reads.

### `Deposit.ReversedTotal`

ReversedTotal and ReversalCompensatedTotal are B4a's reversal aggregates: what chargebacks took and what won disputes gave back.

Two MONOTONE columns rather than one signed figure, for the reason LG-2 keeps every allocation term additive — a compensation has to be visible as its own quantity rather than as a subtraction that makes the reversal it reverses unreadable.

### `Deposit.ReversibleExposure`

ReversibleExposure is generated by the database (credited − refunded − reversed + compensated): what a chargeback on this deposit could STILL take back. Read-only here for the same reason `available` has no column — two writers on one number is the drift bug this service is built to avoid.

It is the cap every reversal is planned against, and that is what makes "a dispute after a refund on the same charge" a single debit rather than two.

### `Deposit.Kind`

Kind says how the deposit was created and which provider object anchors it (P2). Immutable after CREATED.

### `Deposit.Provider`

Provider names the adapter every provider object below belongs to. Written once at claim time (MP-5) and read by every later step — the sweep, the callback, the replay, the browser's adapter choice (MP-4). Rows written before the column existed read as Stripe.

### `Deposit.Livemode`

The provider object handles, stored VERBATIM as the provider's own ids beside `provider` and looked up as (provider, id), never by id alone (MP-2). The physical columns keep their historical `stripe_*` names until the contract release; these are the provider-neutral Go names.

### `Deposit.ProviderReceiptURL`

ProviderReceiptURL, CardBrand and CardLast4 are the settled charge's receipt facts, stamped write-once by the settlement command from verified facts.

### `Deposit.CallbackTokenHash`

CallbackTokenHash is the at-rest form of the redirect capability — the plaintext was returned exactly once and is not recoverable from here. It and its expiry are the only two fields a caller needs to VERIFY a capability, which is why they travel on the aggregate rather than behind a dedicated lookup: a verification that needs a second query is one a handler is tempted to skip.

### `Deposit.ParkedAt`

ParkedAt and ParkReason are the machine's admission that it has no safe automatic action left — a crashed checkout create past the provider's idempotency retention, where a re-drive could mint a second payable session.

It is NOT a payment status: the provider has said nothing, and what happened is that we stopped asking. It is also not a manual close: a close is an operator's verdict that a deposit is finished, a park is a request for one.

### `Deposit.Nonterminal`

Nonterminal reports whether the reconcile-until-terminal sweep must keep visiting this deposit.

A manual close ends the sweep WITHOUT pretending the provider resolved anything: `payment_status` still records the provider's last word, and the close records that a human stopped asking. Collapsing the two would erase one of them, and which one you lose depends on which you overwrite.

### `DefaultTerminalGrace`

DefaultTerminalGrace is how long a negative-terminal, uncredited deposit stays visitable by the full sweep.

72 hours, and the number comes from what it has to cover: an asynchronous payment method that settles after Stripe has already reported the session failed or expired. Stripe's own async methods settle in "up to a few business days"; three days covers a Friday failure whose Monday settlement notification is lost.

It is a WINDOW rather than "forever" because the set has to be bounded to be operable. An unbounded revisit means every declined card ever is re-read from the provider until the end of time, which is a cost that grows without limit and a queue no operator can ever see the bottom of. Past the window the deposit is a data-retention question rather than a live payment, and the ops surface plus the audit trail are what answer it.

### `Deposit.InTerminalGrace`

InTerminalGrace reports whether a deposit the provider has already refused is still worth asking about (the reconcile-until-terminal, applied to the transition the monotone rank exists to PERMIT).

\# The hole this closes

`CanTransition` allows FAILED/CANCELLED -> SUCCEEDED deliberately: a payment Stripe reported as declined can be retried and settle, and a session Stripe reported as expired can settle through an async method. But every reconcile query excluded the negative terminals outright, and the success callback reconciled only [Deposit.Nonterminal] deposits — so the ONLY thing that could ever act on that permission was a webhook. The sequence that loses money is then three ordinary events:

1. an out-of-order `payment_intent.payment_failed` arrives and the deposit goes FAILED;
2. the payment actually settles at Stripe;
3. the success webhook is lost — a deploy, a 5xx past Stripe's retry budget, an endpoint reconfigured in the dashboard.

Stripe has the money, the row says FAILED, and nothing asks again. Every other failure mode in B3 self-heals through the sweep; this one was the sweep's own blind spot.

Only UNCREDITED deposits qualify: a credited one is already resolved, and a refund or dispute on it is B4's aggregate, not a reconcile.

- `return false`: SUCCEEDED is absorbing and everything else is nonterminal, so neither belongs to the grace set.
- `return now.Sub(d.PaymentStatusAt) < grace`: Measured from `payment_status_at` — when the provider said no — rather than from `created_at`. A deposit that failed on day six of a long checkout gets the same window as one that failed immediately, because what the window bounds is how long a LATE SETTLEMENT can arrive after the refusal.

### `Deposit.Parked`

Parked reports whether the machine has handed this deposit to an operator.

### `Deposit.HasProviderObject`

HasProviderObject reports whether the deposit owns something the provider can be asked about: a hosted session or a payment intent. A deposit with neither is one whose create crashed before the provider answered, and it is the only state a re-drive is for.

### `AnchorKind`

AnchorKind says which provider object a deposit is READ through.

### `AnchorNone`

AnchorNone is a deposit with no provider object yet.

### `AnchorSession`

AnchorSession is a hosted session, read through the provider's session endpoint (Stripe Checkout).

### `AnchorPaymentIntent`

AnchorPaymentIntent is a payment intent, read through the provider's intent endpoint.

### `DepositAnchor`

DepositAnchor is the (kind, id) the read-side helpers consult.

### `Deposit.Anchor`

Anchor names the provider object this deposit is read through, from the ROW's bound ids rather than from its kind.

`DepositKind` stays the immutable OPERATION type — it chooses the request shape before any provider object exists and the decoder on a re-drive. What changed is that the read side stops consulting the kind: a hosted-page deposit on a provider with no session object (Airwallex) is anchored on an intent and is read through the intent, exactly as an Elements deposit is. The session is preferred when both are bound because it is the object the deposit was created as, and a session read expands its intent anyway.

### `Deposit.AnchoredOnPaymentIntent`

AnchoredOnPaymentIntent reports whether the deposit's provider object is an intent rather than a session — by the ROW, so a hosted-page deposit that has only an intent counts (see [Deposit.Anchor]).

### `Deposit.NeedsReconcile`

NeedsReconcile is the union the sweep and the redirect callback both ask about: still nonterminal, or terminal-negative and inside the grace window — and not parked.

A parked deposit is excluded from every AUTOMATIC path on purpose. Leaving it in meant each sweep re-made the same unsafe decision, logged the same page and moved no closer to a resolution: an alert that fires every fifteen minutes for a state only a human can change is an alert that gets filtered. The operator re-read action ignores this predicate, which is what makes parking a queue rather than a grave.

### `Deposit.DisplayStatus`

DisplayStatus is the DERIVED status a UI or support tool shows. It is derived rather than stored, because a stored display status is a fifth aggregate that can disagree with the four real ones.

- `case d.CreditedPrincipal.IsPositive() && d.ReversedTotal.IsPositive() &&`: B4a: a chargeback is not a refund and must not read as one. The customer did not ask for this money back, the wallet may be in debt because of it, and support needs to see the difference at a glance.

  The comparison is on the NET reversal, so a won dispute — whose compensation restored the lots — reads as `credited` again rather than leaving a permanent mark on a deposit whose money is ours after all.
- `return "paid_pending_credit"`: Paid but not yet credited: the settlement command has not run or is mid-flight. It is a REAL state and it is visible on purpose — hiding it behind "credited" is how a stuck settlement goes unnoticed.

### `ErrDepositTransition`

ErrDepositTransition is the refusal a non-monotone transition produces.

### `Deposit.ProvenanceConflict`

ProvenanceConflict returns the refusal when any PRESENT identifier in `facts` names a different provider object than the one this deposit is already bound to, or nil when they agree (or when either side is absent).

It lives on the aggregate rather than in a caller because it has to be applied in two places that cannot see each other: the application layer, which refuses early and says so in a log, and the STORE, which re-applies it under the deposit's row lock. Two copies of a comparison this consequential would be two chances to compare a different set of fields.

The provider row relies on `d.Provider` being populated, which the store guarantees (NOT NULL DEFAULT 'stripe' in the schema, and scanDeposit refuses an unknown name): a Deposit built by hand with an empty Provider — as a test fixture might — skips the cross-provider comparison, so fixtures that mean to exercise it must set Provider.

Present-and-disagreeing only. An ABSENT id is "this payload did not carry that field", which is normal — a `payment_intent.*` event has no session, a session event has no charge — and an unbound column is the same case from the other side. Refusing on absence would refuse legitimate events and would also block the late-id fill a replay legitimately performs.

- `{"payment provider", string(facts.Provider), string(d.Provider)},`: The PROVIDER first (MP-4): facts from one provider naming another provider's deposit are somebody else's object however the ids look.

### `ErrProviderProvenanceConflict`

ErrProviderProvenanceConflict is the ONE refusal for "these facts describe a different provider object than this deposit is bound to".

Terminal and paging. The same facts will say the same thing on every retry, so waiting is not a recovery path, and the two ways to reach it both need a human now: a foreign object claiming our deposit, or TWO REAL PAYMENTS for one purchase — of which we would be crediting one and silently ignoring the other. The second is the reason this cannot be a warning.

### `ErrUnconfirmablePayment`

ErrUnconfirmablePayment is the refusal a settlement gets when it cannot check the provider's CURRENT state for itself.

Every path that settles a stored paid claim re-reads the provider object the deposit already owns, because a stored payload says what was true once and a credit is write-once. When there is no such object — a deposit whose session was never recorded, or an attribution that only ever had caller-writable metadata to go on — there is nothing to re-read, and the honest answer is a refusal rather than a credit on the strength of bytes.

Terminal and paging: the payload will not change, and the two ways to get here are a foreign object claiming our deposit and a deposit whose provider state we genuinely lost. Both need a human.

### `ErrDepositNotFound`

ErrDepositNotFound is the 404 for an unknown deposit id.

## depositgauges.go

### `DepositGaugeReader`

DepositGaugeReader answers the deposit sweep's alert signals as AGGREGATES.

It is a port of its own, separate from [DepositStore], for the reason [DisputeStore] and [RefundStore] are separate: the sweep's fakes implement the store interface in full, and a gauge query has no business being one of the methods they have to satisfy. The scanner discovers it with a type assertion and keeps its old page-derived behaviour when a store does not implement it.

The reason it exists at all is that the figures CANNOT come from the sweep's own page. The page is LIMITed and ordered by backoff deadline; a per-deposit exponential backoff means the oldest deposit has failed the most times and so carries the largest deadline, so under a backlog the oldest rows are precisely the ones the page does not contain. The age gauge then reports the age of the newest nonterminal deposits, which is the opposite of what it is for. Both existing gauge readers in this package learned the same lesson from the other side — a count taken off a capped listing stops growing at the cap and reports a healthy number for an unhealthy backlog.

### `DepositGaugeSnapshot`

DepositGaugeSnapshot is the deposit alert signal, taken as an aggregate.

The two pairs PARTITION the deposits that are not finished, and both have to be alerted on to cover the set:

- the NONTERMINAL pair is what the machine is still working on. The sweep will visit these again; a rising age means the provider is not answering or our own reconcile is failing.
- the PARKED pair is what the machine has given up on. No sweep will visit these again, by design — parking exists so that a condition only a person can resolve stops re-firing an alert every fifteen minutes — but before this snapshot existed, parking also removed a deposit from every gauge and every alert. The one deposit guaranteed to need a human was the one nothing counted, and a customer whose payment sat in that queue was invisible.

A manually closed deposit is in NEITHER: a close is an operator's verdict that the deposit is finished, so it leaves the parked count even though `parked_at` is still set. That is what makes the parked gauge a QUEUE rather than a monotonically rising total of everything that ever needed attention.

### `DepositGaugeSnapshot.Nonterminal`

Nonterminal counts deposits the provider has not had its last word on, with no LIMIT applied. Parked and manually closed rows are excluded.

### `DepositGaugeSnapshot.OldestCreatedAt`

OldestCreatedAt is the creation time of the oldest such deposit, or zero when there is none. Creation time rather than a status timestamp because the question the alert asks is how long the customer has been waiting.

### `DepositGaugeSnapshot.Parked`

Parked counts deposits handed to an operator and not since closed.

### `DepositGaugeSnapshot.OldestParkedAt`

OldestParkedAt is when the oldest still-parked deposit was PARKED, or zero when none is. Measured from the park rather than from creation because this pair answers "how long has a payment been waiting for a person", and the wait begins when the machine stopped trying.

## depositports.go

### `DepositStore`

DepositStore is the persistence port for B3's tables.

It is a SEPARATE interface from [Store] rather than more methods on it, for two reasons that both matter at review time: [Store] is the closed set of LG-20 typed money operations and adding provider bookkeeping to it would blur what "closed set" means, and the deposit flow's collaborator can then be faked in a test without standing up the whole authorization protocol. The same concrete type implements both.

SettleDeposit is the one method that spans both: it is a money operation and a provider-bookkeeping operation in one transaction, and it lives here because its idempotency key is the deposit.

### `DepositStore.ActiveFeeSchedule`

ActiveFeeSchedule returns the schedule effective at `at` for `currency`, preferring the tier row for the subject's kind (`personal` or `organization`, P2) over the `any` fallback. A currency with no covering schedule is a REFUSAL, never a default: pricing a purchase against an invented schedule is exactly the silent fallback the design forbids.

### `DepositStore.EnsureProviderCustomer`

EnsureProviderCustomer binds a provider customer id to a wallet, once PER PROVIDER (MP-2: a wallet that bought through Stripe and later saves a card with Airwallex has one customer per provider).

The binding's create is invoked ONLY while this call holds the wallet's customer lock and only when the wallet has no customer at that provider yet, which is what "serialized per-wallet customer creation" means concretely. The request material is persisted BEFORE the call and the recovery rule applies (see [CustomerBinding]). It returns the bound id and whether this call was the one that created it.

### `DepositStore.CreatePurchase`

CreatePurchase claims the client key and writes the deposit in ONE transaction, before any provider call.

`replayed` is true when the key was already used with an equal request hash, in which case the returned rows are the stored ones. An unequal hash is ErrPurchaseKeyConflict.

### `DepositStore.StampPurchaseResponse`

StampPurchaseResponse records the answer the first caller got, once.

### `DepositStore.AdvanceDeposit`

AdvanceDeposit applies a monotone payment-status transition and stamps provider ids. It is a CONDITIONAL update: a losing racer, or a transition the monotone rule refuses, changes nothing and says so.

### `DepositStore.SettleDeposit`

SettleDeposit is the settlement command's effect. It credits the principal through the SAME `deposit_credit` / `debt_repayment` path B2 owns (LG-9, LG-11) and stamps the deposit row in the SAME transaction, so the ledger and the row cannot disagree even across a crash.

### `DepositStore.ListNonterminalDeposits`

ListNonterminalDeposits is the reconcile sweep's and the ops surface's query. `dueBefore` zero means "every nonterminal deposit regardless of backoff" — the full sweep; a non-zero value is the responsive short scan.

### `DepositStore.ListDepositsBySubject`

ListDepositsBySubject is the CALLER-facing purchase history: every deposit belonging to one billing subject, newest first, keyset-paginated.

It is a separate query from ListNonterminalDeposits rather than a widening of it, deliberately. That one answers an operator's question — "what does the sweep still have to ask the provider about" — and its predicate is the sweep's eligibility rule, which excludes terminal deposits outside the grace window. That is most of a real purchase history. Reusing it would have made "your purchases" mean "your purchases the reconciler still cares about": a list that is emptiest exactly when everything has worked.

The subject is not one predicate among several. It is the query's own required field, because PB-5 makes a caller-selectable payer a spoof and a scoping rule that lives beside optional filters is one an future option can be written past.

### `DepositStore.CloseDepositManually`

CloseDepositManually is the audited operator verdict.

### `DepositStore.ParkDeposit`

ParkDeposit hands a deposit to an operator: the machine has no safe automatic action left. `parkedNow` is false when it was already parked, which is what keeps the alert an EVENT rather than a per-pass repetition.

### `DepositStore.RecordOperatorReconcile`

RecordOperatorReconcile audits an operator's "re-read the provider now" action and returns the row the caller should then reconcile. It does not un-park; see OperatorReconcileCommand.

It is the recovery path for the two states the machine deliberately will not resolve on its own: a parked deposit, and a payment that settled after its grace window closed. A manual close is NOT that path — closing records that a human stopped asking, credits nothing, and turns a recoverable payment into an abandoned one with paperwork.

### `DepositStore.RecordReconcileOutcome`

RecordReconcileOutcome advances the per-deposit backoff.

### `DepositStore.InsertInboxEvent`

InsertInboxEvent stores a verified event. `duplicate` is true when the provider event id was already present — the normal redelivery case, and not an error.

### `DepositStore.ClaimInboxEvents`

ClaimInboxEvents takes a renewable lease on up to `limit` due events.

### `DepositStore.FinishInboxEvent`

FinishInboxEvent marks a claimed event processed.

It takes the CLAIM rather than the event id, and the claim is a fencing token: a worker whose lease expired mid-flight must not clear the claim of the worker (or the operator replay) that holds the event now. A fenced-out caller gets ErrInboxClaimFenced and has changed nothing.

The OUTCOME is mandatory, which is deliberate: there is no way to finish an event without saying what was done with it, so an event that produced no settlement command still leaves a record of why.

### `DepositStore.FailInboxEvent`

FailInboxEvent records a retryable failure and schedules the next attempt. Fenced on the same claim, for the same reason: a stale worker's failure must not overwrite an operator's replay with a backoff.

`blockedOnDepositID` names the deposit whose unresolved question this event is waiting on, or is empty for an ordinary failure — in which case it CLEARS any previous wait, so an event that was deferred and now fails for another reason is no longer woken by a verdict.

### `DepositStore.InboxBacklog`

InboxBacklog counts every unprocessed event received at or before `cutoff` and returns when the oldest arrived (zero when there is none).

### `DepositStore.ListInboxEvents`

ListInboxEvents backs the ops surface.

### `DepositStore.ReplayInboxEvent`

ReplayInboxEvent re-opens a non-processed event for immediate reprocessing and audits the action. Idempotent by construction: the command it re-triggers is keyed on the deposit, so re-running it cannot double-credit. ReplayInboxEvent re-opens a non-processed event. `onBehalfOf` is the human the operator acts for (empty when none was named); it is recorded beside the actor, never as it.

### `CustomerBinding`

CustomerBinding is what a provider customer create needs persisted and how it is recovered (MP-10).

The bind writes a `creating` row with the request, the key and `attempts = 0` BEFORE the call, and `bound` with the id after it. An ambiguous result leaves `creating`; the next attempt first asks the provider (Lookup) and adopts a customer it finds, else re-presents the persisted body under the same key. Neither moves money — a duplicate customer is an orphan object at the provider, not a charge — which is why the recovery may retry where a deposit's may not. After [CustomerBindAttempts] attempts outside the provider's documented idempotency window the row is PARKED and the provider's purchase surface answers 503 until an operator supplies the id.

### `CustomerBinding.Create`

Create presents `request` — the PERSISTED body the store hands back, which on a retry is the first attempt's bytes, never a rebuilt one — under the persisted key and returns the provider's customer id.

### `CustomerBinding.Lookup`

Lookup asks the provider for a customer carrying our binding (by merchant customer id), for a retry after an ambiguous result. Optional: nil when the provider has no such query.

### `CustomerBinding.Request`

Request is the request body material, persisted before the first call and replayed VERBATIM by every retry.

### `CustomerBinding.IdempotencyKey`

IdempotencyKey is the persisted key; IdempotencyKeySent is the key as the adapter presents it when its limit is shorter than ours (empty when the key is sent unchanged).

### `CustomerBinding.Policy`

Policy is the provider's idempotency contract. Inside a DOCUMENTED window a retry is a replay and never parks (Stripe keeps behaving as it did); outside one the attempt bound applies.

### `CustomerBindAttempts`

CustomerBindAttempts is the bound on ambiguous customer creates before the binding is parked.

### `ErrProviderCustomerParked`

ErrProviderCustomerParked is the 503 a purchase gets while a wallet's customer binding at a provider is parked for an operator.

### `CreatePurchaseCommand`

CreatePurchaseCommand is the one-transaction claim-and-create.

### `CreatePurchaseCommand.DepositID`

DepositID is generated by the caller so the provider idempotency key can be derived before the row exists. It is a UUID, so a caller cannot collide with an existing deposit.

### `CreatePurchaseCommand.Provider`

Provider is the adapter this purchase is created on (MP-5), persisted at claim time and read by every later step.

### `CreatePurchaseCommand.ProviderIdempotencyKeySent`

ProviderIdempotencyKeySent is the key as the adapter presents it (MP-10), empty when unchanged.

### `CreatePurchaseCommand.ProviderRequest`

ProviderRequest is the EXACT provider request body material this deposit's first provider call will use, written in this transaction — before that call happens — and replayed verbatim by every re-drive.

A provider idempotency key is bound to the request BODY, so a retry whose body differs by one character is rejected outright. Recomputing the body on retry guaranteed a difference (its `expires_at` came from the retrying process's clock), and it failed in exactly the case the key exists for: the first create succeeded and its response was lost.

### `CreatePurchaseCommand.Kind`

Kind is the deposit's kind (P2). Empty means Checkout, the B3 default.

### `PurchaseResult`

PurchaseResult reports the claim outcome.

### `PurchaseResult.Replayed`

Replayed is true when the client key was already used with an equal request. The caller must then answer from Operation.Response rather than contacting the provider again.

### `AdvanceDepositCommand`

AdvanceDepositCommand is a conditional, monotone status transition plus provider-id stamping. Every id field is optional; an empty string leaves the stored value alone (and the database refuses a rebind outright).

### `AdvanceDepositCommand.From`

From, when set, makes the update a compare-and-set on the current status. Used by the checkout leg, which must not overwrite a status a webhook has already advanced past while the create call was in flight.

### `AdvanceDepositCommand.FailureCode`

There is deliberately NO charge or balance-transaction id here.

Those two are the settled payment's own provenance — the charge is the money movement and the balance transaction is its line in Stripe's payout ledger — so they are bound ONLY by the settlement command, from the facts it verified. A status transition is by definition a path where no credit was verified, and a field that let one stamp a charge id would let a failure event, a processing notice or a cancellation write the provenance of a payment nobody checked. The columns are write-once, so the first such write would also be the last.

### `AdvanceDepositCommand.ClearPark`

ClearPark lifts `parked_at` with the transition. Only two callers may set it, and both act on EVIDENCE: the operator's reconcile binding a verified candidate intent (binding is what lets the abandonment path cancel it and a later payment be credited), and a re-read that found the provider's own terminal verdict, after which there is nothing left for a human to decide. A settlement clears the park on its own.

### `AdvanceDepositCommand.PaymentIDMustAgree`

PaymentIDMustAgree makes the write conditional on the row's payment intent being unbound or equal to ProviderPaymentID, IN THE SAME STATEMENT as the transition and ClearPark: a candidate intent that verified but loses to one bound first must change NOTHING — not the status, not the park. Without it the coalesce keeps the first id while the rest of the update lands, and a refusal issued afterwards describes a change that already happened. Set by the operator's candidate-intent bind.

### `SettleDepositCommand`

SettleDepositCommand credits a verified payment.

It carries NO amount. The principal comes from the deposit's own immutable quote snapshot, read inside the transaction — AT-37f's reasoning applied to a deposit: a caller that can supply the credited amount can supply a different one, and the whole point of verifying against the quote is defeated by then crediting the caller's number.

### `SettleDepositCommand.Verified`

Verified is the provider evidence, already checked against the deposit by the settlement command. It is recorded, not trusted for arithmetic.

There is deliberately NO clock on this command: the store stamps the settlement from its own clock AFTER taking the wallet lock, so the caller cannot back-date or forward-date a credit. A `Now` field was here and was never read; it suggested the caller controlled settlement timing, which it must not.

### `SettleDepositResult`

SettleDepositResult reports the LG-11 split and whether this call was the one that applied it.

### `SettleDepositResult.Duplicate`

Duplicate is true when the deposit was already credited, in which case the figures above are the STORED ones. This is the exactly-once guarantee surfacing: it comes from LG-7's effect uniqueness, not from the inbox.

### `ProviderPaymentFacts`

ProviderPaymentFacts is what a verified provider payment asserts.

Every field is compared for EXACT equality against the deposit before any credit ("verify authoritative paid status + exact amount/currency/livemode/deposit-id/org metadata"). It is a struct rather than loose arguments so a new field cannot be added to the extractor and silently left out of the comparison.

### `ProviderPaymentFacts.Provider`

Provider is the adapter these facts came from. Compared against the deposit's provider before anything else: facts from one provider about another provider's deposit have no innocent reading.

### `ProviderPaymentFacts.Paid`

Paid is the AUTHORITATIVE paid status, not the session's completion. A `checkout.session.completed` with `payment_status = unpaid` sets this false and must not credit.

### `ProviderPaymentFacts.Binding`

Binding is the HMAC product binding the object carries in its metadata (see [DepositBinder]). It is the ONLY field in this struct a foreign caller cannot choose, which is why the metadata-only recovery path requires it and the provider-id paths do not need it.

### `ProviderPaymentFacts.AmountRefundedMinor`

AmountRefundedMinor and Disputed are the CURRENT state of the money, and they exist because "was paid" and "is still paid" are different questions.

A Checkout session's `payment_status` stays `paid` after a refund and after a dispute, so a stored payload — or a session read — asserting `paid` says nothing about whether the money is still ours. Any credit that rests on a re-read (a metadata-only recovery, an operator replay) checks these, and a non-zero refund or a live dispute refuses.

They are populated only by a read that expands the charge. A webhook payload leaves them zero, which is why they are checked on the paths that re-read rather than treated as a blanket gate.

### `ProviderPaymentFacts.ReceiptURL`

ReceiptURL, CardBrand and CardLast4 are the charge's receipt facts (P2). Populated only by a read that expands the charge, like the two above, and RECORDED by the settlement rather than compared: they are display facts, not identity.

### `ProviderPaymentFacts.Source`

Source names the event type or the reconcile read the facts came from, for the audit trail.

### `ProviderPaymentFacts.Status`

Status is the provider's own view of this payment, already mapped out of the provider's vocabulary by the bridge.

It carries the fact `Paid` cannot: an EXPIRED-and-unpaid session is a terminal verdict, and without it the reconcile sweep can only ever conclude "not paid yet". That would leave every abandoned checkout — the most common non-success outcome there is — nonterminal forever, swept indefinitely and resolvable only by an operator closing it by hand, unless a `checkout.session.expired` webhook happened to arrive.

It is a HINT for the status transition and is deliberately NOT consulted by the credit verification: a provider that claimed SUCCEEDED here must still satisfy every exact-equality check on the money before anything is credited. Empty means the source carried no usable status.

### `ParkDepositCommand`

ParkDepositCommand takes a deposit out of every automatic path.

### `ParkDepositCommand.Reason`

Reason is stored on the row and is what an operator reads first. It is mandatory: a park with no reason is a deposit nobody can act on.

### `OperatorReconcileCommand`

OperatorReconcileCommand is the audited "re-read the provider now" REQUEST.

It records the attempt and nothing else. In particular it does NOT un-park: every automatic park happens to a deposit with no recorded session, so un-parking to attempt a read would refuse for the reason the deposit was parked and then hand the row back to a sweep that re-parks and re-pages it. The park is left until the evidence changes, and the only thing that changes it — a verified session — is bound, un-parked and credited in one transaction by the settlement.

### `OperatorReconcileCommand.OnBehalfOf`

OnBehalfOf is the human the operator acts for — descriptive, recorded in its own audit column, never the actor. Empty when none was named.

### `OperatorReconcileCommand.CandidateSessionID`

CandidateSessionID is the provider session the operator found during review, recorded in the audit detail so the attempt is reconstructable — including a wrong one, which is the case worth being able to look up.

### `OperatorReconcileCommand.CandidatePaymentIntentID`

CandidatePaymentIntentID is the same for a provider with no session object : the intent the operator found, recorded whether or not it verified.

### `CloseDepositCommand`

CloseDepositCommand is the operator's terminal verdict on a deposit the provider will never resolve.

It is audited (`billing_ops_audit`) and it does NOT touch payment_status: the status keeps recording the provider's last word and the close records that a human stopped the sweep. It also refuses to close a deposit that has been credited — a credited deposit is already resolved, and "closing" it would put an operator's note on a settled payment.

### `CloseDepositCommand.OnBehalfOf`

OnBehalfOf is the human the operator acts for — descriptive, recorded in its own audit column, never the actor. Empty when none was named.

### `DepositSweepQuery`

DepositSweepQuery selects deposits for the reconcile sweep or the ops list.

The two callers want DIFFERENT orderings and the difference is not cosmetic. The sweep asks "what is DUE?" and wants backoff order, because that is its work queue. An operator asks "what is STUCK?" and wants oldest-first, because age is the symptom. A per-deposit exponential backoff makes those orderings actively opposed: the oldest deposit has failed the most times, so it has the LARGEST `next_reconcile_at` and sorts LAST in sweep order. Taking a LIMIT in sweep order over a backlog of young deposits drops exactly the rows an operator is looking for.

### `DepositSweepQuery.DueBefore`

DueBefore, when non-zero, restricts to deposits whose backoff has elapsed (the responsive short scan). Zero means every nonterminal deposit (the correctness sweep).

### `DepositSweepQuery.NegativeTerminalSince`

NegativeTerminalSince, when non-zero, ALSO selects FAILED and CANCELLED deposits that were never credited and whose provider refusal is more recent than it — the late-settlement grace window (see [Deposit.InTerminalGrace]).

It is a separate field rather than a flag because the caller supplies the cutoff: the window is configuration, and a store that computed it would need its own copy of the config and its own clock.

### `DepositSweepQuery.Now`

Now bounds the grace revisit's own backoff. Grace rows respect `next_reconcile_at` EVEN IN A FULL SWEEP, which is the opposite of the rule for nonterminal rows, and the asymmetry is deliberate: a full sweep that ignored the backoff here would re-read every failed payment from the provider on every pass, so the cost of the window would scale with the number of declined cards rather than with the number of live payments.

### `DepositSweepQuery.CreatedAfter`

CreatedAfter, when non-zero, restricts to recent deposits — the short window's other half.

### `DepositSweepQuery.CreatedBefore`

CreatedBefore, when non-zero, is the AGE cutoff: only deposits created before it. It exists so the ops surface's age filter runs in SQL rather than in Go after the limit, which would silently return nothing.

### `DepositSweepQuery.OldestFirst`

OldestFirst orders by creation time instead of by backoff deadline. The operator's ordering.

### `DepositSweepQuery.IncludeParked`

IncludeParked keeps deposits the machine handed to an operator in the result. The SWEEPS leave it false — that is what makes parking take a row out of the automatic loop — and the ops listing sets it, because a parked deposit an operator cannot see is a deposit nobody will ever resolve.

### `DepositHistoryQuery`

DepositHistoryQuery selects one subject's purchases for the caller-facing list.

The cursor is a KEYSET rather than an offset. An offset over a table that gains rows while a customer pages through it silently repeats and skips purchases, and "my purchase is missing from page 2" is indistinguishable from a genuine failure to record it — which is the exact confusion this endpoint exists to remove.

### `DepositHistoryQuery.SubjectID`

SubjectID is required and comes from the verified delegation identity.

### `DepositHistoryQuery.Before`

Before, with BeforeID, is the exclusive keyset cursor: rows strictly older than (Before, BeforeID) in the (created_at DESC, deposit_id DESC) order. Zero means "from the newest".

The id is part of the cursor because created_at is not unique: two purchases in the same microsecond would otherwise either repeat forever or skip one, depending on which side the comparison fell.

### `DepositHistoryQuery.Limit`

Limit is clamped to [DefaultDepositHistoryPage, MaxDepositHistoryPage] by the store. A caller-controlled page size with no ceiling is a way to ask one org's history to scan the table.

### `DefaultDepositHistoryPage`

The caller-facing page bounds, in the domain rather than in the store, because the HTTP layer needs the resolved size for one decision — "was this page full, so is there a next cursor" — and a store-private default would make that decision from a number the handler had guessed.

### `DepositHistoryQuery.PageSize`

PageSize resolves the limit the store will actually apply.

### `InboxQuery`

InboxQuery selects inbox rows for the ops surface.

### `InboxQuery.States`

States, empty, means "everything not processed" — the stuck set, which is what an operator actually asks for.

### `MarshalInboxPayload`

MarshalInboxPayload is a small helper so the HTTP layer and the store agree on how a raw provider payload is stored. It exists to keep `json.RawMessage` handling in one place rather than at every call site.

## discovery.go

Dispute discovery

A dispute whose OPENING webhook never arrived has no row in deposit_disputes to re-read, and a SUCCEEDED deposit is not in the nonterminal sweep — so nothing local can find it. A provider that can list disputes by update time (`Capabilities().DisputeListingByTime`) closes that gap with a closed-window pass run under the full-sweep lease. The window shrinks when a pass cannot finish it and grows back when it can; the watermark moves ONLY after a whole window was listed and every item settled.

### `DisputeDiscoveryOverlap`

DisputeDiscoveryOverlap is re-listed on every pass so an item whose `updated_at` landed just before the watermark is seen again. Every item is idempotent, so seeing one twice costs nothing.

### `DisputeDiscoveryWindowStart`

DisputeDiscoveryWindowStart is the initial and maximum window.

### `DisputeDiscoveryWindowFloor`

DisputeDiscoveryWindowFloor is the smallest window. A floor window that still exceeds a pass's page budget is an incident, not a loop.

### `DiscoveredDispute`

DiscoveredDispute is one item of a closed-window listing: the dispute's facts as the provider states them, and when the provider last updated it.

### `DisputeDiscovery`

DisputeDiscovery is what one closed-window listing produced.

### `DisputeDiscovery.Failures`

Failures are listed items the adapter could not turn into facts. They are reported beside the good ones so one of them cannot hide the rest, and any of them keeps the watermark where it is.

### `DisputeDiscovery.Complete`

Complete is true when the window was listed to its end within the pass's page and time budget. False means the caller must NOT advance its watermark: the window has items nobody saw.

### `DisputeDiscoveryFailure`

DisputeDiscoveryFailure names one listed dispute and why it has no facts.

### `DisputeDiscoverer`

DisputeDiscoverer is the optional adapter surface behind `Capabilities().DisputeListingByTime`. An adapter that declares the capability and lacks the method is a wiring error the pass logs and skips.

### `DisputeDiscoverer.DiscoverDisputes`

DiscoverDisputes lists every dispute updated inside [from, to], paging to the pass's budget. It assumes nothing about item order.

### `DisputeDiscoveryWatermark`

DisputeDiscoveryWatermark is one provider's row in dispute_discovery_watermarks. UpdatedAt is how far discovery has completely listed; Window is the current closed window (the halving rule's state); AdvancedAt is when UpdatedAt last moved, which is what the stuck alert reads.

### `DisputeDiscoveryStore`

DisputeDiscoveryStore persists the watermark. It is discovered on the deposit store like the other optional ports; a store without it disables the pass.

### `DisputeDiscoveryStore.PutDisputeDiscoveryWatermark`

PutDisputeDiscoveryWatermark upserts the row in its own transaction. The caller advances UpdatedAt only after every item of the window settled.

### `EventTypeDisputeDiscovered`

EventTypeDisputeDiscovered is the inbox event type of a dispute the discovery pass listed and could not attribute. It is Tokevo's own type, not a provider's: the drain classifies it itself (Kind dispute, the ids below) and then does exactly what it does for a provider's dispute event — re-reads the dispute through the event's adapter and attributes it. The payload is [DisputeDiscoveredPayload]; nothing in it is trusted.

### `DisputeDiscoveredPayload`

DisputeDiscoveredPayload is the stored body of an EventTypeDisputeDiscovered event: the ids the drain resolves through, and when the provider updated it.

### `DisputeDiscoveryEventID`

DisputeDiscoveryEventID is the inbox key a discovered dispute that resolves to no deposit is recorded under: the bare id `discovery:<dispute id>:<updated_at unix ms>` qualified by [ProviderKey] exactly as every other inbox key is (MP-3) — bare for Stripe, `<provider>:` otherwise. It appears in the ops stuck list and is replayable, the same disposition B4a gives an unattributable withdrawal.

### `ReconcileCandidate`

ReconcileCandidate is the provider object an operator FOUND during review of a parked, object-less deposit: a hosted session for a provider that has them, or a payment intent for one that does not. At most one is set. Neither is trusted — each is re-read through this deployment's credential and must carry the deposit's product binding before anything is written.

### `ReconcileCandidate.Empty`

Empty reports whether the operator offered nothing.

### `BindProviderCustomerCommand`

BindProviderCustomerCommand is the operator's answer to a PARKED customer binding: the provider customer id found at the provider for a wallet whose create ended ambiguously past the retry budget. The service verifies the id through the adapter's own lookup before the store binds it.

### `ProviderCustomerBinder`

ProviderCustomerBinder is the store half of the verb.

### `ProviderCustomerBinder.BindParkedProviderCustomer`

BindParkedProviderCustomer moves a `parked` row to `bound` with the supplied id and writes the audit row in the same transaction. A row that is not parked is refused: a `creating` row recovers on its own and a `bound` one is write-once.

## dispute.go

Settlement command keys (one command per provider ECONOMIC EFFECT) ────────────────────────────────────────────────────────────────────

A dispute produces TWO economic effects over its life and they are keyed separately, because they are separately idempotent and can be days apart: the DEBIT when the provider withdraws, and the REVERSAL OF THAT DEBIT when the provider gives it back. `charge.dispute.created`, `.updated`, `.closed`, `.funds_withdrawn` and `.funds_reinstated` are five notifications that all converge on one or the other of them, decided by the dispute's CURRENT status as re-read from the provider — never by which event type happened to arrive.

### `DisputeState`

Disputes and dashboard refunds.

\# Why a dispute has its own state machine

A dispute is a child of a deposit, like a refund order, and it is the one child whose lifecycle is driven ENTIRELY by the provider: we never open one, we cannot close one, and the only thing we control is what our ledger does about it. So the state here is a PROJECTION of Stripe's dispute status — mapped in the provider bridge, exactly as a session's status is — and the projection is deliberately coarser than Stripe's vocabulary in one place and exactly as fine in another:

- the two inquiry statuses collapse into WARNING, because the difference between "an inquiry needs a response" and "an inquiry is being reviewed" has no monetary consequence: no funds are withdrawn for either.
- the three terminal verdicts stay apart (WON, LOST, PREVENTED), because each one implies a different ledger action.

\# Why the state machine is monotone

Provider events arrive out of order and are redelivered for days, so "the sender knows best" is not a transition rule. It is the same argument [CanTransition] makes for a deposit's payment status, and the consequence that matters most is the same: a redelivered `charge.dispute.created` arriving after the dispute was WON must not reopen it, because reopening is what would let a second debit land against a dispute whose funds were already reinstated.

### `DisputeWarning`

DisputeWarning is an INQUIRY — Stripe's `warning_needs_response` / `warning_under_review`. The cardholder's bank is asking questions and no money has moved. It is not a chargeback and it must not produce a debit.

### `DisputeWarningClosed`

DisputeWarningClosed is an inquiry that closed without escalating.

It is deliberately NOT terminal. An inquiry can close and the same dispute id can later escalate to a real chargeback, so ranking this as an end state would refuse the transition that actually takes the money.

### `DisputeNeedsResponse`

DisputeNeedsResponse is a live chargeback awaiting our evidence. For card disputes the funds are withdrawn when the dispute is created, so this state implies money has already left.

### `DisputeUnderReview`

DisputeUnderReview is a live chargeback whose evidence is with the network.

### `DisputeWon`

DisputeWon is terminal: the funds are reinstated, so the reversal is compensated (LG-13).

### `DisputeLost`

DisputeLost is terminal: the funds are gone for good. The reversal stands, and whatever of it could not be revoked from the deposit's own lots remains as explicit per-source debt (LG-5).

### `DisputePrevented`

DisputePrevented is terminal: Stripe prevented the chargeback, typically because the charge was refunded first (Visa RDR and friends).

Economically it is a WON dispute — no chargeback loss — and it is treated as one: any debit we applied is compensated. The refund that prevented it arrives on its own path (`charge.refunded`) with its own reversal, and the two compose correctly: debit −A, compensation +A, refund reversal −A.

### `disputeStateRank`

disputeStateRank mirrors the SQL function of the schema exactly.

Two implementations of one ordering, kept in step by a property test — the same bet [paymentStatusRank] makes: the Go copy names the rule when it refuses, the SQL copy is the one no code path can bypass.

- `case DisputeNeedsResponse, DisputeUnderReview:`: One rank, two members: Stripe moves a live dispute between "we need your evidence" and "the network is reviewing it" in BOTH directions as evidence is submitted and re-requested, so ranking them against each other would refuse a legitimate transition about half the time.
- `case DisputeWon, DisputeLost, DisputePrevented:`: The three terminal verdicts share a rank, so a transition BETWEEN them is refused rather than applied. WON -> LOST would mean money leaving again under an id that already reported it reinstated; that is a page.

### `DisputeStateRank`

DisputeStateRank exposes the rank for the SQL/Go conformance test.

### `AllDisputeStates`

AllDisputeStates is the closed set, for exhaustive tests.

### `DisputeState.Valid`

Valid reports whether the state is one this binary knows. A row carrying an unknown state is a schema newer than the code, and there is no safe reading of it: treating it as open holds a freeze forever, treating it as closed releases one that should hold.

### `DisputeState.Open`

Open reports whether the dispute still holds the wallet's freeze.

WARNING_CLOSED is open=false and terminal=false at the same time, which is not a contradiction: the inquiry is over, so the freeze must not persist, and the dispute may still escalate, so the row is not final. Holding a wallet frozen on a closed inquiry would freeze customers for questions that were answered.

### `DisputeState.Terminal`

Terminal reports whether the provider has issued a final verdict.

### `DisputeState.FundsWithdrawn`

FundsWithdrawn reports whether this state implies the provider has taken the money.

It is the gate on the debit: an inquiry withdraws nothing, so debiting one would take credit from a customer whose money is still ours. The reversal is applied on the first state that implies a withdrawal and is never applied twice, because the ledger effect is keyed on the dispute id (LG-12).

PREVENTED is false: a prevented dispute never withdrew. WON is true because a won dispute withdrew first and was reinstated afterwards — the withdrawal happened, and the compensation is what accounts for the reinstatement.

### `DisputeState.CompensationDue`

CompensationDue reports whether a terminal state means the provider gave the money back, so an applied reversal must be compensated (LG-13).

### `CanTransitionDispute`

CanTransitionDispute reports whether `from -> to` is monotone.

Three legal shapes and nothing else: a no-op (which every redelivery takes and which must be legal rather than an error), a strict rank increase, or a swap inside the NEEDS_RESPONSE / UNDER_REVIEW pair.

### `Dispute`

Dispute is the child aggregate of a deposit.

The provider's facts and our money stamps are separate field groups on purpose: they arrive at different times and either can be present without the other. A dispute that Stripe has already closed but whose debit we have not applied is a real state (a lost webhook plus a late reconcile), and so is a debited dispute whose verdict has not arrived.

### `Dispute.DisputeID`

DisputeID is the row's primary key: the QUALIFIED provider key (MP-3) — the bare id for Stripe, `<provider>:<id>` otherwise. ProviderDisputeID is the bare id the adapter is asked about.

### `Dispute.ProviderStatus`

ProviderStatus is Stripe's own word, verbatim, kept beside our projection so an operator can compare the row against the Stripe dashboard.

### `Dispute.AmountMinor`

AmountMinor / Amount is what the provider took: the GROSS charge, principal plus our fee. It is not the same figure as DebitedAmount — see [PlanDisputeReversal].

### `Dispute.DebitSettledAt`

DebitSettledAt records that the debit DECISION was applied, which is not the same as a positive reversal: a dispute against a deposit whose exposure was already taken back debits nothing, and that is a decision rather than a state to revisit.

### `Dispute.DebitWalletVersion`

DebitWalletVersion is the wallet `version` this debit was decided at, read under the wallet lock. It is the causal token an audited freeze override is compared against — see AcquireFreezeHoldCommand.OverrideFloorVersion.

### `Dispute.Age`

Age is how long the dispute has been open. The ops listing and the age alert both read it.

### `Dispute.HoldsWallet`

HoldsWallet reports whether this dispute must hold the wallet's freeze.

Two conditions, and the second is the one a convergence hole taught us. An OPEN dispute holds because money is actively in question. But a dispute whose WITHDRAWAL HAS NOT BEEN ACCOUNTED FOR holds too, even after the provider closed it — because that is exactly the state a deferred debit leaves behind, and the freeze is the only thing stopping a customer from spending credit a chargeback has already taken.

The sequence: dispute B's debit is deferred while dispute A holds the exposure; B then closes LOST before A does. On state alone B releases its hold, A's closure releases the last one, and there is a window — until the sweep revisits B — where the wallet is unfrozen and B's withdrawal is still unrevoked. Holding until the DEBIT is decided closes it: the wallet thaws only when nothing is outstanding.

A dispute whose state never withdrew anything (an inquiry, a PREVENTED verdict) has nothing to account for and so holds nothing extra.

### `Dispute.DebitApplied`

DebitApplied reports whether a reversal decision has been recorded.

### `Dispute.Compensated`

Compensated reports whether the reversal has been compensated (LG-13).

### `DisputeReversalPlan`

DisputeReversalPlan is the split between what the customer's wallet can be charged for and what the platform absorbs.

### `DisputeReversalPlan.Reversal`

Reversal is what is taken back from the wallet: revoked from the reversed deposit's own lots first (LG-12), with the residue becoming per-source debt (LG-5).

### `DisputeReversalPlan.PlatformLoss`

PlatformLoss is money the provider took that no customer account can be charged for. It is REALIZED (the withdrawal happened) and it is a platform loss, never a debit.

### `PlanDisputeReversal`

PlanDisputeReversal splits a provider withdrawal into a customer reversal and a platform loss.

Two entirely separate reasons the withdrawal can exceed what the wallet owes, and conflating either with customer debt is a real money bug:

- THE FEE. A chargeback takes back the GROSS charge — principal plus the platform fee the customer paid on top (plan D4). The ledger only ever credited the principal, so the fee portion is revenue we lose, not credit the customer holds. Turning it into debt would bill the customer for a fee they already paid us and that we have now returned to them.
- AN EARLIER REVERSAL. A dashboard refund, or a previous dispute on the same charge, has already taken the exposure back. `reversible_exposure` is what is left, and debiting past it charges the customer twice for one withdrawal — which is exactly the "no double-count with a later dispute on the same charge" property.

`exposure` is the deposit's CURRENT `reversible_exposure`, read under the wallet lock. It is an input rather than something computed here because it is a fact about live wallet state, the same argument LG-14a makes for the compensation planner's availability input.

### `DisputeDebitCommand`

DisputeDebitCommand is the settlement-command key for a dispute's withdrawal.

### `DisputeReversalCommand`

DisputeReversalCommand is the settlement-command key for the REVERSAL OF THE DEBIT — a won or prevented dispute's compensation (LG-13).

### `ExternalRefundCommand`

ExternalRefundCommand is the settlement-command key for a refund we did not issue: an operator refunding in the Stripe dashboard, or a refund Stripe issued itself to prevent a dispute.

Keyed on the CHARGE, because "this charge was refunded outside our refund flow" is the economic fact the inbox is recording. The LEDGER effect is keyed one level finer — see [ExternalRefundSource] — because several partial refunds against one charge are several movements of money and the ledger has to be able to say so.

### `ExternalRefundSource`

ExternalRefundSource is the LEDGER source key for one external refund object: ADR-0003's `provider_reversal_id` for the `reversal` effect, and the `debt_source_id` of any obligation the refund creates.

Per PROVIDER REFUND OBJECT rather than per charge, and the difference is not cosmetic. Stripe permits several partial refunds on one charge; keyed on the charge, the second one would present the same (effect_type, source_id) with a different amount, and LG-7 would — correctly — refuse it as a divergent financial statement and page. The refund id makes each movement its own effect, which is what it is.

### `ExternalRefundSourcePrefix`

ExternalRefundSourcePrefix is what distinguishes a refund reversal's source key from a dispute id, so a compensation can refuse one (a refund is never compensated by a won verdict — the customer has the money on their card, and restoring the credit would pay for one purchase twice).

### `DisputeStore`

DisputeStore is the persistence port for B4a's tables.

A THIRD interface beside [Store] and [DepositStore], on the same reasoning [DepositStore]'s doc gives: [Store] is the closed set of LG-20 typed money operations, and a dispute settlement is a money operation AND a provider bookkeeping operation in one transaction. The same concrete type implements all three.

### `DisputeStore.SettleDispute`

SettleDispute is THE dispute settlement command.

One call, one transaction, and every step inside it individually idempotent: record the state, apply the debit if the provider has withdrawn and we have not accounted for it, compensate if the provider has given it back, and hold or release the wallet's freeze according to the state. It is shaped this way because the alternative — a verb per step — would let a crash between two of them leave a debit with no freeze, or a freeze with no debit, and a retry has no way to know which half landed.

### `DisputeStore.ApplyExternalRefund`

ApplyExternalRefund reverses a refund we did not issue.

### `DisputeStore.ReadDispute`

ReadDispute returns one dispute row, or CodeDisputeNotFound.

### `DisputeStore.ListDisputes`

ListDisputes backs the ops surface.

### `DisputeStore.ListDisputesForReread`

ListDisputesForReread returns the sweep's candidates: disputes the PROVIDER could still move, oldest ATTEMPT first, stamped as attempted by the sweep.

Two things separate it from ListDisputes, and both were review findings.

It includes states that are closed LOCALLY but reopenable at the provider — `WARNING_CLOSED`, the inquiry that ended and can escalate months later. A candidate set of "locally open" disputes cannot see the case where the ESCALATION webhook is the one that went missing, which is the expensive direction: money left and nothing here knows.

And it orders by last ATTEMPT rather than by age, because oldest-first over a capped batch starves everything past the cap forever: the same 25 oldest disputes are re-read on every sweep and the 26th is never visited, not even after it closes.

### `DisputeStore.StampDisputeReread`

StampDisputeReread records that the sweep has just attempted this dispute, which is what makes the ordering above rotate.

### `DisputeStore.DisputeGauges`

DisputeGauges answers the alert signals with AGGREGATES rather than with a page of rows: a count taken from a capped listing silently stops growing at the cap, and counting frozen wallets row-by-row counts a wallet twice when two chargebacks hold it.

### `DisputeStore.ReadDepositByCharge`

ReadDepositByCharge resolves a deposit through our OWN unique charge column, which is what makes a dispute's attribution unforgeable.

### `DisputeStore.InternalRefundExists`

InternalRefundExists reports whether one of OUR OWN refund orders already accounts for a provider refund object.

B4a has no refund flow, so today it can only answer from the ledger: a `refund_debit` effect whose payload names this provider refund id. B4b's refund saga MUST write that payload field, or its own refunds will be reversed a second time by this path as though a human had issued them in the provider dashboard.

### `DisputeStore.AcquireFreezeHold`

AcquireFreezeHold / ReleaseFreezeHold / ListFreezeHolds are the freeze operations (LG-20 op 12, B4a's hold shape).

### `DisputeStore.RecordDisputeOpsAction`

RecordDisputeOpsAction audits an operator verb on a dispute.

### `SettleDisputeCommand`

SettleDisputeCommand carries the AUTHORITATIVE provider facts and the deposit the caller resolved.

It carries no amount of its own: the figure comes from `Facts.AmountMinor`, bridged into ledger units inside the transaction using the DEPOSIT's own quote scale. A caller that could supply the amount could supply a different one, and the whole point of re-reading the provider is defeated by then debiting the caller's number (the same argument [SettleDepositCommand] makes).

### `SettleDisputeCommand.DepositID`

DepositID is the deposit the caller resolved through one of our own unique provider columns (or, under the B3 metadata gate, proved otherwise).

### `SettleDisputeCommand.Audit`

Audit, when set, is written INSIDE the settlement transaction — and only if the settlement actually changed something.

It exists because the alternative is lossy in a way a review caught: the sweep used to settle, commit, and then write its audit row on a second connection, so a crash in between left a machine-initiated money movement with no durable record of what caused it. The next sweep sees a no-op and writes nothing, so the gap never heals. Writing it in the same transaction removes the choice between correct money and a durable audit trail — there was never a real tradeoff, only two writes that should have been one.

The webhook path leaves it nil: an inbox row already records the event, the claim and the outcome, which is the same evidence for a notification-driven settlement.

### `SettleDisputeCommand.WriteOff`

WriteOff is an operator's answer to a debit that waits for review ([SettleDisputeResult.WriteOffReview]). Empty everywhere else, and refused for a dispute that waits for no such answer.

### `WriteOffDecision`

WriteOffDecision says who bears the part of a chargeback whose credit was written off at the end of its term.

The customer paid for that credit, never spent it, lost it when it lapsed, and then got the payment back from their bank. Neither answer is right for every customer, so a person picks one.

### `WriteOffCustomerDebt`

WriteOffCustomerDebt books it like credit the customer spent.

### `WriteOffPlatformLoss`

WriteOffPlatformLoss leaves the customer owing nothing for it.

### `WriteOffDecision.Valid`

Valid reports whether the decision is one this binary knows.

### `DisputeReversalPlan.Absorb`

Absorb moves amount from what the customer is charged to what the platform loses. The two still add up to the withdrawal.

### `SettleDisputeResult`

SettleDisputeResult reports what the settlement did, step by step, because each step is separately idempotent and a caller needs to know which of them was this call's work — an inbox row records the economic effect that actually happened.

### `SettleDisputeResult.Created`

Created is true when this call inserted the dispute row.

### `SettleDisputeResult.StateChanged`

StateChanged is true when this call advanced the state machine.

### `SettleDisputeResult.Debited`

Debited is true when this call applied the debit DECISION, which includes the zero-amount decision for a deposit whose exposure was already gone.

### `SettleDisputeResult.DebitDeferred`

DebitDeferred is true when the withdrawal could not be CLASSIFIED yet: it exceeds the deposit's remaining exposure and another open dispute is holding the difference, so whether that difference is revoked credit or platform loss depends on a verdict nobody has reached.

The dispute row and its FREEZE are still written — that is what makes waiting safe, because a frozen wallet cannot spend the credit the debit has not yet revoked — and `debit_settled_at` stays NULL, which is what brings the next pass back to it. DebitDeferredBy is how much the other dispute holds, for the log line an operator reads.

### `SettleDisputeResult.DebitDeferredOnRefundOrder`

DebitDeferredOnRefundOrder names the B4b refund order that caused the deferral, when that is what caused it rather than another dispute.

The two causes are worth telling apart in a log line: another dispute means "wait for a verdict nobody controls", while a refund order means "wait for a provider call of ours to finish" — which is minutes, not weeks, and points an operator at a completely different queue.

### `SettleDisputeResult.WriteOffReview`

WriteOffReview is the part of the debit that would become customer debt because its credit was written off, when that is what deferred the debit. It waits for a person ([WriteOffDecision]), not for a provider, and the wallet stays frozen meanwhile.

### `SettleDisputeResult.Reversal`

Reversal is the LG-12 split of the debit, when one was applied.

### `SettleDisputeResult.Compensated`

Compensated is true when this call compensated the reversal (LG-13).

### `SettleDisputeResult.FreezeSuppressed`

FreezeSuppressed is true when an operator's audited override kept this settlement from re-freezing the wallet for a dispute that is still open. It is carried out of the transaction so the caller can LOG it: a customer trading against a live chargeback is a deliberate exception and has to read like one.

### `CompensationSummary`

CompensationSummary is the domain-visible part of LG-13's outcome.

### `ExternalRefundApplyCommand`

ExternalRefundApplyCommand reverses ONE provider refund object.

Per refund object rather than per charge, because that is the granularity at which money actually moved — see [ExternalRefundSource].

### `ExternalRefundApplyCommand.Charge`

Charge is the charge the refund is against, compared against the deposit's bound charge before anything is written.

### `ExternalRefundResult`

ExternalRefundResult reports the reversal an external refund caused.

### `ExternalRefundResult.Settled`

Settled reports that THIS call wrote the refund's settlement anchor — that is, the call decided the refund rather than recognising a decision already made. It is true exactly once per provider refund object, including for a refund that reversed nothing and so has no ledger effect of its own, which is what lets a caller account for platform loss without double-counting a redelivery.

### `DisputeQuery`

DisputeQuery selects disputes for the ops surface.

### `DisputeQuery.OpenOnly`

OpenOnly restricts to disputes that still hold a freeze, which is the question an operator actually asks.

### `DisputeQuery.MinAge`

MinAge filters by how long the dispute has been open. It is applied in SQL, not after the LIMIT: filtering in Go would filter rows the limit had already discarded, so an age filter over a backlog of young disputes would answer with an empty list — indistinguishable from "nothing is open".

### `DisputeRereadQuery`

DisputeRereadQuery selects the sweep's candidates.

### `DisputeRereadQuery.Now`

Now and MinAge bound how young a dispute may be. A dispute that has just opened does not need re-reading: its webhook arrived seconds ago.

### `DisputeRereadQuery.RetryAfter`

RetryAfter is how long an attempt suppresses the next one for the SAME dispute. It is what turns the ordering into a rotation rather than a re-scan — without it, a batch smaller than the candidate set keeps returning its own first page.

### `DisputeGaugeSnapshot`

DisputeGaugeSnapshot is the alert signal, taken as an aggregate.

### `DisputeGaugeSnapshot.OpenDisputes`

OpenDisputes counts every dispute that still holds a freeze, with no LIMIT applied — a gauge computed from a page of rows stops growing at the page size and reports a healthy number for an unhealthy backlog.

### `DisputeGaugeSnapshot.FrozenWallets`

FrozenWallets counts DISTINCT wallets held by a dispute hold. Two chargebacks against one customer are two disputes and one frozen wallet, and the number an operator is asked about is the second one.

### `DisputeGaugeSnapshot.OldestOpenedAt`

OldestOpenedAt is the open dispute that has been open longest, or zero when none is.

### `DisputeListing`

DisputeListing is a dispute plus the wallet state an operator needs beside it.

The freeze state travels with the row because the two questions are always asked together — "what is disputed" and "who is frozen" — and a listing that answered only the first would send the operator to a second endpoint per row.

### `DisputeListing.WalletFrozen`

WalletFrozen and FrozenReason are the wallet's CURRENT freeze state.

### `DisputeListing.ActiveFreezeHolds`

ActiveFreezeHolds is how many holds the wallet has. It is the number that answers "will closing this dispute thaw the wallet?" — and the answer is no whenever it is greater than one.

### `DisputeListing.WriteOffReview`

WriteOffReview is the written-off credit an undecided debit may be waiting for a person about. Zero once the debit is decided, and for a payment none of whose credit was written off.

### `DisputeOpsAuditCommand`

DisputeOpsAuditCommand records an operator verb against a dispute.

### `DisputeOpsAuditCommand.OnBehalfOf`

OnBehalfOf is the human the operator acts for — descriptive, recorded in its own audit column, never the actor. Empty when none was named.

### `CodeDisputeNotFound`

Dispute-side protocol codes.

### `CodeDisputeNotInReview`

CodeDisputeNotInReview refuses a write-off decision nobody is waiting for.

### `CodeDisputeUnattributable`

CodeDisputeUnattributable is a dispute — or a dashboard refund — that resolves to no deposit of ours.

It is its own code rather than a reuse of `deposit_not_found` because the operational response is different: an unattributable PAYMENT event is ordinary (one Stripe account can serve more than this service), while an unattributable WITHDRAWAL is money leaving the account with no customer behind it. The first is filed; the second is filed AND surfaced.

### `CodeDisputeTransition`

CodeDisputeTransition is a dispute state change the monotone machine refuses.

Its own code rather than a reuse of `dispute_not_found`, which is what it used to carry. The two say opposite things about the row: "not found" means there is nothing here, while this refusal means the row exists, is known, and declined to move backwards. A caller branching on the code — and a dashboard grouping by it — would read a redelivered `charge.dispute.created` as a MISSING dispute, which is the one reading that would send an operator looking for a chargeback that is sitting right there. It is the same distinction [CodeDisputeUnattributable] was split out of `deposit_not_found` to make.

### `CodeRefundAwaitsDispute`

CodeRefundAwaitsDispute is a refund whose ledger effect cannot be decided yet: an open dispute holds exposure the refund needs, and whether that exposure comes back depends on a verdict nobody has reached.

It is a WAIT rather than a failure, and it is deliberately not an alert: the inbox retries a failed event on a capped backoff indefinitely, so the refund settles by itself when the dispute closes. The signal that something is truly stuck is the inbox's own age gauge, which is age-based and therefore says something this code cannot.

### `ErrDisputeTransition`

ErrDisputeTransition is the refusal a non-monotone dispute transition produces. Warn rather than page: a redelivery re-asserting an earlier state is the ordinary case this refusal exists to absorb.

### `ErrDisputeNotFound`

ErrDisputeNotFound is the 404 for an unknown dispute id.

### `ErrDisputeUnattributable`

ErrDisputeUnattributable is the refusal for a provider withdrawal that names no deposit of ours.

TERMINAL and PAGING, and both are deliberate departures from how B3 treats an unattributable payment event. A payment event that resolves to nothing is ordinary — another product on the same Stripe account — and B3 records it and moves on. A DISPUTE or a REFUND that resolves to nothing is money leaving the account we are accountable for: either it belongs to a product we do not know about, or it belongs to a deposit whose provider ids we failed to bind. The second case is a hole in our own provenance and it will not fix itself, so the event is recorded with its outcome and a human is told.

### `ErrDisputeNotTerminal`

ErrDisputeNotTerminal is the refusal the manual close verb gives when the provider still reports the dispute as open.

A manual close is a way to record a verdict the WEBHOOK missed, not a way to reach a verdict on the provider's behalf. Closing an open dispute locally would release the wallet's freeze and, on a "won" verdict, compensate a reversal whose money is still with the cardholder's bank.

### `ErrDisputeNotInReview`

ErrDisputeNotInReview refuses a write-off decision for a dispute that does not wait for one: its debit is already decided, none of its credit was written off, or it waits for another dispute or a refund first.

## errors.go

Constructors for the refusals AZ-30 tabulates. Each one fixes the status, the code and the retryability together, because the three are one decision: the whole point of AZ-30 is that a caller can tell "buy credits" from "try again".

### `ProtocolError`

ProtocolError is a refusal with the protocol's own vocabulary attached: the stable code the caller switches on, the HTTP status, and the observability obligation (a counter, an alert, or a page).

ADR-0001 makes the codes a TYPED VOCABULARY rather than a generic error surface — a 409-heavy protocol whose codes are all "conflict" tells the core-side client nothing about whether to retry, compensate, or page. So the code travels with the error rather than being reconstructed at the HTTP boundary from a sentinel comparison.

### `ProtocolError.Message`

Message is rendered from THIS service's money type where amounts are involved. The projection's own `problem` strings render at its documented 1e-6 scale (see the money package doc), so they are logged with an explicit scale label and never copied here verbatim.

### `ProtocolError.Rule`

Rule is the ADR rule id, carried so an alert names the clause that fired.

### `ProtocolError.Alert`

Alert is the observability obligation. AZ-14/AZ-15 distinguish "return 200 and count it" from "return 409 and page", so it cannot be inferred from the status.

### `ProtocolError.NoStore`

NoStore marks a response that MUST NOT be cached (AZ-18b): a 410 or 422 keyed on a charge_event_id that may later be the subject of a legitimate operation would poison it at any intermediary.

### `ProtocolError.Retryable`

Retryable drives Retry-After. AZ-31: a 503 MUST NOT be conflated with a 402 — telling a funded customer to buy credits because billing was unreachable is a support incident and an accuracy failure.

### `ProtocolError.Conditions`

Conditions is the list of named preconditions a refusal failed, when the refusal is a multi-condition test rather than a single verdict.

It exists for LG-22, which requires all eight refund conditions to be EVALUATED so a support answer can name every reason at once. A message alone cannot carry that: a caller (or a UI) that wants to say "you spent this credit AND your wallet is frozen" has to parse prose, and a customer told one reason fixes it and asks again. Empty on every other refusal, so the envelope is unchanged for them.

### `ProtocolError.BlockedOnDepositID`

BlockedOnDepositID names the deposit whose outstanding question this refusal is waiting on, when there is one.

It exists so a WAIT can be woken by the event that resolves it instead of by a timer: the inbox records it on the failed row, and the transaction that settles that deposit's dispute makes exactly those rows due. Without it the wakeup has to fall back on matching the error MESSAGE across the whole table, which turns one verdict into a scan and wakes every blocked withdrawal in the deployment rather than the ones that were waiting.

### `ProtocolError.Terminal`

Terminal marks a failure that will recur identically however many times it is retried, so a background sweep should stop asking.

It is NOT `!Retryable`. Most refusals are neither: an internal error is not retryable in the Retry-After sense (there is no advertised delay) and is emphatically not terminal (the next attempt may well succeed). Deriving one from the other is how the donor's scanner came to mark a Stripe network timeout as permanently FAILED (`scanner.go:71-77`), writing the raw Go error into a customer-visible field in the process. So the two are separate booleans and the default for both is false — keep asking, and do not promise a delay.

### `CodeInvalidRequest`

Stable codes this service originates. The authorization-protocol codes come from the projection (billingcontract.Code\*) so they cannot drift; these are the ones the projection does not name.

### `CodeGrantNotLapsed`

Refusals of an expiry (LG-20 op 10). None of them writes anything.

### `ErrInvalidRequest`

ErrInvalidRequest is a 422 for a request billing cannot interpret at all.

### `ErrInsufficient`

ErrInsufficient is AZ-30's 402: CONFIRMED insufficiency, or outstanding debt. Never returned for an unavailability of any kind.

### `ErrFrozen`

ErrFrozen is AZ-30's 403-class freeze response.

### `ErrUnavailable`

ErrUnavailable is AZ-30/AZ-31's 503 + Retry-After: billing or the subject's state is unknown. Fail closed, but do NOT tell the customer to buy credits.

### `ErrSubjectNotAdmissible`

ErrSubjectNotAdmissible is the A0 §1.3 refusal for an archived, pending-delete, deleted or merged-away subject.

### `ErrInternal`

ErrInternal is the 500 of last resort. It carries AlertPage because every path that reaches it is a money path that produced no answer.

### `ErrInvariant`

ErrInvariant is the refusal a failed LG assertion produces. It always pages and always wraps ErrInvariantViolation, so the infrastructure layer cannot accidentally report a broken identity as an ordinary internal error and lose the rule id in the process.

It exists as a constructor rather than a struct literal because ProtocolError.wrapped is unexported: an error that claims to be an invariant violation but does not wrap the sentinel would be invisible to errors.Is(err, ErrInvariantViolation), which is the one check a reconciliation job runs.

### `ErrConflict`

ErrConflict is a 409 with an explicit rule and alert level. Used for the refusals this service raises outside the projection's transition table — a divergent grant specification under a reused source key, for instance.

### `AsProtocolError`

AsProtocolError extracts a \*ProtocolError, or wraps anything else as an internal error. Used at the HTTP boundary so no error can reach a client without a code.

- `return ErrInternal(err.Error(), err)`: LG-24b: an unreducible lot or a broken identity fails CLOSED. It must never fall through to a plausible-looking answer.

## fee.go

### `FeeSchedule`

FeeSchedule is one versioned, effective-dated fee policy (plan D4, LG-27).

Every number that decides what a customer pays lives here as DATA, including the rounding mode. D4 makes the fee schedule and its rounding finance-ratified line items, so a change has to be expressible as a new row rather than a release — and a quote has to be re-derivable from the exact row that produced it, which is why a deposit stores the schedule id beside the computed figures.

### `FeeSchedule.AppliesTo`

AppliesTo is the schedule's TIER (P2): `any`, `personal` or `organization`. Empty reads as `any` for a row written before the column existed.

### `FeeSchedule.EffectiveTo`

EffectiveTo is the exclusive end of the window; nil is the open-ended current schedule (at most one per currency).

### `FeeSchedule.RateNumerator`

RateNumerator and RateDenominator express the percentage as an exact rational rather than a float.

5\.5% arrives from the database as the decimal string "0.055000", and it is held as 55000/1000000 — never as 0.055 in a float64, and never as an integer number of basis points. Both alternatives lose: a float cannot represent 0.055 exactly, so `rate * C` would be off by a fraction of a cent that rounding sometimes turns into a whole cent; basis points cannot represent a rate finance might state as 5.45% without rounding the RATE, which changes every fee rather than one.

With a rational, `fee = C * num / den` is one integer multiplication and one integer division, and the remainder is exactly the quantity [money.RoundToMinor] resolves.

### `FeeQuote`

FeeQuote is the snapshot a deposit stores. Every field is persisted, because re-deriving any of them later would mean re-rating a purchase the customer already agreed to.

### `FeeQuote.PrincipalMinor`

PrincipalMinor is C: the cent-aligned credit the customer buys.

### `FeeQuote.TaxMinor`

TaxMinor is 0 under every launch schedule. It is part of the quote rather than a comment because the settlement command reconciles `gross_minor` against Stripe's `amount_total`, and Stripe puts tax in that total.

### `FeeQuote.GrossMinor`

GrossMinor is what Stripe charges: principal + fee + tax (D4).

### `FeeQuote.PrincipalAmount`

PrincipalAmount is the ledger's view of C — the ONE conversion out of minor units, made here and never repeated.

### `CodeAmountOutOfRange`

Deposit-side protocol codes. The authorization codes come from the projection (billingcontract.Code\*); these are B3's own.

### `CodePurchaseInProgress`

CodePurchaseInProgress: the first request for this purchase is still talking to the provider. Retryable with the same key.

### `CodeOperatorReview`

CodeOperatorReview is a deposit the machine deliberately stops driving. It is not a failure of the provider and not a failure of ours — it is a state where the safe automatic action is "none", and the recovery is a human with the ops surface.

### `FeeSchedule.Quote`

Quote computes the fee for a principal under this schedule.

The whole D4 rule in one place: C must be inside the bounds and aligned to the currency's minor unit, and `fee = max(rate·C, min_fee)` with the fractional part of `rate·C` resolved by the schedule's own rounding mode.

The ORDER of round-then-max matters and is not arbitrary. Rounding first and taking the max second means the floor is compared against a real charge; the other order would compare against a fraction of a cent and could then round the FLOOR itself, producing a fee below the ratified minimum. At the launch numbers the two agree everywhere, which is exactly why the order has to be pinned by a test rather than left to whoever edits this next.

- `principalAmount, err := money.FromMinor(principalMinor, s.MinorUnitScale)`: rate·C as an exact rational in Amount units, so the remainder the rounding mode resolves is the true one rather than one a float already mangled.

  The product is computed in Amount space (1e-12) rather than in minor units, because C·num in minor units would be a bare int64 multiplication whose intermediate can overflow long before the money does.
- `if s.CollectsTax {`: Tax is quoted at 0 and the launch schedules do not collect it. A schedule that claims to collect tax cannot be quoted by this function at all — the gross would be a guess, and the settlement command compares the gross for exact equality against what Stripe charged.

### `FeeSchedule.Validate`

Validate rejects a schedule row this code cannot price against.

It fails CLOSED on every field, including the rounding mode: a row with an unrecognised mode means the database holds a policy this binary does not implement, and pricing it with a default would charge every customer something finance did not ratify.

### `mulDiv`

mulDiv computes a\*num/den in Amount units without overflowing the product.

The naive `a*num` overflows for a $25,000 principal against a denominator of 1e6 (2.5e16 units times 55000 is 1.4e21, well past int64), so the multiplication is split as a\*num/den = (a/den)\*num + ((a%den)\*num)/den. Only the remainder term is multiplied, and |a%den| \< den keeps it small.

The split is EXACT whenever `den` divides 10^12, which holds for every decimal rate a schedule can express (numeric(9,6) gives den = 10^6). For an exotic denominator the final division truncates a fraction of one 1e-12 unit, twelve orders of magnitude below the cent the result is then rounded to — so it cannot move a rounding decision, and it is bounded rather than unbounded, which is the property a float multiplication would not have given.

- `if num != 0 && (r > maxInt64/num || r < minInt64/num) {`: r\*num, with |r| \< den, so this is the term that stays small.

### `renderMinor`

renderMinor formats an integer minor amount as a decimal string, for the message a refused purchase carries. It is display-only; nothing computes with the result.

- `if dot := len(s) - money.Scale - 1; dot > 0 && scale >= 0 {`: money.Amount.String renders all 12 fraction digits, which is right for a wire amount and wrong for a sentence. Trim to the currency's own scale.

## freeze.go

### `FreezeHoldKind`

The freeze, and the several things that can hold it at once (AZ-32/AZ-34).

\# What was wrong with a reason string

B2 modelled the freeze as `wallets.frozen_at` plus a `frozen_reason` of the form `dispute <id>`, and the won-dispute path cleared it when the reason matched its own dispute. That is correct for one dispute and silently wrong for two:

```text
dispute A opens  → frozen, reason = "dispute A"
dispute B opens  → already frozen, so B's freeze is a NO-OP and nothing
                   anywhere records that B is also holding the wallet
dispute A is WON → the reason matches, the freeze is cleared, and the wallet
                   admits traffic while B is still live at Stripe
```

The B2 review caught the neighbouring version of this (clearing a freeze the dispute did not own) and fixed it with the reason comparison, which is the strongest thing a single string can do. It cannot express a SET.

\# The model

A freeze is now DERIVED: the wallet is frozen exactly while at least one hold is active. `frozen_at` and `frozen_reason` remain as the materialized view of that set — one lock-held read on the admission path instead of a join — with the reason naming the oldest active hold.

Holds are ROWS, not a counter, and they are history rather than mutable state:

- a counter cannot answer the two questions an operator actually has (who is holding this wallet, and since when), and an integer that can be double-decremented is the same over-clearing bug in a smaller box;
- `released_at` is write-once, so re-acquiring is a NEW row. An inquiry that closes and escalates months later takes a fresh hold with its own timeline, and the release history of the first one survives.

\# What debt has to do with it (nothing)

B2's unfreeze additionally required `outstanding_debt = 0`. That conjunct is dropped here, and deliberately:

- it is not needed. The design gives debt its own gate — `debt > 0` refuses paid AND free admission with a 402 — and LG-22 R7 blocks refunds while any debt is outstanding. Keeping the freeze on for debt duplicates both.
- it is harmful. A LOST dispute leaves debt by design (LG-5), so the conjunct made every lost dispute a PERMANENT freeze: deposits are allowed while frozen precisely so they can repay the debt, but nothing in the unfreeze path ever runs again for a dispute that is already closed. The wallet would sit frozen after the customer had paid what they owed, and only a hand-written UPDATE would fix it.

So: a freeze answers "money is actively in dispute"; debt answers "you owe us money". They are different refusals with different remedies, and the truth table already distinguishes them.

\# What a freeze does NOT do yet

AUTO-TOP-UP SUPPRESSION IS PHASE 2. Auto top-up does not exist (the design puts it in P2), so there is nothing here to suppress — but when it lands it MUST consult the freeze: a wallet frozen by a chargeback that then automatically charges the same card again is the worst possible sequence, because the card most likely to be disputed is the one that just was. The hold set is the thing to read, and `Wallet.AdmissionStatus() == FROZEN` is the one-line form of it.

### `FreezeHoldDispute`

FreezeHoldDispute is a chargeback holding the wallet. Released when the dispute stops being open — won, lost, prevented, or an inquiry that closed.

### `FreezeHoldLifecycle`

FreezeHoldLifecycle is BS-8's org.deleted / org.merged freeze. It is never released by a dispute path: a won chargeback does not un-delete an org.

### `FreezeHoldManual`

FreezeHoldManual is an operator's.

### `FreezeHoldLegacy`

FreezeHoldLegacy is what the schema recorded for a wallet that was already frozen when the table was created and whose reason did not name a dispute. Only an audited operator override clears one.

### `FreezeHoldKind.Valid`

Valid reports whether the kind is one this binary knows.

### `FreezeHold`

FreezeHold is one reason the wallet is frozen.

### `FreezeHold.Active`

Active reports whether the hold still holds.

### `FreezeHold.Age`

Age is how long the hold has been in place.

### `ManualFreezeHoldKey`

ManualFreezeHoldKey is the key every operator freeze on ONE wallet shares.

One key per wallet rather than one per request: a wallet is either manually frozen or it is not, and a per-request key would accumulate holds nobody could enumerate a reason to release. An operator who wants a second, differently-justified freeze is describing an audit-trail entry, which the ops audit log already provides.

It is PER WALLET, and the first version was not — it was the bare string `operator`, which the active-hold uniqueness makes global. So manually freezing a second wallet anywhere in the deployment collided with the first one's hold, was refused as a foreign owner, and left that wallet unfrozen: a freeze an operator asked for and did not get. Only the keys that are GLOBALLY unique at the provider (a dispute id) may be global here; everything else carries the subject it belongs to.

### `AcquireFreezeHoldCommand`

AcquireFreezeHoldCommand places one hold.

The reason is MANDATORY and the actor is mandatory for a manual hold: a freeze with no attribution is a customer who cannot spend and a support engineer who cannot say why.

### `AcquireFreezeHoldCommand.OverrideFloorVersion`

OverrideFloorVersion is the wallet `version` an audited override must have been granted AT OR AFTER in order to suppress this hold. It is how an override stops covering money that moved after it was granted.

The hole it closes is an inquiry that escalates. Stripe announces an inquiry (`warning_needs_response`) and a chargeback under ONE dispute id, and an inquiry withdraws nothing; so an operator can reasonably override the freeze an inquiry took. If that inquiry later escalates and the provider takes the money, a suppression keyed only on the dispute id would go on honouring a decision made when nothing had been withdrawn — leaving the wallet trading against a chargeback that has actually removed funds, with the override's own audit line as the only trace.

It is a VERSION rather than a timestamp, and that is a correction a review earned. Comparing two wall clocks decides "which happened first" by NTP skew between two hosts; the wallet's `version` is a single authoritative sequence that every mutating transaction advances, and both sides read it under the same wallet lock — so lock order and version order are one order, with no clock in the comparison at all.

The floor is the WITHDRAWAL's own version (`debit_wallet_version`), which is stable across redeliveries: an override granted at or after it keeps suppressing forever, and one granted before is superseded by the withdrawal it could not have known about. Zero means nothing has been withdrawn, so any override suppresses.

### `AcquireFreezeHoldCommand.Validate`

Validate rejects a hold that could not be released deliberately later.

### `ReleaseFreezeHoldCommand`

ReleaseFreezeHoldCommand releases one hold and clears the freeze only if no other hold remains.

### `ReleaseFreezeHoldCommand.Force`

Force releases EVERY active hold rather than the named one.

It is the only way to clear a dispute's or a legacy hold by hand, and it requires an actor and a reason for that reason. It does not touch the dispute row: the dispute is still open at the provider, and pretending otherwise is what the manual-close verb refuses to do.

### `ReleaseFreezeHoldCommand.Validate`

Validate rejects an unattributed override.

### `FreezeResult`

FreezeResult reports what a hold operation did.

### `FreezeResult.Changed`

Changed is true when this call placed or released a hold. A second identical acquire is a no-op and says so, which is what makes a redelivered dispute event cheap.

### `FreezeResult.FrozeWallet`

FrozeWallet / ThawedWallet report the transition of the DERIVED freeze, as opposed to the hold. A second dispute freezes nothing new; the last release is the one that thaws.

### `FreezeResult.RemainingHolds`

RemainingHolds is how many holds are still active after the call. It is what the "unfreeze only if no other open dispute holds the wallet" property is asserted on.

### `FreezeResult.ReleasedHolds`

ReleasedHolds names what a Force release cleared, for the audit line.

### `FreezeResult.Suppressed`

Suppressed is true when a hold was NOT placed because an operator's audited override had already released that exact hold.

It is reported rather than folded into `Changed` because the two mean opposite things to a reader: `Changed == false` on an acquire ordinarily means "the hold was already there, the wallet is frozen", and this means "the wallet is deliberately NOT frozen for a dispute that is still open". A caller that cannot tell them apart cannot log the second one, and an unlogged suppression is a customer trading against a live chargeback with no record of who allowed it.

## grant.go

### `GrantKind`

GrantKind is the closed set of lot kinds. spend_priority is configured per kind (LG-10), which is what makes "promotional credit before purchased credit" a policy value rather than a hard-coded ordering.

### `GrantCorrectionCredit`

GrantCorrectionCredit is LG-14's replacement lot: a restoration whose original lot is no longer available. The customer must not lose money because our correction was late.

### `GrantDebtRepaymentRestoration`

GrantDebtRepaymentRestoration is LG-13 step 4: money the customer actually paid, handed back after a won dispute.

### `GrantMergeTransfer`

GrantMergeTransfer is LG-28c's destination lot, one per SOURCE lot so each lot's terms survive the subject boundary.

### `GrantKind.RefundEligibleKind`

RefundEligibleKind reports whether a lot of this kind may ever carry a refundable_until. LG-13/LG-14/LG-28d: a restitution, a correction credit and a transferred lot are not unused purchases, so the 24h unused-refund window does not apply to them. Mirrored as a table CHECK in the schema.

### `DefaultSpendPriority`

DefaultSpendPriority is the LG-10 priority per kind. Lower sorts first.

Promotional credit is spent before purchased credit (the customer-favourable choice: the money that is likeliest to lapse goes first), and the non-purchase credits sit between them because they are also use-it-or-lose-it. Purchased credit is last because it is the only kind the customer paid cash for, and the only kind a refund can ever reach.

It is a FUNCTION of the kind rather than a constant on the lot so that a policy change is one edit; the value is snapshotted onto the lot at creation so a later policy change never re-orders money that is already banked.

- `return 1000`: An unknown kind must not silently sort first and spend a customer's cash ahead of their promotional credit.

### `RefundReservationState`

RefundReservationState is the lot-level refund lock of LG-25: the grant is marked REFUND_PENDING under the wallet lock BEFORE any call to Stripe.

### `Grant`

Grant is one credit lot.

Every subtractive quantity is a separate ADDITIVE column (LG-2), and `Restorations` is additive too rather than decrementing `SpendAllocations`. That is why `Remaining` can exceed `Original`, which every reader must expect: `spend_allocations` stays the record of what was actually charged, and a downward correction adds to `restorations` instead of rewriting history.

### `Grant.SourceKey`

SourceKey is the natural key of whatever created the lot. UNIQUE in the schema, and therefore the idempotency primitive for grant creation.

### `Grant.CountsAsPurchasedPrincipal`

CountsAsPurchasedPrincipal records whether this lot's `original` moved the wallet's `purchased_principal` aggregate. It is stored on the lot so a CreateGrant replay can COMPARE it (LG-7): a retry asserting a different aggregate movement is a different financial statement, and one that lives only on the request cannot be compared against anything.

### `ErrGrantArithmetic`

ErrGrantArithmetic marks a lot whose columns cannot be reduced to a remaining figure. LG-24b: fail closed rather than falling through to a plausible-looking number.

### `Grant.ComputeRemaining`

ComputeRemaining is LG-2, evaluated with checked arithmetic:

```text
remaining = original - spend - refunds - expiries
```

- revocations - merge_transfers_out + restorations

The stored `Remaining` column exists so the allocation planner reads one value under the lock; this function is what every write recomputes it from, and the schema pins the equality as a table CHECK so the two can never disagree.

- `if !g.Original.IsPositive() {`: LG-I2 first: every additive column is >= 0, and `original` is positive. Without this a NEGATIVE subtrahend would INCREASE the remaining balance — the equation would still "hold" and the lot would silently gain value. The table CHECKs forbid it in storage; this makes the pure function equally strict, so a caller cannot construct a lot in memory that the planner would then spend from.
- `if acc.IsNegative() {`: LG-2: `0 <= remaining` at all times. A negative result is a corrupt lot, not a small one, and returning it would let the planner treat the deficit as headroom on the next lot.

### `Grant.Expired`

Expired reports whether the lot's term has elapsed at `now`. A lot with no expiry never expires.

### `Grant.Available`

Available reports whether a restoration may be applied to this lot in place, which is LG-14a's explicit availability input. A lot that is expired, fully refunded, or itself revoked is NOT available and the restoration is redirected to a replacement grant — the planner cannot infer this, because availability is a fact about CURRENT wallet state.

- `var disposed money.Amount`: The DISPOSAL columns, summed — not each compared to `original` on its own.

  Two defects are closed together here. `merge_transfers_out` was absent entirely, so a lot whose value had wholly left for another subject (LG-28c: its own column, never `expiries`, because the money still EXISTS elsewhere) read as a valid restoration target while a wholly-refunded one did not. And the per-column form could not see a lot disposed of by MORE THAN ONE mechanism: original 10 with revocation 4 and merge_transfers_out 6 has an LG-2 remaining of exactly zero, yet neither column reaches 10 on its own, so it was judged available on the strength of a lot that holds nothing. corrections.go (loadUnavailableLots) and compensation.go use this as the SOLE oracle for restoring value in place.

  `spend_allocations` is deliberately NOT a disposal. A spent lot is exactly what LG-18 restores INTO — ADR-0003 example 5 refills g5 after it was fully consumed — so counting spend here would break downward corrections outright. Refunds, expiries, revocations and merge transfers are different: none is reversible in place, which is what LG-14 means by a lot that "is no longer available".

  LG-24b: fail CLOSED when the sum does not reduce. An unavailable verdict redirects the restoration to a replacement grant (LG-14), so the customer keeps the money either way; treating a lot whose arithmetic is already broken as available would put value back into it.

### `Allocation`

Allocation is one lot's share of a plan.

### `ErrInsufficientCredit`

ErrInsufficientCredit means the lots could not cover the requested amount. It is the confirmed-insufficiency signal AZ-30 maps to 402 — as opposed to any unavailability, which maps to 503.

### `SortAllocationOrder`

SortAllocationOrder puts lots in LG-10's total order:

```text
(spend_priority ASC, expires_at ASC NULLS LAST, created_at ASC, grant_id ASC)
```

The order is TOTAL, which is the point: `created_at` then `grant_id` make it impossible for two concurrent allocations under the wallet lock to produce different plans, so LG-I13 ("every allocation plan is a deterministic function of (wallet state, amount)") holds without depending on the caller's iteration order or on the database's row order.

`expires_at ASC NULLS LAST` spends soonest-expiring money first, which is the customer-favourable choice.

### `lessInAllocationOrder`

- `switch {`: NULLS LAST: a lot with no expiry sorts after every lot that has one.

### `PlanAllocation`

PlanAllocation allocates `amount` across `lots` in LG-10 order.

`holds` maps grant_id to the amount already held against that lot by ACTIVE or STRANDED authorizations and by refund reservations. A hold is not a debit, so it does not reduce `Remaining` (LG-3) — but it must reduce what a NEW allocation may take, or two concurrent authorizations would each be issued against the same money and `reserved <= Σ grant_remaining` (LG-I3) would break. Passing holds in rather than deriving them here keeps the planner a pure function of its inputs.

It refuses rather than partially allocating: a hold for less than the requested ceiling is not a smaller authorization, it is an authorization for an amount nobody asked for.

- `for id, held := range holds {`: The hold map is VALIDATED, not trusted. A negative hold would increase the free amount and let an authorization exceed what the lot holds; a hold larger than the lot is corrupt state, and letting it fall through to "this lot has nothing free" would report a wallet whose state is UNKNOWN as a confirmed insufficiency — a 402 telling the customer to buy credits for a problem that is ours (AZ-30/AZ-31 keep those two answers apart).

### `LapsedGrant`

LapsedGrant names a lot whose term has elapsed and that still holds value.

### `LapsedCreditTotals`

LapsedCreditTotals is the deployment-wide lapsed credit whose expiry is not written yet. Amount is a decimal string: it sums every wallet, so it is not bounded by the per-wallet money type.

## inbox.go

### `InboxState`

The provider inbox.

\# Why this is a state machine and not the donor's claim table

The donor's webhook ledger was one `INSERT` whose unique violation meant "already handled" (webhook.go:100-109). That is exactly right about the EFFECT and silent about everything else: a claimed event whose handler then crashed is indistinguishable from a completed one, so the credit never lands and nothing notices. The donor knew — its own comment says a scanner is the backstop and "a missed credit that self-heals beats a double credit that does not".

This is that claim upgraded to the states the plan asks for:

```text
received → processing → processed
               ↘ failed → (lease expires / ops replay) → processing → …
```

The division of labour is the important part, and it is NOT what the donor's shape implies:

- the INBOX provides AT-LEAST-ONCE delivery. Its claim is a renewable lease, so a worker that dies mid-effect does not strand the event.
- EXACTLY-ONCE is provided by the LEDGER, through LG-7's `(effect_type, source_id)` uniqueness on `deposit:<id>`. Nothing about the inbox is load-bearing for it.

That split is the only one that survives a crash between the claim and the effect, which is the specific kill point the design makes a gate. A claim that tried to BE the exactly-once guarantee has to be released before the effect (double credit) or after it (lost credit); there is no third option.

### `InboxReceived`

InboxReceived is a verified, stored event nobody has claimed.

### `InboxProcessing`

InboxProcessing is a claimed event with a live lease.

### `InboxFailed`

InboxFailed is a retryable failure. It carries the error, because a failed event with no reason is one an operator can only guess about.

### `PaymentEvent`

PaymentEvent is one inbox row.

### `PaymentEvent.ProviderEventID`

ProviderEventID is the primary key: the provider's own event id, verbatim. It is the only identifier both sides agree on, so a redelivery cannot invent a new one.

### `PaymentEvent.SettlementCommand`

SettlementCommand is the ONE command this event's economic effect maps to . Three different Stripe event types can all mean "this deposit is paid", and they converge here on a single key rather than each crediting once.

### `PaymentEvent.ClaimGeneration`

ClaimGeneration is the FENCING TOKEN. It is incremented by every claim and by every operator replay, so "I hold this event" is a fact a stale worker cannot assert: it carries the generation it was handed, and the row has moved on.

`claimed_by` alone cannot fence, because a worker whose lease expired still knows its own name — so its late Finish would clear whichever worker (or operator) holds the event now.

### `PaymentEvent.ReplayedAt`

ReplayedAt and ReplayedBy are set by the audited ops replay verb.

They are load-bearing rather than informational: a replayed event's payload is HISTORY an operator asked to re-run, not a fresh notification, so its "paid" claim must be re-checked against the provider's CURRENT state before anything is credited. A payment that has since been refunded or disputed must not credit because a stored payload still says it once settled.

### `PaymentEvent.Outcome`

Outcome is what the drain DID with this event, recorded on the row (B4a).

`SettlementCommand` says which economic effect happened and is empty for every event that caused none — which conflates "not ours", "nothing to do", "refused" and "ignored". B4a needs those apart: a dispute that resolves to no deposit of ours is money leaving the account with no customer behind it, and "processed, no command" is not a record anybody can read afterwards.

### `PaymentEvent.Age`

Age is how long the event has been in the inbox. The ops surface and the age-based alert both read it.

### `PaymentEvent.Stuck`

Stuck reports whether the event has been un-processed for longer than `threshold`. It is the alert predicate, and it deliberately ignores `state`: an event stuck in `processing` because its worker keeps dying and one stuck in `failed` because the command keeps refusing are the same operational problem.

### `PaymentEvent.Claim`

Claim is the FENCING TOKEN a worker presents when it finishes with an event.

It is (event, owner, generation) rather than just the event id, and the generation is what makes it a token rather than a label. `claimed_by` alone cannot fence: it is a worker identity, and a worker whose lease expired still knows its own identity — so its late Finish would clear whichever worker holds the event now, or overwrite an operator's replay. The generation moves on every claim and every replay, so a stale holder's token is simply out of date.

### `InboxClaim`

InboxClaim is what [PaymentEvent.Claim] returns. It travels as a value so a caller cannot finish an event it did not claim by constructing the id alone.

### `ErrInboxClaimFenced`

ErrInboxClaimFenced is what a stale worker gets when it tries to finish or fail an event whose claim has moved on.

It is NOT an alarm. On a multi-replica deployment a lease expiring mid-flight is ordinary — that is what makes the claim renewable — and the correct outcome is that the stale worker's write does nothing. It carries the authorization protocol's own `fenced_out` code because it is the same idea: a writer holding an out-of-date token is refused rather than allowed to clobber.

### `InboxResult`

InboxResult is what a drain pass has to say about an event it finished.

It is a struct rather than three parameters so a new field cannot be added at the store and silently left unset at half the call sites — and there are eight of them, one per way an event can end.

### `InboxResult.SettlementCommand`

SettlementCommand is the economic effect this event caused, empty when it caused none. One command per provider economic effect.

### `InboxResult.Detail`

Detail is a short human-readable note: which amount, which refusal. It is what an operator reads before opening the payload.

### `InboxOutcome`

InboxOutcome is the closed vocabulary of what a drain pass did with an event.

One vocabulary for three consumers — the metric label, the row's `outcome` column and the log line — so an operator reading a dashboard and an operator reading a row see the same word. A per-consumer set would drift within a release.

### `OutcomeIgnored`

OutcomeIgnored is an event type this service does not act on. The row is kept because "the provider told us X and we did nothing" is a fact worth having when a dispute or a support question arrives later.

### `OutcomeUnattributed`

OutcomeUnattributed is a PAYMENT event that resolves to no deposit. Ordinary: one Stripe account can serve more than this service.

### `OutcomeStatusRecorded`

OutcomeStatusRecorded is a non-paying event whose status was applied.

### `OutcomeRegressionRefused`

OutcomeRegressionRefused is the monotone guard firing — the correct outcome for a late failure event after a settled payment.

### `OutcomeCredited`

OutcomeCredited / OutcomeCreditReplayed / OutcomeStatusReconciled are the three ways an authoritative payment re-read can end.

### `OutcomeDisputeRecorded`

B4a OutcomeDisputeRecorded is a dispute whose state was recorded with no money effect: an inquiry, or a state we already knew.

### `OutcomeDisputeDebited`

OutcomeDisputeDebited is a chargeback whose reversal this event applied.

### `OutcomeDisputeCompensated`

OutcomeDisputeCompensated is a won or prevented dispute whose reversal this event compensated (LG-13).

### `OutcomeDisputeTransitionRefused`

OutcomeDisputeTransitionRefused is a redelivery re-asserting an earlier state. The ordinary case, and not an error.

### `OutcomeExternalRefundReversed`

OutcomeExternalRefundReversed is a dashboard refund this event reversed.

### `OutcomeExternalRefundNoExposure`

OutcomeExternalRefundNoExposure is a refund against a deposit whose reversible exposure was already gone — a second refund after a chargeback, most often. Nothing to take back, and NOT an error.

### `OutcomeInternalRefund`

OutcomeInternalRefund is a refund OUR OWN refund flow issued, so this path must not reverse it a second time.

### `OutcomeRefundNotSettled`

OutcomeRefundNotSettled is a refund the provider has not completed. An ACH refund can sit `pending` for days and can still fail.

### `DepositCreditCommand`

DepositCreditCommand is the settlement-command key for a deposit's credit.

ONE command per provider ECONOMIC EFFECT. `checkout.session. completed`, `checkout.session.async_payment_succeeded` and `payment_intent.succeeded` are three notifications of one economic fact — this deposit was paid — and they all converge here. The key is also the ledger source key's sibling: the effect is keyed on the deposit id (LG-9), so the command being idempotent and the effect being unique are the same statement twice.

### `InboxBackoff`

InboxBackoff is the retry schedule for a failed event.

Capped rather than unbounded: past the cap the event is a human problem, and the ops surface exists so a human can see it. An exponentially growing delay would eventually mean "never" while still looking like progress.

## lifecycle.go

### `LifecycleHandler`

LifecycleHandler is the billing-side entry point for the org lifecycle facts of BS-16. Core writes them to its billing_lifecycle_outbox and posts them to /internal/v1/subjects/lifecycle.

BS-18: billing never infers a delete from a missing upsert or from a `scope.purge`, which is an RBAC-cleanup instruction with no ordering guarantee relative to the org row.

### `LifecycleHandler.HandleEvent`

HandleEvent consumes one fact idempotently, keyed on (kind, billing_subject_id, event_id).

### `LifecycleSource`

LifecycleSource produces lifecycle facts. Draining it is the consumer's job.

### `LifecycleSource.Drain`

Drain delivers every fact currently available to `handle`, in order, and returns the number delivered. It MUST NOT swallow a handler error: a fact billing failed to apply has to be retried, not acknowledged.

### `LifecycleSource.Name`

Name identifies the source in logs and in readiness output, so an operator can tell "the outbox is quiet" from "billing is not wired to an outbox at all". Those two look identical in a metric and are not the same incident.

### `StoreLifecycleHandler`

StoreLifecycleHandler adapts a Store into a LifecycleHandler.

### `StoreLifecycleHandler.HandleEvent`

HandleEvent validates the subject id at the boundary (BS-2) and delegates.

- `if ev.IntoSubjectID == ev.SubjectID {`: BS-9 / LG-28b: a self-merge is refused. Everything else about a merge (value and debt both crossing, in opposite ledger directions) is legal, including the V>0 AND D>0 case that an earlier ADR draft wrongly forbade.

### `PushLifecycleSource`

PushLifecycleSource is the source when the facts arrive over HTTP.

It produces nothing on Drain: there is nothing to poll.

It exists so the boot line is true. The interface was written for a reader that polls core's outbox table, which would mean billing holding a connection to core's schema — a cross-service database read the microservices split forbids. Core already owns the outbox, the dispatcher, the ordering and the lag SLO, so the fact travels as a request and this type records that choice.

### `PushLifecycleSource.Name`

Name identifies the push route.

### `PushLifecycleSource.Drain`

Drain delivers nothing: the events arrive as requests.

### `DrainLifecycle`

DrainLifecycle wires a source to a handler and drains everything currently available, returning how many facts were applied.

It is called once at boot.

- `return err`: BS-17: the facts are at-least-once, so a failure MUST NOT be acknowledged — it has to be retried.
- `log.Error().`: BS-11: a refusal is recorded by the handler AND surfaced here. A silently-dropped lifecycle event is indistinguishable from one that never arrived, and the two need different operator responses.

## opsreport.go

The operator READ surface.

Every ops verb this service had was a queue: stuck inbox events, nonterminal deposits, refund orders, disputes. An operator standing up billing for a platform has a prior question — what is the state of the whole book — and had no way to ask it short of a psql session on the ledger. These types are the answer: cross-tenant totals, a wallet listing, one wallet in full, and the fee schedules as they stand. All of it is read-only; the ledger is mutated only through the verbs that already exist.

Amounts are carried as decimal strings, exactly as the customer credits endpoint carries them, so a consumer never learns a float.

### `OpsWalletRow`

OpsWalletRow is one wallet as an operator sees it: the subject's display name beside the balances, the activation and freeze state, and the auto top-up policy.

### `OpsWalletRow.Available`

Available is ledger balance minus every hold, computed by the database in exact numeric arithmetic so it is the same figure the customer's own credits endpoint shows.

### `WalletListQuery`

WalletListQuery narrows the wallet listing. Zero values mean "no filter"; Limit 0 means the store's default.

### `WalletListQuery.ActivationState`

ActivationState keeps only wallets in this state (DISABLED, SHADOW, …).

### `WalletListQuery.FrozenOnly`

FrozenOnly keeps only wallets with an active freeze.

### `WalletListQuery.Search`

Search matches the subject id or display name, case-insensitively.

### `DefaultWalletListLimit`

The listing's page bounds, shared by the HTTP layer and the store so the advertised ceiling and the enforced one are the same number.

### `OpsWalletStateTotals`

OpsWalletStateTotals is one row of the wallets-by-activation-state table.

### `OpsDepositStatusTotals`

OpsDepositStatusTotals is one row of the deposits-by-payment-status table. Gross and fee are in minor units because that is how they were quoted; credited principal is the ledger's decimal.

### `OpsDailyDeposits`

OpsDailyDeposits is one day of credited deposits.

### `OpsStateCount`

OpsStateCount is a (state, count, amount) row for the queues.

### `OpsReport`

OpsReport is the whole book at one instant.

### `OpsReport.Since`

Since bounds the daily series; the totals are all-time.

### `FeeScheduleRow`

FeeScheduleRow is a fee schedule as stored, rate carried as text so the exact rational survives the wire.

### `OpsReportStore`

OpsReportStore is the read port behind the operator surface. Nil in the HTTP wiring leaves the routes unmounted, on the same presence-gates-mounting rule the rest of the service follows.

### `OpsReportStore.OpsReport`

OpsReport aggregates the book. since bounds the daily deposit series.

### `OpsReportStore.ListWalletsForOps`

ListWalletsForOps lists live (non-tombstoned) wallets, newest activity first.

### `OpsReportStore.ReadWalletForOps`

ReadWalletForOps returns one wallet, or (nil, nil) when the subject has none.

### `OpsReportStore.ListFeeSchedules`

ListFeeSchedules returns every schedule, current first.

## ports.go

### `Store`

Store is the port the infrastructure layer implements. Per AGENTS.md R1 the domain declares it and owns none of its SQL.

It is deliberately COARSE — one method per typed operation of LG-20, taking a command and returning a result — rather than fine-grained CRUD. The reason is LG-20 itself: "all mutations go through a closed set of typed operations over ONE wallet-lock + idempotency primitive. There is no ad-hoc SQL path into a financial table." A port exposing `UpdateGrant` or `InsertEffect` would be exactly that ad-hoc path, one caller away from a wallet whose aggregates no longer match its lots.

Every effect-applying method has the same internal shape: lock the wallet → conditionally insert the effect → mutate lots and debt → update the materialized balances → assert LG-1..LG-4 before commit.

The authorization protocol (ADR-0001)

Reversals and corrections (ADR-0003 §4/§5, ADR-0002 §8)

### `Store.ProvisionWallet`

ProvisionWallet is get-or-create under the org_public_id UNIQUE constraint, and MUST be safe under concurrency: two racing callers converge on ONE wallet (PP-4's spirit applied to the wallet row).

### `Store.ReadWallet`

ReadWallet returns the wallet without creating one. A missing wallet is a ProtocolError with CodeWalletNotFound, never a zero-valued wallet: a zero-valued wallet reads as "funded with nothing", which is a different and answerable fact.

### `Store.ReadAuthorization`

ReadAuthorization returns nil, nil when no row exists — the RowAbsent case the guards need to distinguish from an error.

### `Store.ReadSubjectStatus`

ReadSubjectStatus returns the wallet and its lifecycle state in ONE statement, for the core-facing status route.

It is its own method rather than two calls to ReadWallet and a subject read for two reasons, and both are about the answer being ONE fact. The design budgets core's pre-flight at exactly one billing RTT, so the route must not pay two database round trips either; and the freeze epoch and the freeze STATE have to come from the same row version, because a freeze landing between two reads produces a lease that says OK and carries the epoch that was supposed to invalidate it (AZ-34 defeated by a race).

A missing wallet is CodeWalletNotFound, exactly as ReadWallet answers it: a status read must not provision, because provisioning on read would turn a misrouted request into a wallet.

### `Store.CreateGrant`

CreateGrant is idempotent on SourceKey. A duplicate with an equal specification returns the stored lot; a duplicate with a different one is a conflict.

### `Store.ExpireGrant`

ExpireGrant is LG-20 op 10. It writes one expiry_debit and MUST NOT reduce outstanding_debt (LG-15): expiring credit does not forgive debt, and a later deposit still repays the debt first.

### `Store.ListGrants`

ListGrants returns the wallet's lots in LG-10 order. Read-only, for the credits surface and for tests.

### `Store.ApplyReversal`

ApplyReversal is LG-20 op 5: revoke the reversed deposit's own lots (LG-12), turn the residue into per-source debt (LG-5), freeze the wallet.

### `Store.ApplyLateEvidence`

ApplyLateEvidence is ADR-0002 §8's Option B: the CAS-guarded correction keyed on (charge_event_id, evidence_id), discharging IssueCustomerCredit as an LG-18 downward correction in the same transaction.

### `Store.ApplyLifecycleEvent`

ApplyLifecycleEvent consumes one BS-16 fact idempotently and records the decision — including a REFUSAL, because a silently-dropped lifecycle event is indistinguishable from one that never arrived.

### `Store.SetFreeze`

SetFreeze is LG-20 op 12. It writes no effect and bumps freeze_epoch (AZ-34), which invalidates every outstanding status lease with a lower epoch without having to reach its holders.

### `Store.ResolveAlias`

ResolveAlias implements BS-12c's three-valued resolver. The three answers are not interchangeable: GONE must not fall through to UNKNOWN, because UNKNOWN is what triggers a provisioning or new-subject path.

### `Store.RecordAlias`

RecordAlias inserts a new alias version, superseding the previous one in the SAME transaction and re-asserting exactly-one-active before commit (BS-12b).

### `Store.CheckWalletInvariants`

CheckWalletInvariants re-derives every LG invariant from the underlying rows rather than from the materialized columns, so it can detect the one class of bug the in-transaction assertion cannot: a materialized column that is self-consistent but no longer matches its own history.

### `CreateGrantCommand`

CreateGrantCommand creates one lot. It is a full specification, never a bare amount (LG-14b): a lot missing its kind, its lifetime or its refundability is one no reconciliation can trace and no expiry job can process correctly.

### `CreateGrantCommand.SpendPriority`

SpendPriority is snapshotted onto the lot so a later policy change never re-orders money that is already banked. Zero means "use the default for this kind".

### `CreateGrantCommand.OriginalLotID`

OriginalLotID links a replacement lot to the lot it stands in for (LG-14b), which is what keeps LG-I9's per-lot exactness checkable across the redirect.

### `CreateGrantCommand.CountsAsPurchasedPrincipal`

CountsAsPurchasedPrincipal marks the lot as customer cash, for the `purchased_principal` figure the credits surface exposes.

### `ExpireGrantCommand`

ExpireGrantCommand is idempotent on GrantID: the effect key is ('expiry_debit', grant_id).

### `ExpireGrantCommand.DeferIfFrozen`

DeferIfFrozen refuses to expire a lot on a frozen wallet. The unattended sweep sets it: a dispute's withdrawal can still be waiting to revoke this lot, and expiring it first would turn that revocation into customer debt.

### `AuthorizeCommand`

AuthorizeCommand is ADR-0001's Authorize. Billing never mints ChargeEventID (AZ-6).

### `AuthorizeCommand.DeadlineAt`

DeadlineAt is informational only (AZ-23): billing has no timer that releases a hold, so its expiry emits metrics and pages and nothing else.

### `ResolveCommand`

ResolveCommand is Capture or Release. The two share one command because they share one envelope (AT-19c) — two structs that must be kept in sync would drift, and the resolution KIND is itself part of the compared semantic core (AZ-20g).

### `CancelCommand`

CancelCommand is ADR-0001's Cancel. It creates a TOMBSTONE when no row exists (AZ-7), which is what makes cancel a complete compensation for "I sent an Authorize and never learned its outcome".

### `CancelCommand.NonContactProof`

NonContactProof is core's assertion that the provider was never contacted (AZ-10). Billing records it verbatim for audit; billing does not and cannot verify it.

### `StrandCommand`

StrandCommand marks an ACTIVE hold as STRANDED. STRANDED is NOT terminal (AZ-1) — it is ACTIVE with an alarm attached — and the hold deliberately stays.

### `OperationResult`

OperationResult is the truthful state after one authorization operation (ADR-0001 §2a's response column), plus what the caller owes.

### `OperationResult.State`

State is the ACTUAL stored state, which is not always the state the operation asked for: AZ-14 requires a money-equivalent terminal mismatch to answer 200 with the real state so the sender stops retrying.

### `OperationResult.Code`

Code is the protocol code from the transition table.

### `OperationResult.DecidedBy`

DecidedBy names the precedence step that produced the outcome, so an operator can see WHICH guard answered.

### `OperationResult.StoredResult`

StoredResult is true when the answer came from an already-terminal row rather than from a fresh transition.

### `OperationResult.Obligations`

Obligations the caller MUST discharge (AZ-29a). Returned as data, never as a queryable predicate: a boolean nobody calls is a breaker that never trips, and the thing being forgotten is what stops a mispriced route bleeding indefinitely.

### `OperationResult.CustomerCharge`

CustomerCharge is the amount actually captured, zero otherwise.

### `OperationResult.Currency`

Currency denominates Reserved and CustomerCharge.

It is on the result — and therefore on the wire — because an amount without its currency is not a money value. Core validates the grant against the currency it asked for and FAILS CLOSED without one: a hold denominated in something other than the attempt's currency does not bound the request at all, and every later comparison against it (the AT-20 settlement validation, the AT-28d cap) would be arithmetic between two different units.

It is the STORED currency, not the requested one, and the distinction is the point: on a replay the answer describes the authorization that exists, so a caller retrying with a different currency learns that from the field rather than from having its own value echoed back at it.

### `OperationResult.Wallet`

Wallet is the post-operation snapshot, so a caller does not need a second round trip to learn what it now holds.

### `OperationResult.Problem`

Problem carries the projection's diagnostic text. It is LOGGED with the scale label of the money package, never returned on the wire verbatim.

### `EffectResult`

EffectResult is the outcome of a non-authorization effect operation.

### `EffectResult.Duplicate`

Duplicate is true when (effect_type, source_id) already existed with an equal payload, so the stored effect was returned and nothing was written (LG-7).

### `ReversalCommand`

ReversalCommand applies a chargeback or dispute. DepositID scopes the revocation: LG-12 forbids a reversal from reaching another deposit's lots.

### `ReversalCommand.DisputeID`

DisputeID is the reversal's own key: ADR-0003's `dispute_id / provider_reversal_id` for the `reversal` effect, and the `debt_source_id` of any obligation the residue creates. For a dashboard refund it is the refund object's key (billing.ExternalRefundSource).

### `ReversalCommand.Origin`

Origin decides whether the wallet is FROZEN by this reversal.

### `ReversalOrigin`

ReversalOrigin says why money is being taken back, which is what decides whether the wallet is frozen (a dispute freezes).

A chargeback freezes because money is actively in dispute and we do not yet know who keeps it. A refund WE caused — an operator in the provider dashboard, or a refund the provider issued to prevent a dispute — is a decision, not a dispute: there is nothing to adjudicate, and freezing the customer for a refund they asked for would be a support incident. Any debt it creates is still enforced by the debt gate (402 for paid AND free), so the reversal is not consequence-free.

### `ReversalOriginDispute`

ReversalOriginDispute is the ZERO VALUE deliberately. A reversal whose origin nobody stated is treated as a chargeback and freezes the wallet, because the opposite default would make a forgotten field into a wallet that was charged back and kept trading.

### `ReversalOriginExternalRefund`

ReversalOriginExternalRefund is a refund issued outside our refund flow. It takes credit back and does not freeze.

### `ReversalOrigin.Valid`

Valid reports whether the origin is one this binary knows.

It is checked rather than assumed because the freezing branch is the DEFAULT: an unknown or misspelled origin would otherwise be silently treated as a chargeback, and a refund applied that way would take a dispute hold that no dispute transition will ever release — a wallet frozen forever by a typo.

### `ReversalResult`

ReversalResult reports the split between revoked lot value and new debt.

### `LateEvidenceCommand`

LateEvidenceCommand submits one correction assertion.

### `LateEvidenceCommandResult`

LateEvidenceCommandResult is the stored result plus the protocol answer and the ledger effect the customer credit was discharged as (if any).

### `LateEvidenceCommandResult.CreditEffectID`

CreditEffectID is the charge_correction_credit effect that discharged IssueCustomerCredit, empty when the correction owed no credit.

### `FreezeCommand`

FreezeCommand freezes or unfreezes a wallet through the MANUAL hold. Both bump freeze_epoch (AZ-34).

`Freeze: false` releases the operator's own hold only. A wallet a dispute is still holding stays frozen, and clearing that requires `Force` — see [Store.SetFreeze] and [FreezeHoldKind].

### `FreezeCommand.Force`

Force releases every active hold, not just the manual one. It requires an actor: it clears holds this process did not place.

### `LifecycleEvent`

LifecycleEvent is one BS-16 fact.

### `LifecycleEvent.EventID`

EventID is the third component of BS-16's idempotency key (kind, billing_subject_id, event_id).

### `LifecycleEvent.SubjectVersion`

SubjectVersion is BS-11a's monotone per-subject version. Billing MUST ignore any event whose version does not exceed the recorded one.

### `LifecycleEvent.IntoSubjectID`

IntoSubjectID is set on org.merged only.

### `RecordAliasCommand`

RecordAliasCommand inserts a new alias version. Retargeting and retirement share this shape because BS-12c makes retirement an ordinary superseding version rather than an in-place flag write.

## provider.go

Provider identity, keys, capabilities and the inbound-event vocabulary .

Everything in this file is provider-NEUTRAL by construction: the domain names the providers it knows, says how their ids become keys, and declares the shape an adapter has to fill in — and it imports no SDK and no HTTP package (R1, MP-6). The adapters live in their own infrastructure packages and are the only importers of their SDK or HTTP client (MP-1).

Mapped enums (MP-7)

Three enums for three different questions. Every domain predicate reads the mapped field; the raw provider word stays beside it for operators and is never compared.

The registry (MP-1, MP-4, MP-5)

### `ProviderName`

ProviderName identifies a payment provider adapter in the registry and on every row that carries a provider object.

### `ProviderStripe`

ProviderStripe is the original provider. Its keys are UNQUALIFIED (see [ProviderKey]) so every row, ledger source, hold key and audit line written before a second provider existed stays byte-identical.

### `ProviderAirwallex`

ProviderAirwallex is the second acquirer.

### `KnownProviders`

KnownProviders is the closed set this binary can route to. A row whose provider is outside it is a schema newer than the code and is refused, never defaulted (MP-4).

### `ProviderName.Valid`

Valid reports whether the name is one this binary knows.

### `ParseProviderName`

ParseProviderName accepts the known spellings, case-insensitively, and nothing else. Empty is reported as invalid: the caller decides whether an absent provider means "the default" (a purchase request) or "refuse" (a row).

### `providerKeySeparator`

providerKeySeparator joins a provider name and a bare id into a qualified key.

### `ProviderKey`

ProviderKey turns a provider's own id into the string this service KEYS on (MP-3): the inbox primary key, the dispute primary key, the ledger source id of a reversal and its allocations, the freeze hold key, the external-refund settlement key, `refund_orders.provider_refund_id` and the refund-debit payload's `provider_refund_id`.

It is `id` for Stripe and `<provider>:<id>` for every other provider. The asymmetry is the point rather than a compromise: Stripe's history is written with bare ids, and a qualified key for Stripe would re-key every existing row, ledger effect and hold — while a bare key for a second provider would let two providers collide on one namespace. Adapters receive and return the BARE id; the qualification happens here, once, at the boundary where an id becomes a key.

An empty id stays empty, so a caller's "nothing to key on" check keeps working.

### `SplitProviderKey`

SplitProviderKey is the inverse of [ProviderKey], for the ops surface: a key with a known provider prefix splits into (provider, bare id); anything else is Stripe's bare id. A Stripe id never contains a colon, so the two cannot be confused.

### `ProviderCapabilities`

ProviderCapabilities is what an adapter declares about its provider (MP-13). The service consults these before offering a surface, so a missing capability is an absent field or a fallback rather than a runtime 501. Nothing in the service branches on [PaymentProvider.Name]; it branches on these.

### `ProviderCapabilities.HostedSessions`

HostedSessions: the provider has a server-side hosted-payment object (a Stripe Checkout Session) that can be read on its own by id. Without it the payment intent is the authoritative read for every deposit.

### `ProviderCapabilities.ServerMintedCheckoutURL`

ServerMintedCheckoutURL: the hosted page is a URL the server receives on create. Without it the browser launches the hosted page itself from the intent id and client secret ([HostedLaunch]).

### `ProviderCapabilities.ProviderReceiptURL`

ProviderReceiptURL: a settled charge carries a receipt URL. Without it the Tokevo receipt is published regardless of receipt mode (MP-14).

### `ProviderCapabilities.ProviderDefaultCard`

ProviderDefaultCard: the customer object has a default payment method the service mirrors its own default onto. Without it the mirror is a no-op.

### `ProviderCapabilities.LivemodeOnEvents`

LivemodeOnEvents: every object and event carries its own livemode flag. Without it the adapter derives livemode from its configured environment and asserts it on every fact it returns (MP-8).

### `ProviderCapabilities.FundsWithdrawnEvents`

FundsWithdrawnEvents: the provider announces the moment a dispute takes the money. Without it the dispute state mapping decides.

### `ProviderCapabilities.SettlementID`

SettlementID: a settled charge carries a settlement / balance-transaction handle finance reconciles against.

### `ProviderCapabilities.SeparateConfirm`

SeparateConfirm: charging a saved card is a create followed by a confirm, and the intent id has to be stamped between the two (MP-15).

### `ProviderCapabilities.DisputeListingByTime`

DisputeListingByTime: disputes can be listed by update time, so the discovery pass can run for this provider.

### `ProviderCapabilities.SaveCardDuringPayment`

SaveCardDuringPayment: a card can be saved as part of a payment (`setup_future_usage`). Without it SaveForFutureUse is refused for this provider and cards are saved through the setup path only.

### `ProviderCapabilities.PausableCards`

PausableCards: a saved card the provider still holds can be temporarily unchargeable (an Airwallex PAUSED or unverified consent). With it the service re-reads the card before a saved-card charge and refuses `card_unusable`; without it an attached card is chargeable by definition and no provider read is spent before the charge.

### `IdempotencyPolicy`

IdempotencyPolicy is what an adapter declares about its provider's idempotency keys (MP-10).

### `IdempotencyPolicy.MaxKeyLen`

MaxKeyLen is the longest key the provider accepts. Where it is shorter than our persisted key the adapter derives a fixed-length key FROM the persisted key (never from the body) and the derived value is persisted too.

### `IdempotencyPolicy.RetentionWindow`

RetentionWindow is how long the provider honours a key. ZERO means UNKNOWN, and unknown means no automatic re-drive of a money-moving create: the deposit parks on the first ambiguous failure instead.

### `IdempotencyPolicy.ReDriveAllowed`

ReDriveAllowed reports whether re-presenting a persisted key is documented to be safe: the window is KNOWN and the operation is younger than it.

- `return p.RetentionWindow > 0 && age >= 0 && age < p.RetentionWindow`: A NEGATIVE age (a future CreatedAt, a clock that went backwards) is not "young", it is unknown — and unknown parks.

### `WebhookEnvelope`

WebhookEnvelope is the transport-neutral inbound webhook: the headers, the raw body and when it arrived. The HTTP layer builds it; the adapter verifies it. It is a domain struct so the port needs no net/http import (MP-6, R1).

### `WebhookEnvelope.Header`

Header returns the first value of a header, matched case-insensitively, or "" — the same contract as net/http's Header.Get without importing it.

### `ProviderEvent`

ProviderEvent is a VERIFIED inbound event, provider-neutral. It is what the inbox stores and what [PaymentProvider.Classify] reads.

`Payload` is the RAW verified body, kept whole so a decision can always be re-derived from what the provider actually said. `Livemode` is the event's own band where the provider carries one and the adapter's configured band where it does not (MP-8) — never the zero value.

### `ProviderEvent.ReceivedAt`

ReceivedAt is when the envelope arrived; zero for a stored event re-parsed by the drain.

### `ProviderEvent.Key`

Key is the inbox primary key for this event (MP-3).

### `EventKind`

EventKind is which of the four provider flows an event belongs to. The drain routes on it rather than on the event type, so a new member of a provider's event set needs no change at the routing site (MP-6).

### `EventKindPayment`

EventKindPayment is B3's flow: a deposit being paid for.

### `EventKindDispute`

EventKindDispute is a chargeback or an inquiry.

### `EventKindRefund`

EventKindRefund is money going back to the customer through a path that is not ours — a dashboard refund, or one the provider issued.

### `EventKindPaymentMethod`

EventKindPaymentMethod is a saved card attaching or detaching (P2).

### `PaymentMethodAction`

PaymentMethodAction is what a payment-method event asks for. It is an explicit action rather than the provider's event name, so the drain never has to know which provider spells "detached" which way (MP-6).

### `EventClassification`

EventClassification is what the inbox drain needs to know about one verified event. Every field is provider-neutral; the adapter fills it from the provider's own payload shape.

### `EventClassification.Kind`

Kind is which provider flow this event belongs to. Empty for an unactionable event.

### `EventClassification.PaymentMethodAction`

PaymentMethodAction is `attach` or `detach` for Kind == payment_method.

### `EventClassification.ReReadRequested`

ReReadRequested (MP-16) says: do not write StatusHint; run the ordinary reconcile of the deposit's own provider object and let the authoritative read decide. It is how a provider whose payment object outlives a failed attempt announces a failure without terminalising the deposit.

### `EventClassification.SettlementCommand`

SettlementCommand is empty for an event with no economic effect.

### `EventClassification.DisputeID`

DisputeID is the provider's dispute id (BARE), for a dispute event. It is the object the drain RE-READS; nothing else about a dispute payload is trusted.

### `EventClassification.DisputeStatusHint`

DisputeStatusHint is the status the payload claimed, carried for the log only.

### `EventClassification.SetupIntentID`

SetupIntentID, PaymentMethodID and CustomerID are the P2 identifiers: the setup the drain RE-READS, the card a detach names, and the customer through which OUR wallet is resolved.

### `EventClassification.RefundID`

RefundID is the provider refund (BARE) a refund event names. Carried for the log and the refusal message; the money decision comes from the authoritative enumeration of the charge's refunds.

### `EventClassification.DepositID`

DepositID, SubjectID and Binding are OUR metadata, read off the object. A CROSS-CHECK, never the authority — see the drain.

### `EventClassification.SessionID`

SessionID / PaymentIntentID / ChargeID are the object handles the payload carries, compared against the deposit's bound ones and never USED for money.

### `EventClassification.StatusHint`

StatusHint is the payment status this event implies, for AdvanceDeposit. A HINT: the credit path re-reads.

### `EventClassification.PaidClaim`

PaidClaim is true when the event ITSELF asserts the payment settled. A claim and nothing more; every paid claim is confirmed by a re-read.

### `EventClassification.Actionable`

Actionable is false for an event we store and do nothing with.

### `HostedPayment`

HostedPayment is what [PaymentProvider.CreateHostedPayment] returned. It replaces the Stripe-shaped CheckoutSession because a provider need not have a session object at all: the deposit anchors on whichever id came back ([Deposit.Anchor]), and the browser launches the page from [HostedLaunch].

### `HostedPayment.SessionID`

SessionID is the hosted session's id, when the provider has one.

### `HostedPayment.PaymentIntentID`

PaymentIntentID is the payment intent's id, when the create returned one.

### `HostedPayment.Status`

Status and PaymentStatus are the provider's own vocabulary, verbatim, for the log; the mapped [PaymentStatus] travels beside them.

### `HostedLaunch`

HostedLaunch is how the browser reaches the hosted page: a URL the server minted (Stripe), or an intent id plus client secret the browser's provider SDK launches from (Airwallex). Exactly one shape is populated — ENFORCED by the deposit service's launch-shape rule (hostedLaunchAgrees), which refuses a launch carrying both shapes, neither, or the wrong one for the provider's capabilities before it is stored or published; BrowserLaunched is only read after that rule has passed.

### `HostedLaunch.ForSessionID`

ForSessionID is the hosted session the adapter read URL off, so the service can prove the URL belongs to the session the deposit binds before either is stored or handed to a browser. Adapter-to- service only: never serialized.

### `HostedLaunch.BrowserLaunched`

BrowserLaunched reports whether the browser has to launch the page itself.

### `ConfirmPaymentIntentInput`

ConfirmPaymentIntentInput is the second half of a two-step saved-card charge (MP-15). It is JSON-marshalled into `purchase_operations.provider_confirm_request` BEFORE the call and replayed verbatim, so every field is fixed by the deposit and the persisted create request.

### `ConfirmPaymentIntentInput.PaymentMethodID`

PaymentMethodID is the saved card's provider handle (a consent id for Airwallex).

### `ConfirmPaymentIntentInput.OffSession`

OffSession marks the job's charge: no customer present, so a challenge is a decline.

### `ConfirmIdempotencyKey`

ConfirmIdempotencyKey derives the confirm's key from the deposit, in its own namespace so a create and its confirm can never replay each other's answer.

### `ProviderDisputeListing`

ProviderDisputeListing is [PaymentProvider.ListChargeDisputes]'s answer. `Complete` is true only when the provider's paging finished; an incomplete listing is never summed or acted on as if it were whole. (The ops listing row is the unrelated [DisputeListing].)

### `PaymentIntentState`

PaymentIntentState is a payment intent's mapped state.

### `PaymentIntentState.Valid`

Valid reports whether the state is one this binary knows.

### `PaymentIntentState.PaymentStatus`

PaymentStatus maps the intent state onto the deposit's payment-status aggregate. `requires_payment_method` is "waiting for the customer to present a card" — the intent analogue of an open session — and maps to CHECKOUT_CREATED. An unrecognised state maps to PROCESSING, nonterminal: an unknown provider state is one the sweep should keep asking about, and a terminal guess would abandon a payment that may have settled.

### `SetupState`

SetupState is a setup / consent's mapped state.

### `RefundState`

RefundState is a provider refund object's mapped state.

### `RefundState.Valid`

Valid reports whether the state is one of the four the schema admits.

### `RefundState.Terminal`

Terminal reports whether the provider will not move this refund again. An EMPTY or unknown state is NOT terminal: "I do not recognise this status" must never license a second create.

### `ProviderAvailability`

ProviderAvailability is the optional availability report of an adapter whose provider was unreachable at boot (MP-12). An adapter that does not implement it is always available.

### `ProviderRegistry`

ProviderRegistry maps a provider name to a built adapter and names the one new purchases go to. The deposit service holds the registry, not one provider; every code path that once called `s.provider.X(dep…)` resolves the adapter from the ROW's provider.

### `NewProviderRegistry`

NewProviderRegistry builds a registry. `defaultProvider` MUST name one of the registered adapters (MP-5); an empty registry with an empty default is legal and is what a deployment with no payment credential gets.

- `if _, ok := p.(DisputeDiscoverer); !ok {`: The capability is a PROMISE the discovery pass relies on; an adapter that declares it without the method would silently leave lost dispute webhooks undiscovered. Refused at boot, where it is a wiring error, rather than logged on every sweep.

### `ProviderRegistry.Names`

Names lists the configured providers, sorted.

### `ProviderRegistry.Len`

Len is how many providers are configured.

### `ProviderRegistry.DefaultName`

DefaultName is the provider new purchases go to (MP-5).

### `ProviderRegistry.Default`

Default returns the default adapter, refusing when none is configured.

### `ProviderRegistry.Get`

Get resolves the adapter for a row's provider. A provider not in the registry is a RECORDED REFUSAL with its own code, never a fallback to the default (MP-4); an adapter that reports itself unavailable answers a retryable 503 (MP-12).

- `return nil, ErrProviderNotConfigured(name)`: Rows written before the provider column existed read as Stripe; the store fills the column, so an empty name here is a programming error on a path that built facts by hand. Refused rather than defaulted.

### `ProviderRegistry.Has`

Has reports whether a provider is configured, without the availability check.

### `ProviderRegistry.Each`

Each calls fn for every configured adapter, in name order.

### `CodeProviderNotConfigured`

CodeProviderNotConfigured is the refusal for a row whose provider this deployment has no adapter for (MP-4).

### `ErrProviderNotConfigured`

ErrProviderNotConfigured is MP-4's recorded refusal: the row names a provider this process cannot talk to, and asking a different provider about it would be asking the wrong company about somebody else's object.

Terminal (the configuration will not change under a retry loop) and paging: a deposit, dispute or refund that cannot be routed is money nobody is watching.

### `ErrProviderUnavailable`

ErrProviderUnavailable is MP-12's degraded answer: the adapter is registered and its credential was never rejected, but the provider could not be reached at boot and the background retry has not succeeded yet. Retryable, 503.

## providerport.go

### `PaymentProvider`

PaymentProvider is the port every payment adapter implements (R1: the domain declares it, infrastructure owns the SDK or HTTP client).

ONE port, N adapters, one registry (plan multi-provider-billing.md MP-1). The first version of this comment recorded a decision NOT to port the donor's provider registry "for a deployment that has exactly one provider"; a second provider revisited that decision, and what was kept is the property that made the decision cheap to revisit — the boundary is provider-neutral in its types. Amounts are `int64` minor units in every direction (MP-9), ids cross as the provider's BARE ids and become keys only in the domain (MP-3), and the domain never sees an SDK type.

A note on narrowness: the P2 half below does have a "charge this saved card" verb. What replaces the old narrowness argument is the discipline the checkout create already has — a deposit-derived idempotency key, a body persisted before the call and replayed verbatim, and a client_operation_key per interval bucket so a crash is a replay.

P2: PaymentIntents, SetupIntents and saved cards

The "charge this saved card" verb the B3 comment above said did not exist now does (CreatePaymentIntent with a payment method, off-session, confirmed). What replaces the narrowness is the discipline the checkout create already has: a deposit-derived idempotency key, a body persisted before the call and replayed verbatim, and — for the job — a client_operation_key per interval bucket so a crash is a replay.

### `PaymentProvider.Name`

Name is the registry key and the value written into every row's `provider` column. Nothing in the service branches on it (MP-13); it is routing and persistence only.

### `PaymentProvider.Capabilities`

Capabilities declares what this provider can do, so the service can offer a surface or fall back rather than discover a 501 at runtime (MP-13).

### `PaymentProvider.IdempotencyPolicy`

IdempotencyPolicy declares the key-length limit and the DOCUMENTED retention window; zero retention means unknown and therefore no automatic re-drive of a money-moving create (MP-10).

### `PaymentProvider.Livemode`

Livemode is the band the configured credential operates in. Compared against the declared deployment band at BOOT, and against every inbound webhook event's own livemode (MP-8).

### `PaymentProvider.VerifyWebhook`

VerifyWebhook authenticates an inbound envelope — signature FIRST, then the payload — and returns the parsed event with its band asserted. An adapter whose provider carries no livemode on events fills Livemode from its configured environment (MP-8). Nothing before the signature check may branch on the body.

### `PaymentProvider.Classify`

Classify decides what one verified event means, in the domain's own vocabulary. Classification is provider work; what the drain does with the classification is domain work, and the drain imports no adapter (MP-6).

### `PaymentProvider.CreateCustomer`

CreateCustomer creates the provider-side customer for a wallet under the DETERMINISTIC idempotency key `wallet:<id>:customer:v1`.

Called only from inside [DepositStore.EnsureProviderCustomer]'s wallet lock, and only when no customer is bound yet.

### `PaymentProvider.CreateHostedPayment`

CreateHostedPayment creates the hosted-page payment for a deposit, under an idempotency key derived from the deposit ([CheckoutIdempotencyKey]). The answer carries whichever ids the provider minted and how the browser reaches the page ([HostedLaunch]); the deposit anchors on the ids.

### `PaymentProvider.ReadPayment`

ReadPayment fetches the AUTHORITATIVE current state of a deposit's payment, by checkout session id. It is the reconcile sweep's evidence source, and it exists so the sweep never has to infer a payment's state from the absence of a webhook.

### `PaymentProvider.ReadDispute`

ReadDispute is the AUTHORITATIVE read of one dispute, and it is what every dispute money effect rests on (B4a).

The discipline is B3's, unchanged: a stored webhook payload says what was true when the provider sent it, and a dispute's status is exactly the field that moves afterwards — an event asserting `needs_response` can arrive after the dispute was already won. So the payload attributes and the RE-READ decides.

### `PaymentProvider.ReadCharge`

ReadCharge is the authoritative read of a charge's CURRENT money state: what has been refunded, whether it is disputed, and the individual refund objects behind the total.

It is the evidence source for a dashboard refund. `charge.refunded` carries a charge whose refund list is a snapshot, and a refund can be followed by another; the total we act on is the one the provider reports now.

### `PaymentProvider.ListChargeDisputes`

ListChargeDisputes returns every dispute the provider holds against a charge, and says whether it saw all of them.

It exists for the one path that knows a charge is disputed without knowing which dispute did it: a re-read of a deposit's payment reports `charge.disputed = true` and carries no dispute id (Stripe puts no dispute list on a charge). That is the B3 refund/dispute gate's input, and turning it into an idempotent settlement rather than a page is what makes the gate relaxation possible at all. An INCOMPLETE listing is an error to act on, never a short list: the caller refuses rather than guesses.

### `PaymentProvider.ReadRefund`

ReadRefund is the authoritative read of ONE refund object, and it exists for the notification that names nothing else.

A refund's `charge` is nullable in the provider's schema, and `charge.refund.updated` is the only event that announces an asynchronous refund settling. Refusing such an event because the payload was thin makes a WITHDRAWAL depend on how the provider chose to serialize it — while the provider will answer the question directly if asked. So: the refund id is always present (it is what the event is about), and this read turns it into the charge and payment intent the settlement needs.

Its answers are checked like every other authoritative read: the id it returned must be the id we asked for, and its band must be ours.

### `PaymentProvider.RefundPayment`

RefundPayment issues OUR OWN refund of a deposit's principal (B4b).

It is the SECOND money-moving provider call this service makes, and it is the only one that moves money OUT — so it carries the same three disciplines the checkout create does, for the same reasons:

- an IDEMPOTENCY KEY derived from the refund order, persisted before the call, so a crashed or lost response is recoverable by re-presenting it;
- a request body fixed at reservation time and replayed VERBATIM, because a Stripe idempotency key is bound to the body and a recomputed one is rejected in exactly the ambiguous case the key exists for;
- `amount` explicitly, because a refund with no amount is a refund of the GROSS charge, and the platform fee is not refunded at launch (plan D4).

"Already refunded" is NOT an error. Two ordinary paths reach it — an operator refunded in the provider dashboard first, and a re-drive after the idempotency key aged out — and reporting either as an outage would make the saga retry a refund that has already happened, forever. It is reported as a RESULT (`AlreadyRefunded`) so the caller, which is the side that knows which refund objects its own orders already own, can converge on the existing one.

### `PaymentProvider.CreatePaymentIntent`

CreatePaymentIntent creates the intent an Elements or auto top-up deposit is anchored on, under [PaymentIntentIdempotencyKey]. A card DECLINE on a confirmed create is a RESULT (PaymentIntent.Declined), not an error: the intent exists and the deposit records it as FAILED.

For a provider with `Capabilities().SeparateConfirm` the create is CREATE ONLY (MP-15): the intent comes back unconfirmed, the service stamps its id on the deposit and persists the confirm request, and only then calls ConfirmPaymentIntent.

### `PaymentProvider.ConfirmPaymentIntent`

ConfirmPaymentIntent is the second verb of a two-step saved-card charge (MP-15). A provider that confirms in the create call implements it as a re-read of the intent (Stripe). A declined confirm is a RESULT, never an error.

### `PaymentProvider.ReadPaymentIntent`

ReadPaymentIntent is the authoritative read of an intent-anchored deposit's payment, expanding the latest charge for the receipt and card facts.

### `PaymentProvider.CancelPaymentIntent`

CancelPaymentIntent abandons an intent the customer never confirmed, so an Elements deposit reaches a terminal status the way an expired session does.

### `PaymentProvider.ListPaymentMethods`

ListPaymentMethods is the authority on which cards a customer holds. Every card the provider still holds is returned, usable or not ([ProviderPaymentMethod.Usable]); a card the provider no longer holds is absent, which is what reconciliation reads as detached.

### `RefundPaymentInput`

RefundPaymentInput is a fully-specified refund request.

It is the struct that gets JSON-marshalled into `refund_orders.provider_request` at reservation time and unmarshalled back on every attempt, so EVERY field has to be derivable from state that is already immutable by then. Nothing here comes from a clock or from configuration — that is what makes the body byte-stable across a re-drive, a return-URL change and a secret rotation.

### `RefundPaymentInput.RefundOrderID`

RefundOrderID is the order this refund belongs to. It rides in the provider's metadata under [RefundOrderMetadataKey], for a human in the Stripe dashboard joining a refund back to our order — and, since the recovery path was hardened, as EVIDENCE that a refund object on our charge is the one this order created. It is still not identity: the authority is our own write-once `provider_refund_id` column, and the tag is only ever allowed to decide in the conservative direction. See that constant.

### `RefundPaymentInput.ChargeID`

ChargeID is preferred over PaymentIntentID, which INVERTS the donor's preference, and the reason is that our provenance is the other way round: a refundable deposit is by definition a credited one, and the settlement bound `deposits.stripe_charge_id` from verified facts in the same transaction as the credit. The charge is therefore the id we are most sure of, and it is also the object the refund has to be reconciled against afterwards. The intent is the fallback for a deposit whose charge was never recorded.

### `RefundPaymentInput.AmountMinor`

AmountMinor is the PRINCIPAL in the provider's minor units. Explicit, because omitting it refunds the gross.

### `RefundPaymentInput.Reason`

Reason is the provider's own enum (`requested_by_customer`, `duplicate`, `fraudulent`) or empty. `fraudulent` has a side effect — it adds the card to the provider's block lists — so it is never sent implicitly.

### `ProviderRefundResult`

ProviderRefundResult is what the refund call answered. It deliberately carries NO "did this call create it" flag. There was one, it was set unconditionally on every 2xx from the create endpoint, and it could not have been honest: a provider replaying its own stored answer under our idempotency key returns the same 200 with the same body as the call that created the refund. Nothing read the field, and a field that cannot be computed and is not read is a claim waiting to be believed.

### `ProviderRefundResult.Livemode`

Livemode is the band of the refund's charge when the response expanded it, and the band of the CONFIGURED CREDENTIAL otherwise. It is never the zero value, because the verifier compares it unconditionally and a default-false would read as "test mode" on a live refund.

### `ProviderRefundResult.AlreadyRefunded`

AlreadyRefunded is the provider saying the money has already gone back and it will not do it again. It is a SUCCESS PATH: the caller re-reads the charge and converges on the existing refund object, because the alternative — treating it as a failure — makes the saga retry a completed refund forever.

### `ProviderRefundResult.Source`

Source names the call this came from, for the audit trail.

### `ProviderRefundFacts`

ProviderRefundFacts is one refund object read on its own.

It carries the refund PLUS the two identities that make it attributable, which is the whole reason to read it: a refund reached through the charge already has them, and a refund that named no charge is exactly the case where they have to come from somewhere.

### `ProviderRefundFacts.Source`

Source names the read this came from, for the audit trail.

### `ProviderDisputeFacts`

ProviderDisputeFacts is one dispute as the provider currently reports it.

Every identity field is here so attribution can prefer OUR OWN unique columns (the charge, then the payment intent) and fall back to metadata only under the same gate B3 applies — which is why `Binding` travels: a dispute carries the CHARGE's metadata, inherited from `payment_intent_data.metadata` at session creation, and the binding tag is the one value in it a foreign caller cannot produce.

### `ProviderDisputeFacts.DisputeID`

DisputeID is the provider's BARE id. [ProviderDisputeFacts.Key] is the dispute row's primary key, the ledger source id and the freeze hold key (MP-3).

### `ProviderDisputeFacts.Status`

Status is the provider's own vocabulary, verbatim, kept beside the mapped state so an operator can compare a row against the provider's dashboard.

### `ProviderDisputeFacts.State`

State is the provider status mapped into our own state machine by the bridge — the domain never parses provider vocabulary (R1).

### `ProviderDisputeFacts.AmountMinor`

AmountMinor is what the provider withdrew, in its own minor units: the GROSS charge, principal plus our fee.

### `ProviderDisputeFacts.DepositID`

DepositID, SubjectID and Binding come from the CHARGE's metadata, not the dispute's: we never create a dispute, so a dispute object of ours carries no metadata of ours.

### `ProviderDisputeFacts.Source`

Source names the read this came from, for the audit trail.

### `ProviderDisputeFacts.Key`

Key is the qualified dispute key (MP-3).

### `ProviderRefund`

ProviderRefund is one refund object on a charge.

### `ProviderRefund.RefundID`

RefundID is the provider's BARE id. [ProviderRefund.Key] is what the ledger, the settlement registry and the refund-order row key on (MP-3).

### `ProviderRefund.Status`

Status is the provider's own word, verbatim, for operators. It is never compared: the adapter maps it into State and every predicate reads that (MP-7).

### `ProviderRefund.State`

State is the mapped refund state. Only a SUCCEEDED refund has actually moved money, and acting on a pending or failed one would take credit back for a refund that never landed. Empty means the adapter did not recognise the provider's word — which counts as still in flight.

### `ProviderRefund.Metadata`

Metadata is the refund object's metadata, verbatim. It travels because OUR OWN creates tag themselves with [RefundOrderMetadataKey], and crash recovery needs that tag to tell "the refund I created and lost the response to" from "a refund somebody else issued for the same amount". See that constant for what the tag is and is not allowed to decide.

### `ProviderRefund.Key`

Key is the qualified refund key (MP-3): the ledger source id of the refund's reversal, the external-refund settlement key and `refund_orders.provider_refund_id`.

### `ProviderRefund.SucceededStatus`

SucceededStatus reports whether this refund has actually MOVED money.

It reads the MAPPED state (MP-7), so the same answer holds in the three places that have to agree — this predicate, the settlement's state switch and the `refund_state` CHECK of the schema — whatever word the provider used.

### `ProviderRefund.TerminalStatus`

TerminalStatus reports whether the provider will not move this refund again.

Exactly three mapped states are terminal — succeeded, failed, canceled — and EVERYTHING ELSE, an unmapped status included, is treated as still in flight. That default is the safe one for the decision it feeds: whether creating a second refund could duplicate this one. "I do not recognise this status" must never license a create.

### `ProviderRefund.NamesRefundOrder`

NamesRefundOrder reports whether this refund object carries OUR tag for the given order.

See [RefundOrderMetadataKey] for why this is evidence rather than identity, and for the one direction it is allowed to decide.

### `ProviderChargeFacts`

ProviderChargeFacts is a charge's current money state.

### `ProviderChargeFacts.Refunds`

Refunds is the individual refund objects. The LEDGER keys one reversal per refund object (LG-12's `provider_reversal_id`), because several partial refunds on one charge are several movements of money.

It may be TRUNCATED by the provider: Stripe returns the ten most recent refunds on a charge unless the list is paged. `RefundsComplete` says whether what is here is all of them, and a truncated list must never be summed into a total — see [ProviderChargeFacts.SucceededRefunds].

### `ProviderChargeFacts.SucceededRefunds`

SucceededRefunds returns the refunds that actually moved money, in a TOTAL order of our own rather than in the order the provider happened to page them.

The order is load-bearing, which is why it is not the provider's. Each refund's reversal is capped by the deposit's exposure at the moment it is applied, so on a charge whose refunds together exceed that exposure, whichever refund is processed last is the one that books platform loss. Leaving that to Stripe's paging means the same charge, re-read after a retry, can attribute the loss to a different refund object — and each refund gets exactly ONE ledger effect keyed on its own id (LG-7), so the two passes would present divergent financial statements for the same money.

`(created ASC, refund_id ASC)` is the same shape LG-11a uses to order debt obligations and for the same two reasons: oldest first is the provider's own timeline, and the id makes the order total so a tie cannot leave it undefined. LG-I13 requires exactly this — an allocation plan is a function of wallet state and the amounts, never of the caller's iteration order.

It is also deliberately NOT the whole answer to "did our refund happen": a refund created `pending` has moved nothing yet and is absent from this list, while still being a refund that exists at the provider and must not be created twice. The recovery path therefore reads `Refunds` in full; this projection is for the callers that are asking about MONEY (the external-refund reversal, the snapshot's consistency sum).

### `CreateCustomerInput`

CreateCustomerInput is what the provider needs to create a customer.

It carries the wallet id and the billing subject, and NOTHING derived from the request. The donor keyed customer identity on a searchable metadata field and then had to defend that search against query-language injection (stripe.go:117-132) and case-insensitive metadata matching (stripe.go:155). Here the metadata is written for HUMANS reading the Stripe dashboard and is never read back as an index, so neither hazard exists.

### `CreateCustomerInput.Email`

Email and Name are the principal's, from the delegation claims, so the Stripe customer receives Stripe's own receipts. Part of the request BODY under a body-bound idempotency key, which is why the deposit persists the email it was created with (CreateCheckoutInput.CustomerEmail) and a re-drive presents that one rather than whatever the retrying request carries.

### `CreateCustomerInput.IdempotencyKey`

IdempotencyKey is supplied by the caller rather than derived here, so the determinism is visible at the call site and testable without a provider.

### `CreateCheckoutInput`

CreateCheckoutInput is a fully-specified hosted-Checkout request.

### `CreateCheckoutInput.GrossMinor`

GrossMinor is what the customer is charged: principal + fee + tax (D4). Provider minor units, from the deposit's immutable quote.

### `CreateCheckoutInput.PrincipalMinor`

PrincipalMinor and FeeMinor travel as metadata only, so a human reconciling in the Stripe dashboard can see the split without joining against our database.

### `CreateCheckoutInput.Binding`

Binding is the HMAC product binding ([DepositBinder.Sign]) the provider stores in its metadata, so a later metadata-only recovery can prove the object was created by us for this deposit. Empty when binding is not configured, in which case the key is omitted rather than written blank.

It MUST be deterministic for a given deposit: this struct is the Stripe request body, and a Stripe idempotency key is bound to the body, so a re-drive that produced a different tag would be rejected outright.

### `CreateCheckoutInput.ExpiresAt`

ExpiresAt bounds the session. A session that never expires is a payment link that outlives the quote it was priced from.

### `CreateCheckoutInput.CustomerEmail`

CustomerEmail is NOT part of the session body. It rides in the persisted request so the customer create a re-drive may have to perform presents the same body the first attempt did. Omitted from older rows, which decode as empty and behave exactly as before.

## providerport_selfserve.go

The P2 half of the provider port: PaymentIntents, SetupIntents and saved cards. The narrowness argument in providerport.go changes shape here — there IS now a "charge this saved card" verb (CreatePaymentIntent with a payment method, off-session, confirmed) — so the discipline that replaces the narrowness is the one B3's checkout create already has: a deterministic idempotency key derived from the deposit, a request body persisted BEFORE the call and replayed verbatim, and a client_operation_key on the auto top-up deposit that makes a crash or a second replica a replay rather than a second charge.

### `CreatePaymentIntentInput`

CreatePaymentIntentInput is a fully-specified PaymentIntent request.

It is JSON-marshalled into `purchase_operations.provider_request` at claim time and unmarshalled on every re-drive, so every field has to be fixed by the quote or by the request that created the deposit. Nothing here comes from a clock or from configuration.

### `CreatePaymentIntentInput.GrossMinor`

GrossMinor is what the customer is charged: principal + fee + tax (D4).

### `CreatePaymentIntentInput.Binding`

Binding is the HMAC product binding, exactly as the checkout body carries it.

### `CreatePaymentIntentInput.PaymentMethodID`

PaymentMethodID is a saved card's provider id, when the caller chose one. With it the intent is CONFIRMED in the create call; without it the browser confirms it with the client secret.

### `CreatePaymentIntentInput.SaveForFutureUse`

SaveForFutureUse sets `setup_future_usage=off_session` so the card the customer enters is attached to the customer for the auto top-up job.

### `CreatePaymentIntentInput.OffSession`

OffSession marks the auto top-up job's charge: no customer is present, so an authentication challenge is a decline (`authentication_required`).

### `CreatePaymentIntentInput.CustomerEmail`

CustomerEmail is NOT sent on the intent. It travels with the persisted body so a customer create re-driven after a crash presents the same customer body under the same deterministic key (see CreateCustomerInput.Email).

### `PaymentIntent`

PaymentIntent is what the provider returned from a create, a confirm or a re-read.

### `PaymentIntent.Status`

Status is the provider's own vocabulary, verbatim, for operators. Never compared: the adapter maps it into State (MP-7).

### `PaymentIntent.State`

State is the mapped intent state every predicate reads.

### `PaymentIntent.Declined`

Declined is true when the create CONFIRMED the intent and the card was refused. The intent still exists (its id is above) and is recorded on the deposit as its anchor; the deposit goes FAILED with the codes below.

### `PaymentIntent.RequiresAction`

RequiresAction reports whether the customer has to complete a challenge (3DS) before the payment can settle.

### `PaymentIntent.Succeeded`

Succeeded reports whether the intent settled in the create call itself, which a confirmed saved-card charge normally does.

### `PaymentIntent.PaymentStatus`

PaymentStatus is the deposit status this intent implies, through the mapped state (MP-7).

### `PaymentIntentIdempotencyKey`

PaymentIntentIdempotencyKey derives the PaymentIntent key for a deposit. Its OWN namespace: a provider replays by key alone, and `deposit-checkout:<id>` is a hosted payment's key.

### `CreateSetupIntentInput`

CreateSetupIntentInput is a SetupIntent request.

### `SetupIntent`

SetupIntent is what the provider returned: a Stripe SetupIntent or an Airwallex PaymentConsent.

### `SetupIntent.Status`

Status is the provider's word, verbatim; State is the mapped one every predicate reads (MP-7).

### `SetupIntent.Succeeded`

Succeeded reports whether the setup verified a chargeable card.

### `ProviderPaymentMethod`

ProviderPaymentMethod is one card as the provider reports it.

### `ProviderPaymentMethod.ID`

ID is the CHARGEABLE handle: a `pm_` id for Stripe, a consent id for Airwallex.

### `ProviderPaymentMethod.Usable`

Usable says the provider will accept a charge against this card now. A card that is present but paused or unverified stays attached locally and is refused with `card_unusable` when named; Stripe reports every card usable.

### `hashString`

hashString is a hex SHA-256, for deriving bounded idempotency keys from caller-supplied strings.

## purchase.go

### `PurchaseOperation`

PurchaseOperation is the client-idempotency record for one deposit request.

Its job is to make a retry a REPLAY. The client supplies a key, `(org, key)` is UNIQUE, and the row is written — with the Stripe idempotency key and the deposit id — BEFORE Stripe is contacted. That ordering is the whole design: it is what makes a crash between "we decided to charge" and "we charged" recoverable, because the retry presents Stripe the same key and Stripe replays its own answer instead of creating a second session.

### `PurchaseOperation.RequestHash`

RequestHash is what distinguishes a retry from a collision. Same key and same hash is a replay; same key and a DIFFERENT hash is two intents sharing a name, and it gets a 409 rather than either answer.

### `PurchaseOperation.Provider`

Provider is the adapter the operation was claimed on (MP-5).

### `PurchaseOperation.ProviderIdempotencyKey`

ProviderIdempotencyKey is DERIVED from the operation, never random. The donor's `idempotencyKeyFor(orderID)` is the pattern, including its namespacing: a provider replays by key ALONE, so one string reused across two operations returns a checkout session where a refund was requested.

### `PurchaseOperation.ProviderIdempotencyKeySent`

ProviderIdempotencyKeySent is the key as the ADAPTER presented it when its limit is shorter than ours (MP-10) — derived from ProviderIdempotencyKey, never from the body, and persisted so an operator can search the provider by it. Empty when the adapter sent the key unchanged.

### `PurchaseOperation.ProviderConfirmRequest`

ProviderConfirmRequest and ProviderConfirmIdempotencyKeySent are MP-15's second step, persisted BEFORE the confirm call for a provider that confirms a saved-card charge in a second call. A deposit found bound to an intent with a persisted confirm and no recorded outcome is a confirm of unknown outcome, and it is PARKED rather than re-confirmed.

### `PurchaseOperation.ProviderRequest`

ProviderRequest is the request body material the first provider call used, persisted before that call and replayed VERBATIM on every re-drive.

Its existence is what makes the persisted idempotency key worth anything: a Stripe idempotency key is bound to the body, so re-presenting the key with a recomputed body is rejected — and the body used to carry an `expires_at` derived from the retrying process's clock, so it always differed. The rejection landed exactly in the ambiguous-success case (the first create worked, its response was lost), which is the one case that cannot be resolved by trying again.

It also decouples a re-drive from CONFIGURATION and from SECRETS: the return URLs and the HMAC product-binding tag are inside it, so changing the base URL or rotating the binding secret cannot strand a deposit that is already in flight.

### `PurchaseOperation.Response`

Response is the answer the first caller got. Stored so a replay returns the IDENTICAL checkout URL rather than a freshly minted one — two live sessions for one deposit is two chances to pay.

### `PurchaseOperation.UpdatedAge`

UpdatedAge is how long ago UpdatedAt was, measured by the DATABASE clock at read time: the one clock every replica shares, so a grace measured against it (parkAmbiguousConfirm) does not shrink or stretch with skew between the replica that stamped the row and the one reading it.

### `CheckoutIdempotencyKey`

CheckoutIdempotencyKey derives the Checkout key for a deposit.

Namespaced per OPERATION (`deposit-checkout:`), following the donor's `store-checkout:` / `store-refund:` split for the reason its comment gives: Stripe replays by key alone, so a single namespace shared between two different calls returns one call's result for the other.

Keyed on the DEPOSIT rather than on the client's key, because the deposit id is ours and the client's key is not: a client that reuses a key across two orgs, or picks one that collides with an internal namespace, must not be able to reach into another deposit's Stripe idempotency space. `(org, client_key)` already guarantees one deposit per key, so nothing is lost.

### `CustomerIdempotencyKey`

CustomerIdempotencyKey is the DETERMINISTIC customer-creation key of `wallet:<id>:customer:v1`.

This is the replacement for the donor's metadata-search identity (stripe.go:136-182), and it kills the race rather than narrowing it. The donor searched Stripe for a customer carrying the profile id, and Stripe Search is eventually consistent — its own comment (stripe.go:162-166) records that two concurrent first-time charges both miss and create two Customers.

A deterministic key inverts the guarantee: two concurrent creates present the SAME key, and Stripe's idempotency layer returns the SAME customer to both. Combined with `wallets.stripe_customer_id UNIQUE` and the conditional bind-once UPDATE, the local mapping and the provider's mapping agree by construction instead of by timing.

The `:v1` suffix is not decoration. A Stripe idempotency key is bound to the request BODY as well as the key, so changing the customer parameters under an unchanged key makes Stripe reject the call outright. The suffix is how a future parameter change gets a fresh key deliberately, rather than discovering it as a production error.

### `HashPurchaseRequest`

HashPurchaseRequest is the canonical request hash.

It covers exactly the fields that change what the customer is charged. The currency and the principal are in; nothing else is, because a retry that differs only in a field with no monetary meaning is still a retry, and hashing it would turn a harmless client difference into a 409.

The encoding is length-prefixed rather than delimiter-joined. A bare `currency + ":" + amount` would let two different field splits produce one string; that is a theoretical concern for two fields and a real one the moment a third is added, and the fix costs one `strconv.Itoa` per field.

### `PurchaseRequestTerms`

PurchaseRequestTerms are the fields of an INTENT-ANCHORED purchase (Elements, saved card, auto top-up) that change what happens to the customer's money — not only how much, but from which card, whether that card is kept, and whether the customer is present to authenticate.

A Checkout purchase has none of these: the customer chooses the card on the provider's page, so [HashPurchaseRequest] over currency and principal is the whole of its terms, and that hash is left as it was so claims already in the table keep replaying.

### `PurchaseRequestTerms.PaymentMethodID`

PaymentMethodID is the PROVIDER's id of the card to charge, empty for an in-page Elements purchase where the browser collects one.

### `HashPurchaseRequestTerms`

HashPurchaseRequestTerms is the request hash for an intent-anchored purchase.

Before it existed the Elements path hashed only currency and principal, so a retry under the same client_operation_key naming a DIFFERENT saved card was indistinguishable from a replay at the store, which handed back the first claim; the app layer then found the card it had resolved did not match and answered a baffling 404 for a card that plainly existed. With the card in the hash the store sees the field that changed and answers the 409 the contract promises for a key reused with different terms.

Same length-prefixed encoding as v1, for the same reason; a distinct version tag so the two can never collide on the same bytes.

### `ErrPurchaseKeyConflict`

ErrPurchaseKeyConflict is the 409 of the "same key + different amount → 409".

It is a conflict rather than a fresh purchase because both readings are wrong: honouring the new amount charges something the first request never asked for, and replaying the old one returns a session for an amount the caller no longer wants. The only honest answer is that the key is already spent.

## quotereview.go

### `PurchaseQuoteReader`

PurchaseQuoteReader recovers a purchase's immutable quote without creating or re-driving any provider object. A missing scoped operation returns nil.

### `QuoteReviewID`

QuoteReviewID binds the displayed economic terms to the resolved payer. It is an optimistic concurrency check, not an authorization token. QuotedAt is deliberately excluded: another quote at the same price needs no new consent.

### `ValidateQuoteReview`

ValidateQuoteReview runs only for a newly claimed purchase, before commit. Existing operations replay their original quote/body under the existing key. Empty preserves older clients and unattended auto top-up contracts.

## refund.go

### `RefundRequest`

RefundRequest is the input to LG-22's eligibility test.

Note which fields are INPUTS and which are not. LG-24a forbids taking the grant's settled spend from the caller: a caller that can supply its own "settled spend" can supply zero, which turns the strongest refund condition into a request parameter. So `Lot` is the lot as read under the wallet lock, and R2 is evaluated from its own `SpendAllocations` column. Active authorization holds and refund reservations legitimately remain inputs, because they live on `credit_authorizations` and `refund_orders` rather than on the lot.

### `RefundRequest.Lot`

Lot as read under the wallet lock — not a caller-supplied summary.

### `RefundRequest.ActiveAuthorizationHolds`

ActiveAuthorizationHolds is the amount held against this lot by ACTIVE or STRANDED authorizations (R3).

### `RefundRequest.ActiveRefundReservations`

ActiveRefundReservations is the amount held by in-flight refund orders (R4).

### `RefundRequest.RequestedAmount`

RequestedAmount must equal the lot's entire remaining principal (R5): refunds are full-only in v1, partial refunds are phase 2.

### `RefundRequest.DepositDebtRepaidAmount`

DepositDebtRepaidAmount is the snapshot LG-11 wrote on the originating deposit. R8/LG-23: a deposit that repaid ANY debt is PERMANENTLY ineligible, because part of that money was consumed the instant it landed — it discharged an obligation, it was not parked as unused credit.

### `CheckRefundEligibility`

CheckRefundEligibility returns the failing LG-22 condition codes, empty when the refund is admissible.

It delegates to the projection so the eight conditions cannot drift, and it is here (rather than only in B4b) because the refund-after-debt rule is a plan r5 implementer note: encode it in ADR-3, in `refund_orders` eligibility AND in tests, not only in the parity matrix. B2 owns the first and the third.

The amounts fed to the projection come from the lot itself, which is what makes R2 unfalsifiable by a caller (LG-24a).

- `if _, err := r.Lot.ComputeRemaining(); err != nil {`: LG-24b: if the lot's own totals cannot be computed — an overflowed or corrupt lot — the refund is REFUSED rather than falling through to "eligible". Fail-closed is the only safe default for an operation that moves money out.

### `RefundAdmission`

RefundAdmission is the WHOLE refund decision: LG-22's eight lot-and-wallet conditions plus B4b's four deposit-level ones.

It is one struct with one evaluator because the two halves are asked at the same instant, under the same wallet lock, about the same request — and splitting them across two call sites is how a caller ends up performing one and forgetting the other. Every field is a fact read under the lock; nothing here is derived from a caller's summary (LG-24a).

### `RefundAdmission.Deposit`

Deposit is the purchase, as locked. Its `debt_repaid_amount` feeds LG-23 and its quote is what the provider request's amount has to equal.

### `RefundAdmission.Lot`

Lot is the credit lot, as locked.

### `RefundAdmission.ActiveAuthorizationHolds`

ActiveAuthorizationHolds and ActiveRefundReservations are R3 and R4: they live on `credit_authorizations` and `refund_orders`, so they legitimately arrive as inputs.

### `RefundAdmission.RequestedAmount`

RequestedAmount and RequestedAmountMinor are the caller's REQUEST — compared, never used.

### `CheckRefundAdmission`

CheckRefundAdmission returns every failed condition, in a stable order: the ADR's R0–R8 first, then B4b's deposit-level narrowings, then the lot's provenance.

Every condition is evaluated even after one has failed, which is LG-22's own requirement and not a stylistic choice: a customer told the first reason fixes it and asks again, and a support engineer needs the whole answer in one exchange.

- `if a.Lot.SourceKey != a.Deposit.DepositID || a.Lot.Kind != GrantPurchased {`: B4b-5: the lot must be the one this deposit CREATED. `source_key` is the deposit id for a purchased lot (LG-9), and the check exists because a refund against a lot the deposit merely mentions — a restitution grant naming the repaying deposit, for instance — would refund one dispute's compensation through another purchase's window.

### `CheckRefundWalletConditions`

CheckRefundWalletConditions returns the wallet-and-deposit conditions that stay evaluable when the deposit created no lot: R6 (frozen), R7 (outstanding debt) and R8 (this deposit repaid debt on arrival). R3 is deliberately absent — a hold is held against a GRANT, and a deposit with no lot has, by construction, nothing a hold could be held against.

The thresholds mirror the projection's CheckRefundEligibility exactly, because two evaluations of one rule that can disagree is how a refusal names the wrong code.

### `CheckRefundDepositConditions`

CheckRefundDepositConditions returns B4b's DEPOSIT-level narrowings — the ones evaluable from the locked deposit alone, with no lot in hand.

It is exported, and split out of [CheckRefundAdmission], because the reservation has one path where the lot genuinely does not exist: a deposit that never credited created no purchased lot to reserve. Answering that path with "no lot" and nothing else is what made the earlier version report ONE reason for a deposit that had several — and the missing ones are the actionable ones (a deposit with no charge bound needs reconciling, not refunding).

- `if !dep.CreditedPrincipal.IsPositive() {`: B4b-1: there has to be a principal to give back. An uncredited deposit's money is either still at the provider or was never taken, and neither is something a `refund_debit` can describe.
- `if dep.ReversibleExposure != dep.CreditedPrincipal {`: B4b-2: PRISTINE. A deposit whose money has already partly gone back has no launch rule for its remainder — LG-27 leaves fee and tax treatment to finance, and refunding "whatever is left of the lot" is a partial refund of a purchase dressed as a full one. `reversible_exposure` is the database's own credited − refunded − reversed + compensated, so this is one comparison rather than three.
- `if requested != dep.Quote.PrincipalAmount ||`: B4b-3: the amount we send the provider is the deposit's OWN quoted principal, so the lot's remaining value, the caller's request and the quote must be one figure. A drift between them is a state no single number describes, and the provider request body is already fixed by the time anything could reconcile them.
- `if strings.TrimSpace(dep.ProviderChargeID) == "" {`: B4b-4: the deposit must name a CHARGE. It used to be an application-layer short-circuit that ran before the reservation and returned this code on its own, which made it the one refund condition that could not appear beside the others — so an admin refunding a frozen wallet's uncharged deposit was told about the charge, fixed nothing, and asked again. It belongs here for the reason every other condition does: the whole answer, evaluated against rows read under one lock.

  And it is load-bearing rather than tidy. The charge is the object the entire crash-recovery procedure re-reads, so an order that could not name one would have no way to answer "did the refund happen" and no safe action available at all.

## refundorder.go

### `RefundOrderState`

Our own refunds (`refund_orders`).

\# Why a refund is a saga and not a method call

A refund crosses a process boundary in the middle of itself. The reservation is ours, the money movement is Stripe's, and the ledger effect is ours again — and between the second and the third there is a window in which the customer's money has left our Stripe balance and nothing in our database says so. Every state below exists because that window has to be survivable:

```text
PENDING            the lot is reserved, the provider has NOT been contacted.
                   A crash here is free: cancel the reservation and nothing
                   happened.
PROVIDER_REQUESTED we have asked. A crash here is the dangerous one — the
                   refund may or may not exist — so the ONLY safe recovery is
                   to re-present the persisted request under the persisted
                   idempotency key and let the provider answer. It must never
                   be resolved by creating.
SUCCEEDED          the `refund_debit` effect exists, the lot is consumed.
FAILED             the provider refused terminally; the reservation is
                   released and the credit is the customer's again.
```

The distinction between PENDING and PROVIDER_REQUESTED is the whole reason there are four states rather than three: "we are about to ask" may be retried by creating, "we have asked" may not.

\# Why FAILED is not a way back to SUCCEEDED

A FAILED order released its reservation, so the credit is spendable again. A `refund_debit` written afterwards would have no reservation to balance and could drive the lot negative. So a refund that lands at the provider AFTER we gave up is not this order's business: it is money leaving, and it is accounted for by B4a's external-refund reversal — which revokes the credit again and books any residue the customer has already spent as debt. That path is exact rather than truncated (a spend reduces the LOT, not the deposit's `reversible_exposure`), so nothing is lost by refusing to rewrite this row's history.

### `RefundOrderPending`

RefundOrderPending is the reserved-but-not-yet-requested state. LG-25: the grant is REFUND_PENDING under the wallet lock BEFORE Stripe is called.

### `RefundOrderProviderRequested`

RefundOrderProviderRequested means the provider has been asked. Recovery is by re-presenting the persisted request, never by creating.

### `RefundOrderSucceeded`

RefundOrderSucceeded is terminal: the `refund_debit` effect exists.

### `RefundOrderFailed`

RefundOrderFailed is terminal: the reservation was released and the credit stayed with the customer.

### `AllRefundOrderStates`

AllRefundOrderStates is the closed set, for exhaustive tests.

### `RefundOrderState.Valid`

Valid reports whether the state is one this binary knows. A row carrying an unknown state is a schema newer than the code, and there is no safe reading of it: treating it as in-flight holds a reservation forever, treating it as terminal releases one whose refund may still land.

### `RefundOrderState.Terminal`

Terminal reports whether the order will move no further.

### `RefundOrderState.HoldsReservation`

HoldsReservation reports whether the lot is still out of circulation for this order.

It is the predicate B4a's external-refund path consults before reversing anything: a provider refund arriving while ANY order on the deposit still holds a reservation cannot yet be classified as ours or external, and reversing it as external would revoke a lot whose remaining value is already reserved — which breaks LG-I3 rather than merely being wrong.

### `CanTransitionRefundOrder`

CanTransitionRefundOrder reports whether `from -> to` is a legal edge of the saga, mirroring the schema's `billing_refund_order_transition_legal` exactly.

ENUMERATED, not ranked, and that is the whole point of the function. The earlier trigger compared an integer rank and called any increase legal, which gets the terminals right (they shared a rank, so neither could become the other) and gets one edge wrong in the expensive direction: PENDING → SUCCEEDED is a rank increase and a claim that a refund the provider was never asked for has settled. There are four edges, they are written out, and there is nothing left to infer:

```text
PENDING            → PROVIDER_REQUESTED   we are about to ask
PENDING            → FAILED               cancelled before asking
PROVIDER_REQUESTED → SUCCEEDED            the refund settled
PROVIDER_REQUESTED → FAILED               the refund did not
```

A no-op is legal because every idempotent replay takes it. Neither terminal leads anywhere: a FAILED order released its reservation, so a `refund_debit` written afterwards would have nothing to balance it (see the type doc), and a SUCCEEDED order's effect is not revisable.

Two implementations of one state machine, kept in step by a conformance test over all sixteen pairs — the same bet the deposit and dispute guards make. The agreement is with the TRIGGER's effective behaviour rather than with the SQL function literally: the trigger consults `billing_refund_order_transition_legal` only when the state actually changes, so the SQL half answers false for `from = to` while this one answers true. The conformance test asserts `(from == to) || sqlLegal(from, to)`, which is the predicate the database actually enforces.

Nothing in production Go calls this. PostgreSQL is the enforcement point — that is the whole argument for putting the rule in the guard — and this exists as the oracle the conformance test compares against, which is what makes a future edit to one copy fail rather than drift.

### `RefundOrder`

RefundOrder is the child aggregate of a deposit.

The provider's facts and our own stamps are separate field groups for the same reason a [Dispute]'s are: they arrive at different times, and either can be present without the other. An order that has bound a provider refund id whose status is still `pending` is a real and ordinary state — an ACH refund takes days — and so is an order that asked and never learned the answer.

### `RefundOrder.Provider`

Provider is the adapter the deposit's charge lives at (MP-4); the order asks it and no other. Rows written before the column existed read as Stripe.

### `RefundOrder.GrantID`

GrantID is the ONE lot this refund consumes. LG-22 R5 makes a refund the whole of a lot's remaining principal, so an order never names a set.

### `RefundOrder.Amount`

Amount and AmountMinor are the PRINCIPAL. The platform fee and any tax are not refunded at launch (plan D4 / LG-27), which is why this is never the deposit's gross.

### `RefundOrder.ProviderIdempotencyKey`

ProviderIdempotencyKey and ProviderRequest are fixed at reservation time and replayed VERBATIM by every re-drive. A Stripe idempotency key is bound to the request body, so a recomputed body is rejected in exactly the ambiguous case the key exists for.

### `RefundOrder.ProviderIdempotencyKeySent`

ProviderIdempotencyKeySent is the key as the adapter presented it (MP-10), empty when unchanged.

### `RefundOrder.ProviderRefundID`

ProviderRefundID is write-once. It is the registry entry B4a's `InternalRefundExists` was written against: a refund of ours this column cannot name is one B4a reverses a second time. ProviderRefundID holds the QUALIFIED key (MP-3): the bare id for Stripe, `<provider>:<id>` otherwise. ProviderRefundStatus is the provider's raw word, for operators; ProviderRefundState is the mapped one every comparison reads (MP-7).

### `RefundOrder.LastAttemptAt`

LastAttemptAt and Attempts drive the resume pass's rotation. Stamped on every attempt, successful or not, so an order the provider cannot answer for leaves the head of the queue instead of starving everything behind it.

### `RefundOrder.EffectID`

EffectID is the `refund_debit` this order produced, so an auditor can walk from the order to the money without having to know the source key.

### `RefundOrder.Actor`

Actor and Reason are mandatory. A refund is a discretionary movement of a customer's money initiated by a human; an order with neither is indistinguishable from a bug.

### `RefundOrder.OnBehalfOf`

OnBehalfOf is the human the operator acted for, as the request named them. Descriptive only — `Actor` is the audited principal.

### `RefundOrder.Age`

Age is how long the order has existed. The ops listing and the age gauge both read it.

### `RefundOrder.InFlight`

InFlight reports whether the saga still owes an outcome.

### `RefundOrder.ClaimsProviderRefund`

ClaimsProviderRefund reports whether this order already accounts for a provider refund object.

It is the definitive form of the question B4a asks with `InternalRefundExists`, and it is available EARLIER: the id is bound as soon as the provider answers, while the ledger effect appears only once the refund has settled. Between those two the order is still in flight, so the deferral rule covers the gap.

### `RefundIdempotencyKey`

RefundIdempotencyKey is the order-keyed provider idempotency key.

Keyed on the ORDER rather than on the deposit, and the difference matters exactly once: a FAILED order may be followed by a second attempt, and that attempt is a genuinely new request that must not be answered from the provider's memory of the first. A deposit-keyed key would replay the refusal forever.

The `:v1` suffix is the same escape hatch B3's keys carry: if the request body ever has to change shape for reasons unrelated to a particular refund, the version is how a new generation of keys is minted without colliding with the provider's memory of the old ones.

### `RefundDebitSource`

RefundDebitSource is the LEDGER source key for a refund order's effect (ADR-0003's `refund_order_id` for `refund_debit`).

It is the ORDER id verbatim rather than a decorated string, because LG-20 op 8 names the order as the idempotency key and the ledger's own uniqueness on `(effect_type, source_id)` is what makes the refund exactly-once. Nothing else in the schema mints a uuid that could collide with it.

### `RefundStore`

RefundStore is the persistence port for B4b's table and its three LG-20 operations (7 `ReserveRefund`, 8 `SettleRefund`, 9 `CancelRefundReservation`).

A FOURTH interface beside [Store], [DepositStore] and [DisputeStore], on the same reasoning their docs give: a refund settlement is a money operation AND a provider-bookkeeping operation in one transaction, and [Store] is the closed set of typed money operations. The same concrete type implements all four.

### `RefundStore.ReserveRefund`

ReserveRefund is LG-20 op 7 and LG-22's eligibility test, in ONE wallet-locked transaction: evaluate every condition against rows read under the lock, mark the lot REFUND_PENDING, and create the order PENDING.

It writes no ledger effect — a reservation is not a debit (LG-3) — and it moves `reserved_refunds` by the lot's whole remaining value, which is what takes the money out of `available` without taking it out of the lot.

An order that already exists and is still in flight is RETURNED rather than refused, with `Created` false. That is what makes the operator verb safe to press twice: the UNIQUE index is the structural guarantee, and this is the friendly path to the same answer.

### `RefundStore.MarkRefundRequested`

MarkRefundRequested moves PENDING → PROVIDER_REQUESTED, and it is called BEFORE the provider. The row has to say "we have asked" before we ask, or a crash in the provider call leaves a PENDING order that a resume would answer by creating a second refund.

### `RefundStore.BindProviderRefund`

BindProviderRefund records the provider's answer: the refund object's id (write-once) and its current status. Idempotent — re-binding the same id is a no-op, and a DIFFERENT id is a conflict, because two refund objects under one order is two movements of money under one key.

### `RefundStore.SettleRefund`

SettleRefund is LG-20 op 8: the `refund_debit` effect (whose payload carries `provider_refund_id` — B4a reads it), the lot consumed, the reservation released, the deposit's `refunded_total` moved and the order SUCCEEDED, all in one transaction.

It RE-EVALUATES eligibility (LG-26) against the rows under the lock and refuses rather than writing a truncated effect.

### `RefundStore.CancelRefundReservation`

CancelRefundReservation is LG-20 op 9: the order FAILED with its reason, the lot back to NONE and `reserved_refunds` released. No ledger effect, because nothing moved.

### `RefundStore.ReadRefundOrder`

ReadRefundOrder returns one order, or CodeRefundOrderNotFound.

### `RefundStore.RefundOrdersForDeposit`

RefundOrdersForDeposit returns every order against a deposit, newest first. It is what the claim/defer decision and the deposit DTO both read.

### `RefundStore.LatestRefundOrders`

LatestRefundOrders is the ops listing's bulk lookup: the newest order per deposit, for a page of deposits. One query rather than one per row, because the listing is capped at a few hundred and N+1 against a money table under an operator's page load is a self-inflicted incident.

### `RefundStore.ListRefundOrders`

ListRefundOrders backs the ops surface.

### `RefundStore.ListRefundOrdersForResume`

ListRefundOrdersForResume returns the sweep's candidates: orders still in flight, least recently attempted first.

### `RefundStore.StampRefundOrderAttempt`

StampRefundOrderAttempt records that a resume was attempted, which is what makes the ordering above a rotation rather than a re-scan.

### `RefundStore.RefundGauges`

RefundGauges answers the alert signals as AGGREGATES, for the reason DisputeGauges does: a count taken from a capped listing stops growing at the cap and reports a healthy number for an unhealthy backlog.

### `RefundStore.RecordRefundOpsAction`

RecordRefundOpsAction audits an operator verb against a deposit's refund.

### `ReserveRefundCommand`

ReserveRefundCommand is the one wallet-locked eligibility-and-reservation operation.

Note what the caller supplies and what it does not. The REQUEST is the caller's (the amount asked for, the actor, the reason, the byte-stable provider body); every FACT the decision rests on is read under the lock. LG-24a is the rule: a caller that could supply the lot's settled spend could supply zero, and the strongest refund condition would become a request parameter.

### `ReserveRefundCommand.RefundOrderID`

RefundOrderID is minted by the caller so the provider idempotency key can be derived before the row exists — the same reason B3 mints its deposit id early. It is a uuid, so a caller cannot collide with an existing order.

### `ReserveRefundCommand.OnBehalfOf`

OnBehalfOf is the human the operator acts for — descriptive, stored on the order beside the actor and never as it. Empty when none was named.

### `ReserveRefundCommand.RequestedAmount`

RequestedAmount is what the caller asked to refund. It is compared against the lot's own remaining principal (LG-22 R5, full-only) and against the deposit's quoted principal; it is never used as the amount.

### `ReserveRefundCommand.RequestedAmountMinor`

RequestedAmountMinor is the same figure in the provider's minor units — the number the persisted request body carries. It is validated against the deposit's own immutable quote so the body and the ledger cannot disagree.

### `ReserveRefundCommand.ProviderIdempotencyKeySent`

ProviderIdempotencyKeySent is the key as the adapter presents it (MP-10), empty when unchanged.

### `RefundOrderStepCommand`

RefundOrderStepCommand is a state step that carries no new facts.

### `BindProviderRefundCommand`

BindProviderRefundCommand records the provider's answer.

### `BindProviderRefundCommand.ProviderRefundID`

ProviderRefundID is write-once. Empty is refused: a bind with no id records nothing and would let the status move while the object stayed unnamed.

### `BindProviderRefundCommand.Status`

Status is the provider's own word, verbatim, for operators. State is the MAPPED one (MP-7) the row's `refund_state` column and every comparison read; only a succeeded state has moved money.

### `SettleRefundCommand`

SettleRefundCommand writes the `refund_debit`.

It carries NO amount. The figure comes from the order row, read inside the transaction and re-checked against the lot — the same argument [SettleDepositCommand] makes about a deposit: a caller that can supply the amount can supply a different one, and re-reading the provider is pointless if the caller's number is then what moves.

### `SettleRefundCommand.ProviderRefundID`

ProviderRefundID is the object the provider says settled, compared against the bound one. A settlement for a refund object this order does not own is refused rather than absorbed.

### `SettleRefundCommand.ProviderStatus`

ProviderStatus is recorded on the row, so the order keeps the provider's own word for why it was settled; ProviderState is the mapped one the schema's CHECK reads (MP-7).

### `SettleRefundCommand.Audit`

Audit, when set, is written INSIDE the settlement's transaction and only if something moved — the sweep passes one, because nothing else would record that a machine decided to move money. The operator path leaves it nil: its request was already audited before the provider was contacted.

### `CancelRefundCommand.Reason`

Reason is mandatory: a failed order with no reason is one an operator can only guess about, and it is also the customer-facing explanation for why the credit is still there.

### `RefundOrderResult`

RefundOrderResult is what one refund operation did.

### `RefundOrderResult.Created`

Created is true when this call inserted the order.

### `RefundOrderResult.Applied`

Applied is true when this call was the one that wrote the effect (settle) or released the reservation (cancel). A replay reports false and the STORED figures, which is the exactly-once guarantee surfacing.

### `RefundOrderResult.Reserved`

Reserved is the amount taken out of `available` by the reservation, or released by a cancel.

### `RefundOrderResult.Effect`

Effect is the `refund_debit` a settlement wrote, zero-valued otherwise.

### `RefundOrderQuery`

RefundOrderQuery selects orders for the ops surface.

### `RefundOrderQuery.InFlightOnly`

InFlightOnly restricts to orders that still owe an outcome, which is the question an operator actually asks.

### `RefundOrderQuery.MinAge`

MinAge is applied in SQL, not after the LIMIT: filtering in Go would filter rows the limit had already discarded, so an age filter over a backlog of young orders answers with an empty list — indistinguishable from "nothing is stuck".

### `RefundOrderResumeQuery`

RefundOrderResumeQuery selects the resume pass's candidates.

### `RefundOrderResumeQuery.MinAge`

MinAge keeps the sweep off an order the operator verb is still working on. A refund created two seconds ago does not need resuming; its own HTTP request is still in flight, and resuming it would double the provider calls for no repair.

### `RefundOrderResumeQuery.RetryAfter`

RetryAfter is how long an attempt suppresses the next one for the SAME order. It is what turns the ordering into a rotation rather than a re-scan.

### `RefundGaugeSnapshot`

RefundGaugeSnapshot is the alert signal, taken as an aggregate.

### `RefundGaugeSnapshot.InFlight`

InFlight counts orders that still owe an outcome, with no LIMIT applied.

### `RefundGaugeSnapshot.Reserved`

Reserved is the total value those orders hold out of `available`. It is the figure that says how much customer credit is currently unspendable because a refund is mid-flight — the number a support question is actually about.

### `RefundGaugeSnapshot.OldestCreatedAt`

OldestCreatedAt is the in-flight order that has existed longest, or zero when none is.

### `RefundOpsAuditCommand`

RefundOpsAuditCommand records an operator or machine verb against a refund.

### `RefundOpsAuditCommand.TargetID`

TargetID is the DEPOSIT for the operator verb (that is the object an admin names) and the ORDER for the sweep's repair (by then the order exists and is the finer handle). It is one column in `billing_ops_audit`, so the choice is recorded here rather than implied.

### `RefundOpsAuditCommand.OnBehalfOf`

OnBehalfOf is the human the operator acts for — descriptive, recorded in its own audit column, never the actor. Empty when none was named.

### `CodeRefundNotEligible`

Refund-side protocol codes.

CodeRefundNotEligible is LG-22 refusing. Its message names EVERY failed condition rather than the first, because a support answer that names one reason invites the customer to fix it and ask again.

### `CodeRefundOrderNotFound`

CodeRefundOrderNotFound is the 404 for an unknown order id.

### `CodeRefundPartialUnsupported`

CodeRefundPartialUnsupported is the 422 for an amount that is not the lot's entire remaining principal. Partial refunds are phase 2 (plan D6), and this code says so rather than hiding the request inside the eligibility list.

### `CodeRefundAwaitsOrder`

CodeRefundAwaitsOrder is B4a's deferral, applied to a refund order.

A provider refund arriving while an order on the same deposit still holds a reservation cannot yet be classified: it may be the object OUR order is about to bind, in which case reversing it as external double-counts it, or it may be a dashboard refund, in which case reversing it would revoke a lot whose remaining value is reserved and break LG-I3. Both answers are still possible, so nothing is decided — the event is refused RETRYABLY and the order's own resolution wakes it.

### `CodeRefundOrderConflict`

CodeRefundOrderConflict is a divergent assertion about an existing order: a second provider refund object, or a settlement naming a refund the order does not own.

### `CodeRefundOrderNeedsOperator`

CodeRefundOrderNeedsOperator is an order whose provider outcome cannot be established safely any more: it asked, it never learned the answer, and the provider's idempotency retention has lapsed — so re-presenting the key is an unconditional CREATE that could refund the customer twice.

### `CodeRefundOrderAwaitsProviderRefund`

CodeRefundOrderAwaitsProviderRefund is an order held still because a refund on its charge, for its exact amount, is still in flight at the provider.

It is the inverse of CodeRefundAwaitsOrder: there the EVENT waits for our order, here our ORDER waits for a provider refund object. Both exist because two readings are still possible and neither may be acted on — this one because the in-flight refund may be this order's own create with a lost response (creating another would refund the customer twice) or a refund somebody else issued a moment ago (binding it would claim money we did not move).

RETRYABLE, and it resolves without a human: what unblocks it is the provider settling or failing that refund, which does not depend on us.

### `RefundB4bDepositCredited`

B4b's deposit-level conditions, beyond ADR-0003 LG-22's R1–R8.

R1–R8 are all about the LOT and the wallet. These are about the DEPOSIT, and they exist because a full-only refund of a lot is only a refund of a PURCHASE when the purchase's money is otherwise untouched:

- a deposit that was never credited has no principal to give back;
- a deposit whose money has already partly gone back — a dashboard refund, a partial chargeback — has no launch rule for its remainder. LG-27 leaves the fee and tax treatment to finance, and "refund whatever is left of the lot" is a partial refund of a purchase wearing a full refund's clothes;
- the amount we send the provider is the deposit's OWN quoted principal, so a lot whose remaining value has drifted from it is a state no single figure describes;
- and a deposit with no CHARGE bound cannot be refunded at all, because the charge is the object crash recovery re-reads to decide whether the refund happened. An order that could name none would have no safe action available.

The first three are launch narrowings, not protocol: partial refunds are phase 2 (plan D6), and relaxing any of them is a finance decision plus a partial-refund implementation, in that order. The fourth is structural and does not relax.

`RefundB4bGrantBelongsDeposit` is the fifth condition and the only one about the LOT's provenance rather than the deposit's state, which is why [CheckRefundDepositConditions] evaluates the first four and [CheckRefundAdmission] adds it.

### `refundConditionText`

refundConditionText explains each condition in one sentence.

It exists because the codes are the machine's vocabulary and a support engineer reading a 409 is not the machine. The map is exhaustive over both sets — the projection's R0–R8 and B4b's four — and a code missing from it renders as itself rather than as nothing, so an added condition degrades to terse instead of silent.

### `ExplainRefundConditions`

ExplainRefundConditions renders the failed conditions as a sentence per code.

### `ErrRefundNotEligible`

ErrRefundNotEligible is LG-22's refusal, naming every condition that failed.

409 rather than 422: the request is well-formed and the refusal is about the STATE of the money, which is exactly the distinction AZ-30 draws between "we cannot interpret this" and "we understood you and the answer is no". Not retryable and not an alert — a refused refund is a business outcome, and paging on it would page on every customer who spent their credit.

### `ErrRefundOrderNotFound`

ErrRefundOrderNotFound is the 404 for an unknown order id.

### `ErrRefundPartialUnsupported`

ErrRefundPartialUnsupported refuses an amount that is not the whole lot.

It is its own code rather than an R5 entry in the eligibility list because the caller can act on it: "ask for exactly this figure" is a different instruction from "this purchase is not refundable".

### `ErrRefundAwaitsOrder`

ErrRefundAwaitsOrder is the deferral B4a's `refund_awaits_dispute` is the sibling of. See CodeRefundAwaitsOrder for the two answers it refuses to choose between.

RETRYABLE and NOT an alert. The inbox retries a failed event on a capped backoff indefinitely, and the order's own settlement or cancellation wakes the blocked rows for this deposit immediately — so nothing here needs a timer and nothing here needs a human.

### `ErrRefundOrderNeedsOperator`

ErrRefundOrderNeedsOperator is the refusal for an order whose provider outcome can no longer be established safely.

TERMINAL and PAGING, and the reason is the one B3 gives for parking a crashed checkout create: past the provider's idempotency retention, re-presenting the key is an unconditional create, and for a refund that means giving the customer their money back twice. Waiting does not help and guessing is worse, so a human reconciles it against the Stripe dashboard.

## refundrequest.go

The refund order's PERSISTED PROVIDER REQUEST (B4b).

Split from refundorder.go on the seam the saga itself draws. That file is the order's state machine and its persistence port; this one is the single subject of "the bytes we will present to the provider, and everything they have to agree with before they are stored or replayed".

The discipline is B3's `purchase_operations.provider_request`, applied to the second money-moving provider call this service makes, plus the check B3 did not need: a checkout create's body describes money coming IN and is reconciled by the settlement that follows it, while a refund's body describes money going OUT against a lot that is already reserved. So a refund body that disagrees with its order is not a request that will fail — it is two movements of money, one at the provider and one in the ledger, that will each look correct on its own.

The persisted provider request, and what it has to agree with

### `RefundOrderMetadataKey`

RefundOrderMetadataKey is the provider-metadata key our own refund creates carry, naming the order that created them.

It is written for HUMANS reading the provider dashboard AND read back by the crash-recovery procedure, and the second use needs its limits stated. It is not identity: anyone with dashboard access to the same account could put this value on a refund of their own. What it is is EVIDENCE, and it is only ever consulted in the conservative direction — a nonterminal refund on our charge, for our exact amount, carrying our order id, is BOUND rather than duplicated. Being wrong about that adopts somebody else's refund; being wrong the other way refunds the customer twice.

### `RefundReasonRequestedByCustomer`

RefundReasonRequestedByCustomer is the ONLY provider refund reason this service ever sends.

`fraudulent` is the one it must never send, and not because it is inaccurate: the provider adds the card to its block lists when it sees it, which is a decision about a PERSON rather than about a payment, and it is not one an admin refund verb gets to make implicitly. `duplicate` is merely unused.

It is a constant rather than a literal at the call site because two places have to agree on it — the app that builds the request body and the reservation that verifies the body before storing it — and a reason bound to the idempotency key but compared against nothing is a field a caller can choose freely.

### `RefundRequestBinding`

RefundRequestBinding is the set of facts a persisted provider refund request must agree with EXACTLY, taken from the order row.

It exists because "the body is valid JSON" and "the body's key matches the row's key" were the only two things anything checked, and neither notices the failure that matters: a body that would ask the provider to move a different amount, or to move it against a different charge, than the row the ledger will reconcile against. Both movements would then be individually well-formed and mutually inconsistent, and the reconciliation that discovers it happens after the money has left.

### `RefundRequestBinding.Reason`

Reason is the provider's own enum, and it is bound for a reason that is not about money at all. `fraudulent` has a SIDE EFFECT — it adds the card to the provider's block lists — so it is a decision about a person rather than about a payment, and this service never sends it. Leaving the field uncompared meant a caller could persist a body carrying it: the amount, the charge and the key would all agree, the refund would be correct to the cent, and a customer would quietly be unable to pay with that card again. It is part of the request BODY and therefore part of what the idempotency key is bound to, so it is as immutable as the amount and gets the same treatment.

### `DecodeRefundRequest`

DecodeRefundRequest decodes a persisted provider refund request and refuses unless every field the ORDER ROW also carries agrees with it.

A missing or unparseable body is a REFUSAL, not a reason to rebuild it. The whole point is that the bytes are the ones the first attempt used; rebuilding them presents the provider a key it remembers with a body it never saw, which is rejected in precisely the ambiguous-success case the key exists for.

The comparison is over the ROW's fields only. The charge and the payment intent are not columns of `refund_orders`, so they are asserted by [RefundPaymentInput.AgreesWithDeposit] at the one point a locked deposit is in hand — the reservation, which is also the only place the body is ever written.

- `return ErrInvariant("B4b-request-binding",`: An INVARIANT rather than a bad request: the body and the row are written by one statement, so a disagreement is corruption or a caller regression, never something the caller can correct by asking differently.

### `RefundPaymentInput.AgreesWithDeposit`

AgreesWithDeposit is the RESERVATION's additional assertion: the provider objects the body names must be the ones the LOCKED deposit owns.

It runs under the wallet lock, against the deposit row the whole admission decision was made from, and it is the check that would have caught a caller assembling deposit A's order around deposit B's charge — a shape in which every other check passes, the provider moves money on somebody else's payment, and the `refund_debit` lands on this deposit's lot.

- `return ErrInvariant("B4b-request-binding",`: Unreachable: the admission refuses a deposit with no charge before the body is ever verified. Asserted because the consequence of getting here is a refund request whose crash recovery has nothing to re-read.

### `quoteOrNone`

quoteOrNone renders an empty provider id as a word rather than as nothing, so a refusal about a missing id does not read as a refusal about a blank one.

## selfserve.go

Self-serve card entry (plan P2): the deposit KIND, the card-entry mode a deployment offers, the saved-card projection, the auto top-up policy and the activation ops verb.

Everything here is a domain type or a port. The money rules are unchanged — an Elements deposit and an auto top-up deposit credit through the same settlement command as a Checkout one, keyed on the same `(effect_type, source_id)` — and what this file adds is the vocabulary the new paths need to say WHICH provider object a deposit owns and WHICH card a job may charge.

Activation (the ops verb)

### `DepositKind`

DepositKind says how a deposit was created, and therefore which provider object anchors it and which idempotency namespace a re-drive presents.

It is written once at CREATED and is immutable (the schema's guard): a deposit whose kind changed is a deposit whose persisted provider request no longer describes its provider object.

### `DepositKindCheckout`

DepositKindCheckout is the hosted-page flow (B3). Anchored on the hosted session where the provider has one (Stripe Checkout) and on the payment intent where it does not (Airwallex) — see [Deposit.Anchor].

### `DepositKindElements`

DepositKindElements is the in-page card form: a PaymentIntent this service creates directly and the customer's browser confirms with the provider's browser SDK. Anchored on the intent — there is no session.

### `DepositKindAutoTopup`

DepositKindAutoTopup is the background job's PaymentIntent, confirmed off-session against the wallet's default saved card. Anchored on the intent, like Elements.

### `DepositKind.Valid`

Valid reports whether the kind is one this binary knows.

### `DepositKind.AnchoredOnPaymentIntent`

AnchoredOnPaymentIntent reports whether this KIND of deposit is created as a payment intent rather than a hosted page. It decides the request shape and the re-drive decoder; the READ side asks the row instead ([Deposit.Anchor]), because a hosted-page deposit on a provider with no session object is anchored on an intent too.

### `CardEntryMode`

CardEntryMode is the deployment's default card-entry surface, and the two values a purchase request may name in its `mode` field.

### `ParseCardEntryMode`

ParseCardEntryMode accepts the two spellings and nothing else. Empty is the caller's "use the deployment default", reported as such.

### `ReceiptMode`

ReceiptMode says which receipt a deposit DTO PREFERS to publish. It is a preference, not a guarantee: a SUCCEEDED deposit always has a receipt (MP-14), and when its provider has no receipt URL the Tokevo receipt is published regardless of mode.

### `ReceiptModeProvider`

ReceiptModeProvider publishes the provider's receipt link. Spelled `provider` in configuration; `stripe` is accepted as an alias for one release, and the config route keeps ANSWERING `stripe` until the contract release so an old web build's parser keeps passing.

### `receiptModeStripeAlias`

receiptModeStripeAlias is the pre-multi-provider spelling of [ReceiptModeProvider], accepted on input and still emitted on the wire.

### `ParseReceiptMode`

ParseReceiptMode accepts the three spellings plus the `stripe` alias; empty means `both`.

### `ReceiptMode.WireValue`

WireValue is what GET /v1/billing/config answers for the mode. `provider` is still spelled `stripe` there, because the deployed web client refuses any other word (the vocabulary changes in the contract release, after the new web build is out).

### `ReceiptMode.PublishesProviderReceipt`

PublishesProviderReceipt / PublishesTokevoReceipt are the two halves of the mode, named so the DTO reads as a statement rather than a comparison.

### `ReceiptMode.PublishesTokevoReceiptFor`

PublishesTokevoReceiptFor applies MP-14: the Tokevo receipt is published when the mode asks for it OR when the deposit's provider has no receipt of its own, so a SUCCEEDED deposit never goes without one.

### `CodePaymentDeclined`

Self-serve protocol codes.

CodePaymentDeclined is a card the provider refused. It travels on a deposit's `failure_code` rather than as an HTTP refusal — the deposit row is the record of the attempt — and here as the code a saved-card verb answers when the provider refuses the card outright.

### `CodeConflict`

CodeConflict is the generic 409 for a self-serve state refusal: detaching the only card while auto top-up is on, reading a receipt for an unsettled deposit.

### `CodePaymentMethodNotFound`

CodePaymentMethodNotFound is the 404 for an unknown or foreign saved card.

### `CodeCardEntryUnavailable`

CodeCardEntryUnavailable is the 503 an Elements purchase gets on a deployment with no publishable key: the surface exists, the credential the browser needs does not.

### `CodeActivationRefused`

CodeActivationRefused is the ops verb's refusal of a transition the runbook forbids — ENFORCED before the ENFORCING cutover has passed.

### `CodeCardUnusable`

CodeCardUnusable is the 409 for a saved card the provider still holds but will not charge right now (a paused or unverified consent). The card stays attached; the purchase or top-up naming it is refused.

### `ErrCardUnusable`

ErrCardUnusable refuses a charge against a card the provider reports present but not chargeable.

### `ErrPaymentMethodNotFound`

ErrPaymentMethodNotFound is the 404 for a saved card the caller does not own. The SAME answer for "no such row" and "somebody else's row", deliberately.

### `ErrSelfServeConflict`

ErrSelfServeConflict is a 409 with the generic code and a specific message.

### `ErrCardEntryUnavailable`

ErrCardEntryUnavailable is the 503 for an Elements purchase with no publishable key configured.

### `PaymentMethod`

PaymentMethod is one saved card, as this service projects it.

Stripe is the authority for whether the card exists; this row adds the two facts the provider does not hold for us — the wallet it belongs to and whether the auto top-up job may charge it.

### `PaymentMethod.Provider`

Provider is the adapter the card lives at; a purchase naming this card is created on it (MP-5). ProviderPaymentMethodID is the chargeable handle at that provider.

### `PaymentMethod.Attached`

Attached reports whether the local card has been detached. A provider can temporarily make an attached card unusable; purchases re-read that state.

### `UpsertPaymentMethodCommand`

UpsertPaymentMethodCommand records a card the provider reports.

### `UpsertPaymentMethodCommand.MakeDefaultIfFirst`

MakeDefaultIfFirst promotes the card when the wallet has no default. It is the "first card becomes default" rule, and it is a flag rather than unconditional because a list reconciliation must not promote a card the customer never chose.

### `SetupIntentClaim`

SetupIntentClaim is the (subject, client key) idempotency record for a SetupIntent create.

### `SetupIntentClaim.ProviderRequest`

ProviderRequest is the request body material, persisted before the first provider call and replayed VERBATIM by every retry (MP-10). ProviderIdempotencyKeySent is the key as the adapter presented it.

### `SetupIntentClaim.Attempts`

Attempts counts provider creates presented for this claim. After [SetupClaimAttempts] outside the provider's documented idempotency window the claim is CLOSED (409 setup_closed): a setup is a browser interaction with a fresh client key each time, so there is nothing to recover.

### `SetupIntentClaim.SetupIntentID`

SetupIntentID is empty until the provider's answer was stamped.

### `SetupClaimAttempts`

SetupClaimAttempts is the bound on ambiguous setup creates before the claim is closed.

### `SetupIntentClaim.Closed`

Closed reports whether the claim spent its attempts without recording a setup and the provider's window no longer makes a re-present a replay.

- `return false`: Bound, or never presented: nothing to re-drive.
- `if !policy.ReDriveAllowed(now.Sub(c.CreatedAt)) {`: At least one create was presented and its outcome is unknown. Inside a DOCUMENTED window a re-present is a replay, bounded by the attempt count; outside one — or with an unknown window (MP-10) — the very first ambiguous attempt closes the claim, because a second present could mint a second setup.

### `CodeSetupClosed`

CodeSetupClosed is the 409 a closed setup claim answers: start a new one.

### `ErrSetupClosed`

ErrSetupClosed tells the client to start a new setup with a fresh key.

### `PaymentMethodStore`

PaymentMethodStore is the saved-card port. Discovered on the concrete store rather than required on DepositStore, so the B3 fakes keep compiling.

### `PaymentMethodStore.ReadSubjectByProviderCustomer`

ReadSubjectByProviderCustomer resolves a (provider, customer id) pair to OUR subject through the customer binding we wrote — never through metadata (MP-2).

### `PaymentMethodStore.DetachPaymentMethod`

DetachPaymentMethod marks the card detached and, when it was the default, promotes the oldest remaining attached card. It REFUSES (CodeConflict) when auto top-up is enabled and this is the only attached card.

`detach` is the PROVIDER's detach. The store calls it after the last-card rule has passed and before anything is written, holding a per-subject card-configuration lock that serializes detaches (and auto top-up enables) — but NOT the wallet row lock, which every money operation takes and which must never be held across a provider call. The provider's detach is irreversible and the projection's detached_at is write-once, so the order is "decide under the card lock, ask the provider, then record under the wallet lock": a provider failure writes nothing, and a second concurrent detach of a two-card wallet waits for the card lock and is then refused BEFORE it reaches the provider.

### `PaymentMethodStore.MarkPaymentMethodDetached`

MarkPaymentMethodDetached is the webhook's write: by (provider, id), idempotent.

### `PaymentMethodStore.ReconcilePaymentMethods`

ReconcilePaymentMethods makes the table agree with ONE provider's list: cards that provider holds are upserted, cards it no longer holds are marked detached. Only rows of that provider are touched (per (provider, customer) reconciliation). Returns every attached card of the subject afterwards, all providers.

`knownBefore` is the projection's attached provider ids as read BEFORE the provider was asked, and only THOSE rows may be detached by this call. The provider's list is necessarily read outside the wallet lock, so a card the webhook attached while the list was in flight is absent from the list through no fault of its own; detaching it would be final (detached_at is write-once) and would silently stop auto top-up charging a card the provider still holds. A row not in the snapshot is newer than the list and is left for the next read to judge.

### `PaymentMethodStore.PersistSetupRequest`

PersistSetupRequest records the request body and the key as sent, once, BEFORE the provider is called (MP-10).

### `PaymentMethodStore.RecordSetupAttempt`

RecordSetupAttempt counts one provider create presented for the claim and returns the new count.

### `DetachResult.PromotedDefault`

PromotedDefault is the card that became the default because the detached one was, or nil.

### `SetupIntentIdempotencyKey`

SetupIntentIdempotencyKey derives the setup key from the wallet and the client's key. The client key is hashed: it may be 255 characters and a provider idempotency key may not exceed that. An adapter whose limit is shorter than this string derives a fixed-length key FROM it (MP-10).

### `AutoTopupPolicy`

AutoTopupPolicy is the wallet's policy as a customer reads it.

### `AutoTopupPolicy.DefaultCard`

DefaultCard is the card the job would charge, or nil.

### `CodeAutoTopupNotEligible`

CodeAutoTopupNotEligible is the claim's refusal of an unattended charge whose wallet stopped qualifying between the job's scan and the charge: the feature was switched off, the wallet was frozen, debt is outstanding, or the available balance climbed back above the threshold (the customer topped up by hand while the job was working through the rest of its batch). Re-checked under the wallet lock at the purchase claim (ledger.CreatePurchase), because the candidate query reads none of those with a lock.

### `AutoTopupDisabledAmountNotPurchasable`

AutoTopupDisabledAmountNotPurchasable is the disabled_reason the JOB writes when the stored amount is one the purchase path refuses before any provider is asked — the fee schedule tightened after the policy was set, so the amount that validated at set-time is now below the minimum, above the maximum or misaligned. Unlike a decline code it is not the provider's word; it is ours, and the customer's remedy is a new amount, not a new card.

### `SetAutoTopupCommand`

SetAutoTopupCommand is the PUT.

### `AutoTopupCandidate`

AutoTopupCandidate is one wallet the job should top up now.

### `AutoTopupOutcomeCommand`

AutoTopupOutcomeCommand records what one attempt did.

### `AutoTopupOutcomeCommand.Failed`

Failed is a provider DECLINE, not a transport failure: only a decline counts towards MaxFailures, because a 503 from the provider says nothing about the card.

### `AutoTopupOutcomeCommand.MaxFailures`

MaxFailures is the threshold at which the policy is switched off.

### `AutoTopupOutcomeCommand.Permanent`

Permanent switches the policy off on THIS failure regardless of the count. It is for a refusal that is deterministic — the purchase path rejected the stored amount before any provider call — where "try again next pass" can only produce the same refusal forever, and counting towards MaxFailures would be counting something that is not a card verdict. Meaningful only with Failed.

### `AutoTopupStore`

AutoTopupStore is the auto top-up port.

### `AutoTopupStore.ListAutoTopupCandidates`

ListAutoTopupCandidates selects wallets with the policy enabled, available below the threshold, not frozen, no outstanding debt, no nonterminal auto deposit and a default card.

### `AutoTopupClientKey`

AutoTopupClientKey is the deposit's client_operation_key, and it is what makes a crash — or two replicas — unable to double-charge: every attempt inside one interval bucket presents the same key and is a replay of the same purchase.

### `SetActivationCommand`

SetActivationCommand is POST /internal/v1/ops/wallets/{subject}/activation.

### `SetActivationCommand.Actor`

Actor comes from the ops PRINCIPAL, never from the body.

### `SetActivationCommand.Validate`

Validate rejects a malformed command.

### `ActivationTransitionAllowed`

ActivationTransitionAllowed is the runbook's two-phase rule: ENFORCED is reachable only from ENFORCING whose effective_at has PASSED, unless the operator forces it. Every other transition is an operator's call.

The rule exists because ENFORCING is the announcement and ENFORCED is the switch: a wallet moved straight to ENFORCED was never told, and the first thing its owner learns is a 402.

### `ActivationStore`

ActivationStore is the ops verb's port.

### `SubjectKindReader`

SubjectKindReader answers whether a subject is a personal account, for the fee tier. Discovered on the store; a store that cannot answer prices every subject against the `any` schedule.

## status.go

The internal subject-status projection (ADR-0001 §10)

Core needs THREE facts before it may admit a billable request, and it needs them in ONE round trip because the design budgets the pre-flight at exactly one billing RTT:

1. the subject's ACTIVATION state, with an AUTHORITY-ISSUED `valid_until` and the activation epoch;
2. an ADR-0001 §10 STATUS LEASE, so a free model can be admitted as FREE_STATUS_APPROVED rather than refused 503 (AT-5);
3. the balance projection, so the refusal for a free model under debt is the 402 the debt row requires rather than an opaque 503.

This file is the pure projection. It takes ONE snapshot read under ONE statement and produces the three answers together; nothing here reads a clock or a database of its own, so the whole set of expiry rules is unit-testable.

### `StatusPolicy`

StatusPolicy is the pair of AUTHORITY-ISSUED bounds this deployment publishes.

Both are billing's to choose because billing is the authority: r4-1 makes the activation entry's expiry something only the authority can compute, and AZ-35 makes the lease's lifetime something the authority must keep inside it. Core invents neither — it refuses an answer that omits them.

\# Why the two numbers are not one number

They bound different things and are read by different checks on the core side:

- ActivationTTL sets `activation.valid_until`. Core caches the entry until then, MINUS its own clock-skew allowance, so core's real refresh cadence is `ActivationTTL − core_clock_skew`. Core REFUSES an entry it receives whose valid_until is already inside that skew window, so ActivationTTL must comfortably EXCEED core's clock skew (1m) or every status read this service serves is refused on arrival.
- LeaseTTL sets `status.not_after`. Core checks it against its own activation cache bound (30s) and refuses a longer one (AZ-35).

Those two core defaults pull in opposite directions, and the defaults here are chosen so both hold AND the free path stays continuous:

```text
DefaultActivationTTL (90s) − core skew (60s) == DefaultLeaseTTL (30s)
```

The equality is the point. Core serves the lease out of the SAME cache entry, so a lease that expires before the entry does leaves every free request refused for the remainder of the entry's life — a hole that is invisible in a single-request test and obvious under sustained free traffic. Sizing the entry so it goes stale exactly when its lease does closes it.

### `StatusPolicy.ActivationTTL`

ActivationTTL is how far ahead `activation.valid_until` is issued.

### `StatusPolicy.LeaseTTL`

LeaseTTL is the status lease's lifetime. It may not exceed ActivationTTL: a lease that outlives the entry it was issued alongside reintroduces exactly the stale-SHADOW window two-phase activation exists to close (AZ-35).

### `StatusPolicy.PeerClockSkew`

PeerClockSkew and PeerLeaseCeiling are the CONSUMER's two knobs, mirrored here so the pair above can be checked against them at boot.

Mirroring a peer's configuration is normally a smell, and it is justified here by what the alternative costs. These two numbers do not describe billing's behaviour — they describe what core will ACCEPT — and every way of getting the pair wrong produces a silent, total outage of one path with a perfectly healthy billing service on both sides of it. Without them Validate can only check the one inequality billing owns (AZ-35), and the three that actually bite are invisible until traffic hits.

Core fixes both values, so a change there needs the same change here.

### `StatusPolicy.PeerDeliveryAllowance`

PeerDeliveryAllowance is how much of the entry's life is assumed to be gone BY THE TIME THE CONSUMER EVALUATES IT.

The issuance anchor is sampled before the database read (so a lease is never stamped later than the state it certifies) and truncated down to the second (so both published deadlines land on the same instant). Both are deliberate, and both mean the anchor is already in the past when core does its own arithmetic: up to a second from the truncation, plus the read, the encode and the hop.

So an entry checked only against `anchor + PeerClockSkew` can pass here and be discarded there. It never bites on the ordinary path — a 90s entry against a 60s skew has 30s of headroom — but it bites exactly where the margin is thin, which is the clamped near-cutover entry: precisely the case this check exists for.

The bound is knowable rather than guessed: core abandons the read at its own timeout (3s), so anything still in flight past that is not going to be evaluated at all. One truncated second plus that timeout plus slack is the default.

The alternative — sampling a SECOND clock reading after the read and checking against that — is more precise about the read and says nothing about the hop, which is the larger term; it would also make the refusal boundary depend on how long the database took, so the same configuration would refuse intermittently and no test could pin it. A stated allowance is checkable.

### `DefaultActivationTTL`

The defaults. See the type doc for why these specific numbers.

### `DefaultPeerClockSkew`

DefaultPeerClockSkew mirrors core's clock skew.

### `DefaultPeerLeaseCeiling`

DefaultPeerLeaseCeiling mirrors core's activation cache bound, which is the AZ-35 ceiling core checks a lease's span against.

### `DefaultPeerDeliveryAllowance`

DefaultPeerDeliveryAllowance is one truncated second plus core's own 3s timeout plus slack.

### `DefaultStatusPolicy`

DefaultStatusPolicy is the policy an unconfigured deployment publishes.

### `StatusPolicy.Validate`

Validate rejects a policy billing must not boot on.

It is a BOOT check for the same reason the AZ-11 retention inequalities are one: every failure below is a total outage of one admission path, produced by one environment variable, with nothing wrong on either side except the numbers. "Every free request 503s in production" is not a thing to discover from a per-request log line.

FIVE inequalities, and each one names a different way the pair breaks:

```text
lease  <= activation                        AZ-35: the lease may not outlive
                                            its entry
activation >  peer skew + delivery allowance or core refuses every entry ON
                                            ARRIVAL
lease  <= peer lease ceiling                or core refuses every lease (AZ-35
                                            again, from the consumer's side)
lease  >= activation − peer skew            or the free path has a hole in
                                            every refresh cycle
```

The last one is the one that is easy to miss and impossible to see in a single-request test. Core serves the lease out of the SAME cache entry it caches activation in, and it refreshes that entry at `valid_until − skew`. A lease shorter than that interval expires while the entry is still being served, so every free request between the two instants is refused 503 — continuously, for as long as traffic keeps the entry warm.

- `if p.ActivationTTL <= p.PeerClockSkew ||`: SUBTRACT, DO NOT ADD. `PeerClockSkew + PeerDeliveryAllowance` can overflow int64 even when both operands pass their own range checks — a skew near the maximum whole-second duration plus a two-second allowance wraps NEGATIVE, and an activation TTL compared against a negative floor passes every time. Taking the two bounds out of the TTL one at a time cannot wrap, because each step only shrinks a value already known positive.

### `SubjectStatusSnapshot`

SubjectStatusSnapshot is everything the status route reads, in ONE statement.

It is one struct rather than two reads because the freeze epoch and the freeze STATE have to come from the same row version. Read separately, a freeze landing between them produces a lease that says OK and carries the epoch that was supposed to invalidate it — which is AZ-34 defeated by a race rather than by a bug in the rule.

### `SubjectStatusSnapshot.SubjectState`

SubjectState is the A0 §1.3 lifecycle projection. SubjectAbsent means the projection has no row, which is a 503 and never an assumed ACTIVE.

### `ActivationAnswer`

ActivationAnswer is the activation half of the status response.

### `ActivationAnswer.Epoch`

Epoch is the activation epoch. Core enforces per-subject monotonicity on it and freezes it onto every attempt (AT-2), so a value that goes backwards stamps a permanent, wrong figure onto financial rows.

### `ActivationAnswer.ValidUntil`

ValidUntil is issued by the AUTHORITY. Core never computes it: r4-1 makes the bound something only the authority knows, and a core-invented expiry is the stale-SHADOW hazard with a plausible timestamp on it.

### `SubjectStatusAnswer`

SubjectStatusAnswer is the whole one-round-trip answer.

### `SubjectStatusAnswer.Lease`

Lease is the ADR-0001 §10 status lease, or nil when this deployment may not honestly issue one for this subject. Nil is a legitimate answer and core degrades to "free models are refused 503" rather than to a failed read — which is the correct direction: AT-5 forbids resting a free admission on a status nobody established.

### `SubjectStatusAnswer.LeaseIssuedAt`

LeaseIssuedAt and LeaseNotAfter are the RFC3339 instants the wire carries. They are kept beside the lease rather than derived from its Unix fields so the transport renders exactly what the projection decided.

### `SubjectStatusAnswer.LeaseDeclined`

LeaseDeclined is why no lease was issued, empty when one was.

It carries a DEFENSIVE failure outward rather than dropping it: the bound check that produces it is a self-check on this service's own arithmetic, so tripping it means that arithmetic changed — and every other symptom appears on the CORE side, as free-model traffic refused with nothing here explaining it. Not serialised onto the wire; it is for this service's log.

### `SubjectStatusAnswer.LedgerBalance`

The balance projection. No admission decision is taken from it — the authoritative answer to "can this be afforded" is the Authorize call — but it is what lets a refusal for a free model under debt be the 402 the plan §4.7 debt row requires rather than an opaque 503.

### `ProjectSubjectStatus`

ProjectSubjectStatus turns one snapshot into the answer, or refuses.

Every refusal below is a case where answering would mean asserting something billing cannot establish:

- an ABSENT lifecycle projection is 503, never an assumed ACTIVE. Authorize already answers 503 for it (see subjectState) and a status read that was more permissive than the authorization it precedes would admit free traffic for a subject whose state nobody knows.
- an UNKNOWN activation state is 503. The column is CHECK-constrained, so reaching this means the row was written by something that is not this binary — and defaulting to DISABLED there would silently un-bill an enrolled org.
- an activation entry the CONSUMER would refuse on arrival is 503 here. That happens only when a scheduled cutover (`activation_effective_at`) lands inside one cache lifetime plus the consumer's skew allowance, which r4-1 forbids the WRITE side from doing; refusing is how the violation becomes visible with its cause attached, instead of being served as an entry core rejects one hop later with a vaguer reason.

`sampledAt` is the RAW instant the caller sampled BEFORE reading the snapshot, so a lease never claims to have been issued after the state it certifies. It is used at FULL precision for exactly one thing — ordering against the raw `activation_effective_at` column — and everything PUBLISHED derives from the second-truncated copy of it.

THE SPLIT IS NOT TIDINESS, and collapsing it reopened a stale-activation window. Truncating before the ordering comparison made a still-future cutover look past: sampled at 12:00:00.100, a cutover at 12:00:00.400 truncates to the same 12:00:00 as the anchor, fails "is it after now", clamps nothing, and the old mode is published with a 90-second expiry — so a SHADOW→ENFORCED cutover keeps serving unbilled traffic for the life of the cached entry. Ordering is a question about the real instants; publication is a question about the wire's resolution; they need different values of "now".

- `now := sampledAt.Truncate(time.Second)`: ONE anchor for everything PUBLISHED, normalized once. Both expiries and the lease's issued_at derive from it, which is what makes the consumer's cache-refresh point and its lease expiry the same instant rather than the same second-ish.
- `validUntil := activationValidUntil(snap.Wallet, policy, now, sampledAt)`: THE ENTRY MUST BE USABLE BY THE CONSUMER WHEN THE CONSUMER LOOKS AT IT, not merely in the future when this service decides it.

  Core refuses a freshly fetched entry unless `now + clock_skew < valid_until`, and its `now` is later than this anchor by the second the truncation dropped plus the read, the encode and the hop. So the margin checked here is the skew PLUS the delivery allowance: without it, an entry can clear the check on this side and be discarded on the other, which turns a refusal that could have named the cutover into core's generic "past its valid_until".

  It never fires on the ordinary path — a 90s entry against a 60s skew has 30s of headroom — and it fires exactly where the margin is thin, which is the clamped near-cutover entry this check exists for.

  THE COMPARISON SUBTRACTS RATHER THAN ADDING. `skew + allowance` can overflow int64 even when both operands pass their own range checks — a skew near the maximum whole-second duration plus a two-second allowance wraps NEGATIVE, and a negative floor is one every entry clears. Deriving the remaining lifetime first and then spending it against each bound in turn cannot wrap: both subtrahends are positive and each subtraction only shrinks a positive value.
- `out.LeaseDeclined = declined`: The withheld lease names itself. Core answers 503 for a subject with no usable lease, so without this the refusal has no explanation on either side.

### `scheduledCutoverDetail`

scheduledCutoverDetail names the cutover that clamped the entry, when there is one. It is a separate helper so the refusal above cannot dereference a nil `activation_effective_at` — the same refusal is also reachable from a misconfigured (non-positive) TTL, where there is no cutover to name.

### `activationValidUntil`

activationValidUntil computes the authority-issued expiry.

It is `anchor + ActivationTTL`, CLAMPED to a scheduled cutover.

The clamp is the whole reason `activation_effective_at` is read here at all. r4-1 puts the obligation on the WRITE side — a cutover must be scheduled beyond the maximum cache lifetime plus clock skew — but an entry that outlives a cutover is the exact failure two-phase activation exists to prevent, so the read side does not simply trust that the obligation was met.

TWO INSTANTS OF "NOW", AND THE SPLIT IS LOAD-BEARING:

- `sampledAt` at FULL precision decides whether the cutover is still ahead. Both sides of that comparison are real instants — the column is a timestamptz somebody wrote — so comparing truncated copies answers a different question. Truncating first is what let a cutover 300ms away look past: it collapsed onto the anchor, failed `After`, clamped nothing, and the pre-cutover mode was published with a full-lifetime expiry. On a SHADOW→ENFORCED cutover that is unbilled traffic for the life of the cached entry, which is precisely the stale-activation window two-phase activation exists to close.
- `anchor`, the truncated copy, is what everything PUBLISHED derives from, including the clamp itself: the wire carries whole seconds, so an untruncated clamp would be rounded by the encoder into a deadline the projection never decided. Down rather than nearest, because the entry must expire no LATER than the cutover.

A cutover truncating onto or before the anchor therefore yields an expiry with no usable life left, which the caller's own margin check refuses with the cutover named. That is the correct outcome: a cutover that close is inside any clock-skew allowance, so the consumer would refuse the entry anyway, and refusing here says why.

- `return validUntil`: The cutover has LANDED, so `activation_state` is already the post-cutover mode and there is nothing left for the entry to outlive.

### `issueStatusLease`

issueStatusLease mints the ADR-0001 §10 lease, or declines to.

The lease is an ADVISORY READ (AZ-36): it reserves nothing, appears in no `reserved` total and is not capturable, so it is computed rather than stored.

It is DECLINED — not faked — in two cases, and in both the honest answer is "no lease", which core reads as "refuse free admission 503":

- the subject's lifecycle state does not admit free traffic (A0 §1.3). An OK lease for a DELETED or MERGED_AWAY subject would serve free inference to an org whose balance has already been moved somewhere else.
- the lease would not fit inside the activation entry (AZ-35). That can only happen when a scheduled cutover has already clamped the entry to less than one lease lifetime, and truncating the lease to fit would be fine — but a zero- or negative-length lease is not, and this is the branch that catches it.

A FROZEN or IN_DEBT subject still gets a lease, deliberately. Those two states are exactly what makes core's refusal a specific 403/402 instead of an opaque 503, and the design requires the debt row to answer 402 for free models too.

The final string is the reason a lease was DECLINED, empty when one was issued. It exists so a decline is explicable: the caller logs it, and without it the only trace of this branch is core refusing traffic for no stated reason.

- `issued := now`: `now` is already the second-normalized anchor the whole projection is derived from, so nothing is re-truncated here. Re-truncating only ONE of the two expiries is what put a sub-second hole in the free path: the entry stayed usable for the fraction of a second by which the lease had already expired.
- `if notAfter.After(activationValidUntil) {`: AZ-35, applied as an ABSOLUTE comparison rather than a comparison of durations: the lease may not outlive the entry, whatever their spans are.
- `bound := int64(policy.PeerLeaseCeiling / time.Second)`: The projection re-checks its own output against the bounds the CONSUMER will apply, using the contract's own predicate. Running it here means an inadmissible lease is one this service never emits, rather than one the peer refuses and nobody on this side can explain.

  The ceiling is the PEER's, not this deployment's LeaseTTL: a lease clamped short by a cutover is still admissible, and checking it against its own configured span would be checking it against a number it deliberately does not have.
- `return billingcontract.StatusLease{}, time.Time{}, time.Time{}, false, problem`: THE REASON TRAVELS OUT, rather than being dropped on the floor.

  This is a defensive self-check on arithmetic a few lines above, so tripping it means that arithmetic changed — and the only symptom visible anywhere else is core refusing free-model traffic with nothing on the billing side explaining why. `_ = problem` made the one component that could explain the refusal the one that stayed silent about it.

  It is RETURNED rather than logged because this package is pure domain and has no logger; the HTTP layer that calls it does.

### `leaseIDFor`

leaseIDFor derives the lease identifier from the facts the lease certifies.

It is DERIVED rather than random, and that is a deliberate choice with one concrete payoff: two replicas answering the same subject from the same wallet version at the same second produce the SAME id, so a log line correlating leases across replicas means something. A random id would make every correlation a per-replica coincidence.

It commits to the wallet `version` as well as the freeze epoch, because the epoch alone does not move on every wallet write — two materially different wallet states inside one second would otherwise share an id.

It is not a secret and carries no capability: AZ-36 makes the lease advisory, so the id identifies an observation and authorises nothing.

### `ActivationState.Valid`

Valid reports whether the activation state is one this build knows.

It is checked rather than assumed at the status boundary because the failure direction is asymmetric: defaulting an unrecognised state to DISABLED would silently un-bill an enrolled org, which is the one outcome the activation machinery exists to prevent.

## subject.go

Package billing is the billing service's domain: the money entities, the pure planners the ADRs specify, and the ports infrastructure implements.

Per AGENTS.md R1 this package imports no HTTP and no database package. It does import tokevo/contract/billingcontract, which is the machine-checkable projection of the three protocol ADRs and carries no I/O of its own — the projection is the vocabulary, so reimplementing its enums and transition tables here is exactly the drift the projection exists to prevent.

Division of labour with the projection:

- The projection owns the protocol DECISIONS: the ADR-0001 §6a guard precedence and transition table (ResolveOperation), the AT-28d money equations (SettlementMoney.Validate), the AT-37h correction algebra (DeriveCorrection / ApplyLateEvidence), the LG-22 refund conditions.
- This package owns the ENTITIES and the STATE those decisions are applied to: wallets, grant lots, the allocation planner over them, the debt account, and the invariant assertions that run inside every transaction.

### `subjectIDPattern`

subjectIDPattern is BS-2's ingress validation: `org_` plus 16 lowercase hex characters. Billing validates the SHAPE and nothing else — BS-2 forbids parsing the id, deriving a number from it, or assuming anything past this.

### `ErrInvalidSubjectID`

ErrInvalidSubjectID is returned at the ingress boundary. It is deliberately not a "normalise and continue" path: a subject id billing does not recognise is a payer it cannot attribute money to.

### `ValidateSubjectID`

ValidateSubjectID enforces BS-2 at the ingress boundary.

### `SubjectState`

SubjectState is billing's own projection of the org lifecycle (A0 §1.3). Billing keeps it locally because admission decisions cannot depend on a live call into core.

### `SubjectAbsent`

SubjectAbsent is the zero value: billing has never seen this subject.

### `SubjectState.IsTerminal`

IsTerminal reports BS-11c: DELETED and MERGED_AWAY are terminal.

### `SubjectState.AdmitsPaid`

AdmitsPaid and AdmitsFree project A0 §1.3's admission columns. Both refuse on every state except ACTIVE — Q11 of the A0 open questions chose "archived refuses both", and every state past it is stricter.

### `SubjectState.AdmitsDeposits`

AdmitsDeposits projects the deposits column: an ARCHIVED subject may still settle its balance, PENDING_DELETE and the terminal states may not.

### `AllSubjectStates`

AllSubjectStates is the closed set, so a table-driven test can walk it.

### `LifecycleEventKind`

LifecycleEventKind is BS-16's closed set of facts billing consumes.

### `AllLifecycleEventKinds`

AllLifecycleEventKinds is the closed set of BS-16.

### `lifecycleTargetState`

targetState is the state each event asserts. org.renamed is absent because BS-11d makes it state-PRESERVING: it changes display metadata only, is legal from every state including the terminal ones, and still advances the version.

### `TargetStateFor`

TargetStateFor reports the state an event asserts, and whether the event is state-preserving (BS-11d).

### `allowedEvents`

allowedEvents is BS-11's complete table, keyed on (from state, EVENT KIND) rather than on (from state, target state).

The event identity is normative, not just its target: BS-11's cells carry the event that may produce them (`ACTIVE ✅ org.created` in the absent row, `ACTIVE ✅` via `org.unarchived` in the archived row), and keying on the target alone loses that. It also loses money safety — an `org.unarchived` for a subject billing has never seen would otherwise CREATE a live ACTIVE subject, which is the resurrection BS-11b exists to close, arriving through a different door.

Anything not listed MUST be refused, and the refusal MUST be recorded rather than silently ignored: a silently-dropped lifecycle event is indistinguishable from one that never arrived.

`org.renamed` is absent from every row here and handled separately, because BS-11d makes it state-PRESERVING and legal from every state including the terminal ones.

- `EventOrgDeleted: true,`: BS-11b: a delete or a merge for a subject billing has never seen creates the subject DIRECTLY in the terminal state, exactly as AZ-7 does for cancellation tombstones. Without it, a later org.created for that id would be admitted and produce a live wallet for a dead org — and for a merge that is worse than for a delete, because the balance has already moved to the surviving subject, so the same money would be spendable twice.
- `EventOrgCreated:         true,`: The self-transitions of BS-11's ACTIVE row ("✅ self"): a re-asserted creation or un-archival re-states what is already true. A genuine REPLAY never reaches here — BS-11a's version guard runs first — so these only admit an out-of-order but version-fresh re-assertion.
- `EventOrgDeleted: false,`: BS-11: a delete MUST pass through PENDING_DELETE. Accepting it here would make DELETED reachable in one step and defeat BS-10's grace window, which is the whole mechanism that lets an accidental deletion be undone without destroying the customer's balance.
- `EventOrgUnarchived: true,`: BS-11's PENDING_DELETE row permits reaching ACTIVE; an un-archival is the other event that asserts it.
- `SubjectDeleted:    {},`: BS-11c: terminal. Only the state-preserving rename of BS-11d is legal.

### `LifecycleOutcomeKind`

LifecycleOutcomeKind is what billing did with one event.

### `LifecycleApplied`

LifecycleApplied: the event advanced the projection.

### `LifecycleDuplicate`

LifecycleDuplicate: the same (kind, subject, event_id) was already consumed (BS-16, BS-17: facts are applied at-least-once, idempotently).

### `LifecycleStale`

LifecycleStale: subject_version did not exceed the recorded one, so the event is discarded (BS-11a/BS-16a). This is what makes the terminal states genuinely terminal under at-least-once redelivery.

### `LifecycleRefused`

LifecycleRefused: the transition is not in BS-11's table. Recorded, never silently dropped.

### `LifecycleDecision`

LifecycleDecision is the pure verdict on one event, given the currently recorded projection. It is separated from the write so the table above can be exhaustively tested without a database.

### `LifecycleDecision.NextState`

NextState is meaningful only when Outcome is LifecycleApplied. For a state-preserving event (BS-11d) it equals the current state.

### `LifecycleDecision.CreatesTombstone`

CreatesTombstone is true for BS-11b's absent → terminal case, where the subject row must be created directly in the terminal state.

### `DecideLifecycle`

DecideLifecycle applies BS-11, BS-11a, BS-11b and BS-11d in that order.

Version ordering is checked BEFORE the transition table on purpose. A redelivered old org.created looks like a legitimate `absent → ACTIVE` to a consumer that pruned its row and like a legitimate `ARCHIVED → ACTIVE` to one processing out of order, so the table alone cannot stop a resurrection; only the monotone version can.

- `if current != SubjectAbsent && eventVersion <= recordedVersion {`: BS-11a/BS-16a: discard anything that does not strictly advance.
- `if current == SubjectAbsent {`: BS-11d: legal from every state, including the terminal ones — an org's name can be corrected after it is deleted, for audit legibility. It leaves the state unchanged and advances the version. A rename for a subject billing has never seen has nothing to preserve, so it is refused rather than creating a row with no state.

### `AliasKind`

AliasKind is BS-12's closed set.

### `AliasResolution`

AliasResolution is BS-12c's three-valued answer. The three are NOT interchangeable: a retired alias must not fall through to "unknown", because an unknown reference is what triggers provisioning or a new-subject path, and silently creating a subject for a reference we deliberately retired is how a deprecated external id acquires a second wallet.

### `AliasResolved`

AliasResolved: one active row, not retired.

### `AliasGone`

AliasGone: one active row, retired. Known, deliberately unresolvable.

### `AliasUnknown`

AliasUnknown: no active row. Never expected under BS-12b; a P1.

### `_`

Sanity check that this package's vocabulary and the projection's have not drifted apart on the shared enums. Compile-time, zero cost.

## wallet.go

### `ActivationState`

ActivationState is the per-org activation state machine. Billing is authoritative; core caches with versioned pushes and a `valid_until` on every entry.

### `AllActivationStates`

AllActivationStates is the closed set.

### `Wallet`

Wallet is the per-subject money account. Its aggregates are MATERIALIZED under the wallet lock rather than recomputed per read, with one deliberate exception: `available` (LG-4) has no column, because a stored `available` is two writers on one number and the classic drift bug. It is computed by [Wallet.Available] on read.

### `Wallet.FreezeEpoch`

FreezeEpoch is the monotone counter of AZ-34. Every freeze, unfreeze and debt-crossing transition bumps it, which invalidates every outstanding status lease with a lower epoch without having to reach its holders.

### `Wallet.LapsedCredit`

LapsedCredit is the value in lots whose term has elapsed and whose expiry is not written yet, less what live holds name on them. It is DERIVED from the lots at the instant of the read and has no column. It is still part of LedgerBalance (nothing has left the ledger) but admission will not spend it.

A wallet a store method returns always carries it. Inside a transaction, before the final flush, it is zero until the store loads it.

### `Wallet.PurchasedPrincipal`

PurchasedPrincipal and LifetimeSettledSpend are DECIMAL STRINGS, not money.Amount, and that is deliberate.

They are display-only: nothing computes with them and no invariant mentions them. But unlike every other figure here they grow WITHOUT BOUND, so putting them through an int64 capped at ~$9.2M would eventually break the wallet entirely — the aggregate UPDATE would succeed and the scan that follows it would fail, rolling back every operation on that wallet forever. numeric(24,12) holds them exactly; Go passes them through untouched and the credits surface renders them verbatim.

### `Wallet.AutoTopupEnabled`

The auto top-up policy (P2). Configuration a customer set and the job enforces; none of it is a money aggregate and none enters the invariants.

### `Wallet.Frozen`

Frozen reports whether the wallet is frozen (a dispute is active).

### `Wallet.InDebt`

InDebt is AZ-32's debt predicate: outstanding debt, or a negative balance.

It is a method rather than an inline test because two things have to agree on it exactly — the status a lease publishes, and the transition that bumps `freeze_epoch` to invalidate outstanding leases (AZ-34). Two spellings would eventually disagree, and the direction they would disagree in is a lease that still says OK for a subject that owes money.

### `Wallet.Tombstoned`

Tombstoned reports whether the wallet's subject reached a terminal lifecycle state. The wallet itself is never deleted (BS-8).

### `Wallet.Reserved`

Reserved is LG-3: active credit-authorization holds plus active refund reservations. Holds are grant-allocated and are NOT ledger effects — a hold moves no money.

### `Wallet.Available`

Available is LG-4: max(0, ledger_balance - reserved - lapsed), computed on read.

### `Wallet.AdmissionStatus`

AdmissionStatus projects the wallet onto AZ-32's status vocabulary — the admission-relevant fact a status lease carries.

Order matters: FROZEN outranks IN_DEBT because a frozen wallet refuses free traffic too, whereas the debt answer is what tells a caller that funding will fix it.

### `ErrInvariantViolation`

ErrInvariantViolation wraps a failed LG-1..LG-4 assertion. LG-21 makes the identity a runtime PRECONDITION, not a nightly report: a violation aborts the transaction that would have caused it.

### `InvariantFailure`

InvariantFailure names the rule and the arithmetic that failed.

### `Wallet.CheckInvariants`

CheckInvariants asserts LG-1 through LG-4 and LG-I2/LG-I3 over a wallet's materialized aggregates. It is called inside every mutating transaction before commit (LG-21).

This is deliberately a second line of defence rather than the only one: the same three equations are also table CHECK constraints, so a bug in this function cannot commit a broken wallet and a bug in the SQL cannot either. Money code is the one place where two independent checks of the same fact is a feature.

- `for _, f := range []struct {`: LG-I2: every account has its declared range.
- `want, err := money.Sub(w.GrantRemainingTotal, w.OutstandingDebt)`: LG-1 / LG-I1: the ledger identity.
- `reserved, err := w.Reserved()`: LG-I3: reserved \<= sum of grant remaining.
- `if _, err := w.Available(); err != nil {`: LG-4/LG-I4: available is computed and never negative. Asserted here as well as computed, because the only way this can fail is an arithmetic overflow in the computation itself.
