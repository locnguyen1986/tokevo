# tokevo-services/services/core/internal/handlers/inference/creditgate

## gate.go

### `Deps`

Deps is the gate's dependency set. Every member is a domain interface or a plain function, so the gate stays on the handlers side of the depguard fence.

### `Deps.Coordinator`

Coordinator is the ADR-0002 §7 saga. It is a concrete domain type rather than an interface because it IS the domain service; handlers calling domain services directly is R1's shape.

### `Deps.Subjects`

Subjects translates a verified numeric org id into the A0 BS-1 subject.

IT IS NOT THE PAYER RESOLVER ANY MORE. The payer is the signed `tokevo.billing.subject_id` claim (BS-3/PB-8/PB-9) — see principal(). This port survives for the transition warning in unboundPayer, which names the wallet the deleted org-id fallback would have debited so an operator can size the affected population before raising the activation ceiling. It is safe for it to be nil, and safe for it to fail: nothing it answers reaches a money decision.

### `Deps.Catalog`

Catalog resolves a model's full priced shape (lines plus token limits).

### `Deps.Enabled`

Enabled reports whether billing is switched on for this deployment at all.

It is a FUNCTION rather than a bool because it is read per request and the activation ceiling is a property of the live source, not a value copied at wire time — and because the whole p99 story of this gate is that a DISABLED deployment answers it without touching anything else.

### `Deps.Authority`

Authority reports whether billing's per-org answer is acted on verbatim. It is what distinguishes "fail closed on an unattributable request" from "serve it exactly as the pre-billing system did".

### `Deps.Reserver`

Reserver takes the usage-limit reservation on the paths the coordinator does not: billing off process-wide, and billing on but this org not enrolled.

The gate holds it so the RESERVATION happens in exactly one place regardless of whether billing is on. When the coordinator admits, it reserves inside the same transaction as the attempt row (AT-6); when it bypasses, there is no transaction to join and the gate reserves directly. The alternative — each producer branching on whether billing is enabled and calling a different pair of functions in each arm — is the shape that leaves one arm untested, and the untested arm leaks a reservation for the whole limit window.

It is the SAME port the coordinator uses, deliberately: two reservation paths through one port cannot disagree about what a reservation is, and the port is substitutable, so a test can assert that a bypassed request still takes one.

### `Deps.MaxImages`

MaxImages clamps an image request's `n`. MaxWebSearches bounds the per_web_search unit when a request enables search without declaring its own limit.

### `Deps.MaxChoices`

MaxChoices caps the OpenAI `n`. Zero disables the cap, which is safe only because Compute prices whatever count it is given: the bound is still a bound, it is just a larger one.

### `Deps.Settler`

Settler is the AT-17 transaction. Like the coordinator it is the concrete domain service rather than an interface, for the same reason: it IS the domain, and a handler calling it directly is R1's shape.

### `Deps.Usage`

Usage is the pre-billing analytics recorder, and it is still here because the BYPASSED path still needs it. A deployment with billing DISABLED must behave exactly as it did before billing existed, which means the same estimated cost and the same usage-limit finalize — so the gate keeps both tails and chooses between them, rather than every producer branching on the mode.

### `Deps.PersistTimeout`

PersistTimeout bounds the settlement tail. Zero takes the Responses producer's own pre-existing bound, which is the value the default exists to preserve for the four producers that had none.

### `Deps.Now`

Now is the clock the settlement is stamped with. Nil is time.Now.

### `Gate`

Gate is the admission seam.

### `New`

New builds the gate.

- `deps.Enabled = func() bool { return false }`: A gate that could not tell whether billing was on would have to guess, and both guesses are wrong. Refusing to be optimistic: with no predicate the gate is off, which is the pre-billing behaviour.

### `Request`

Request is what a producer knows before it contacts a provider.

### `Request.Classification`

Classification is the CI-enforced route classification. It is passed in rather than looked up here so a producer cannot accidentally admit under another's identity.

### `Request.Dialect`

Dialect selects the injected output default and the price units the request can consume.

### `Request.ModelKey`

ModelKey is the PUBLIC model id, used for the catalog lookup. It must be the id the catalog is keyed on, not the provider's own model string.

### `Request.Catalog`

Catalog short-circuits the lookup when the producer has already resolved the provider-model row. Both paths exist because they are genuinely different situations: chat and messages hold the row by the time they gate, and the Responses streaming path gates BEFORE any provider is selected (it has to — that is the last point before the SSE stream opens).

### `Request.Prices`

Prices are the serving offering's prices from the offering versions (OfferingPricesOf), nil when PRICE_SOURCE is legacy. Authoritative (offerings) they replace Catalog and the lookup; otherwise (shadow) they are quoted beside them and only compared.

### `Request.ProviderKey`

ProviderKey names the provider the plan will contact first. Empty is permitted only where the producer genuinely does not know yet; the coordinator then refuses a credit-authorized admission, because the AZ-29 breaker cannot be evaluated without it.

### `Request.Units`

Units is the countable request shape.

### `Request.WebSearchEnabled`

WebSearchEnabled says the request may perform server-side web searches, so the per_web_search unit must be bounded even though the caller cannot say by how many.

It is a separate flag from Units.WebSearches because "the caller declared a count" and "the caller enabled the capability without a count" need different answers, and conflating them would apply the configured cap to EVERY request against a search-priced model — over-reserving on ordinary traffic.

### `Request.RefuseChoicesAboveCap`

RefuseChoicesAboveCap says the producer cannot reduce the outbound `n`, so a count over the configured cap makes the request UNBOUNDABLE instead of being clamped — which for a credit-authorized admission is a 422, and for an uncharged one is nothing at all.

Only passthrough sets it, and only because the bytes are the customer's: clamping the price there would authorize the cap for a request that returns the full count, and clamping the body would rewrite it, which is the one thing passthrough promises not to do.

### `Request.UnboundableReason`

UnboundableReason lets a producer report that IT could not establish a bound, naming why. Non-empty makes the quote unboundable, exactly as an over-cap choice count does — which for a credit-authorized admission is a 422 and for an uncharged one is nothing at all.

It exists because the producer sometimes knows something the ceiling cannot see: passthrough reads cost-bearing fields out of a body the gate never receives, and a field that is present but undecodable is positive evidence that the request declares a bound this layer cannot compute.

### `Request.Limit`

Limit carries through what the existing usage-limit reservation needs, so the reservation and the attempt commit in one transaction (AT-6).

### `Request.ClientRequestID`

ClientRequestID is the caller's optional, NON-unique correlation value (A0 EX-5). It must never be used for idempotency or any money decision.

### `Request.ChargeExempt`

ChargeExempt admits a request the platform will not charge for because the organization's OWN provider key serves it (bring your own key, domain/routing/orgcredential). It is the bypass path — no attempt row, no hold, no wallet — with one difference: the ceiling is still quoted, from Catalog (the org's internal price), so the usage-limit reservation is taken at that price and budgets keep working. A fallback to Tokevo capacity is a SEPARATE admission without this flag, charged at list price.

### `Ticket`

Ticket is what a producer carries from admission through the provider call.

### `Ticket.ExecutionID`

ExecutionID is the A0 EX-1 canonical generation id, populated on EVERY ticket — billed, shadowed and bypassed alike. It is the usage key (EX-3), and a producer writes it onto its token_usage row unconditionally.

### `Ticket.Decision`

Decision is the coordinator's answer. Bypassed means no attempt row exists and the producer behaves exactly as it did before billing existed.

### `Ticket.Quote`

Quote is the ceiling that was computed, or the zero value on a bypassed ticket. A producer that received a clamped output bound MUST apply it — see ClampMaxOutputTokens.

### `Ticket.dialect`

dialect and units are the inputs the ceiling was computed from, kept so a FALLBACK can be re-priced against its own catalog with the same request shape. Without them the fallback would have to be dispatched on the primary's price, which AT-13 forbids and which leaves the hold bounding the wrong provider.

### `Ticket.servedSnapshot`

servedSnapshot and servedPricingVersion are the price lines the interaction that actually ran was dispatched on. They are EMPTY until a fallback runs, because until then the primary's quote is that interaction.

They exist because settlement rates what happened, and after a fallback the primary's snapshot is not the prices anything was served at. Rating a fallback's usage at the primary's lines is a wrong charge in whichever direction the two catalogs differ, and it also mis-keys the AZ-29 breaker: AT-13 gives the fallback child its own pricing version precisely so a mispriced fallback trips its own triple rather than a healthy route's.

### `Ticket.shadow`

shadow is set when PRICE_SOURCE=shadow quoted the request at the offering versions; shadowSnapshot is that quote's snapshot, empty when the offering has no sell price. Settlement re-rates the observed usage at it and counts the difference. Never used for money.

### `Ticket.shadowLegacySnapshot`

shadowLegacySnapshot is the legacy quote's snapshot the shadow compared at admission, empty when unpriced: a bypassed ticket (billing off, an exempt or unenrolled request) has no rating snapshot of its own, and its settlement compares at this one.

### `Ticket.shadowProducerChanged`

shadowProducerChanged: shadowSnapshot is not the versions of the upstream that served the request (OfferingPrices.ProducerChanged); the settlement comparison is unavailable.

### `shadowState`

shadowState is PRICE_SOURCE=shadow's admission evidence, carried on the ticket to settlement (observeShadowAdmission).

### `shadowState.carry`

carry puts s on t, a ticket admit returns, with the request's dialect the settlement rates the observed usage in. It changes nothing a ticket is charged, held or settled at.

### `Ticket.RatingSnapshot`

RatingSnapshot is the pricing snapshot a settlement must rate against, and the version that snapshot is.

It is the FALLBACK's when one ran and the primary's otherwise, which is the AT-40 reading applied to the interaction that actually happened: the frozen version is frozen per provider interaction, not per attempt.

### `Ticket.Bypassed`

Bypassed reports whether billing is inert for this request.

### `Ticket.ReservationSettledByBilling`

ReservationSettledByBilling reports whether the usage-limit reservation this request holds is finalized by a SETTLEMENT rather than by the producer.

On an admitted attempt, every settlement — the one at the stream tail, the one after a non-streaming response, and the fenced finalizer's for an attempt that was stranded UNCERTAIN — finalizes the reservation at the figures it settled (Settler.commit, step 3). The producer's deferred lattice used to finalize it at the ADMISSION ESTIMATE whenever the request reached the provider and no in-handler settlement recorded usage — which is exactly every dispatch error with the client still connected, the paths AT-8 leaves to the finalizer. And FinalizeReservationGroup touches only rows still `reserved`, so once the producer had written the estimate the finalizer's correct figure was ignored forever. The producer therefore leaves the reservation alone whenever this is true; only a BYPASSED ticket, which no settlement will ever visit, is finalized at the estimate.

The one lattice that applies it is passthrough.Forward's deferred exit (reservationExitFor): chat, messages, responses and the raw passthrough route all forward through it, so that defer is the producers' shared lattice rather than one of several. The image handler's own defer finalizes only when its record path did not, which is the same rule reached differently.

### `Ticket.ReservationGroupID`

ReservationGroupID is the usage-limit reservation this request holds, from whichever side took it.

One accessor AND one storage location, so a producer's compensating defer is identical in both modes: the coordinator and the gate both put their reservation on Decision.Limit. An earlier version had the gate keep its own field and the accessor choose between them, which is the shape where a later edit reads one and forgets the other — and the forgotten one leaks the reservation for the whole limit window.

### `Ticket.UsageExecutionID`

UsageExecutionID hands the execution id to a usage row. Typed \*uuid.UUID to match the column and UsageEvent; see Decision.UsageExecutionID.

### `ClientRequestIDHeader`

ClientRequestIDHeader is the request header a caller supplies its own correlation value on (A0 EX-5).

It is NOT `X-Request-Id`. That header is core's own server-side correlation id, synthesized by middleware when the caller does not send one, and conflating the two would make every request carry a "caller-supplied" value the caller never supplied — which is the shape of a value somebody eventually keys on.

### `maxClientRequestIDLen`

maxClientRequestIDLen is the storage width of billing_attempts.client_request_id.

### `clientRequestIDFrom`

clientRequestIDFrom reads the caller's correlation value, or nil.

AN OVERSIZED OR UNPRINTABLE VALUE IS IGNORED, not truncated and not refused. Truncating would store a value the caller can never search for, which is worse than storing nothing; refusing would fail an inference request over a field that is explicitly optional and explicitly never an input to a money decision (A0 EX-5). Ignoring is the only option that cannot surprise anybody.

- `if r < 0x20 || r == 0x7f {`: Control characters have no business in a correlation value and would reach a log line and an operator's terminal unescaped.

### `GenerationIDHeader`

GenerationIDHeader is the response header every producer publishes the canonical generation id on.

A HEADER IN ADDITION TO THE BODY FIELDS, because two producers have no body field to put it in and never will:

- PASSTHROUGH forwards the provider's bytes unaltered. That is the endpoint's entire contract; adding a member would make it a transforming endpoint with a misleading name.
- The DIRECT Anthropic stream forwards the provider's own SSE events, and its `message_start` is upstream's object rather than one this build composes.

A header is outside the body, so neither promise is broken, and it is set at ADMISSION — before any byte of any response has been written — so it is present on a stream from the first frame and on a passthrough forward before the upstream's own headers are copied over it (they are Added, not Set, so nothing collides).

### `publishGenerationID`

publishGenerationID puts the canonical generation id on the response.

It is deliberately silent when the response has already started: a header set after WriteHeader is a header nobody receives, and pretending otherwise would make a debugging aid into a lie. In practice admission always precedes the first write — that is the point of admission.

### `BudgetRemainingHeader`

Budget headroom headers. Set at admission, before the first byte, so a streamed response carries them too. They report the tightest blocking USD budget after this request's own reservation, so an agent can show what is left and slow down before the 429.

### `Ticket.GenerationID`

GenerationID renders the execution id for the CUSTOMER — the value returned in response metadata and `GET /v1/generation?id=` takes.

It answers "" rather than a zero uuid when there is none, and that is the whole reason it exists instead of a bare `.String()` at seven call sites: a rendered `00000000-0000-0000-0000-000000000000` looks exactly like an id, and a client that stored one would query a generation that can never exist. Empty is omitted by every dialect's `omitempty`, so the absent case simply says nothing.

A zero id means the gate never minted one — no producer path does that today, since the ticket carries an execution id on the bypassed path too, but a producer that constructs a zero Ticket in a test or a future degraded mode should publish silence rather than a lie.

### `Ticket.ClampMaxOutputTokens`

ClampMaxOutputTokens reports the output bound the producer MUST put on the outbound request, and whether it has to.

THE SECOND RETURN IS TRUE FOR AN INJECTED DEFAULT AS WELL AS FOR A CLAMP, and that distinction was a systematic money leak in the first version of this method. It returned Quote.ClampedMaxOutputTokens, which is true only when the caller asked for MORE than the model can produce — so a request that declared no output limit at all was priced at the injected 4096 default and then forwarded with no limit, leaving the provider bounded only by its own native maximum while the hold was bounded by 4096. rated_actual then exceeds authorized_amount on essentially every such request: AT-28d caps the customer debit, the platform eats the difference, and AZ-29 trips the breaker and takes the route offline.

A producer that ignores a true return has broken the ceiling.

It reports false for passthrough even when a bound exists, because nothing may be changed on a byte-for-byte forward — there the bound holds because it IS the provider's own declared maximum.

### `Ticket.ClampChoices`

ClampChoices reports the completion multiplicity the ceiling covers, and whether the producer must reduce the outbound `n` to it.

Same rule as the output bound and the same consequence: `n` multiplies the billable output, so sending a larger one than was priced exceeds the hold by that factor.

### `Gate.Admit`

Admit runs the admission truth table for one request.

THE ORDER OF THE STEPS IS THE DESIGN, and each step is placed where it is for a reason that costs something if moved:

1. IS BILLING ON AT ALL. Answered first, from a local predicate, with no lookup and no I/O. The default deployment therefore pays one function call and one UUID mint for the whole of this gate, which is what keeps the pre-flight latency low for everyone who has not enabled billing.
2. THE CEILING. Before the subject, because AZ-27's 422 is a statement about the REQUEST and does not depend on who is asking: refusing it after an org lookup would make an unpriceable request's answer depend on the caller's provisioning state.
3. THE SUBJECT. Only now, and its failure is interpreted against the ceiling's answer — which is what limits a key with no payer to free models.
4. THE COORDINATOR. Everything after this point is ADR-0002's, including the compensation lattice.

A nil error means proceed. A \*RefusalError is a differentiated refusal to render with WriteAdmissionRefusal; a \*usagelimits.LimitExceededError is the existing 429; anything else is an infrastructure failure for the producer's normal error path.

- `req.Limit.TeamID = nil`: Team attribution comes only from the signed credential, never a nominated team or current membership. This covers billing-enabled and bypass paths.
- `if _, isRefusal := Refused(err); isRefusal {`: EVERY ERROR LEAVING THIS METHOD IS EITHER A RENDERABLE REFUSAL OR THE TYPED USAGE-LIMIT BREACH. Nothing else escapes, and that is a money fix rather than tidiness.

  The producers' error ladders do not have a branch for "the gate failed", and what they do with an unrecognised error is worse than dropping it: the chat route falls through to BuildFallbackResponse and answers 200 with a synthetic assistant message, and the messages route treats a non-nil error as "the handler already wrote the response" and returns having written nothing at all. So a database failure while inserting the attempt row would have been delivered to the customer as model output, or as an empty 200 — failure reported as success, which is exactly what this codebase guards against everywhere else.

  Wrapping here rather than adding a branch to five ladders is deliberate: the gate knows which of its failures are refusals, and a producer that forgot the branch would reintroduce the hole silently.

### `Gate.admit`

admit is Admit's body. See Admit for why its errors are wrapped on the way out.

- `return Ticket{`: NO GATE WIRED: behave exactly as before billing existed.

  This is the state the handler constructors document as supported, and it is reachable in tests that build a handler directly. An earlier version returned an error here, which contradicted that documentation and would have failed every request in such a build.

  The execution id is minted with uuid.New rather than through the coordinator, which is the SAME value MintExecutionID produces when its id source is absent — so this is not a second minter, it is the same fallback reached one level up. No attempt row exists to key anything on either way.
- `return Ticket{}, fmt.Errorf("creditgate: a gated request must carry its route " +`: AT-41: an attempt with no producer is unmetered spend. A gate that admitted without one would make the route-conformance registry advisory.
- `if req.ClientRequestID == nil {`: The caller's correlation value, read ONCE for all five producers.

  It is captured here rather than in each producer because it is a property of the REQUEST, not of a dialect, and five copies of a header read is five chances for one dialect to silently not support the search `GET /v1/generations?client_request_id=` promises.

  A producer that already set the field wins: the header is a default, not an override, so a future producer that learns the value from the request body keeps it.
- `shadow := g.observeShadowAdmission(req)`: PRICE_SOURCE=shadow: the offering quote beside the legacy one, counted and kept for the settlement's comparison, never admitted at. Observed BEFORE the request's charge eligibility is decided, so an organization's own key, billing off and an exempt request are compared too: the soak measures the traffic, not only its charged share. EVERY ticket admission returns carries it, through this one step, whichever branch below produced it.

### `Gate.admitPriced`

admitPriced is admit after the shadow observation: the charge eligibility, the ceiling, the subject and the coordinator. It never touches the shadow state; admit carries it on whatever ticket this returns.

- `if req.ChargeExempt {`: 0. The org's own key serves it: meter, reserve, charge nothing.
- `if !g.deps.Enabled() {`: 1. Billing off: mint the id, reserve the limit, do nothing else.
- `quote, err := g.quote(req)`: 2. The ceiling.

  An UNAVAILABLE catalog is not an error here: it produces an unboundable quote and the coordinator refuses only if the admission kind needs a bound. What it changes is the CODE — an unreadable catalog is a retryable 503 rather than the non-retryable 422 an unpriced model gets — so the distinction is carried rather than collapsed.
- `if quote.Boundable() {`: Reserve the priced ceiling against monetary budgets as well as the wallet. These remain separate reservations and refusal types.
- `UnboundableIsTransient: catalogUnavailable,`: An unreadable catalog is RETRYABLE; an unpriced model is not. Both are unboundable, and only the coordinator knows whether being unboundable matters for this org's mode — so the distinction travels with the flag rather than being decided before the mode is known.
- `return Ticket{}, dec.Limit.Err`: The existing typed error, rendered by the existing 429 writer with its existing rate-limit headers. A usage limit and a credit limit are different facts with different remedies.
- `reserveStart := time.Now()`: THE PER-ORG DISABLED CASE, and it needs the reservation taken here.

  The coordinator's DISABLED branch returns before it opens its transaction — correctly, because there is nothing to write — which means it also reserves nothing. The gate's own bypass() only runs when billing is off PROCESS-wide, so an enabled deployment serving an org billing reports as DISABLED fell between the two and reserved nothing at all: usage limits silently switched off for every unenrolled org, which in a staged rollout is most of them.

  The execution id from the coordinator is carried through rather than re-minted, so there is still exactly one minter.

### `Gate.bypass`

bypass is the pre-billing path: mint the execution id, take the usage-limit reservation, contact nothing.

The RESERVATION IS TAKEN HERE, not skipped, and that is the whole reason this helper exists rather than a one-line return. The coordinator's DISABLED branch returns before it opens its transaction, so nothing in the billing stack reserves — and a gate that simply returned "proceed" would have silently turned usage limits off for every deployment that has not enabled billing, which is all of them.

### `Gate.reserveForBypass`

reserveForBypass takes the usage-limit reservation for a request that will not be billed, under an execution id that has already been minted.

It serves BOTH bypass routes — billing off process-wide, and billing on but this org not enrolled — because they need identical behaviour and having two copies is how one of them ended up reserving nothing.

- `if res.Err != nil {`: A breach comes back as the typed \*usagelimits.LimitExceededError on LimitReservation.Err, and is returned unchanged so the existing 429 writer renders it with its existing rate-limit headers.
- `t.Decision.Limit = res`: The reservation travels on the Decision, exactly where the coordinator puts its own — so Ticket.ReservationGroupID has one place to look and a producer's compensating defer cannot read the wrong one.

### `Gate.quote`

quote computes the ceiling.

IT NO LONGER REFUSES. An unboundable request comes back as a Quote whose Outcome is OutcomeUnboundable, and the COORDINATOR decides what that means — because whether it means anything depends on the admission kind, which only the coordinator knows.

The previous version returned the 422 straight from here, which put it ahead of the per-org activation lookup and so applied it to orgs the truth table says to serve: an unenrolled (DISABLED) or shadowed org whose model happened to be unpriced was refused 422, although its request is allowed and not charged. AZ-27's refusal exists to stop an unbounded HOLD being taken, so it belongs where the decision to take a hold is made.

- `floor = g.holdFloor(req, p.Holds)`: PRICE_SOURCE=offerings: the serving offering's sell price, the hold raised to the dearest offering the router may pick, and the versions recorded on the snapshot.

### `Gate.holdFloor`

holdFloor is the highest priced ceiling of the request over holds, the sell prices of the offerings the router may pick. An unboundable or free one raises nothing: it is a candidate admission could not price either, and routing never falls back to it under this hold.

### `Gate.shadowQuote`

shadowQuote is what the request would be admitted at from the offering versions (PRICE_SOURCE=shadow), computed beside the legacy quote and never used for money: hold is quoted at the offering offerings would serve (Prospective) raised to the dearest prospective candidate, as offerings admits it; served is the served offering's own sell price and versions, whose snapshot the settlement comparison rates the usage that offering produced at, never a replacement's.

### `Gate.observeShadowAdmission`

observeShadowAdmission is PRICE_SOURCE=shadow's comparison of the admission ceiling: the legacy quote (what admission uses) against the offering one (compared only), counted for every request that carries shadow prices. It returns the evidence settlement compares with: both snapshots, each empty when its side is unpriced. Nothing it computes reaches money.

### `observeShadowHold`

observeShadowHold counts the shadow comparison of the admission ceiling: the legacy quote (used) against the offering one (compared only). Two sides with no ceiling are no comparison at all: unavailable, never a match.

### `Gate.quoteCatalog`

quoteCatalog computes the ceiling of req at cat (ok false: unpriced; err: the catalog could not be read), raised to floor and recording ref. logClamps is false for the extra quotes of the hold and the shadow, so a clamp is logged once per request.

- `return billingceiling.Quote{`: A catalog read failure DOES NOT REFUSE HERE, and the reason is the same one that moved the 422 to the coordinator: whether a price is needed at all depends on the admission kind, which only the coordinator knows.

  Refusing here 503'd every request for a per-org DISABLED or SHADOW subject during a pricing-database blip — neither of which needs a priced hold, and both of which the truth table says to serve. In a staged rollout that is most of the traffic, so a read blip on one table became a near-total outage.

  So it comes back as an unboundable quote that is RETRYABLE, and the coordinator refuses 503 only when the kind requires a bound.
- `PricingVersion: billingceiling.PricingVersionOf(nil),`: A pricing version is required even here: AdmitRequest.validate refuses an admission without one (a settlement rated at a different version is a different financial statement), and an unpriced model still has to reach the coordinator so the truth table can decide whether being unpriced matters for this org's mode. The version of an empty line set is a stable hash, which is the honest value — this model is priced by nothing.
- `if units.Choices <= 0 {`: CHOICE MULTIPLICITY, clamped rather than refused, for the same reason the image count is: `n` multiplies the billable output, so an unbounded one is an unbounded cost — but the fix is one integer, and serving the capped number is a result the caller can act on where a 422 would not be.
- `unboundable := req.UnboundableReason`: UNBOUNDABLE, not clamped, for the one producer that cannot rewrite its own outbound request. Passthrough forwards the customer's bytes unchanged, so clamping the PRICE while forwarding the original `n` would authorize the cap for a request that returns the full count — the exact under-bound AZ-27 exists to prevent — and clamping the BODY would break the byte-for-byte promise.
- `unboundable = fmt.Sprintf(`: Reported as an unboundable QUOTE rather than refused outright, for the same reason the catalog-read failure below is: whether a bound is needed at all depends on the admission kind, and only the coordinator knows it. Refusing here would 422 a SHADOW or unenrolled org's request, which the truth table says to serve — it is observed, never charged, so its `n` costs nothing to leave unbounded.
- `if logClamps {`: CLAMPED, not refused. /v1/images/\* validates nothing about `n` today, so an over-large count is a caller mistake rather than an attack, and serving the capped number is the behaviour a caller can act on — a 422 would tell them their request shape is unbillable when the fix is one integer.
- `units.WebSearches = g.deps.WebSearches`: Applied only when the request ENABLED the capability, and only bites when the catalog actually charges for the unit (Compute ignores a count for a unit with no price line). Both conditions matter: without the first, every ordinary request against a search-priced model would reserve five searches it cannot perform.
- `if unboundable != "" && quote.Outcome == billingceiling.OutcomePriced {`: ONLY A PRICED QUOTE IS OVERRIDDEN, and the two outcomes left alone are left alone for opposite reasons.

  UNBOUNDABLE is already the answer, so there is nothing to say. FREE is the important one: the catalog priced every unit this request consumes at zero, so there is no amount for a bound to bound. Overriding it would have turned a genuinely free row into a 422 — the request would go through FREE_STATUS_APPROVED and be charged nothing either way, so a cap on the billable count has nothing to protect. That is the three-way outcome earning its keep: "priced at zero" and "priced by nobody" produce the same number and must not produce the same decision.
- `quote = billingceiling.Quote{`: The pricing version is kept: AdmitRequest.validate requires one even for a refusal, and the honest value is the version this request WOULD have been rated at.

### `Gate.catalogFor`

- `return p.Catalog, p.Catalog.Priced(), nil`: THE SERVING OFFERING'S SELL PRICE, AND NOTHING ELSE. An offering with no sell price is not priced: it never borrows the key's other rows' rate as the legacy lookup below does, so a credit-authorized request on it is refused 422 rather than charged another offering's price.

### `Gate.principal`

principal resolves the billing subject and the credential identity.

THE PAYER IS THE SIGNED `tokevo.billing.subject_id` CLAIM AND NOTHING ELSE. It is NOT derived from `tokevo.principal.organization_id`, and the difference is a cost-shifting hole rather than a stylistic preference:

Auth resolves the subject through an ADMISSIBILITY subquery, not a join on `users.active_organization_id` (services/auth/.../postgres/store.go, `sessionIdentityColumns`). The subject is emitted only while an ACTIVE membership in a live, non-archived org still exists; when it does not, auth emits an EMPTY SUBJECT — and deliberately leaves the numeric organization_id alone, because that claim is the RBAC/analytics scope (PB-8) and narrowing it would change authorization rather than billing.

So `organization_id` present + subject absent is auth's FAIL-CLOSED ANSWER, and the shape it takes in practice is a user removed from the org they were last active in: `users.active_organization_id` survives the removal (membership_sync.go does not clear it), the `/v1/chat/` policy row declares no permission so nothing re-checks membership, and translating the numeric claim here converted that answer into a charge against a wallet the caller no longer belongs to — indefinitely, on the one path with no RBAC check to catch it. The same credential on `GET /v1/billing/credits` is refused 503 `principal_provisioning` by billing's own resolver: the money service refused to name the payer while core charged it.

An absent claim therefore returns billing.ErrSubjectUnresolvable — the UNBOUND-PRINCIPAL sentinel — so unattributable() applies the contract PB-3 row it already owns: free-models-only, and 503 `principal_provisioning` for a paid request under AUTHORITY. Nothing in either arm debits a wallet, which is the whole point.

`Deps.Subjects` survives for ONE job, and it is not deciding the payer: it names, in the transition warning below, the wallet the deleted fallback would have debited. See unboundPayer.

- `if subject = strings.TrimSpace(ar.Principal.BillingSubjectID); subject != "" {`: Read EXACTLY, with no normalisation beyond the trim the JWT reader already applied (accept_gateway_jwt.go). BS-2 makes the subject opaque and case-sensitive, so anything more would validate one string and bill another.

### `Gate.unboundPayer`

unboundPayer is the fail-closed answer for a principal whose signed payer claim is absent, plus the ONE-RELEASE TRANSITION WARNING for it.

\# Why a warning and not a feature flag

The staged-rollout switch for this behaviour ALREADY EXISTS and is the activation ceiling: unattributable() serves these requests exactly as the pre-billing system did (unbilled, with the usage-limit reservation still taken) until a deployment sets the ceiling to AUTHORITY. A second flag would mean two switches with "charge the wrong organization" as one of the states between them, and a flag whose off position re-enables a cost-shifting hole is a flag that never gets turned on.

What an operator actually needs before flipping the ceiling is the SIZE of the affected population and the identities in it, so that is what this logs — at WARN, with a stable event name, and only when `organization_id` is present. A principal with no organization at all reached the same sentinel before this change, so there is nothing new to warn about; a principal WITH one is exactly the case the old fallback silently charged.

NO I/O. The first cut also looked up the wallet the deleted fallback would have debited, to put it on the line — a synchronous, untimed store call on every request from this population, on the admission hot path, for a log field. The numeric organization id is on the line and is the same fact one join away; an operator sizing the population has it, and a degraded store no longer adds latency to exactly the requests that are already being refused.

### `credentialID`

credentialID is the A0 PB-7 inference-capable principal identity.

IT IS THE PRINCIPAL, NOT THE API KEY, AND THAT IS A KNOWN GAP RATHER THAN A CHOICE. The delegation JWT carries `tokevo.principal.type` and a numeric subject; it does NOT carry the canonical api-key id — that claim arrives with A2a, which adds the key class and the canonical key id to the token. Until then the best verified identity core holds for an api-key caller is the owning user, so the value is `<type>:<id>`.

It is safe to record what we have because nothing keys money on it: the money key is charge_event_id and the attribution key is billing_subject_id. This field is for attribution and support ("which credential made this call"), so an identity at user granularity is less useful than one at key granularity but is not wrong. What would be wrong is inventing a key id, or leaving the field empty — the coordinator requires it precisely so that an attempt always names some principal.

### `Gate.unattributable`

unattributable answers a request whose billing subject cannot be resolved.

The three answers are different and the difference matters:

- CEILING SHADOW (billing consulted, capped at SHADOW): proceed unbilled with a counter. An observation soak must not become an outage: 503-ing every request from a user with no organization would take the deployment down in order to collect data, and the data collected would be about the outage.
- AUTHORITY plus a FREE model: proceed unbilled. A key with no payer may use free models only. No attempt row is written because there is no subject to attribute one to, and Attempt.Validate would refuse one without it.
- AUTHORITY plus a PAID model: refuse 503 principal_provisioning (A0 PP-2). A paid request nobody can be billed for is not admissible, and the code says what is true — the credential's provisioning is incomplete, and it is worth retrying once it completes. It is deliberately not a 402: the customer has no balance problem.

- `if !errors.Is(cause, billing.ErrSubjectUnresolvable) {`: A MISSING VERIFIED PRINCIPAL IS NOT AN UNBOUND PRINCIPAL, and collapsing the two is a hole in both directions.

  The PB-3 row is about a credential that carries NO payer claim: a key that was never bound to a payer, or a caller auth has ruled out as an admissible payer for its active org. Both are structural facts about the credential, and both arrive as billing.ErrSubjectUnresolvable from principal(). A request with no gin context or no AuthorizedRequest at all is something else entirely: it is a wiring or middleware failure, the caller may be perfectly well bound to a frozen or indebted org, and treating it as "unbound" would serve its free traffic without ever consulting the status lease and (under the SHADOW ceiling) its PAID traffic with no subject, no attempt, no reservation and no clamp.

  So only the structural case takes the row's exemption. Everything else is an unknown, and every unknown here fails closed.

  (Before C1 this branch also caught a transient organization-store error from the org-id → subject translation. That translation is no longer on the payer path, so that failure class is gone by construction rather than by check.)
- `return g.reserveForBypass(ctx, req, g.deps.Coordinator.MintExecutionID())`: The usage-limit reservation is STILL taken. An unbound principal is exempt from billing, not from limits — and skipping it here would have made "no organization" a way to bypass every usage policy.

### `ProviderCall`

ProviderCall is the producer's outbound call.

THE KEY IS COMMITTED BEFORE THE CALL AND NO PRODUCER FORWARDS IT YET. That is a known, named gap rather than an oversight, and it is worth stating precisely because the parameter looks like it is being used and is not:

The coordinator mints the key and commits it with the provider child BEFORE the outbound call (AT-7/AT-13), so core can always ask again about the same interaction. What it does NOT yet do is present the key to the provider. None of core's provider clients has a way to send one — ChatCompletionClient, AnthropicMessagesClient and the image service all take no idempotency parameter — so there is nothing to thread it into without changing every client's signature and knowing, per provider, which header it honours (OpenAI documents `Idempotency-Key`; Anthropic's Messages API does not).

THE CONSEQUENCE, stated so it is not rediscovered: if a provider serves a request and the response is lost, a retry is a NEW billable generation at the provider while core records one interaction. Core's own accounting stays correct — one attempt, one child, one settlement — so the customer is charged once; the second generation is the PROVIDER's charge to the platform, i.e. platform loss. It is bounded by the retry count and it is not a double-charge to the customer, which is why it is tolerable for C1 and why it is not tolerable indefinitely.

The image path is the sharpest instance: callWithRetry retries up to three times inside ONE Dispatch, so all three present no key at all.

TODO(C2): add an idempotency parameter to the provider clients that honour one and pass this key through, keeping it stable across retries and taking the newly minted one for a fallback.

### `Gate.Dispatch`

Dispatch wraps the outbound provider call in saga steps S5 through S7.

IT IS NOT OPTIONAL FOR AN ADMITTED TICKET, and the reason is a money leak rather than tidiness. An attempt left at ADMITTED while its provider call goes out is indistinguishable, from the row, from one that was never dispatched — so the reaper is entitled to compensate it, which releases the customer's hold for a request the provider served. AT-7 costs a transaction to make that distinction durable, and skipping this call throws the transaction away.

On a bypassed ticket it simply runs the call, with a minted request key, so the producer's provider-idempotency plumbing is identical in both modes. A code path that only exists once billing is on is a code path nobody has run.

- `plan.ProviderKey = "unresolved"`: OpenProviderCall refuses a plan with no provider, because the child record could not say who was contacted. On a bypassed ticket there is no child, so a placeholder is harmless and keeps the two paths identical.
- `return billingadmission.ProviderContact{`: The provider's own request id is not surfaced by any of core's provider clients today, so the contact carries none and first-byte receipt is the evidence (AT-26 permits that, and the child was committed before the call either way). C2's finalizer is what needs the id; wiring it through every client belongs with the code that reads it.

### `ErrFallbackExceedsHold`

DispatchFallback is Dispatch for a SECOND provider interaction after the first has resolved (AT-13).

It is a separate method rather than a flag on Dispatch because the two must not be confusable at a call site. A retry has to present the COMMITTED request key, or a provider that honours request idempotency bills the generation twice; a fallback has to present a NEW one, because it is genuinely a second interaction and two children sharing a key would be one interaction recorded twice — which a settlement summing the children would double-count. Defaulting to "retry" is the safe half of that choice, so turning duplication ON is an explicit call. ErrFallbackExceedsHold means the fallback provider's own ceiling is larger than the hold the attempt froze, so dispatching to it would let the request cost more than was authorized.

The caller's correct response is to STOP falling back and surface the primary's error: the attempt keeps its hold and settles against the primary's failed child, which is what AT-14 already makes platform loss.

### `Gate.DispatchFallback`

THE TICKET IS TAKEN BY POINTER, and that is not a micro-optimisation. The fallback's own price lines are computed HERE, and settlement has to rate against them: a fallback rated at the primary's lines is a wrong charge and a misdirected breaker trip (see Ticket.RatingSnapshot). The producer holds the only ticket, so this is where the served interaction's identity has to be recorded — returning it instead would make remembering it the producer's job, and a producer that forgot would silently rate at the wrong prices.

- `plan := billingadmission.ProviderPlan{`: THE FALLBACK'S OWN PRICE, AND THE FALLBACK'S OWN BOUND.

  The previous version inherited the primary's pricing version and snapshot, which was wrong twice over. AT-13 gives each child its own pricing version precisely because a fallback priced at the parent's would be rated against a catalog that never applied to it — and the breaker key derived from it would name the wrong triple, so a mispriced fallback would trip the PRIMARY's pricing version and take a healthy route offline.

  Worse, the hold only ever bounded the PRIMARY. A dearer fallback exceeds it on every request, and the excess is platform loss (AT-28d) with no breaker trip that names the provider responsible. So the fallback's ceiling is recomputed here and CHECKED against the frozen authorization: over it, the fallback is refused rather than served on a hold that does not cover it.
- `if fallback.Catalog == nil || !fallback.Catalog.Priced() {`: A CATALOG IS MANDATORY for an admitted ticket's fallback.

  An earlier version made the re-price conditional on one being supplied, which meant a fallback with no catalog silently inherited the primary's pricing version and was dispatched with NO hold comparison at all — the exact defect the re-price exists to close, reachable by omitting a field. A fallback whose price cannot be established cannot be shown to fit the hold, and AZ-27's rule is that what cannot be bounded is refused.
- `Config: billingceiling.Config{`: The margin is DISABLED: t.units already carries the inflated prompt figure, so applying it again would compound it and refuse fallbacks that are in fact within the hold.
- `t.servedSnapshot = plan.PricingSnapshot`: THE SERVED INTERACTION IS RECORDED BEFORE THE CALL, not after it succeeds. A fallback that failed part-way still consumed the fallback's tokens at the fallback's prices, and AT-14 makes that cost platform loss — which has to be rated at the lines it was actually incurred on or the loss figure is wrong.

### `FallbackPlan`

FallbackPlan is what the producer knows about the provider it is falling back to.

Catalog is what makes the bound checkable. Without it the fallback is dispatched on the primary's pricing version and against a hold that was never computed for it — so it is optional only for the bypassed path, where there is no hold to exceed.

### `Gate.AbandonBeforeDispatch`

AbandonBeforeDispatch compensates a ticket the producer decided, after admission, not to dispatch — a late validation failure, a model deny-list, a local policy rejection.

It exists because the alternative is leaving the attempt for the reaper, and the reaper's compensation is correct but slow: the customer's hold stays reserved for the sweep interval on a request that was never going to run.

## refusals.go

The gate builds two refusals of its own — the ones it decides BEFORE the coordinator is reached — and both are looked up from the ADR-0001 §9 table rather than typed here.

Looking them up matters for the same reason it matters in the domain: the table is the contract, and a literal 422 or 503 written at a call site is a second opinion about it. The two would drift, and the drift would be about which customers are told to pay.

### `errCatalogUnavailable`

errCatalogUnavailable marks a quote whose cost could not be bounded because the price catalog was UNREADABLE, as opposed to unpriced.

It is a sentinel rather than a refusal because the quote still has to reach the coordinator: whether being unboundable matters at all depends on the admission kind, and a per-org DISABLED or SHADOW subject is served without a priced hold. Refusing at the gate 503'd all of that traffic during a pricing-database blip, which in a staged rollout is most of it.

### `principalProvisioning`

principalProvisioning is the A0 PP-2 row: the credential's organization does not resolve to a billing subject yet.

503 with Retry-After rather than 402 or 403, and the distinction is the whole point of the row: nothing is wrong with the customer's balance and nothing is wrong with their permissions — the provisioning of their principal is incomplete, which is a server-side condition that resolves by itself.

### `lookup`

lookup resolves a code to its status and retryability from the §9 table.

- `return &billingadmission.Refusal{`: An unknown code is a programming error, and the only safe answer is the fail-closed one: it must not become a 200, and it must not become a 402 either — it is not a statement about the customer's balance.

## settle.go

The settlement seam (ADR-0002 AT-16, AT-17, AT-21)

AT-16 removes the fire-and-forget usage write from the billable path in as many words: the recording "MUST become the synchronous tail of the request, bounded by the persist timeout" — because a dropped settlement is a dropped charge or an orphaned hold, and a goroutine nobody waits for drops one every time the process restarts mid-flight. What replaces it is this method, and it is ONE method for the reason Admit is one method: five producers each writing their own settlement tail is five places for the money truth table to drift.

FOUR THINGS IT DOES THAT A PRODUCER MUST NOT DO FOR ITSELF:

1. IT DETACHES FROM CLIENT DELIVERY (AT-21). The settle context is derived with context.WithoutCancel, so a client that disconnects mid-stream cancels the RESPONSE and not the SETTLEMENT. That is the whole of AT-21 — "streaming settles via the server-side path, independent of client delivery" — and it is the part a producer cannot be trusted to remember, because the omission is invisible until a customer disconnects and their generation goes unbilled.

```text
WithoutCancel rather than context.Background(): the trace span, the request
id and the logger stay attached, so a settlement that fails is findable from
the request that caused it. Background() loses all of that for no benefit —
cancellation was the only thing that needed dropping.
```

2. IT BOUNDS THE TAIL. The persist timeout is the same bound the Responses producer already applied to its own synchronous recording, so making the other four synchronous does not make any of them unbounded.
3. IT RATES AGAINST THE FROZEN PRICES (AT-40), from the snapshot the serving interaction was dispatched on — which after a fallback is not the primary's.
4. IT DECIDES WHICH TAIL APPLIES. A bypassed ticket goes through the pre-billing analytics recorder unchanged — a DISABLED deployment must behave exactly as it did before billing existed — and an admitted one goes through the AT-17 transaction, which writes the usage row itself. A producer branching on that would be a producer with two tails, and the untested one leaks.

### `SettleOutcome`

SettleOutcome is what a producer observed after its provider call.

### `SettleOutcome.Outcome`

Outcome is the AT-39 row. The producer decides it because only the producer watched the request happen: the attempt state says how far the machine got, not what the provider did.

### `SettleOutcome.ServingProvider`

ServingProvider is the provider whose evidence justifies the charge. It matters because the AZ-29 breaker is keyed on it, so a mispriced FALLBACK trips the fallback's triple rather than the primary's healthy one. Empty takes the provider the ticket was admitted against.

### `SettleOutcome.UsageKnown`

UsageKnown is AT-28l's presence flag as the producer sees it: did the provider report usage AT ALL.

It is separate from the token counts because zero tokens reported and no report are different facts with different settlements. Conflating them would let an absent report be captured as a charge of zero — which AT-39's default rule forbids, since a charge requires evidence — or let a genuine zero be dressed up as platform exposure.

### `SettleOutcome.CacheWrite1hTokens`

CacheWrite1hTokens is the part of CacheWriteTokens written with a one-hour TTL: a subset, rated at the 1h line or, without one, at the cache-write rate.

### `SettleOutcome.Images`

Images and WebSearches are the whole-unit counts that HAPPENED, for the catalogs that price them. They are what was produced rather than what was authorized: an image request admitted for ten and serving two is rated for two, because rating prices the request and the ceiling bounded it.

### `SettleOutcome.AudioInputTokens`

The voice classes (billingceiling.Observed): audio and image tokens DISJOINT from the text figures above, and a transcription's billed seconds. Zero for every non-voice producer.

### `SettleOutcome.Usage`

Usage is the analytics event the producer already builds. It is taken as-is EXCEPT for the execution id, the cost and the token counts, which the settlement owns: AT-30 makes `usage.cost` the customer charge and nothing else, and A0 EX-3 makes the execution id the join between the metering half and the money half.

### `SettleOutcome.ReleaseReasonHint`

ReleaseReasonHint names why a release happened when the outcome alone does not say — which moderation rule fired, which local policy refused.

### `SettleReport`

SettleReport is what the producer needs to know afterwards.

### `SettleReport.Settled`

Settled is true when a resolution now exists for this attempt, whether this call wrote it or found one already there (AT-38).

### `SettleReport.Resolution`

Resolution is what the settlement resolved to. Empty on the bypassed path, which resolves nothing because it authorized nothing.

### `SettleReport.LimitSettled`

LimitSettled reports that the usage-limit reservation is NOT the producer's to compensate — either because it has been discharged, or because something else owns discharging it.

THE SECOND HALF IS THE PART THAT MATTERS, and an earlier version got it wrong. It reported only "discharged", so a producer whose settlement FAILED fell back to finalizing the reservation itself with the figures it had — an estimate, or on the passthrough path a literal zero. That finalize is PERMANENT: FinalizeReservationGroup selects only rows still `reserved`, so when the finalizer later settles the attempt for a real amount the usage-limit record keeps the wrong one forever, and a customer walks past their cost limit.

So for an ADMITTED ticket this is ALWAYS true: the settle transaction discharges the reservation when it commits, and the fenced finalizer discharges it when it does not. Leaving it reserved in the meantime is the conservative direction — temporarily over-reserved beats permanently under-counted.

On the BYPASSED path there is no attempt and no finalizer, so it is true only when the analytics row was actually written; otherwise the producer's deferred lattice is the only thing that can release it.

### `SettleReport.Cost`

Cost is the AT-30 public view of what this settlement decided, ready for a dialect to merge into its `usage` object.

IT IS BUILT HERE, ONCE, FOR THE SAME REASON Settle IS ONE METHOD. Five producers deriving "what do I show the customer" from the four tagged money fields is five chances to publish `rated_actual` as `cost`, and the one that drifts shows a customer a figure larger than the one they were debited. The zero value renders nothing at all, so a producer that has not been taught about it emits exactly the bytes it emitted before this PR.

### `Gate.Settle`

Settle is the synchronous settlement tail.

A returned error means the settlement did not commit. Provider evidence may already be durable. The producer logs the error and serves the response anyway: the generation happened, and withholding it because the accounting failed would give the customer nothing AND charge them nothing. The attempt stays unsettled and RESOLVABLE, so the fenced finalizer picks it up.

- `sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), g.persistTimeout())`: AT-21. Cancellation is dropped and everything else is kept.
- `observeShadowBypass(t, obs)`: Mode DISABLED, or an org that is not enrolled. The pre-billing recorder, unchanged — and now awaited, which is the only behavioural difference: a failure is visible to the caller instead of being logged inside a goroutine nobody joins.

  PRICE_SOURCE=shadow compares it too, at the snapshots admission kept, and charges nothing either way.
- `return SettleReport{}, fmt.Errorf(`: Not bypassed and no attempt row: a gate bug rather than a request outcome. Settling nothing silently would lose the charge, so it is reported.
- `observed := g.rate(t, obs)`: The rated figure is derived ONCE, here, because it is needed twice: the settlement is validated against it, and an attempt that never resolves still owes the customer an honest answer about what the generation would have cost. Deriving it a second time later would re-read the pricing snapshot at a different moment and could disagree with the figure the settlement used.
- `return SettleReport{LimitSettled: true, Cost: unresolvedCost(a, observed)}, fmt.Errorf(`: Billing admitted the request and there is nothing to settle it with. That is a WIRING failure and it is reported rather than swallowed: the attempt holds the customer's credit at PROVIDER_ACCEPTED, and only the finalizer will release it.
- `deadline, _ := sctx.Deadline()`: Reserve half the remaining tail for accounting if evidence storage stalls. Both operations remain inside the original AT-16 deadline.
- `var res billingsettle.SettleResult`: The evidence has its own commit, so AT-17 rollback cannot erase it.
- `res, err = g.deps.Settler.Settle(sctx, req)`: Reuse the original deadline; invalid requests do not take this branch.
- `return g.fencedOut(sctx, t, a, observed)`: A finalizer took the fence while this request was still running. This handler must not retry under its old token (AT-24) — but it must NOT report the accounting complete either, and an earlier version did.

  A FENCE CLAIM IS OWNERSHIP, NOT A RESOLUTION. The finalizer may claim the fence and then DEFER (no evidence yet, window still open) or fail; the attempt is then unsettled with nobody's evidence recorded, and answering "settled" here told the producer to stop compensating a reservation that is still reserved. What this handler saw — the provider's own usage report — is also the best evidence anybody will ever have for this generation, and the finalizer will be working from the child record's partial figures or from nothing at all.

  So the stored resolution is READ. If it exists, the winner owns the settlement and there is nothing left to do; if it does not, this is reported as a settlement that did not happen, which is what it is.
- `return SettleReport{LimitSettled: true, Cost: unresolvedCost(a, observed)}, err`: THE RESERVATION IS STILL THE SETTLEMENT'S, not the producer's. The attempt is admitted and unsettled, so the finalizer will settle it and finalize the reservation with the committed charge; a compensating finalize here would put an estimate — or a zero — in a record the finalizer can no longer correct.
- `g.log.Info().`: Somebody settled it first — a finalizer that claimed the fence, or a retry of this same tail. AT-38 makes the stored resolution the answer, and it is a success rather than an error.
- `LimitSettled: true,`: The settle transaction finalized the reservation the attempt carries, in the same transaction as everything else (AT-17) — and that holds for the already-settled answer too, because the settlement that won did the same.

### `resolvedCost`

resolvedCost is AT-30 applied to a committed resolution.

The whole rule is the switch below, and the branch people get wrong is the middle one: a SHADOW_OBSERVATION also carries `customer_charge = 0` — the table CHECK guarantees it — so reading only the charge would render a shadow request as `"cost": 0, "billing_status": "final"`, telling an org that is not enrolled that it was billed and charged nothing. It was not billed at all, and AT-4 says it never will be, so it gets its own status and its rated counterfactual.

- `return usagecost.Final(res.Money.CustomerCharge, res.Currency)`: CAPTURE and RELEASE alike. A RELEASE's charge is exactly zero and that is a FINAL answer — the customer was billed for this generation and debited nothing, which is a different sentence from "this generation is not billable".

### `unresolvedCost`

unresolvedCost is what a billable attempt shows when no resolution exists yet.

The distinction it draws is the one AT-1 makes orthogonal to lifecycle: an attempt's ADMISSION KIND already decides whether it can ever be debited, and it decided that at admission. So a SHADOW or FREE_STATUS_APPROVED attempt answers `not_billed` even with its settlement unwritten — the answer cannot change, and making the customer poll `/v1/generation` for a zero we already know is a pointless round trip. A CREDIT_AUTHORIZED one answers `pending`, because its charge is genuinely undecided and rendering the rated figure as `cost` would publish a number the finalizer is about to cap.

### `Gate.fencedOut`

fencedOut answers the AT-24 case: another worker holds a higher token.

It is a READ rather than an assumption. The distinction it draws is between "the winner already recorded a resolution" (nothing left to do) and "the winner claimed the fence and has not settled" — which is a settlement that did not happen, and must be reported as one so the producer's compensation lattice still runs and the operator can see it.

- `Cost: resolvedCost(*stored),`: THE WINNER'S FIGURE, not this handler's evidence. The stored resolution is what the customer is debited (AT-38), and showing them what this request would have settled to instead would print a number nothing charges.
- `g.log.Error().Err(err).`: Either the read failed or there is no resolution. Both mean this generation is unsettled, and the evidence this handler holds is the best that will exist for it: the finalizer works from the child record (PARTIAL) or from nothing, and with nothing it releases the whole ceiling as platform exposure (AT-36).
- `LimitSettled: true,`: The attempt is admitted, so the reservation is the SETTLEMENT's to discharge either way — see SettleReport.LimitSettled.

### `Gate.rate`

rate prices the observed usage at the SERVING interaction's own pricing snapshot.

AT-40 freezes the pricing version at admission, and re-rating a settlement against today's catalog is exactly the retroactive re-rate it forbids: the ceiling the settlement is validated against (AT-20) was computed at the frozen version, so a charge computed at a newer one can exceed it for reasons that have nothing to do with the request — and AZ-29 would then trip the breaker on a route that is priced correctly.

AN UNRATABLE SNAPSHOT IS NOT A LICENCE TO CHARGE SOMETHING ELSE. The honest record is "we have no rated figure", which the settler turns into a conservative release rather than a guess (AT-39's default rule: a charge requires evidence).

- `Images:       obs.Images,`: The whole-unit counts reach the settler too, not only the rating call below: without them an image generation settles as a positive charge over four zero token figures, indistinguishable from a report that was lost.
- `rated, err := billingceiling.RateFromSnapshot(snapshot, t.dialect.RatedUsage(observed))`: THE IMAGES DIALECT IS RATED ON ITS WHOLE-UNIT LINES ONLY, as are a transcription and a web tool call (billingceiling Dialect.RatedUsage). The token figures stay on `out` and on the usage row: analytics keeps the provider's counts; money is the per-image line.
- `out.EvidenceKind = billingcontract.EvidenceAuthoritative`: AUTHORITATIVE: the provider reported the usage and the frozen catalog priced it. It is the one evidence kind that permits a capture.

### `Gate.RecordProgress`

RecordProgress keeps the usage the provider has reported for an answer that is still running, so a core that dies before Settle is called leaves something to charge from (Settler.RememberProgress).

It returns at once: the write happens beside the stream, and a failed one is only logged, because Settle does not depend on it. A request that is not charged from credit keeps nothing.

- `return`: Settle rates the same snapshot and reports the problem
- `attempt := *a`: the handler goes on changing its own copy

### `progressTimeout`

progressTimeout bounds one RecordProgress write.

### `observedOf`

observedOf is what the provider reported, as the ceiling rates it.

- `Requests:    1,`: One request happened. The per-request line is part of what the ceiling authorized, so omitting it here would under-rate every request against a catalog that charges one.

### `CostBasisBYOKInternal`

CostBasisBYOKInternal is the basis of a row an organization's own provider key served: estimated_cost_usd is the org's internal price, nothing was charged.

### `Gate.recordBypassed`

recordBypassed writes the pre-billing analytics row for a request billing never admitted.

Explicit request facts are retained even without measured usage. They are marked unknown and leave the reservation with the producer's deferred release. Known usage retains the analytics estimate; a bypass never creates a charge.

- `return SettleReport{Cost: usagecost.NotBilled(decimal.Zero, false, "")}, nil`: No recorder or explicit request evidence: there is nothing to persist.
- `if event.CostBasis != CostBasisBYOKInternal {`: A row an organization's own key served keeps its own basis: it is metered at the org's internal price, which is not an estimate of a charge.
- `estimate := usagetracking.EstimateCost(event)`: THE SAME FUNCTION THE PERSISTED ROW GETS, called with the same inputs, so the figure the customer is shown is the figure `token_usage.estimated_cost_usd` holds for this request. Re-deriving it from a different catalog — or, worse, publishing the ceiling — would make the response and the analytics row disagree about a request whose whole point is that neither is a charge.
- `return SettleReport{Cost: cost}, err`: Record finalizes the reservation only after the row is written, so a failure leaves it outstanding — and on this path there is no attempt and no finalizer, so the producer's lattice is the only thing that can release it.

  The COST still stands: this request is not billable whether or not its analytics row survived, and that is the only claim the field makes.

### `Gate.usageRowFrom`

usageRowFrom projects the producer's analytics event onto the settler's row.

The fields the SETTLEMENT owns — the execution id, the cost, the token counts and the reservation group — are deliberately not carried across: the settler sets them from the attempt and from the evidence, and passing the producer's values would invite a caller to believe they matter. Everything else is the producer's observation of the request, which the settlement has no opinion about.

- `PromptTokens:       e.InputTokens,`: THE PROVIDER'S OWN FIGURES, as the producer recorded them on the event — raw, consistent or not. The settler overwrites them with the RATED figures whenever it has a rated figure; when the report was refused or absent it keeps these, so the row still says what the provider said instead of landing as zeros (see Settler.commit). Before they were carried, every producer's "the analytics event records what the provider said" was true of the event and false of the row.
- `OrganizationID: g.organizationFor(ctx, e),`: THE ORG IS RESOLVED HERE, OUTSIDE THE TRANSACTION, and it has to be resolved at all: usagetracking.Record fills a missing organization id from the user's sole membership, and passthrough relies on it — so a settled row that skipped the step would silently lose org attribution for every passthrough forward.
- `LaunchID:          e.LaunchID,`: The Insights join labels, stamped by usagemeta.Collect and, for the upstream request id, by passthrough.RecordUsage. The bypassed row has always carried them; without them a settled row links by window at best.
- `AgentType:          e.AgentType,`: The agent classification admitted for the request. The settled row must carry every column the bypassed row does.
- `CredentialSource: credentialSourceOr(e.CredentialSource),`: Which secret served the request (Claude Pool attribution). Empty maps to NULL exactly as usagetracking.Record does, so a settled row and a bypassed one agree.
- `ProviderCostUSD: e.ProviderCostUSD,`: The cost to serve, as the producer priced it. The settled row must carry every column the bypassed row does.

### `Gate.organizationFor`

organizationFor mirrors usagetracking.Record's own attribution so a settled row and a bypassed one are attributed identically.

### `sourceOr`

sourceOr defaults the analytics source the way usagetracking's own normalize does, so a settled row and a bypassed one are labelled identically.

### `Gate.persistTimeout`

persistTimeout bounds the settlement tail.

- `return 30 * time.Second`: The Responses producer's own pre-existing bound, which is the value this default exists to preserve for the four producers that had none.

### `Gate.now`

now samples the clock the settlement is stamped with.

## stage_metrics.go

### `observeLimitReserve`

observeLimitReserve records the usage_limit_reserve admission stage for a reservation billing does not authorize: a typed limit breach is the customer's answer, any other failure is an error.

### `observeCreditAuthorize`

observeCreditAuthorize records the credit_authorize admission stage: the coordinator's admission, which with billing enabled also takes the usage-limit reservation in the same transaction.

## units.go

Small adapters the producers share

They live here rather than being inlined at five call sites because each one encodes a rule that is easy to get subtly wrong, and getting it wrong in one producer and not the others is exactly the drift the single gate exists to prevent.

### `CatalogOf`

CatalogOf builds the priced shape from the rows a producer has already resolved, so the gate does not repeat a lookup the handler just did.

THE TOKEN LIMITS COME FROM BOTH ROWS, and the precedence matters. The provider-model's own TokenLimits is an explicit per-provider override ("override provider top caps", per its field comment) and wins; the model catalog's ContextLength is the vendor-level fact and fills in what the override does not state. Reading only the catalog would ignore a provider that permits less, and reading only the override would leave the prompt side unbounded for every provider that does not set one.

A nil return means "the gate should look it up itself", which is what the Responses streaming path needs: it gates before any provider is selected.

- `return nil`: An unpriced row is not a catalog. Returning it would short-circuit the gate's own lookup with an empty answer and refuse the request 422, when the lookup might well have found a priced row for another provider.

### `OfferingPrices`

OfferingPrices are the serving offering's prices from the offering versions (PRICE_SOURCE shadow or offerings): the sell catalog, one catalog per offering the router may pick (the hold covers the dearest), and the versions they came from.

### `OfferingPrices.Authoritative`

Authoritative is PRICE_SOURCE=offerings: these prices admit and settle the request. Otherwise they are only compared.

### `OfferingPrices.Catalog`

Catalog is the serving offering's sell price with the row's limits; no lines when the offering has no sell price.

### `OfferingPrices.Holds`

Holds are the sell prices of the offerings the router may pick, each with its own token limits: the hold is the highest ceiling over them, whatever the serving price (a free serving offering included). A candidate with no sell price is left out: it cannot be rated, and admission refuses it if it serves.

### `OfferingPrices.Prospective`

Prospective is, under PRICE_SOURCE=shadow, the sell price (with its own limits) of the offering offerings would serve, which the shadow hold is quoted at; no lines when offerings would serve none priced. Catalog and Ref stay the served offering's own, for the settlement comparison. Nil: the served offering is the prospective one.

### `OfferingPrices.ProducerChanged`

ProducerChanged is, under PRICE_SOURCE=shadow, set when Catalog and Ref are not the versions of the upstream that served the request (a remap, rebinding or removal its cached row did not see): the settlement comparison counts unavailable.

### `OfferingPricesOf`

OfferingPricesOf builds the gate's offering prices from a row the price source selected (domain/catalog/pricesource), nil when it carries none (legacy mode, or a synthetic row such as an organization key's).

### `limitsOf`

limitsOf is a catalog carrying only an offering's own token limits.

### `observeShadowSettle`

observeShadowSettle counts the shadow comparison of the settled charge: the observed usage rated at the snapshot the request was admitted at (rated, used) against the offering snapshot (compared only). A fallback that served the request has its own snapshot, which the shadow did not price: it is counted unavailable, never skipped.

### `observeShadowBypass`

observeShadowBypass is the settle comparison of a bypassed ticket (billing off, an exempt or unenrolled request), which has no rating snapshot of its own: the observed usage rated at the legacy snapshot admission compared (shadowLegacySnapshot) against the offering one. No usage, or no legacy snapshot, is unavailable. It only counts: a bypass is never charged.

### `observeShadowSettleUnavailable`

observeShadowSettleUnavailable counts a shadowed settlement the legacy side cannot rate (no usable snapshot, or a fallback's): an explicit unavailable, not silence.

## writers.go

Package creditgate is the handler-facing admission seam of billing: one gate every inference producer calls before it contacts a provider, and one writer set that renders the ADR-0001 §9 refusal table.

WHY ONE WRITER SET RATHER THAN FOUR. AZ-30 is explicit: admission refusals "MUST be distinguishable, with one envelope shape across all four API dialects". The reason is operational rather than aesthetic — a customer whose balance ran out gets the same machine-readable answer whether they were calling /v1/chat/completions, /v1/messages, /v1/responses or a passthrough model, so a client library, a dashboard and a support query all read one field. Four dialect-shaped envelopes would mean four places for the truth table to drift, and the drift would show up as "the 402 works on chat but not on messages".

THE AZ-30 REVISION. The one envelope is not a shape the agent CLIs can read: Claude Code and omp parse Anthropic's error object, Codex and the OpenAI SDKs parse OpenAI's. So a route can be switched to write the same refusal in its own dialect (package refusaldialect). It is still ONE writer and one truth table: status, code, retryability, Retry-After and the `billing` object are decided here exactly as before. Only where the code and message sit in the body changes, and `billing` is carried unchanged as a sibling.

The shape MIRRORS the existing 429 writer (usagelimitguard.WriteLimitExceeded) for the same reason: that envelope is already dialect-blind, already shipped, and already what clients see when they hit a usage limit. A billing refusal that looked different would be a second convention on the same endpoints.

### `RefusalError`

RefusalError carries a differentiated admission refusal out of the gate.

It is an error rather than a written response because of where the four producers write from: chat and messages return their errors to a route that renders them, the Responses handler writes inline, and the chat route substitutes a synthetic 200 fallback for anything it does not recognise. A gate that wrote directly would race that fallback; an error the route checks FIRST cannot.

### `Refused`

Refused reports whether err is a differentiated billing refusal, and returns it.

### `IsAdmissionRefusal`

IsAdmissionRefusal reports whether err is one of the two refusals WriteAdmissionRefusal renders: a billing refusal or a usage-limit breach. A producer that writes its own dialect envelope for other errors checks this first and hands these to the route, or the client gets the dialect's 400 with the 429 envelope appended to it.

### `retryAfterSeconds`

retryAfterSeconds is what a retryable refusal advertises.

One value for every retryable code, and short. The conditions that produce a 503 here — billing unreachable, an activation entry past its authority-issued expiry, a status lease that cannot be validated, a tripped pricing version, a subject at its exposure cap — all clear on the order of seconds to minutes, and none of them is improved by the client waiting longer. It matches the retry_after_seconds the billing service itself advertises, so a client that honours one honours both.

### `billingDetail`

billingDetail is the machine-readable half of the envelope.

### `billingDetail.Code`

Code is the ADR-0001 §9 code. It is the field a client switches on, and it is duplicated into the top-level `error` so the envelope reads the same as the 429's.

### `billingDetail.Retryable`

Retryable distinguishes "come back later" from "this will never succeed". A 402 is retryable only AFTER FUNDING, which is a different statement from a 503's "retry the same request", so the field is false for 402 and the balance/top-up pointer carries the remedy instead.

### `billingDetail.RetryAfterSeconds`

RetryAfterSeconds mirrors the Retry-After header for clients that read bodies rather than headers.

### `billingDetail.BalanceURL`

BalanceURL and TopUpURL are links for the customer. They are present ONLY on the code that a customer can act on by adding funds: putting a "top up here" link on a 503 caused by a billing outage is the AZ-31 accuracy failure in link form, and on a 422 it points a client at a page that will not fix their request shape.

### `balancePath`

balancePath and topUpPath are the paths as the gateway routes them.

The billing service serves its gateway-facing surface under `/v1/billing`, and the gateway routes nothing at `/v1/credits`.

The top-up pointer is the DEPOSIT resource rather than a page, for the same honesty: core has no idea where the web UI is mounted (the SPA's base URL is not core's to know), so it names the API resource that starts a purchase — `POST /v1/billing/deposits`, B3 — and the D1 billing screen links onward from there. A pointer at a path core invented would be the same defect with a different spelling.

### `WriteAdmissionRefusal`

WriteAdmissionRefusal renders whichever admission refusal err carries, and reports whether it wrote anything.

It is the single entry point every producer calls, and it handles BOTH refusal families on purpose. A usage-limit breach and a credit refusal arrive at the same call site, they are different facts with different remedies, and the one thing a handler must not do is render either with the other's envelope — a customer with plenty of credit told to buy more, or a customer out of credit handed rate-limit headers with no values in them. Making it one call means a producer cannot wire up one and forget the other.

The order matters: the billing refusal is checked FIRST. A limit-exceeded error never wraps a refusal, but a refusal returned from a path that also carries limit state would otherwise be rendered as a 429.

### `WriteRefusal`

WriteRefusal renders one refusal.

Every status and every code comes from the refusal itself, which the domain built by looking the code up in billingcontract.AdmissionRefusals() — the ADR-0001 §9 table as data. Nothing here types a literal 402 or 403: a second opinion about the table is how the four producers end up disagreeing, and the disagreement would be about which customers are told to pay.

- `status = http.StatusServiceUnavailable`: Defensive: a refusal that rendered as a success status would be the "failure reported as success" behaviour every dialect handler in this codebase has an explicit guard against.
- `c.JSON(status, refusaldialect.Envelope(refusaldialect.Of(c), status,`: The dialect is the ROUTE's (refusaldialect, B3): the flat AZ-30 envelope unless the route is switched to its own error shape, in which case `error` becomes that dialect's object and `billing` stays a sibling. Status and Retry-After are the same either way.

### `ClientMessage`

ClientMessage is what the caller is told.

It is derived from the CODE, never from Refusal.Detail, and that separation is deliberate: Detail is safe to log and is written for an operator — it names activation modes, peer statuses, lease epochs, breaker triples and internal hosts. Returning it verbatim would hand any authenticated caller the internal state of the billing deployment every time something went wrong, which is the same mistake passthrough.ForwardError.ClientMessage exists to avoid.

The 422 is the one exception and it is not an exception to the rule: a not_safely_billable refusal is about the CALLER's request shape, so the detail is the only thing that makes the answer actionable, and it names token limits and price units rather than infrastructure.

- `return "Billing is temporarily unable to authorize this request. This is not a statement " +`: billing_unavailable and anything unclassified. It says NOTHING about the customer's balance, because it is not a statement about the balance (AZ-31) — telling a funded customer to buy credits because billing was unreachable is a support incident.
