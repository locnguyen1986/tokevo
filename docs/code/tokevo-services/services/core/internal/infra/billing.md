# tokevo-services/services/core/internal/infra/billing

## activation_cache.go

### `SubjectSnapshotSource`

SubjectSnapshotSource is the read the cache is built on. It is an interface so the cache rules can be tested without an HTTP server.

### `ModeCeiling`

ModeCeiling is the process-wide bound on what billing's per-org answer may mean in this deployment.

It exists because activation is a PER-ORG state driven by billing while a deployment still needs a single switch, and the two obligations pull in opposite directions. The ceiling resolves it: billing decides which orgs are enrolled, the operator decides how far this process will act on that.

### `CeilingDisabled`

CeilingDisabled ignores billing's answer entirely: every subject resolves DISABLED, no attempt row is written, no peer is contacted. It is the default and it is what keeps every existing deployment byte-identical to its pre-billing behaviour.

### `CeilingShadow`

CeilingShadow consults billing per subject and then CAPS the result at SHADOW: an org billing reports as ENFORCED is observed rather than charged.

This is the soak gate (run SHADOW until it shows no drift) expressed as a configuration rather than as a promise. Without it, the only way to soak is to have billing itself lie about every org's state, which would make the soak's own data untrustworthy.

### `CeilingAuthority`

CeilingAuthority uses billing's answer verbatim, including the enforcing modes. This is the setting under which money moves.

### `ModeCeiling.Valid`

Valid reports whether the ceiling is one this build knows.

### `ModeCeiling.apply`

apply caps an authority-reported mode.

- `return billingattempt.ModeDisabled`: Never PROMOTE. An org billing has not enrolled must not start writing observation attempts because the process is in shadow: the ceiling is a bound on enforcement, not an instruction to enrol.
- `return billingattempt.ModePausedClosed`: PAUSED_CLOSED IS PRESERVED, not capped to SHADOW.

  Capping it was a real defect and the direction matters: PAUSED_CLOSED is the ROLLBACK state, whose entire purpose is that no NEW paid admission is granted while already-authorized attempts drain. Rewriting it as SHADOW turns that refusal into uncharged provider service — so an operator who pulled the emergency brake would find the traffic still flowing, and flowing for free.

  It is not a promotion either: SHADOW would SERVE requests PAUSED_CLOSED refuses. The ceiling is a bound on how far this process will go toward charging, and passing a refusal through unchanged is inside that bound.
- `return billingattempt.ModeShadow`: ENFORCING and ENFORCED are the two the ceiling exists to cap.

### `CachedActivationSource`

CachedActivationSource is the activation cache.

THE RULES IT IMPLEMENTS, and why each one is load-bearing:

- EVERY ENTRY CARRIES THE AUTHORITY'S OWN valid_until. Core never computes one. The authority sets `effective_at` beyond the maximum cache lifetime plus a clock-skew allowance, and only it knows that bound; an entry with a core-invented expiry is the stale-SHADOW hazard with a plausible timestamp.
- PAST valid_until A REPLICA VERIFIES SYNCHRONOUSLY OR FAILS CLOSED. There is no serve-stale-while-revalidate path, and its absence is the point: the whole hazard §4.8 closes is a partitioned replica continuing to treat SHADOW as authoritative after the cutover, and serve-stale is that hazard by design.
- THE EPOCH IS MONOTONE PER SUBJECT. Once a replica has seen epoch N it never accepts an answer carrying a lower one, because a lower epoch is either a stale read from a lagging billing replica or a rollback nobody announced. Accepting it would let an attempt be admitted under a superseded epoch and recorded as if that epoch were current — and AT-2 freezes the epoch on the row forever, so the mistake is permanent.
- A FAILED VERIFY IS AN ERROR, NEVER A MODE. ActivationSource's contract says so and the reason is that both defaults are wrong: DISABLED un-bills an enforced org during an outage, ENFORCED refuses every request for an org that was never enrolled.

### `CachedActivationSource.skew`

skew is subtracted from the authority's valid_until before it is trusted, so a replica whose clock runs slow does not keep using an entry the authority considers dead. It is a SAFETY MARGIN in the fail-closed direction only.

### `CachedActivationSource.verifies`

verifies counts synchronous verifications, for the p99 budget: the cache exists to keep this number far below the request count.

### `CachedActivationSource.DeliveryEnabled`

DeliveryEnabled implements billingoutbox.DeliveryGate.

Delivery is gated on the process-wide CEILING rather than per subject, because the gate answers "is billing switched on for this deployment at all". A per-subject gate would be wrong here: a lifecycle event for a DISABLED org is exactly what billing needs in order to provision its wallet before that org is ever enrolled.

### `NewCachedActivationSource`

NewCachedActivationSource builds the cache.

It refuses a configuration it cannot honestly serve: a ceiling above DISABLED with no reachable peer would either write attempt rows nothing settles or 503 every request, and the operator would learn which from production traffic.

### `CachedActivationSource.Ceiling`

Ceiling reports the configured process-wide bound.

### `CachedActivationSource.Mode`

Mode reports the ceiling as a billingattempt.Mode, for the boot log and for the billingoutbox delivery gate, which asks "is billing switched on at all".

### `CachedActivationSource.Resolve`

Resolve answers the coordinator's activation question.

- `return billingadmission.Activation{}, fmt.Errorf(`: A missing subject is not a reason to answer DISABLED: under DISABLED the coordinator proceeds unbilled, so returning it for an unresolvable subject would convert an attribution bug into free inference.
- `now := s.clock()`: No peer is contacted at all, which is what makes the default deployment's admission path free of any added I/O. The entry still carries an expiry so the coordinator's Expired() check is exercised in every environment.

### `CachedActivationSource.Status`

Status answers the free-admission question from the same cache entry.

Sharing the entry is what keeps the pre-flight at one billing call for the free path as well as the paid one: a separate lease fetch would double the pre-flight cost of exactly the requests the lease mechanism exists to make cheap.

- `return billingadmission.StatusLease{}, billingadmission.ErrNoStatusSource`: Unreachable through the coordinator (DISABLED never asks), but answering the sentinel rather than a fabricated OK lease keeps the invariant true for any other caller.
- `lease := entry.lease`: The lease leaves here carrying the expiry of the ENTRY IT CAME FROM, so AZ-35 is evaluated within one snapshot. The coordinator resolves activation and status in two calls, and if the entry expired between them it would otherwise compare a fresh lease against a stale expiry and refuse a peer that did nothing wrong.

### `CachedActivationSource.entryFor`

entryFor returns a usable cache entry, verifying synchronously when the held one is past its authority-issued expiry.

- `return cachedActivation{}, fmt.Errorf(`: FAIL CLOSED. The held entry is past its expiry, so it is not an answer any more, and the coordinator turns this error into the differentiated 503 of AZ-31.
- `if highest, seen := s.freezeEpochs[subject]; seen && snap.Lease.LeaseID != "" &&`: VALIDATE THE WHOLE SNAPSHOT, THEN ADVANCE BOTH WATERMARKS

  The ORDER is the fix. Both watermarks are monotone and never lowered, so advancing one from a snapshot that is then REFUSED poisons it permanently: a peer that once answered with a huge freeze epoch — in a snapshot rejected a line later for a stale activation epoch or an unusable expiry — would make every subsequent legitimate lease look stale, and the subject's free traffic would be refused forever with nothing able to clear it.

  So: every rejection below happens before any assignment, and the two assignments happen together at the end.

  THE FREEZE EPOCH IS TRACKED HERE AT ALL because the coordinator only observes one when freeAdmission runs — so an epoch that arrived on a PAID request's activation fetch was seen, discarded, and a later lagging OK lease carrying the older epoch could still admit free traffic for a subject that had just been frozen.
- `return cachedActivation{}, fmt.Errorf(`: A lower epoch than one already observed. Refusing is the only safe answer: AT-2 freezes the epoch on every attempt admitted under it, so accepting a superseded one would stamp a permanent, wrong value onto financial rows.
- `return cachedActivation{}, fmt.Errorf(`: An entry that arrives already expired is not a cache entry. Refusing here gives the operator the specific reason rather than letting the coordinator report the generic "past its valid_until" one line later.
- `s.epochs[subject] = reported.Epoch`: EVERY rejection is behind us, so the monotone watermarks advance together. Advancing either one earlier would let a snapshot that was refused a line later raise it permanently — see the note above the epoch checks.

### `CachedActivationSource.usable`

usable applies the expiry with the clock-skew margin subtracted.

### `CachedActivationSource.Stats`

Stats reports cache hits and synchronous verifications. Exposed so the p99 budget test can assert that the cache is doing its job rather than trusting it.

### `CachedActivationSource.Invalidate`

Invalidate drops the cache. Used by tests and by an operator-triggered refresh.

- `}`: The epoch watermark is deliberately NOT cleared: it is a monotone record of what this replica has seen, and clearing it would re-open the window in which a stale lower epoch is acceptable again.

## authorization_client.go

Package billing is core's client side of the credit-authorization protocol (ADR-0001) and the activation-state cache the admission coordinator reads.

It can land before the billing service is deployed because every call is behind the DISABLED activation mode: with mode DISABLED the coordinator never reaches this package at all, and an unconfigured client fails CLOSED rather than pretending to succeed.

Wire shapes

Every amount is a decimal STRING, never a JSON number. A JSON number is a float64 in most decoders, and a float money value is a rounding error waiting for a large enough figure. The production storage is numeric(24,12) on both sides (ADR-0003 preamble), and a decimal string round-trips it exactly.

### `ClientConfig`

ClientConfig is the transport configuration.

### `ClientConfig.BaseURL`

BaseURL is TOKEVO_BILLING_URL. Empty means "billing is not configured", which is a fail-closed state rather than a disabled one — see the note on New.

### `ClientConfig.ServiceToken`

ServiceToken is the scoped service token core presents. Core→billing is a service-to-service call with no end-user identity: the subject travels in the payload as billing_subject_id, never as an ambient identity, so the token authorises the CALLER and the payload names the customer.

### `ClientConfig.TokenScope`

TokenScope is the scope the token is expected to carry. It is recorded and logged rather than verified here — billing verifies it — but a mismatch between what core thinks it has and what it was issued is worth being able to see in a log line when every call is 403.

### `ClientConfig.Timeout`

Timeout bounds one call. It is on the request path, so it is also the worst case this adds to admission latency (one call per admission).

### `defaultTimeout`

defaultTimeout is deliberately short. This call is on the hot path before the provider is contacted, and a slow refusal is worse than a fast 503: the client can retry a 503, but nobody can give back the latency.

### `authorizationsPath`

authorizationsPath is the ADR-0001 §2 Authorize endpoint.

### `AuthorizationClient`

AuthorizationClient speaks ADR-0001 to the billing service.

### `AuthorizationClient.mismatches`

mismatches counts answers refused as off-protocol. See alertProtocolMismatch for why the count lives here rather than in the process's metrics registry.

### `NewAuthorizationClient`

NewAuthorizationClient builds the client.

An empty BaseURL or ServiceToken does NOT disable the client — it makes every call return ErrBillingUnavailable. The distinction matters: "billing is not switched on for this org" is the DISABLED activation mode, decided per subject and checked before the coordinator gets here, whereas "core cannot reach billing" is an outage. A client that silently succeeded when unconfigured would turn a missing environment variable into free inference for every ENFORCED org, and it would look exactly like a working deployment.

### `AuthorizationClient.Configured`

Configured reports whether the client has somewhere to call. Boot-time checks use it to refuse to start in an enforcing mode with no billing URL.

### `wireScale`

wireScale is the FIXED number of fraction digits every amount is rendered with. It matches the numeric(24,12) storage scale on both sides.

The fixed scale is not cosmetic — it is required by the protocol's idempotency rule. ADR-0001 §6 compares a retry against the STORED operation field by field, as strings (billingcontract.ComparePayloads). decimal.Decimal.String() trims trailing zeros, so a value of 5 renders as "5"; billing, rendering the same amount from its numeric(24,12) column, produces "5.000000000000". Those two strings are unequal, so a perfectly legitimate transport retry would be classified DIVERGENT and answered 409 authorization_semantics_conflict with an alert (AZ-13) — a paged incident manufactured by a formatting difference.

StringFixed(12) makes the rendering canonical for a given value regardless of how that value was computed, which is what the comparison needs.

It is the DOMAIN's constant, not the transport's: the scale is part of the protocol, so the rule core enforces on what it accepts and the rule it follows when rendering must be the same number.

### `maxWireAmount`

maxWireAmount is the largest value numeric(24,12) can hold: 24 significant digits with wireScale of them after the point leaves twelve for the whole part. It is the magnitude counterpart to wireScale's precision.

### `amountString`

amountString renders an amount for the wire at the canonical scale.

### `protocolResponse`

protocolResponse is the shape every ADR-0001 answer shares: a stable code and, for a grant, the amount actually reserved and the currency it is reserved in.

### `protocolResponse.Currency`

Currency is carried so the grant can be CHECKED against what was asked for. Without it an amount is not a money value, and a hold denominated in something else does not bound this request at all — every later comparison against it would be arithmetic between two different units.

IT IS A REQUIREMENT ON THE PEER, and a new one. ADR-0001 specifies the request payload of every operation and the status/code it must be answered with, but it does not enumerate the RESPONSE body — so this field is core declaring what it needs rather than reading something the ADR already said. The billing service must include `currency` on every grant, and until it does, an ENFORCED admission will be refused 503 with "does not bound this request".

Failing closed is the right side to err on: the alternative is accepting an unverifiable ceiling, and the exposure today is nil because billing defaults to DISABLED and the enforcing modes are refused at boot in this build.

### `protocolResponse.Reserved`

The two shapes the peer may actually send

The fields below exist because the billing service renders the same protocol facts under different names, and reading only one spelling silently destroys the differentiated refusals of AZ-30.

Reserved is the grant-allocated total. Billing's authorization response has NO top-level `authorized_amount`: the ceiling it reserved appears as `reserved`, the sum of its grant allocations. Reading only `authorized_amount` would leave the parse failing on an empty string, so EVERY grant would be refused as an unusable one and every ENFORCED admission would 503 with a paged protocol mismatch.

### `protocolResponse.Error`

Error is the nested refusal envelope. Billing puts `code`, `message` and `retry_after_seconds` under `"error"` on every 4xx/5xx. Reading only the top level leaves Code empty on every refusal, so differentiatedRefusal never matches: a confirmed 402 insufficient_credit, a 403 billing_frozen and a 422 not_safely_billable would all degrade into an opaque 503, and the AZ-8 tombstone branch would never fire either. That is precisely the accuracy failure AZ-31 exists to prevent, arriving through the decoder.

Accepting both is the right resolution rather than picking a winner: the nested shape is what the peer sends today and the flat shape is what ADR-0001's own examples show, so a client that insisted on one would break against the other for no protocol reason.

### `protocolResponse.State`

State is billing's echo of the authorization's resulting state. Carried so the mismatch alert can report it; no decision is taken from it, because the protocol's decisions key on (status, code).

### `protocolResponse.normalize`

normalize folds the peer's alternative spellings into the canonical fields.

It runs once, in the transport, so every branch of every operation reads one shape. Doing it per call site is how one branch ends up handling the nested error and another does not — and the branch that misses it is the one that answers 503 to a customer who is actually out of credit.

It never OVERWRITES a value the peer sent at the top level: if both spellings are present the canonical one wins, so a peer migrating from one to the other cannot have its new field ignored or its old field win by accident.

### `AuthorizationClient.Authorize`

Authorize requests a hold (ADR-0001 §2).

There are NO transport retries here, deliberately. A retry cannot shrink the window that matters: once the request has been written, "no response" is indistinguishable from "the hold was created and the reply was lost", which is crash point K2 — and the coordinator already compensates that with an unconditional, tombstoning Cancel. Retrying inside the client would widen the unknown window (more time before the coordinator can compensate) and add latency to the hot path, in exchange for handling a case the caller handles correctly anyway.

- `if !req.MaxAmount.IsPositive() {`: AZ-27: the ceiling must be BOUNDED, which a zero is not — it bounds nothing, and an attempt frozen at zero can never lawfully capture, so whatever the provider costs becomes platform loss. Refusing here saves the round trip and names the request rather than the answer.
- `if req.MaxAmount.Exponent() < -wireScale {`: A ceiling with more precision than the canonical scale would be silently ROUNDED by amountString, so core would freeze one figure and billing would reserve another — a difference in a value every settlement is validated against (AT-20).
- `if req.MaxAmount.GreaterThan(maxWireAmount) {`: THE MAGNITUDE HALF OF THE SAME CONSTRAINT, and it had no check anywhere until now. numeric(24,12) is 24 significant digits with 12 after the point, so twelve are left for the whole part; the guard above rejects a value too PRECISE for that column and this one rejects a value too LARGE for it.

  billingceiling refuses such an amount when it computes one, so in the ordinary path this never fires. It is here because this is the layer that owns the wire format: a caller that reaches Authorize with an amount from anywhere else would otherwise have it rejected by the database on the billing side, AFTER core had committed to the figure — surfacing as a 500 about a numeric field instead of a refusal naming the request.
- `if strings.TrimSpace(req.Currency) == "" {`: An amount without its currency is not a money value, and the grant is checked against this field on the way back.
- `c.alertProtocolMismatch(billingcontract.OpAuthorize, status, resp.Code, problem)`: An unusable grant is 503, never a dispatch. Every settlement is validated against this figure (AT-20), so proceeding on a guess would validate against a ceiling that was never held. The coordinator compensates on the error, which is what releases the hold this answer may have created.
- `c.alertProtocolMismatch(billingcontract.OpAuthorize, status, resp.Code,`: A 2xx whose code is not a grant is a protocol violation, and the safe reading is "no hold exists". Treating it as a grant would dispatch against nothing.
- `return billingadmission.AuthorizeResult{`: AZ-8 / crash point K13: Authorize over a cancellation tombstone. Core MUST NOT dispatch, and the client gets 503 — a tombstone is not a statement about the customer's balance, it is a compensated operation being replayed.
- `return billingadmission.AuthorizeResult{`: Only a MATCHED status/code pair produces a differentiated refusal — see differentiatedRefusal for why the pairing matters.
- `if _, statusIsARefusal := differentiatedRefusalPairs[status]; statusIsARefusal {`: Everything else — 409 semantics conflicts, 410 outside the replay horizon, 5xx, anything unrecognised — is fail-closed and NOT a 402. AZ-31: telling a funded customer to buy credits because billing answered oddly is an accuracy failure, not a UX nit.

  A status the protocol PAIRS with a refusal code, carrying a different code, is alerted on rather than merely 503'd. It means the peer is not speaking the protocol, and the 503 alone is indistinguishable from an outage — so nobody would ever look.

### `AuthorizationClient.grantedCeiling`

grantedCeiling parses and validates the ceiling a grant carries.

The parse is only the first of the checks, and a parse alone is not enough. Each of the rest closes an answer core would otherwise freeze onto the attempt and validate every settlement against (AT-20):

- a NONCANONICAL rendering means the peer is not following the §6 string comparison rule. "5" and "5.000000000000" are the same number and different strings, and the side that stores numeric(24,12) will render the second — so a peer sending the first will classify its own stored value as DIVERGENT on the next retry and answer 409 with an alert (AZ-13). Accepting it here would mean core had confirmed a hold whose retry is a paged incident.
- a NON-POSITIVE ceiling bounds nothing: the attempt could never lawfully capture, so whatever the provider costs becomes platform loss (AZ-27, and AT-28h from the other end of the lifecycle).
- a MISMATCHED currency is not a bound on this request at all.
- an amount that is not EXACTLY what was asked for is a partial authorization, which ADR-0001 does not define.

The coordinator repeats the last three from the AuthorizeResult, because it is the layer that compensates and it must not have to trust a client implementation to have checked. This is the layer that can see the RENDERING.

### `AuthorizationClient.Cancel`

Cancel compensates an authorization (ADR-0001 §2).

It is total by design: over an absent row it creates a terminal CANCELLED tombstone (AZ-7), over ACTIVE it releases the hold, and over a terminal row it returns the stored result. That is what lets the coordinator and the reaper compensate crash point K2 — "sent, outcome unknown" — with one unconditional call rather than having to find out first.

A 409 stranded_requires_resolution is returned as an ERROR, not swallowed. A STRANDED hold is post-contact, so cancelling it would assert non-contact nobody established; the caller must leave it for the finalizer.

- `return nil`: The authorization is terminal and holds nothing. Only the protocol's own pairs count — see acknowledgementPairs.
- `return fmt.Errorf("billing: cancel refused over a captured authorization (%s): %s",`: Cancelling something already captured is not a retryable transport problem — it means core believed the provider was never contacted while billing has a charge. That is a reconciliation alarm, and swallowing it would hide the one case where the two sides disagree about money.
- `c.alertProtocolMismatch(billingcontract.OpCancel, status, resp.Code,`: Anything else leaves the CLAIM standing and the hold presumed live. That is the point of the whitelist: `200 authorized` used to make core write CANCELLED over an authorization that still held the customer's credit.

### `AuthorizationClient.Strand`

Strand retains the hold and raises the alarm (ADR-0001 §2). STRANDED is ACTIVE with an alarm attached (AZ-1), not a different financial state.

- `if strandAcknowledged[ackPair{status, resp.Code}] {`: Only the protocol's own pairs discharge the obligation: the alarm is attached (200 stranded / 200 stored_result over an already-STRANDED row) or the authorization is already terminal, so there is nothing left to alarm about (409 already_terminal — a Strand arriving after settlement is a legitimate reordering, not a fault).
- `c.alertProtocolMismatch(billingcontract.OpStrand, status, resp.Code,`: Anything else leaves strand_pending set, so the reaper keeps retrying.

  The previous version accepted `already_terminal` or `stored_result` at ANY status, and any 2xx whatever its code. Both let an arbitrary answer clear the obligation, and the obligation is the only thing that makes billing raise the alarm AZ-1 requires: cleared wrongly, the hold stays ACTIVE with nothing to distinguish it from a healthy reservation and nothing that will ever look again.

### `AuthorizationClient.post`

post issues one call and decodes the protocol envelope.

- `req.Header.Set("Authorization", "Bearer "+c.cfg.ServiceToken)`: The scoped service token. Core→billing carries no end-user identity: the customer is named in the payload as billing_subject_id, so the token authorises the caller and cannot be confused for the subject.
- `resp, err := c.http.Do(req)`: There is deliberately no Idempotency-Key header. The idempotency key of every operation IS charge_event_id, in the payload (ADR-0001 §2), and a second transport-level key would be a second answer to "is this the same operation" — one the protocol's semantic-core comparison does not consult (it is on the AZ-20d non-semantic exclusion list).
- `return 0, out, fmt.Errorf("%w: %v", billingadmission.ErrBillingUnavailable, err) //nolint:errorlint // tran...`: Includes timeouts and context cancellation. Whether any byte reached billing is unknowable from here, which is exactly why the caller compensates with a tombstoning Cancel rather than assuming either way.
- `payload, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))`: Bounded read: a peer that streams an unbounded error body must not be able to exhaust core's memory from the request path.
- `if resp.StatusCode >= 200 && resp.StatusCode < 300 {`: An undecodable body on a 2xx is not a grant. On a non-2xx the status still classifies the refusal, so the empty envelope is usable.

### `ackPair`

Acknowledgement pairs

An ackPair is one (HTTP status, protocol code) answer.

THE PAIRING IS THE POINT, and reading either half alone was a real defect on every operation. Cancel accepted any 2xx, so `200 authorized` made core write CANCELLED while the hold was still live — a false terminal statement under AT-8, over a customer's reserved credit. Strand accepted `already_terminal` or `stored_result` at ANY status, so an arbitrary answer cleared strand_pending without proof that billing had raised the alarm AZ-1 requires: the hold then sits ACTIVE, indistinguishable from a healthy reservation, with nothing that will ever look again.

### `acknowledgementPairs`

acknowledgementPairs DERIVES the acceptable answers for an operation from the contract's own transition table.

Deriving rather than listing is deliberate. A hand-written list is a second opinion about the protocol, and the two drift silently — the one that decides whether a hold is released would be whichever a reviewer read last. Here the only thing this file asserts is the PREDICATE that says what "the caller's obligation is discharged" means for the operation; every status and code comes from billingcontract, so an ADR change that alters the table alters this set too, and the test pins what the derivation currently produces. The relation is PayloadEqual, and that is the right lens rather than a convenience: core never sends a DIVERGENT operation. A retry carries the same semantic core by construction — the op_id differs and AZ-20d excludes it — so the answers core can legitimately receive are the equal-payload ones, plus the payload-insensitive entries the lookup falls back to. Deriving under PayloadNA instead would pick up the fail-closed divergent outcomes and miss `200 stored_result` entirely.

### `grantAcknowledged`

grantAcknowledged: the answers that mean a hold EXISTS to dispatch against.

The predicate is `the resulting state RESERVES something`, which excludes the `200 stored_result` an Authorize gets over a CAPTURED or RELEASED row — money that is already resolved is not a hold. It cannot exclude it on the WIRE, because that answer is byte-identical to the one a live ACTIVE row gives; what this set buys is that a 2xx carrying any other code is refused, and the amount and currency checks then carry the rest.

### `cancelAcknowledged`

cancelAcknowledged: the answers that mean the authorization RESERVES NOTHING. That is the whole obligation of a Cancel, and it is exactly what makes the operation total over crash point K2 — the tombstone it creates when no row existed (AZ-7) reserves nothing either.

### `strandAcknowledged`

strandAcknowledged: the answers that mean the ALARM IS ON THE HOLD, or that there is no longer a hold to alarm about. A refusal status is acceptable here and nowhere else: `409 already_terminal` is the protocol telling core the money was resolved while its Strand was in flight, which discharges the obligation as completely as raising the alarm would.

### `AuthorizationClient.alertProtocolMismatch`

alertProtocolMismatch discharges the AZ-31 observability obligation for an answer the protocol does not define.

It exists because "fail closed" and "nobody finds out" are two different things, and the client had the second. A 503 from a status/code disagreement is indistinguishable in every dashboard from a 503 caused by billing being down, so a peer that had started answering wrongly would look like an outage that never resolved — and the accuracy failure AZ-31 exists to prevent would be invisible for as long as the outage was tolerated.

The counter is on the client rather than in a global registry: this package must not import the process's metrics wiring (that is bootstrap's, and the dependency would run the wrong way), and one process has one client. The log line carries a stable `event` so an alert rule can key on it without parsing prose.

### `protocolMismatchEvent`

protocolMismatchEvent is the stable name an alert rule keys on. It is a constant so the log line and any dashboard cannot disagree about the spelling.

### `AuthorizationClient.ProtocolMismatches`

ProtocolMismatches reports how many answers this client has refused as off-protocol. Exposed so the runtime can publish it and so a test can assert that failing closed also RAISED something.

### `differentiatedRefusalPairs`

differentiatedRefusalPairs is the closed set of (status, code) pairs that mean what the ADR-0001 §9 table says they mean.

The status ALONE is not enough, and reading it that way was a real defect. A 402 carrying `billing_unavailable` — a plausible shape from a peer whose own dependency is down — became "confirmed insufficient credit", which is precisely the accuracy failure AZ-31 exists to prevent: a funded customer told to buy credits because something else broke. A 402 with an unrecognised or absent code was read the same way.

The pairing also protects the other direction. A refusal whose code and status disagree is a peer that is not speaking the protocol, and the honest answer to that is 503 — fail closed, and page — rather than picking whichever half looks more authoritative.

### `differentiatedRefusal`

differentiatedRefusal reports whether this status/code pair is one the protocol defines.

### `refusal`

refusal builds a domain Refusal from the ADR-0001 §9 table.

The status and Retry-After are looked up from billingcontract rather than written here, so the four dialects cannot end up answering differently for the same condition.

## lifecycle_sender.go

### `lifecyclePath`

lifecyclePath is billing's org-lifecycle ingest endpoint.

### `LifecycleSender`

LifecycleSender delivers org lifecycle facts to billing over HTTP.

It is a thin adaptation of the auth-sync sender shape: one POST per event, 2xx means delivered, anything else leaves the event in the outbox for the backoff.

### `NewLifecycleSender`

NewLifecycleSender builds the sender.

Its timeout is longer than the authorization client's because it is NOT on the request path: a lifecycle event has no user waiting on it, so patience is free here and a short timeout would just manufacture retries.

### `lifecycleBody`

lifecycleBody is the wire shape. The three identity fields are lifted out of the payload so billing can dedupe on (kind, billing_subject_id, event_id) without parsing it (BS-16), and subject_version is lifted so it can apply BS-16a's ordering rule the same way.

### `LifecycleSender.Send`

Send delivers one event.

- `return fmt.Errorf("lifecycle delivery returned %d: %s",`: Every non-2xx is retried, including 4xx. That is deliberate and it differs from the auth-sync sender, which records permanent rejections: BS-17 makes these FACTS rather than commands, so billing has no lawful reason to refuse one permanently. A 4xx here means a version conflict billing will resolve on re-read (BS-16a), a subject it has not provisioned yet, or a bug — and in all three cases the honest state is "not yet delivered", because giving up leaves the subject permanently in the wrong state with nothing to show it.

## limit_reserver.go

### `LimitReserver`

LimitReserver adapts the existing usage-limit machinery to the admission coordinator's port.

It binds to \*usagelimits.Service rather than to the usagelimitguard helper functions, and that choice matters twice over. The helpers are gin-coupled (ResolveSubject reads request headers) and, more importantly, Cancel and Finalize there SWALLOW their errors — they return nothing. The coordinator's compensation depends on knowing whether the release actually happened: it only writes CANCELLED when both compensating sides succeeded, because CANCELLED asserts "compensated" and a false terminal claim stops anyone looking again. An adapter over the error-swallowing helpers would report every compensation as successful, which is precisely the assertion that must not be made blindly.

### `NewLimitReserver`

NewLimitReserver wraps the usage-limit service.

### `LimitReserver.Reserve`

Reserve takes a pre-flight reservation, joining the caller's transaction.

A refused reservation is returned as Allowed=false with the typed LimitExceededError, NOT as an error. The distinction is what lets the handler keep rendering the existing 429 envelope with its rate-limit headers, instead of the billing refusal envelope: a usage limit and a credit limit are different facts with different remedies, and collapsing them would tell a customer with plenty of credit to buy more.

- `return billingadmission.LimitReservation{Allowed: true}, nil`: No usage-limit service configured: there is nothing to reserve and nothing to compensate. Reporting "allowed with no group" is honest — BornState(false) then commits the attempt as CREATED rather than LIMIT_RESERVED, which is exactly the AT-6 distinction.
- `amount.CostUSD = usagetracking.EstimateCost(usagetracking.UsageEvent{Model: req.Model, Provider: req.Provid...`: Billing-disabled deployments retain the router's best-effort estimate; actual usage still settles through the same reservation group.
- `var breach *usagelimits.LimitExceededError`: A breach is a DECISION, not a failure: the transaction rolls back, no attempt row survives, and the handler renders 429. Classifying it as an infrastructure failure instead would answer 503 to a customer who is simply over their own limit.
- `return billingadmission.LimitReservation{Allowed: true}, nil`: No matching policy. Nothing reserved, nothing to release.

### `LimitReserver.Cancel`

Cancel releases a reservation and REPORTS whether it worked.

The coordinator retries the whole compensation on failure rather than tracking which half landed, so this must be idempotent — releasing an already-released group is a normal, expected call, and the underlying CancelReservationGroup no-ops on a blank or unknown group.

## ops_client.go

### `OpsClient`

OpsClient reaches billing's operator surface, /internal/v1/ops/\*, on behalf of a platform administrator using core's admin console.

It is a RELAY, not a client with a model of the surface: it carries the method, path, query and body up, and the status and JSON body back, so the admin console reads exactly what an operator with the ops token would read with curl. Billing owns the shape; teaching core the shape would mean two places to change on every ops addition.

It holds its OWN credential. Billing insists on one secret per caller (ee/services/billing/internal/http/servicetoken.go) so a leaked token names the path it leaked from; the admission token core already holds is not reused. The ops token grants refunds, activation changes and freeze overrides, and this client is the only thing in core that carries it.

### `OpsClientConfig`

OpsClientConfig is what NewOpsClient needs. An empty Token leaves the client unconfigured: Configured() is false and every call answers ErrOpsNotConfigured, which the handler turns into a 503 an operator can read.

### `defaultOpsTimeout`

defaultOpsTimeout is longer than the admission client's 3s: an operator waiting on a report is not on the inference hot path, and a report over a large ledger can take a moment.

### `maxOpsResponse`

maxOpsResponse bounds what is read back. A report is kilobytes; a listing of five hundred wallets is well under a megabyte.

### `ErrOpsNotConfigured`

ErrOpsNotConfigured is returned when TOKEVO_BILLING_OPS_TOKEN (or the billing URL) is unset.

### `ErrOpsUnreachable`

ErrOpsUnreachable wraps a transport failure to billing.

### `OpsClient.Configured`

Configured reports whether both the URL and the ops token are present.

### `OpsResponse`

OpsResponse is what came back: the status and the body as billing sent them.

### `OpsClient.Do`

Do relays one request. path is relative to /internal/v1/ops (e.g. "/report", "/deposits/abc/refund"); query is forwarded as given; body may be nil.

## org_lifecycle_adapter.go

### `OrgLifecycleAdapter`

OrgLifecycleAdapter is the seam through which the organization service reports lifecycle facts to the billing outbox.

It is an adapter rather than a direct dependency so the organization domain never imports billingoutbox: the org service should not know that a lifecycle fact becomes a jsonb payload with a monotone version, only that a fact happened. Everything about the wire shape stays on this side.

### `NewOrgLifecycleAdapter`

NewOrgLifecycleAdapter wraps the outbox emitter.

### `OrgLifecycleAdapter.OrgCreated`

OrgCreated emits org.created.

### `OrgLifecycleAdapter.OrgRenamed`

OrgRenamed emits org.renamed — display metadata only, never the key (BS-13).

### `OrgLifecycleAdapter.OrgArchived`

OrgArchived emits org.archived.

### `OrgLifecycleAdapter.OrgUnarchived`

OrgUnarchived emits org.unarchived.

### `OrgLifecycleAdapter.RequestDispatch`

RequestDispatch asks for the recorded facts to be delivered now.

### `OrgLifecycleAdapter.emit`

emit appends the fact, returning the error so the caller's transaction rolls back.

FAILING THE ORG WRITE ON AN OUTBOX FAILURE IS THE POINT, and it is worth being explicit about because the opposite instinct is strong: an org rename should not fail because a billing table is unhappy. But the alternative is worse. If the append is best-effort, a failure leaves core holding an org state billing will never learn — and there is no journal to recover it from, so the divergence is permanent and silent. A failed rename is visible, retryable, and costs a user one error message.

The blast radius is bounded by what can actually fail here: an INSERT into a local table in a transaction that is already open. That is the same exposure the org write itself already has.

### `OrgLifecycleWiring`

OrgLifecycleWiring is a marker that keeps the side-effecting wiring provider in the Wire graph.

Wire prunes a provider whose result nobody consumes, and this provider's whole job is a side effect (calling SetBillingLifecycle on the org service). Without a consumed return value the emitter would be silently dropped and the outbox would stay empty forever — with nothing failing to say so. It mirrors the existing RBACMirrorWired marker, which exists for the same reason.

## resolve_client.go

The resolution dispatcher's transport (ADR-0001 §2 Capture/Release)

It is a method on AuthorizationClient rather than a client of its own, and the reason is the protocol rather than convenience: Capture and Release are two more operations on the SAME resource, keyed on the same charge_event_id, answered with the same envelope shape and the same §9 code vocabulary. A second client would be a second place that decodes the two response spellings the billing service actually sends (`reserved` for `authorized_amount`, the nested `error` object), and the branch that missed one would degrade every differentiated refusal into an opaque 503 — the AZ-31 accuracy failure arriving through the decoder, for a second time.

THERE ARE NO TRANSPORT RETRIES HERE EITHER, for the reason Authorize states: a retry cannot shrink the window that matters. What is different is who retries: the dispatcher does, from a durable row with a durable backoff, which is strictly better than an in-process loop because it survives a restart.

There is deliberately NO status-based retryability rule here. The dispatcher decides retryability from PermanentRefusal, and a second rule keyed on the HTTP status would be a second answer to the same question — with the two disagreeing exactly where it costs money: a 409 that is permanent and a 409 that is not.

### `resolvePathFor`

resolvePathFor renders the resolve endpoint for one charge event.

The id is path-escaped even though it is a UUID this process minted, for the reason C1's status client gives about the billing subject: it arrives here from a database column, and a client that trusts a format it does not enforce is one schema change away from building a request URL out of arbitrary bytes.

### `resolveBody`

resolveBody is the AT-19c envelope on the wire.

It is a struct of its own rather than the domain's Envelope, so that the transport owns the field NAMES the billing service reads. They happen to match today; a rename on either side should be a compile error here rather than a field the peer silently ignores.

### `resolveBody.Version`

Version is AT-19c's `v`, and its ABSENCE was a defect rather than an omission: the envelope declares a version as part of the payload, so a peer enforcing the versioned contract answers a versionless body with `noncanonical_payload` — which the dispatcher classifies as PERMANENT, so every capture and release would go straight to the dead-letter queue and every customer hold would stand.

It is populated from the STORED envelope like everything else here, so a redelivery renders the same bytes (AT-19b).

### `ResolutionRefusal`

ResolutionRefusal is a peer answer the dispatcher must not keep retrying.

It implements billingcharge.PermanentRefusal, and the set of codes it is built for is deliberately narrow: a refusal is permanent only when it is a statement about the STORED ENVELOPE, which AT-19a makes immutable — so every retry produces the identical answer, forever, while consuming the backoff schedule and hiding behind a lag metric that only counts age.

Everything else keeps retrying, including every 5xx and every transport failure. That asymmetry is the whole point: the cost of retrying a permanent refusal is an invisible backlog, and the cost of NOT retrying a transient one is a customer's hold standing forever.

### `ResolutionRefusal.permanent`

permanent is decided once, at construction, from the code — so the predicate and the classification cannot drift.

### `ResolutionRefusal.Permanent`

Permanent implements billingcharge.PermanentRefusal.

### `permanentResolutionCodes`

permanentResolutionCodes are the ADR-0001 §11 answers that can only ever repeat.

Each one is a statement about the envelope or about a state that is terminal on the billing side, and neither changes when the same bytes arrive again:

- noncanonical_payload      the payload is not a valid intent at all (AZ-20f)
- authorization_semantics_conflict, capture_conflict, release_conflict: a DIVERGENT retry under a used key (AZ-13). The stored operation is not going to change.
- already_captured / already_released / cancel_over_capture / authorization_cancelled / already_terminal billing is terminal in a way this envelope cannot meet (AT-33a). Re-sending is the §11 row-14 platform-loss page, not a recovery.
- unknown_authorization     there is no row to resolve. A delayed Authorize could in principle create one, but AZ-6 has core mint the key BEFORE authorizing, so by settlement time an absent row means the Authorize was never accepted — and a capture against nothing is the §11 page rather than a retry.
- outside_replay_horizon    AZ-18. The epoch is in the immutable envelope, so time only makes this worse.

FENCED_OUT IS NOT ON THE LIST, deliberately. AT-19a makes a fenced-out writer unable to produce an envelope at all, so a fenced_out answer means that guarantee was violated somewhere — it is a reconciliation alarm, and parking it in the DLQ (where a human looks) is what happens anyway once the retries run out. Treating it as permanent immediately would lose the retries that would prove it is not transient.

### `AuthorizationClient.DeliveryEnabled`

DeliveryEnabled reports whether a billing peer is configured, which is the charge dispatcher's gate (billingcharge.DeliveryGate).

It is deliberately NOT the activation ceiling. A resolution releases or captures a hold billing is ALREADY holding, so gating it on the current mode would let an operator rolling back to DISABLED during an incident strand every outstanding authorization for the duration of the rollback. What makes delivery genuinely impossible is having nowhere to send it.

### `AuthorizationClient.Resolve`

Resolve delivers one stored envelope (ADR-0001 Capture/Release, AT-19b).

IT DERIVES NOTHING. Every field on the wire comes from the envelope the settle transaction committed, including the op id and both timestamps — AT-19b makes every delivery byte-identical, and a value minted here would break that for no protocol gain. The only thing this method chooses is the URL.

- `return &ResolutionRefusal{`: A stored envelope from a version this build does not speak. Sending it would put a payload on the wire whose field set this code does not know, and the peer's answer would name the wrong fault. The dispatcher already refuses such a row before it gets here (Row.Validate); this is the same check at the transport, because the transport is the last thing that could send it.
- `OperationEpoch: e.OperationEpoch.UTC().Format(rfc3339Nano),`: RFC3339Nano, matching every other operation this client sends. The instants come from the stored envelope, so a redelivery renders the same bytes.
- `return err`: A transport failure. Unknown whether anything landed, which is exactly why the dispatcher retries the same bytes: billing answers a redelivery with the stored result (AZ-12), so a duplicate is a no-op and a lost one is a hold that never resolves.
- `return nil`: DELIVERED. Only the protocol's own (status, code) pairs count — a 2xx carrying some other code is not an acknowledgement, and treating it as one would mark a resolution delivered that billing did not apply.
- `c.alertProtocolMismatch(op, status, resp.Code,`: A 2xx whose code the protocol does not pair with this operation. It means the peer is not speaking the protocol, and the 503-equivalent alone would be indistinguishable from an outage — so it is alerted on as well as refused.

### `resolutionAcknowledged`

resolutionAcknowledged reports whether (status, code) means the resolution was APPLIED.

It is derived from the contract's own outcome table rather than listed here, for the reason the acknowledgement sets in authorization_client.go give: a second opinion about which answers mean "done" is a second opinion about which charges happened. The predicate is `HTTP < 400 AND the resulting state is the matching terminal` — matching, never crossing (AT-33a): a CAPTURE meets CAPTURED and a RELEASE meets RELEASED, and a capture answered with RELEASED is the §11 row-14 platform-loss page rather than a delivery.

### `rfc3339Nano`

rfc3339Nano is the timestamp format every operation on this client sends.

### `errBillingUnavailableForResolve`

errBillingUnavailableForResolve is the unconfigured-client answer.

It is a plain error rather than billingadmission.ErrBillingUnavailable because the DISPATCHER's response to it is different from the coordinator's: there is no customer waiting, no refusal to render and nothing to compensate. The row stays in the outbox and the backlog metric rises, which is the correct signal for "a deployment is holding settlements it cannot deliver".

## settlement_adapters.go

The settle transaction's seams onto the pre-existing machinery

AT-17 makes settlement one transaction over FOUR writers that already exist — the attempt row, the usage row, the usage-limit reservation and the outbox — and each of them is owned by a different package. These are the adapters, and every one of them exists to keep the settlement domain free of the analytics and limit layers' dependencies (R1) while joining the same transaction.

### `SettlementUsageWriter`

SettlementUsageWriter adapts the token-usage service to the settler's port.

It goes through tokenusage.Service rather than usagetracking.Service, and the choice is the difference between an atomic settlement and a nearly-atomic one. usagetracking.Record does three things the settle transaction must not do: it NORMALIZES the event, which recomputes the cost from an analytics estimate — and AT-30 makes `usage.cost` the customer charge and nothing else; it runs its own RETRY LOOP, which inside a transaction retries against a connection that may already be poisoned; and it FINALIZES the usage-limit reservation itself, as a second independent round trip, which the settler has to do in the same transaction as everything else.

So the settler drives the two halves separately and this adapter is the first of them: the insert, with the cost the settlement decided, and nothing else.

### `NewSettlementUsageWriter`

NewSettlementUsageWriter wraps the token-usage service.

### `SettlementUsageWriter.Record`

Record inserts the token_usage row in the caller's ambient transaction.

- `return fmt.Errorf(`: No usage service configured. It is NOT silently skipped: AT-17 makes the usage row part of the settlement, so a settlement that could not write one is a charge the customer cannot see, and committing the money half alone is exactly the partial settlement AT-17 forbids.
- `UserID:             strconv.FormatUint(uint64(u.UserID), 10),`: token_usage stores the user as a STRING and the org as \*int64, while the admission side carries both as uint. The conversion is here, at the boundary, rather than in the domain: the settlement has no opinion about how the analytics table spells an identity, and giving it one would put an analytics schema detail in a money type.
- `ProjectID: u.ProjectID,`: The analytics correlation columns the pre-billing recorder wrote. They are carried rather than dropped because AT-16 moving the write into the settlement must not also change what the row CONTAINS: a support query that looked a Responses generation up by its public id would stop finding it.
- `WorkloadClass: u.WorkloadClass,`: The caller-declared workload class, for the same reason.
- `LaunchID:          u.LaunchID,`: The Insights join labels, for the same reason: the bypassed writer has always set them, and Insights links telemetry to this row by them.
- `CredentialSource: u.CredentialSource,`: Which secret served the request (Claude Pool attribution), for the same reason: the row must not lose a column because the write moved.
- `ProviderCostUSD: u.ProviderCostUSD,`: The cost to serve, for the same reason.
- `EstimatedCostUSD: u.Cost,`: THE COST IS THE CUSTOMER CHARGE, ALREADY DECIDED (AT-30). It is assigned here rather than left for the service to compute, because tokenusage.Service.RecordUsage recalculates a zero cost from its own catalog — and a settlement's charge is the min(rated, ceiling) of AT-28d, not a per-token recomputation that knows nothing about the ceiling.

  A settlement whose charge is genuinely zero — a RELEASE — therefore has to avoid that recomputation, which is why the settler always passes a non-nil decimal and this adapter never leaves the field unset.

### `orgIDOf`

orgIDOf widens the admission side's \*uint to the analytics table's \*int64.

A nil stays nil: token_usage.organization_id is nullable, and an unattributed row is a real state (a personal-scope request) rather than a zero org.

### `LimitReserver.Finalize`

Finalize discharges the usage-limit reservation with the settled figures.

It is on LimitReserver rather than in a type of its own because it is the same service and the same transaction. It is not part of the admission port, whose only two outcomes are reserve and release: a finalize belongs to settlement, and AT-17 requires the finalize to happen inside the settle transaction.

### `SettlementBreakerTripper`

SettlementBreakerTripper adapts the AZ-29 breaker to the settler's port.

It is a thin adapter over billingbreaker.Breaker and exists for one reason: the settlement domain must not import the breaker's Key type, because the KEY is the thing the two layers have to agree about and a shared struct would let a caller build a partial one. The port takes the three parts separately, so "a key needs all three" is checked in one place.

### `NewSettlementBreakerTripper`

NewSettlementBreakerTripper wraps the breaker.

### `SettlementBreakerTripper.Trip`

Trip records a genuine ceiling overage against the triple.

- `return fmt.Errorf(`: Breaker.Trip already refuses when it has no store, with the reason — a mispriced route would keep serving — so mirroring that here would duplicate the message. Returning an error rather than nil is the point: AZ-29a makes the trip an obligation, and a nil here would let the settle transaction commit a capped capture with nothing tripped.

### `NoProviderEvidence`

NoProviderEvidence is the AT-26 authoritative-evidence seam, unimplemented and SAYING SO.

AT-26 requires a finalizer to "query or cancel the provider BEFORE resolving, and prefer authoritative provider evidence over local inference. Local inference is a fallback, and its use MUST be recorded in `evidence_kind`."

NO PROVIDER IN THIS BUILD CAN BE QUERIED. ChatCompletionClient, AnthropicMessagesClient and the image service all take a request and return a response; none exposes a "what did interaction X cost" surface, and core does not even receive a provider request id from most of them (see the note on creditgate.ProviderCall). So the honest implementation answers `queryable: false` for everything, and the finalizer falls back to the child record committed before the outbound call and then to AT-36's audited release.

It exists as a TYPE rather than as a nil port for two reasons. A nil port is a nil check at the call site, and a nil check is where somebody later writes "if the port is nil, assume the cost was zero" — which is a charge of zero for a generation nobody evidenced. And this is the seam a queryable provider gets wired into, so the ordering AT-26 mandates is already written down and reviewed rather than being invented alongside the first provider that needs it.

### `NoProviderEvidence.Lookup`

Lookup reports that no provider is queryable.

It returns no error, because not-queryable is not a failure: it is the common case, and reporting it as an error would make every finalizer pass log a failure for behaving correctly and bury the passes that failed for a real reason.

### `tagsColumn`

tagsColumn keeps an untagged row's tags NULL, as the bypassed writer does.

## status_client.go

The internal subject-status contract

Core needs three facts before it may admit, and it needs them in ONE round trip because the pre-flight is allowed exactly one call to billing:

1. the subject's ACTIVATION state, with the authority-issued `valid_until` and its epoch — without which a partitioned replica keeps treating stale SHADOW as authoritative after a cutover;
2. an ADR-0001 §10 STATUS LEASE, so a free model can be admitted as FREE_STATUS_APPROVED rather than refused 503;
3. the balance projection, so the refusal for a free model under debt can be a 402 rather than an opaque 503.

Billing answers them on one service-token route:

```text
GET /internal/v1/subjects/{billing_subject_id}/status
Authorization: Bearer <core service token>
```

```text
200 {
  "billing_subject_id": "org_0123456789abcdef",
  "activation": { "mode": "ENFORCED", "epoch": 12,
                  "valid_until": "2026-08-28T12:00:30Z" },
  "status":     { "lease_id": "lease_…", "status": "OK", "freeze_epoch": 4,
                  "issued_at": "2026-08-28T12:00:00Z",
                  "not_after": "2026-08-28T12:00:30Z" },
  "credits":    { "ledger_balance": "12.500000000000",
                  "available": "10.000000000000",
                  "reserved": "2.500000000000",
                  "outstanding_debt": "0.000000000000" }
}
```

```text
503 {"error":{"code":"billing_unavailable","message":"…",
              "retry_after_seconds":5}}   unprovisioned subject, or no
                                         lifecycle projection — mirrors what
                                         Authorize answers
503 {"error":{"code":"principal_provisioning", …}}   org not provisioned
401 {"error":{"code":"unauthorized", …}}
```

Two properties the billing side MUST honour, both of which are the reason the fields exist rather than decoration:

- `activation.valid_until` is issued by the AUTHORITY, not computed by core. A cutover's `effective_at` has to be set beyond the maximum cache lifetime plus clock skew, and core cannot know that bound. A response with no valid_until is refused here (see decodeStatus) rather than defaulted, because a default would be core inventing the very bound it is supposed to be told.
- `status.not_after - status.issued_at` MUST NOT exceed the activation entry's own remaining lifetime (AZ-35). Core checks it (Coordinator's StatusLeaseMaxLifetime) and refuses a longer lease, so an over-long lease is a visible refusal rather than a silent stale-SHADOW window.

When billing cannot answer, every call returns ErrBillingUnavailable: enforcing modes cannot be entered, and free models are refused 503 rather than optimistically admitted.

### `StatusRefusalError`

StatusRefusalError carries a status-read refusal whose code the ADR-0001 §9 table defines, so the differentiated code survives to the client.

It wraps ErrBillingUnavailable so every existing fail-closed check still matches — the point is not to change WHETHER the admission is refused, only to keep WHICH refusal it is. `principal_provisioning` and `billing_unavailable` are both 503 and both retryable, and AZ-30 lists them separately because they say different things about whose problem it is.

### `StatusRefusalError.Unwrap`

Unwrap makes errors.Is(err, ErrBillingUnavailable) true, which is what every fail-closed branch in the coordinator keys on.

### `StatusRefusalError.RefusalCode`

RefusalCode implements billingadmission.CodedRefusal, so the code the peer sent survives into the client's response instead of being flattened to billing_unavailable.

### `statusRefusalCodes`

statusRefusalCodes is the closed set of §9 codes a STATUS READ may legitimately answer with.

IT IS A WHITELIST, NOT "ANY CODE IN THE TABLE", and the difference is a false

402. An earlier version accepted every admission code, so a status endpoint that

answered `insufficient_credit` — through a bug, a misrouted response, or a misconfigured proxy — would have been rendered to the customer as a confirmed 402 telling them to buy credits. A status READ is not a balance decision: the only authority on whether credit suffices is the Authorize call, and AZ-30 gives `insufficient_credit` to "CONFIRMED insufficient available credit" precisely so that an unconfirmed one cannot borrow it.

The two codes here are the two a status read can honestly report: the credential's provisioning is incomplete, or the peer cannot answer.

### `recognisedRefusalCode`

recognisedRefusalCode reports whether the code is one a status read may report.

It is cross-checked against the §9 table so a code that is whitelisted here but absent from the ADR is not silently honoured: the table remains the contract.

### `subjectStatusPathFor`

subjectStatusPathFor renders the status path for a subject.

The subject is path-escaped even though its format is constrained to `^org_[0-9a-f]{16}$`: the value arrives from a database column, and a client that trusts a format it does not enforce is one schema change away from building a request URL out of arbitrary bytes.

### `SubjectSnapshot`

SubjectSnapshot is one answer: activation, status lease and balances together.

### `SubjectSnapshot.LedgerBalance`

Credits is the balance projection. It is carried so a refusal can be specific; no admission decision is taken from it, because the authoritative answer to "can this be afforded" is the Authorize call itself.

### `StatusClient`

StatusClient reads the internal subject-status surface.

### `NewStatusClient`

NewStatusClient builds the client. As with the authorization client, an empty BaseURL or ServiceToken does NOT disable it — every call answers ErrBillingUnavailable, so a missing environment variable is an outage rather than free inference.

### `StatusClient.Configured`

Configured reports whether the client has somewhere to call.

### `statusEnvelope`

statusEnvelope is the wire shape.

It reads `code` BOTH at the top level and nested under `error`, and the reason is the billing service: every refusal it produces nests the code, message and retry_after under `"error"`, while ADR-0001's own examples show them at the top level. Accepting one shape only would turn every differentiated refusal into an opaque one, which is the AZ-31 accuracy failure in a different costume.

### `statusEnvelope.code`

code returns the protocol code from wherever the peer put it.

### `StatusClient.Snapshot`

Snapshot reads one subject's activation, status lease and balances.

- `if code := env.code(); code != "" && recognisedRefusalCode(code) {`: Every non-2xx FAILS CLOSED, including a 404.

  A 404 is the tempting exception — "the subject has no wallet, so it is not enrolled, so proceed unbilled" — and it is exactly the reasoning that un-bills an enforced org during a routing mistake. Enrolment is the ACTIVATION state, and a response core could not read tells it nothing about that state. Billing's Authorize answers 503 for an unprovisioned subject for the same reason.

  But the CODE is preserved when the peer sent one the §9 table defines. An earlier version collapsed everything into ErrBillingUnavailable, so a `principal_provisioning` answer reached the client as `billing_unavailable`: both are 503 and both retryable, but they say different things about whose problem it is, and AZ-30 lists them as separate rows precisely so a client and a support engineer can tell "your credential is still being set up" from "our billing service is down".

### `StatusClient.decodeStatus`

decodeStatus validates the answer before believing it.

Every check below is one where accepting the peer's silence would make core invent a fact it was supposed to be told:

- An UNKNOWN mode is fail-closed rather than DISABLED. Defaulting to DISABLED on an unrecognised string would silently un-bill an org whose mode this build has not learned yet.
- A MISSING valid_until is refused rather than defaulted. The expiry is authority-issued because the authority is the only party that knows the cutover's effective_at; a core-invented expiry is the stale-SHADOW hazard with a timestamp on it.
- A valid_until ALREADY IN THE PAST is refused. An entry that arrives expired is not a cache entry, and treating it as one would have the coordinator's Expired() check refuse the request one line later with a less specific reason.

- `if got := strings.TrimSpace(env.BillingSubjectID); got != subject {`: THE ANSWER MUST BE ABOUT THE SUBJECT THAT WAS ASKED ABOUT.

  The response carries billing_subject_id and an earlier version ignored it, overwriting the lease's subject with the requested one. That turns any misrouting — a proxy cache, a load balancer replaying a body, a bug in the peer's path parsing — into an authorization: org A's request is answered with org B's OK status and epoch, and A's free traffic is served while A is frozen or in debt. The check is one comparison and it closes the whole class.

  An ABSENT subject is refused too, for the same reason an absent currency is on a grant: a field that cannot be checked cannot be relied on.
- `if env.Status.LeaseID != "" {`: The lease is OPTIONAL: a peer that publishes activation but not leases is a legitimate intermediate state, and it degrades to "free models are refused 503" rather than to a failed status read.

### `normalizeSubjectStatus`

normalizeSubjectStatus maps the wire string onto the closed projection.

Anything unrecognised becomes UNKNOWN rather than OK, which is the only safe direction: LeaseAdmits refuses everything but OK, so an unknown string refuses the free admission instead of granting one on a value nobody agreed on.

### `parseWireAmount`

parseWireAmount decodes a decimal string, answering zero for an absent or malformed one.

Zero is safe HERE and nowhere else in this package: these figures are carried for the refusal DETAIL and for operator dashboards, never for an admission decision — the authoritative answer to "can this be afforded" is the Authorize call. A balance that failed to parse must not fail the status read, or a cosmetic field would take a subject offline.

## subject_resolver.go

### `OrgReader`

OrgReader is the narrow read the subject resolver needs. Declared here rather than taking organization.Store whole so the resolver's dependency is one method wide and a test can satisfy it in three lines.

### `SubjectResolver`

SubjectResolver translates the verified numeric organization id into the A0 BS-1 billing subject id, once, at the admission boundary (BS-3).

IT CACHES FOREVER, and that is exact rather than eventual. BS-1 makes the subject id immutable and BS-13 forbids a rename from touching it, so the mapping (numeric id -> public id) cannot change for the life of the row. The usual cache hazard — serving a value that has since changed — is not reachable here, which is why there is no TTL to tune and no staleness window to reason about.

What it deliberately does NOT cache is a miss. An organization that does not exist yet is the A0 provisioning state (PP-2): the row may appear a moment later, and caching its absence would keep answering "not provisioned" after it arrived.

### `NewSubjectResolver`

NewSubjectResolver builds the resolver.

### `ErrSubjectUnresolvable`

ErrSubjectUnresolvable means the principal's organization does not resolve to a billing subject.

It is a sentinel because the gate answers it with the refusal (503 principal_provisioning) rather than a generic failure, and because the two readings of a missing org are opposite: "this deployment has no orgs" (proceed unbilled) and "this principal is mid-provisioning" (fail closed and retry). Only the caller knows which, from the activation ceiling.

### `SubjectResolver.BillingSubject`

BillingSubject returns the immutable subject id for an organization.

- `return "", fmt.Errorf("billing: no organization reader is configured, so no billing " +`: NOT ErrSubjectUnresolvable. That sentinel means "this credential carries no organization", which is the unbound-principal case and earns an exemption from billing. A missing reader is a WIRING failure, and letting it borrow the exemption would serve every request unbilled the moment the dependency went missing.
- `return "", fmt.Errorf("%w: the principal carries no organization id", ErrSubjectUnresolvable)`: A zero org id is an UNBOUND principal (a legacy unbound key), not an error in the resolver. The sentinel lets the gate apply that case's rule — free only, excluded from enrolment — rather than reporting an internal failure for a request the pre-billing system served.
- `return "", fmt.Errorf("billing: organization %d does not resolve to a billing subject",`: Also NOT the unbound-principal sentinel: the credential DOES name an organization, and that organization either does not exist or has no public id. Both are provisioning states, not "this key predates org binding", so they must fail closed rather than take the exemption.

### `BreakerGate`

BreakerGate adapts the overage breaker to the coordinator's one-question port.

The adapter exists so the DOMAIN packages stay independent of each other: billingadmission asks a three-string question and billingbreaker owns a durable store, a read cache and an ops surface, and wiring one to the other directly would put all of that on the admission path's dependency graph for the sake of a boolean.

### `BreakerGate.Tripped`

Tripped implements billingadmission.BreakerGate.

- `return false, nil`: No breaker wired: nothing has ever been tripped, so there is nothing to fail closed about. The error return exists for UNKNOWN state, not for absence.

## unit_of_work.go

### `UnitOfWork`

UnitOfWork adapts transaction.Database to the domain's transaction port.

It exists so the admission coordinator can require atomicity — AT-6's "one core tx: attempt CREATED + limit reservation" — without importing a database package, which depguard's domain-purity fence forbids and R1 forbids for better reasons than the lint.

### `NewUnitOfWork`

NewUnitOfWork wraps the transaction-aware database handle.

### `UnitOfWork.Within`

Within runs fn in one transaction, reusing an outer one when present.

AT-31 is the caller's obligation, not this adapter's: no unit of work may be held open across the HTTP call to billing, because a transaction whose commit depends on a peer's latency turns a billing slowdown into core connection-pool exhaustion. The coordinator is structured so the Authorize happens strictly between two units of work, and the coordinator's tests assert the resulting commit ordering.

### `UnitOfWork.InTransaction`

InTransaction reports whether ctx already carries an open transaction.

GetTx returns the ambient handle when the context has one and the BASE handle otherwise, so comparing the two is what distinguishes them. There is no public predicate on transaction.Database, and adding one there would widen a shared type for one caller; this comparison is exact and local.

### `SystemClock`

SystemClock is the production Clock.

### `SystemClock.Now`

Now returns the current time.

### `UUIDSource`

UUIDSource is the production IDSource.

It uses uuid.New, which panics on a read failure from crypto/rand rather than returning a zero value. That is the behaviour wanted here: a zero execution_id would collide with every other zero one on the unique index, and a zero charge_event_id would make two unrelated requests share a money key.
