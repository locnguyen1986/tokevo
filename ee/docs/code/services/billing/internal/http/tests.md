# ee/services/billing/internal/http: tests

## callback_test.go

### `TestCheckoutOutcomeWithholdsOrgFinancialState`

TestCheckoutOutcomeWithholdsOrgFinancialState pins what the UNAUTHENTICATED redirect leg is allowed to say.

Its credential is a capability, not an identity: it proves "you were sent here by the checkout we created", and nothing about who you are. A link pasted into a chat, or a `session_id` visible in a browser history on a shared machine, is enough to fetch it — so the response must carry only what the person who just paid needs to see.

The support-grade deposit view is a different thing entirely. It goes to a caller holding a delegation JWT with `org.billing.view`, and it publishes the org's financial state: `debt_repaid_amount` says the organisation had a chargeback or an adjustment against it, `reversible_exposure` and `refunded_total` say how much has been clawed back, and the provider object ids are joinable against a Stripe dashboard. None of that belongs behind a capability.

- `for field, secret := range map[string]string{`: Every one of these is a fact about the ORGANISATION rather than about this purchase, or a value that is useful to an attacker holding it.
- `var out map[string]any`: And it must still say enough to be useful: what happened, and how much credit the customer now has from this purchase.

### `TestCheckoutOutcomeOnAnUnpaidDepositSaysSo`

TestCheckoutOutcomeOnAnUnpaidDepositSaysSo pins that the pending case is distinguishable, so a customer whose async payment has not settled is not shown "credited".

## creditsbounds_test.go

### `fakeFeeSchedules`

fakeFeeSchedules is the credits surface's one-method dependency.

### `openRouterSchedule`

openRouterSchedule is the D4 schedule: max(5.5% \* C, $0.80) on a $5–$25,000 cent-aligned principal.

### `walletOnlyStore`

walletOnlyStore is a billing.Store that can answer a wallet and NOTHING about fee schedules — the shape a deployment gets when the store is a test double or a future implementation that has not grown the method.

### `feeAwareStore`

feeAwareStore is walletOnlyStore plus the fee-schedule method, which is what the real ledger store is. The router's wiring finds it by interface, so these two types are the exact difference the production type assertion sees.

### `creditsEnv`

creditsEnv builds the credits surface over a wallet store that either can or cannot answer fee schedules.

It goes through newEnv — the same assembly the production path uses, including the interface check that decides whether bounds are published at all. A test-only constructor that set the field directly would prove the DTO works and say nothing about whether anything wires it.

### `TestCreditsPublishesItsCurrency`

TestCreditsPublishesItsCurrency.

Stack note 7: every amount on this response is denominated in the deployment's single configured currency IMPLICITLY, so a client had to take the unit from its own build-time configuration. A UI built for USD pointed at a EUR deployment then renders the right digits under the wrong symbol, which is not a rendering bug — it is a false statement about money.

### `TestCreditsPublishesTheActiveFeeScheduleBounds`

TestCreditsPublishesTheActiveFeeScheduleBounds.

The web app duplicated the min and max purchase amounts as build-time constants, so a schedule change was a release rather than a row — and a deployment that forgot the rebuild validated an amount the service would then refuse. These are the bounds the SERVICE will price against.

- `num := purchase["fee_rate_numerator"].(float64)`: THE RATE IS A RATIONAL AND STAYS ONE. 5.5% is not representable in binary floating point, so publishing it as a decimal string would have put the lossiness back in at the last step — the client reconstructs the percentage from the two integers exactly.

### `TestCreditsStillAnswersWithoutAFeeSchedule`

TestCreditsStillAnswersWithoutAFeeSchedule.

A deployment that cannot sell credit right now can still show what a customer holds. Failing the balance read on a purchasing problem would turn it into a billing-page outage — including for the org trying to find out why its requests are being refused.

## depositboot_test.go

### `baseValidConfig`

baseValidConfig is a configuration that passes validate() with no Stripe credential, so each test below can add exactly the one thing it is about.

- `Stripe: stripeConfig{SelfServe: selfServeConfig{DefaultProvider: "stripe"}},`: MP-5: the default provider is REQUIRED whenever a key is configured; the fixtures below that set one boot on Stripe.

### `TestDefaultProviderIsRequiredWithAKey`

TestDefaultProviderIsRequiredWithAKey pins MP-5's boot refusal: a configured payment credential with no declared default provider does not boot, and a default naming an unconfigured provider does not either. From the environment the first case cannot arise, because LoadConfig drops the credential (see TestUnsetDefaultProviderTurnsPaymentsOff); a Config built in code still can.

- `cfg = baseValidConfig()`: No key, no default: a deployment that sells no credit needs no provider.

### `TestUnsetDefaultProviderTurnsPaymentsOff`

TestUnsetDefaultProviderTurnsPaymentsOff pins the payments switch. Production loads its secret item whole, so a live key staged there reaches the process while the deployment is still on the test band; with no default provider that key must neither mount the deposit surface nor refuse boot.

### `TestBandMismatchRefusesBootAtConfigValidation`

TestBandMismatchRefusesBootAtConfigValidation is the boot gate, at the level that actually stops the process.

The donor could only check this per-request, because its key lived in an encrypted database column unreadable before the DB was up — so a mismatched deployment booted healthy and failed at the first payment. Our key is env-provided, so the check happens before the process serves anything.

- `for _, pair := range [][2]string{{"sk_test_abc", "test"}, {"sk_live_abc", "live"},`: The matching pairs boot.

### `TestNoStripeKeyIsNotABootFailure`

TestNoStripeKeyIsNotABootFailure pins the first of three DIFFERENT fail-closed shapes.

A deployment with no Stripe credential still serves credits and the money API; it simply cannot sell credit. Treating a missing key as fatal would make billing unbootable in every environment that has not been given one — which is every environment before the first Stripe account exists.

- `cfg.Stripe.Band = ""`: And an undeclared band with no key is fine, because there is nothing to disagree with.

### `TestDepositRoutesAreNotMountedWithoutStripe`

TestDepositRoutesAreNotMountedWithoutStripe pins the second fail-closed shape: no credential, no routes. A 404 is the truth — the surface does not exist — whereas a mounted route over a nil provider would be a 500.

- `req := httptest.NewRequest(http.MethodGet, "/v1/billing/ping", nil)`: The B2 surface is unaffected: a deployment that cannot sell credit can still report it.

### `TestWebhookSecretPresenceGatesTheMount`

TestWebhookSecretPresenceGatesTheMount pins the third fail-closed shape.

An endpoint that cannot verify a signature is not a degraded endpoint — it accepts forged payment notifications. So a missing secret removes the route while the rest of the deposit surface keeps working, which is the same shape B1 chose for a missing JWKS URL.

- `for _, tc := range []struct {`: The wiring is built through webhookAPIs over a one-member registry rather than through buildDeposits, because buildDeposits needs a live store. What is under test is the MOUNT condition: an adapter with no signing secret gets no route (MP-12).

### `TestOpsSurfaceRequiresItsOwnToken`

TestOpsSurfaceRequiresItsOwnToken pins that the ops credential is SEPARATE.

The internal money API's token must not open the ops surface and vice versa. The reason servicetoken.go gives for the first split applies harder here: these three verbs list what is broken, re-trigger an effect and declare a payment closed.

- `if got := call("/internal/v1/ops/inbox", moneyToken); got != http.StatusUnauthorized {`: The money token must NOT open the ops surface.
- `if got := call("/internal/v1/ops/inbox", ""); got != http.StatusUnauthorized {`: No token at all is 401, never a 200.
- `if got := call("/internal/v1/ops/inbox", opsToken); got != http.StatusInternalServerError {`: The ops token reaches the handler.

  The store is nil here, so the handler faults and gin's Recovery middleware (installed by serviceruntime.NewRouter) turns that into a 500. The assertion is therefore that the response is a 500 and NOT a 401: the credential was accepted and the request got as far as the handler.

  Asserting 500 explicitly rather than "not 401" matters. An earlier version wrapped this in `recover()` on the belief that the panic escaped ServeHTTP — with Recovery installed it never does, so the deferred recover swallowed nothing, and had the token been REJECTED the test would still have passed on the 401 never reaching the assertion.

### `TestOpsSurfaceIsUnmountedWithoutItsToken`

TestOpsSurfaceIsUnmountedWithoutItsToken pins that an unconfigured ops credential removes the routes rather than opening them.

### `TestDisputeOpsRoutesAreGatedOnTheDisputePort`

TestDisputeOpsRoutesAreGatedOnTheDisputePort pins B4a's mount condition.

The dispute queue is served over a store that has to be able to answer it, so the routes exist only when the port does — presence gates mounting, the same rule the Stripe key and the webhook secret follow. The value of the test is the negative case: a dispute surface mounted over a store that cannot answer would return 500s where a 404 is the truth, and the mistake is invisible in review because the field is nil-checked three files away from the router.

- `if !withoutPort["GET /internal/v1/ops/deposits"] {`: The B3 verbs are unaffected either way: B4a's absence must not take the deposit queue with it.

### `stubDisputeStore`

stubDisputeStore satisfies the port without implementing it: what is under test is the MOUNT condition, which reads exactly one field for nil-ness.

### `TestShortOpsTokenRefusesBoot`

TestShortOpsTokenRefusesBoot pins that a weak secret is a boot failure rather than a warning. On this surface the token IS the boundary.

### `TestLoadStripeConfigHasNoBandDefault`

TestLoadStripeConfigHasNoBandDefault pins that the env loader leaves the band undeclared rather than inventing one.

A default here would be silently load-bearing: `validate` refuses an undeclared band only when a key is present, so a loader that defaulted to "test" would let a live key boot in test mode with no complaint anywhere.

### `TestAirwallexConfigIsBandCheckedAtBoot`

TestAirwallexConfigIsBandCheckedAtBoot pins the presence rules for the second adapter: half a credential, a missing environment, and every disagreement between the declared environment and the deployment band refuse boot; a base URL on the live band refuses boot; and a default naming Airwallex boots once Airwallex is configured, even with no Stripe key at all.

- `both := func(def string) error {`: Both configured: the default may name either; a third name is refused.
- `cfg := baseValidConfig()`: Stripe only: the default may not name Airwallex.
- `cfg.Airwallex = airwallexConfig{ClientID: "cid", APIKey: "very-secret", Env: "demo", WebhookSecret: "whsec"}`: The client configuration the config route publishes: no secret in either.

### `namedStub`

namedStub is a PaymentProvider that knows only its name; the client-config renderer asks for nothing else.

### `TestOpsSurfaceWithoutPayments`

Without a payment provider an operator still reads the wallets and changes their activation; nothing that acts on a payment exists.

## depositlist_test.go

### `listStore`

listStore is a partial billing.DepositStore.

The embedded nil interface supplies every method this surface does not call, so the fake states exactly which behaviour the test is about. Any OTHER method the handler starts calling panics with a nil-pointer rather than silently returning a zero value — which is what makes the fake a specification instead of a stub.

### `TestDepositListIsScopedToTheTokensSubject`

TestDepositListIsScopedToTheTokensSubject.

The list is the one billing read whose SIZE a caller can influence, so it is also the one where an unscoped query would be least likely to be noticed: a leak here looks like a long page, not like an error. The subject therefore comes off the verified token and there is no request parameter that could carry another one.

- `rr := e.call(t, http.MethodGet,`: Even asked for another org explicitly, the answer is this token's.

### `TestDepositListIsSupportGrade`

TestDepositListIsSupportGrade.

The point of the endpoint is a history a support engineer can act on, so the row has to carry WHY a purchase's credit is gone — a refund and a chargeback are different events with different remedies, and a screen that shows only a status cannot tell them apart.

- `for _, leaked := range []string{"reconcile_attempts", "next_reconcile_at", "parked_at",`: The ops-only bookkeeping stays off the caller's surface.

### `TestDepositListCursorIsWholeOrRefused`

TestDepositListCursorIsWholeOrRefused.

Half a keyset silently restarts the page from the newest row, and a customer paging through a purchase history would see it repeat. That reads exactly like the double-charge this endpoint exists to let them rule out, so it is refused rather than interpreted.

### `TestDepositListPagesWithoutRepeatingOrSkipping`

TestDepositListPagesWithoutRepeatingOrSkipping.

The tie-break on deposit_id is the whole reason the cursor carries two fields: created_at is not unique, and two purchases in the same instant would either repeat forever or lose one depending on which side of the comparison they fell.

- `fixtures = append(fixtures,`: All FOUR share one timestamp on purpose.
- `for i, j := 0, len(fixtures)-1; i < j; i, j = i+1, j-1 {`: Newest-first is what the store returns; the fake preserves the given order.

### `TestDepositListNeedsAVerifiedSubject`

TestDepositListNeedsAVerifiedSubject pins that the surface is not reachable with a token carrying no billing subject: a missing subject is a provisioning answer, never a guess at an org.

## depositpark_test.go

### `TestAParkedDepositTellsTheCallerItNeedsAHuman`

TestAParkedDepositTellsTheCallerItNeedsAHuman is the caller-facing half.

Parking is the machine admitting it has no safe automatic action left, and it is NOT a payment status: the provider has said nothing, and what happened is that we stopped asking. So the derived display status of a parked deposit is `pending` — which is correct, and which rendered in the customer UI as a spinner that would never resolve. "Pending, and a machine is still working on it" and "pending, and nothing will ever look at this again" were the same two words, and the second one is somebody's money.

The assertion goes through JSON rather than through the struct on purpose: the wire shape is the contract, and a field the encoder drops is a field the customer does not have.

- `if _, leaked := body["park_reason"]; leaked {`: The park REASON stays on the ops surface. It is machine text about our own idempotency window and provider bookkeeping, and this view does not publish the sweep's internals (see the type comment on depositResponse).

### `TestAnUnparkedDepositSaysSoExplicitly`

TestAnUnparkedDepositSaysSoExplicitly pins the other value.

`needs_attention` is NOT `omitempty`: a consumer has to be able to read `false` as "checked, and no". An absent field would make "this build does not publish the flag" and "this payment is fine" the same bytes, which is the ambiguity the flag was added to remove.

### `TestTheOperatorViewStillCarriesTheParkReason`

TestTheOperatorViewStillCarriesTheParkReason keeps the ops surface whole: the customer gets a boolean, an operator gets the reason and the timestamp, and adding the first must not have replaced the second.

### `TestAClosedParkedDepositNeedsNobody`

TestAClosedParkedDepositNeedsNobody.

`CloseDepositManually` does not clear `parked_at` — only the credit path does — so a deposit an operator has already ruled on keeps its park stamp forever. Deriving the caller-facing indicator from the stamp alone therefore told the customer "support has been notified" about a purchase support had already finished with, indefinitely, alongside the "closed by support" note in the same row.

It also disagreed with the gauge an operator is paged from: `DepositGauges` applies `AND manually_closed_at IS NULL` to both parked subqueries, so the row was counted by nobody and announced to the customer.

- `if since, ok := body["needs_attention_since"].(string); !ok || since == "" {`: The park is still VISIBLE — it is history, and support needs it — it just no longer asks for anything.

## errors_test.go

### `TestSplitRuleSeparatesTheClauseFromTheDetail`

TestSplitRuleSeparatesTheClauseFromTheDetail pins that the envelope's `rule` field carries a rule ID and nothing else.

The projection packs its verdicts either as a bare id ("AZ-8") or as an id plus a detail ("AZ-28: customer_charge exceeds ..."). Emitting the whole string into both `rule` and `message` — which is what this replaced — tells a reader the same thing twice and makes `rule` useless as an alert grouping key.

- `{"something went wrong", "", "something went wrong"},`: Anything that is not a rule id stays whole in the detail. An empty `rule` is better than a `rule` containing prose, because an alerting rule grouping on it would then have one group per message.

## internal_api_test.go

### `fakeStore`

fakeStore records what the HTTP layer asked for and answers with fixtures. It exists so the transport contract — status codes, the envelope, the decimal wire form, the fail-closed route registration — is testable without a database.

### `fakeStore.statusSnapshot`

statusSnapshot and statusErr drive the core-facing status route. They are separate from `wallet` so a test can pin a lifecycle state without having to construct one everywhere else.

### `fakeStore.lifecycleEvents`

The org-lifecycle ingest's observations: what reached the store, and what the store is told to answer.

### `env`

env bundles the router with the private key its JWKS fixture publishes, so a test can mint a gateway token the router will actually verify.

### `newEnv`

newEnv builds the router the production path builds, over `store`.

`opts` mutate the configuration before the router is assembled, so a test that needs a configured currency or a different retention policy gets one WITHOUT a second assembly path — a second one is how a test ends up proving something the production wiring does not do.

### `env.gatewayToken`

gatewayToken mints a verified delegation JWT carrying the A0 PB-7 claims.

The claims are a raw map so a test pins the wire names, not the struct tags the reader shares.

### `TestInternalSurfaceRequiresItsOwnToken`

TestInternalSurfaceRequiresItsOwnToken pins that /internal/v1 is behind the service token and NOT behind the gateway delegation JWT. The two callers are different principals with different blast radii, so a token that opens one must not open the other.

- `if store.authorizeCmd.MaxAmount != money.MustParse("1.5") {`: The amount must have arrived as an exact money value, not a float.

### `TestInternalSurfaceIsNotRegisteredWithoutAToken`

TestInternalSurfaceIsNotRegisteredWithoutAToken is the fail-closed contract. An unauthenticated /internal/v1/authorizations is not a degraded service, it is an open one: it moves customer money. So the route must not exist at all.

### `TestShortServiceTokenRefusesToBoot`

TestShortServiceTokenRefusesToBoot pins that a weak secret is a boot failure, not a warning. On a money API the token IS the boundary.

### `TestRefusalCarriesTheProtocolCodeAndState`

TestRefusalCarriesTheProtocolCodeAndState pins that a refused operation answers with the code the caller switches on AND the ACTUAL stored state, so a caller never needs a second round trip to learn what billing holds.

- `if !out.Obligations.TripOverageBreaker {`: AZ-29a / AT-28f: the obligations survive a refusal. A capped capture that fails validation still owes its breaker trip.

### `TestResolveRejectsAnAbsentAmount`

TestResolveRejectsAnAbsentAmount pins that an omitted amount is a malformed message, not a defaulted zero. AZ-6c requires customer_charge to be carried EXPLICITLY on a release, and AZ-20a treats an absent core field as divergent — so defaulting one would turn a malformed envelope into a silently different financial statement.

### `TestResolveRejectsAnOverPreciseAmount`

TestResolveRejectsAnOverPreciseAmount pins that the wire refuses what storage cannot hold exactly, rather than rounding a customer's charge.

### `TestResolveRejectsAnUnknownResolutionKind`

TestResolveRejectsAnUnknownResolutionKind pins AZ-20f: a payload that disagrees with its operation is NONCANONICAL, not divergent — it is not a valid intent at all, so answering it with a comparison verdict would name the wrong fault.

### `TestCancelRequiresNonContactProof`

TestCancelRequiresNonContactProof pins AZ-10. Billing records the assertion verbatim and cannot verify it, which is exactly why its ABSENCE has to be refused: an unattributed cancel is a free request nobody can account for.

### `TestOperationEpochIsRequired`

TestOperationEpochIsRequired pins AZ-17 at the boundary. A zero value would read as 1970 and 410 every request, so refusing it as malformed is the honest answer rather than letting the horizon guard produce a misleading code.

### `TestLateEvidenceCarriesOnlyTheAssertion`

TestLateEvidenceCarriesOnlyTheAssertion pins AT-37f from the wire side: the request has no place to put a baseline, so a caller cannot under-report the prior booked loss and get it booked twice.

- `if store.evidenceCmd.Evidence.RevisedRated != money.MustParse("45") {`: The two baseline fields in the body above are simply not part of the DTO, so they cannot reach the store however they are spelled.
- `if out.CumulativeLoss != "10.000000000000" {`: AT-37h requires all four derived quantities to be returned, and AT-37e's ReduceBookedLoss to be visible as an obligation.

### `TestCreditsShapeIsTheParitySurface`

TestCreditsShapeIsTheParitySurface pins the field list exactly, and pins that `available` is COMPUTED from the balance and the reservations rather than read from a column.

- `if out["available"] != "80.000000000000" {`: ADR-0003 example 5's T1: authorizing 60 against a 140 balance leaves 80 available and does NOT move the balance — a hold is not a debit.

### `TestCreditsRefusesAnUnboundPrincipal`

TestCreditsRefusesAnUnboundPrincipal pins A0 PB-3/PP-2 and AZ-31: an unbound or unprovisioned principal gets 503 + Retry-After, NEVER 402. Telling a funded customer to buy credits because their subject is not provisioned is a support incident and an accuracy failure.

- `rr := e.call(t, http.MethodGet, "/v1/billing/credits", e.gatewayToken(t, "", 0), "")`: A token with no billing-subject claim and no org claim at all.

### `TestCreditsNeverFallsBackToTheNumericOrgClaim`

TestCreditsNeverFallsBackToTheNumericOrgClaim pins PB-8 and BS-3 at the one place it was violated.

An earlier version resolved the numeric `organization_id` claim through the BS-12 `core_org_numeric_id` alias when the canonical subject claim was absent. PB-8 forbids that claim in ANY billing decision and reading a wallet is one; BS-3's reason is concrete — the value is ambiguous between two independently-sequenced tables, so a divergence silently selects a different PAYER and nothing in the schema would notice. An alias may resolve an external reference; it cannot launder an identifier the contract forbids as a payer.

So a token carrying ONLY the numeric claim is 503 `principal_provisioning`, the alias resolver is never consulted, and no wallet is provisioned.

- `store := &fakeStore{`: The store is primed to resolve the alias successfully. If the resolver ever consults it, the request would succeed — which is exactly the failure.

### `TestPingSurvives`

TestPingSurvives pins that the B1 auth-chain route is kept. It is the only route on the gateway surface that needs no wallet, no subject resolution and no database, which makes it the one route that isolates a gateway->billing auth regression from a provisioning failure — two faults that need different responses.

### `TestSubjectClaimIsPreferredOverTheNumericOrg`

TestSubjectClaimIsPreferredOverTheNumericOrg pins BS-3/PB-8: the numeric org claim addresses an RBAC scope, the subject claim addresses a payer, and billing must never substitute one for the other. When both are present the subject claim wins and the alias resolver is not consulted at all.

### `TestMalformedSubjectClaimIsRefused`

TestMalformedSubjectClaimIsRefused pins BS-2 at the ingress boundary: a subject id billing does not recognise is a payer it cannot attribute money to.

## lifecycleingest_test.go

The ingest route's contract is its STATUS CODES, because core's dispatcher has no give-up path: 2xx retires the event, anything else leaves it in the backlog where the lag SLO can see it. So each outcome is pinned by the code it returns, not only by what reaches the store.

### `TestLifecycleIngestAppliesAFactAndCarriesItsFields`

- `if got.Actor != "user:42" || !got.IsPersonal {`: The attribution and the personal flag are what make a personal org's enrolment path differ from a real organisation's, so they are asserted rather than assumed.

### `TestLifecycleIngestRefusalIsNotAcknowledged`

A REFUSAL IS 422, NOT 200. It will never become acceptable, and core's dispatcher is deliberately noisier than a dead-letter queue: the event stays in the backlog where an operator sees it. Acknowledging it would lose the fact silently.

- `store := &fakeStore{}`: The refusal comes from the REAL handler, not the fake: a self-merge is refused by StoreLifecycleHandler (LG-28b) before the store is consulted. That is the point of routing through the handler rather than the store — and it means this test also proves into_billing_subject_id survives the wire, since without it the refusal would be the BS-2 one instead.

### `TestLifecycleIngestStoreFailureIsRetryable`

A STORE FAILURE IS 503, so the event is retried. This is the one outcome that can succeed later without anyone intervening.

### `TestLifecycleIngestRefusesAnUnknownKind`

AN UNKNOWN KIND IS REFUSED. BS-16's set is closed, so a kind this build does not recognise means the producer is ahead of this deployment — and a 200 would acknowledge a state change that was never applied.

### `TestLifecycleIngestRequiresAnEventID`

A MISSING event_id IS REFUSED: it is the third component of BS-16's idempotency key, so without it the same fact cannot be recognised on redelivery.

### `TestLifecycleIngestRequiresTheServiceToken`

AND IT IS BEHIND THE SERVICE TOKEN, like every other /internal/v1 route: this endpoint moves a wallet between states.

### `TestLifecycleIngestRefusesAnUnrepresentableSubjectVersion`

TestLifecycleIngestRefusesAnUnrepresentableSubjectVersion pins the bound the comment used to only claim.

subject_version arrives as uint64 and the column is bigint. A value at or above 2^63 does not convert — it WRAPS, to a negative version that orders BEFORE every fact already applied. That is the one shape that could make a stale replay look like the newest state, so it has to be refused rather than converted.

- `` body := `{"kind":"org.created","billing_subject_id":"org_0000000000000001",` + ``: 2^63 exactly: the smallest value that cannot be held by int64.

## opsactor_test.go

C3: every mutating ops verb audits the VERIFIED principal.

\# The defect

Six of the seven mutating verbs took `actor` from the request BODY, so the authoritative audit column held caller-chosen text — `deposits.closed_by`, the inbox replay row, `billing_ops_audit.actor`, `refund_orders.actor`. Anyone holding the ops token could file a refund, close a deposit or override a wallet freeze as somebody else, and the audit trail would agree with them. That is small behind a cluster-private token and it is the wrong shape for the column an investigation starts from.

\# Why this is a table over all six

The activation verb already read the verified principal, and it doing so in its own private way is exactly why the rule did not spread. So the assertion is per-VERB and enumerated: the next verb added to this surface should be a row here, and a verb that reverts to the body fails as its own named case rather than inside somebody else's test.

Each verb is driven with a body naming a DIFFERENT actor from the verified principal, which is the only shape that can tell "we read the principal" from "we happened to receive the same string".

Recording stubs

Each embeds the domain interface and overrides only the method under test, so a store gaining a method does not gain six stub implementations. Anything the handler is not supposed to call panics, which is the assertion we want.

### `actorRecorder`

actorRecorder captures what reached the store: the audited actor, the reason, and the descriptive on_behalf_of that the schema gave a column.

### `auditDisputeStore`

auditDisputeStore records the AUDIT row's actor, which is the column C3 is about, and answers the freeze release the override verb goes on to make.

### `customerBinder`

customerBinder records what the parked-customer bind verb hands the service.

### `opsVerb.noOnBehalfOf`

noOnBehalfOf marks the one verb whose body carries no human name (the activation verb, by design), so the persistence assertion skips it.

### `mutatingOpsVerbs`

- `name: "wallet activation", route: "/wallets/:billingSubjectId/activation",`: The verb that already did this correctly, kept in the table so it cannot regress and so the rule reads as one rule.
- `name: "provider customer bind", route: "/wallets/:billingSubjectId/provider-customers/:provider",`: The parked-customer bind.

### `callOpsVerb`

callOpsVerb POSTs body to the verb behind the ops principal stand-in.

### `TestEveryMutatingOpsVerbAuditsTheVerifiedPrincipal`

TestEveryMutatingOpsVerbAuditsTheVerifiedPrincipal is the C3 assertion.

- `` const body = `{"actor":"someone-else","on_behalf_of":"ticket-4471",` + ``: A well-formed activation body; the other five ignore the extra fields.

### `TestEveryMutatingOpsVerbStillRequiresAReason`

TestEveryMutatingOpsVerbStillRequiresAReason — the actor stopped being the caller's to supply; the reason did not. A financial decision nobody justified is still refused, and refused BEFORE the store is reached.

### `TestEveryMutatingOpsVerbFailsClosedWithNoVerifiedPrincipal`

TestEveryMutatingOpsVerbFailsClosedWithNoVerifiedPrincipal.

Unreachable behind ServiceTokenAuth — every ops route is mounted inside that group (server.go mountOpsAPI) — and asserted anyway, because the failure it guards against is a future route mounted outside it, and the wrong answer is an audit row recording nobody.

### `TestEveryMutatingOpsVerbPersistsOnBehalfOf`

TestEveryMutatingOpsVerbPersistsOnBehalfOf — the human the operator acts FOR used to be logged and echoed and stored nowhere, so an investigation starting from the audit row found who pressed the button and had to grep logs for who asked. The schema gave it a column; every verb that accepts the name must hand it to the store, beside the actor and never as it.

### `TestTheLegacyActorFieldIsPersistedAsOnBehalfOf`

TestTheLegacyActorFieldIsPersistedAsOnBehalfOf — the older scripts send `actor`; it is folded into on_behalf_of and must reach the store as such.

### `TestEveryMutatingOpsVerbRefusesAnOverlongOnBehalfOf`

TestEveryMutatingOpsVerbRefusesAnOverlongOnBehalfOf — the schema bounds the column at 255 characters. Without a check at the front door that bound fired inside the ledger's commit, where an unnamed constraint is a bare 500 on a recovery verb — for what is a caller's typo. The refusal must be the surface's ordinary invalid_request (422), and nothing may reach the store.

- `fits := strings.Repeat("é", maxOnBehalfOfLen)`: characters, not bytes: the CHECK counts length(text)

## opscandidate_test.go

The reconcile verb's two candidate shapes: `checkout_session_id` for a hosted-session provider, `provider_payment_id` for a payment-intent one. Both reach the audit row and the reconciler; both at once is refused before either is written.

### `TestReconcileAcceptsACandidateIntentBesideACandidateSession`

- `` w, rec = postReconcile(t, `{"reason":"both","checkout_session_id":"cs_1","provider_payment_id":"int_1"}`) ``: Both at once: refused BEFORE the audit row and the reconciler.

## opsquery_test.go

### `TestOpsQueryBounds`

The row cap must not shorten the age filter: the console offers one day.

## opsreport_test.go

### `fakeReportStore`

fakeReportStore answers the read port from memory.

### `TestOpsReport_ShapeAndBounds`

TestOpsReport_ShapeAndBounds pins the report envelope an admin console will build on, and that `days` becomes the daily-series bound (default 30).

- `if _, ok := body["refunds_by_state"].([]any); !ok {`: Empty queues serialize as [] rather than null, so a client can iterate.

### `TestOpsWallets_ListFiltersAndAvailable`

TestOpsWallets_ListFiltersAndAvailable pins that the query string reaches the store as a filter, and that `available` is ledger minus holds — the same number the customer's own credits endpoint shows.

### `TestOpsWallet_DetailAnd404`

- `if _, present := body["recent_deposits"]; present {`: No deposit store and no dispute store are wired in this router, so the optional sections are simply absent rather than failing the read.

## publicprefix_test.go

### `TestPublicPrefixCannotReachTheAuthenticatedSurface`

TestPublicPrefixCannotReachTheAuthenticatedSurface is the defence-in-depth assertion behind the gateway's `Public: true` entry for `/v1/billing/checkout/`.

The gateway matches its policy table on the RAW request path with a prefix comparison, and it forwards a public route WITHOUT minting a delegation JWT. So the question is not whether the gateway's table is right — it is what happens if a request is forwarded as public and then asks billing for something authenticated.

The answer has to come from BILLING's own routing, not from the gateway's judgement, because the gateway is one prefix-table edit away from being wrong and billing is the thing holding the money. Every authenticated route is mounted inside the gateway-JWT group; the two public ones are mounted at the root. A request that reaches billing without a verified token cannot get an authenticated answer whatever path it names.

This is asserted with paths that a proxy might plausibly forward unchanged: traversal segments, encoded separators, and a case variation.

- `attempts := []string{`: Every one of these is an attempt to reach an authenticated surface from inside the public prefix, with NO credential at all.
- `switch {`: 401 (the JWT gate refused), 404 (no such route) and 3xx (gin's own path normalisation redirecting) are all acceptable. A 200 is not, and neither is a 500 — a 500 would mean the request reached a handler with a nil store, i.e. past the credential.
- `default:`: Refused, absent, or redirected for re-evaluation.
- `for _, leak := range []string{"credited", "ledger_balance", "billing_subject_id", "debt"} {`: And in no case may the response carry deposit or wallet state.

### `TestPublicRoutesAreExactlyTheThreeIntendedOnes`

TestPublicRoutesAreExactlyTheThreeIntendedOnes pins the SET of routes reachable with no credential.

The value is in the count. Every future route under /v1/billing is authenticated by default because it is mounted inside the JWT group; this test fails if someone mounts a fourth one at the root, which is the mistake that would not otherwise be visible in review.

- `want := map[string]bool{`: The routes billing mounts OUTSIDE the gateway-JWT group. Health endpoints are excluded: they are an orchestrator concern, they touch no money state, and B1 established them.
- `key := r.Method + " " + r.Path`: Anything registered on the /v1/billing group carries the JWT middleware, so the handler chain is longer. The root-mounted ones are the short chains — but rather than count middlewares, compare against the intended set directly.
- `req := httptest.NewRequest(r.Method, strings.NewReplacer(`: A /v1/billing route that is NOT in the intended set must be inside the authenticated group. Prove it by calling it without a credential.

## quotereview_test.go

### `unusedQuoteProvider`

unusedQuoteProvider is the one adapter the registry needs to exist: a quote never reaches a provider, so only its name and (empty) capabilities are real.

## refundops_test.go

The operator refund verb's RESPONSE, which is the part a human reads.

A handler test rather than a DB-backed one: what is under test is the mapping from an outcome to JSON, and that mapping carried a defect no money test could have caught — the response answered a question nobody asked.

### `stubRefunder`

stubRefunder returns a fixed outcome, so the assertion is about the rendering and nothing else.

### `verifiedOpsPrincipal`

verifiedOpsPrincipal is what ServiceTokenAuth sets: the realm plus a fingerprint of the token that matched. It is a fact about the credential and nothing the caller can choose, which is the whole reason it is the audited actor.

### `withOpsPrincipal`

withOpsPrincipal stands in for ServiceTokenAuth. Every ops route is mounted inside that group (server.go mountOpsAPI), so a handler test that omitted it would be driving a state production cannot reach.

### `TestRefundVerbReportsSettlementFromStateAndFromThisCall`

TestRefundVerbReportsSettlementFromStateAndFromThisCall pins the two fields the one `settled` boolean used to conflate.

The old field was `out.Settled`, which is "did THIS call write the `refund_debit`" — an exactly-once fact, and the wrong answer to the question an operator is asking. Pressing the button twice reported `settled: false` the second time over a refund that had, in fact, gone back. So `settled` is now DERIVED FROM STATE ("is this refund done") and `settled_by_this_call` carries the exactly-once fact for a caller that needs to tell a fresh settlement from a replay.

- `name: "a replay over an order that already settled",`: THE REGRESSION. A second press over an already-settled order: the money is back, and the response used to say it was not.

### `TestRefundVerbRequiresAReason`

TestRefundVerbRequiresAReason pins the boundary check (R3). A refund is a discretionary movement of a customer's money; an unjustified one is indistinguishable from a bug, and the handler refuses before the service is reached — which is also what keeps an unjustifiable request out of the audit table.

ACTOR IS NO LONGER A BODY REQUIREMENT, because it is no longer a body field (C3): it comes from the verified ops principal. So a body with a reason and no actor is now a perfectly good request, and the cases below are the ones that are genuinely missing something the caller alone can supply.

### `TestRefundVerbAuditsTheVerifiedPrincipalNotTheBody`

TestRefundVerbAuditsTheVerifiedPrincipalNotTheBody is the C3 pin.

The defect: `actor` came from the request BODY, so `refund_orders.actor` — the authoritative audit column, and the one an investigation into "who sent this money back" starts from — held whatever text the caller typed. Anyone holding the ops token could file a refund as somebody else and the audit trail would agree with them.

The body here names a DIFFERENT actor from the verified principal, on purpose: that is the only shape that can tell "we read the principal" from "we happened to receive the same string".

- `if got["actor"] != verifiedOpsPrincipal {`: The response echoes what was recorded, so a script can see that the actor it sent is not the actor that was stored.

### `TestRefundVerbFoldsTheLegacyActorFieldIntoOnBehalfOf`

TestRefundVerbFoldsTheLegacyActorFieldIntoOnBehalfOf — the older ops scripts and runbook curl lines send `actor`, and they must keep working. The value is kept as the descriptive name; it just stops being the audited one.

### `TestRefundVerbFailsClosedWithNoVerifiedPrincipal`

TestRefundVerbFailsClosedWithNoVerifiedPrincipal.

Unreachable behind ServiceTokenAuth, and asserted anyway: the failure it guards against is a future route mounted outside that group, and the wrong answer is an audit row recording nobody.

### `recordingRefunder`

recordingRefunder captures the request the handler built, which is where the audited actor actually lives.

### `TestRefundVerbPersistsOnBehalfOf`

TestRefundVerbPersistsOnBehalfOf — the refund verb binds its own body, so it is asserted on its own: the descriptive name reaches the refund request (and from there `refund_orders.on_behalf_of` and the audit row), and the audited actor is still the verified principal.

- `recorder = &recordingRefunder{}`: And the legacy spelling folds the same way.

### `TestRefundVerbRefusesAnOverlongOnBehalfOf`

TestRefundVerbRefusesAnOverlongOnBehalfOf — the refund verb binds its own body and so cannot share bindOpsAction; the schema bound must hold there too, as a 400 before any money moves, not a bare 500 out of the ledger's commit.

## refusaltext_test.go

### `TestRefusalsCarryNoProjectionAmounts`

The projection prints this service's amounts a million times too large, so its text must not reach a response.

## selfserve_test.go

### `TestConfigRouteIsAlwaysMounted`

TestConfigRouteIsAlwaysMounted: a deployment with no Stripe key still reports how it takes cards.

It reports `checkout`, not `elements`, and that is the point: in-page card entry cannot be confirmed without a publishable key, so a deployment holding none must not advertise a surface it cannot serve. The default follows the deployment's capability (see selfServeConfig.cardEntry); an operator who declares `elements` without a key gets a boot failure instead.

- `withKey := newEnv(t, &fakeStore{}, func(c *Config) {`: The same deployment WITH a publishable key advertises in-page entry and publishes the key, which is the one Stripe credential meant for a browser.

### `TestSelfServeConfigValidation`

TestSelfServeConfigValidation pins the boot refusals.

### `TestDepositDTOPublishesReceiptsByMode`

TestDepositDTOPublishesReceiptsByMode pins which links each mode publishes, and that ours appears only for a SUCCEEDED deposit.

- `if s := depositToDTOWith(dep, billing.ReceiptModeProvider, true); s.TokevoReceiptURL == "" || s.ReceiptURL ...`: MP-14: the Tokevo receipt is published for every settled purchase, in the provider mode too; the mode decides only whether the provider's is shown.
- `dep.PaymentStatus, dep.CreditedPrincipal = billing.PaymentSucceeded, money.MustParse("25")`: And the receipt view renders the currency-scaled figures.

## selfserveconfig_test.go

The card-entry default is the one place where adding a payment surface could have broken every deployment that never asked for it. These pin the three cases that matter: unset without a key keeps serving Checkout, unset WITH a key opts into Elements, and an explicit Elements without a key refuses to boot instead of answering 503 to the first customer who tries to pay.

### `TestExplicitElementsWithoutAPublishableKeyRefusesToBoot`

- `for _, want := range []string{`: The message has to name both variables: an operator reading it at 3am needs to know which one to set and what the alternative is.

### `TestAZeroAutoTopupMaxFailuresRefusesToBoot`

TestAZeroAutoTopupMaxFailuresRefusesToBoot: the env default is 2, so a zero is an operator's explicit value — and the two consumers treat `<= 0` as "use the default", which would silently turn "off after the first decline" into "after the second". The value is refused where the operator is looking.

- `unset := selfServeConfig{rawReceiptMode: "both"}`: A config built in code with the field left unset keeps the default.

## server_test.go

### `jwksFixture`

jwksFixture serves a gateway-shaped JWKS document for one Ed25519 key and returns the private half so tests can mint tokens the router will actually verify.

### `newTestRouter`

- `t.Setenv("TOKEVO_DELEGATION_PERMISSIVE_REVOCATION", "1")`: No Redis revocation set exists yet; the verifier fails closed without an explicit dev/CI opt-in.

### `TestConfigValidateRequiresDSN`

TestConfigValidateRequiresDSN pins the fail-closed boot contract: unlike auth (which has a DB-less core-compat mode), billing has no meaningful DB-less mode, so a missing DSN must stop the process rather than start a service that can only answer wrongly. Run() turns this error into log.Fatal; the check is factored out so it is testable.

### `TestConfigValidateRejectsInvertedRetention`

TestConfigValidateRejectsInvertedRetention pins ADR-0001 AZ-I10: tombstone_retention >= replay_horizon MUST hold at all times, including immediately after a configuration change, and lowering it below the horizon MUST be rejected AT BOOT.

The inequality is the load-bearing one and it is easy to get wrong. If a tombstone is reaped while its charge_event_id is still inside the replay horizon, a delayed Authorize creates a NEW authorization over an operation that was already compensated — so cancel silently stops being a complete compensation, and nothing at request time can detect it.

### `TestConfigValidateRejectsAnOverlongStatusLease`

TestConfigValidateRejectsAnOverlongStatusLease pins AZ-35 at boot.

A lease that outlives the activation entry it was issued alongside is refused by every core in the fleet, so the production symptom is "every free-model request 503s" and the cause is one environment variable. That belongs at boot, where an operator sees it, and not in a per-request log line nobody reads.

### `TestLoadConfigStatusDefaults`

TestLoadConfigStatusDefaults pins that an unconfigured process publishes the pair that fits core's own defaults, so the check above is never reached by accident.

### `TestLoadConfigRetentionDefaults`

TestLoadConfigRetentionDefaults pins that the recommended AZ-11 windows are what an unconfigured process boots with, so the fail-closed check above is never reached by accident.

### `TestHealthzIsLivenessNotReadiness`

TestHealthzIsLivenessNotReadiness pins the split: /healthz must stay 200 even with no usable database (the process is alive; restarting it would not help), while /readyz must refuse to take traffic. The test router carries no DSN at all, which is the strictest version of "no database".

### `TestReadyzFailsOnUnreachableDSN`

TestReadyzFailsOnUnreachableDSN pins that readiness is a real check, not a config-presence check: a configured but dead database is not ready.

### `TestBillingPingRejectsForeignEnvelope`

TestBillingPingRejectsForeignEnvelope pins the audience/purpose pinning: a token the gateway minted for another service must not open billing.

### `TestRouterWithoutJWKSHasNoAuthenticatedSurface`

TestRouterWithoutJWKSHasNoAuthenticatedSurface pins the fail-closed contract: with no way to verify gateway tokens, /v1/billing must not exist at all rather than serve unauthenticated.

### `TestServeDrainsOnContextCancel`

TestServeDrainsOnContextCancel pins the graceful-shutdown path: serve returns cleanly once the process context is cancelled.

## subjectstatus_test.go

GET /internal/v1/subjects/{id}/status, over the real store

The transport tests below run against Postgres rather than the fake store, and the reason is what is actually being tested: this route's contract is a WIRE SHAPE that another service's client is already written against, and the fake store can only prove that this package copies its own structs faithfully. What has to hold is that a real wallet, read through the real query and rendered through the real DTO, produces a body core's decoder accepts and admits on.

Every test skips without a DSN, on the same contract the rest of the suite uses, so `go test ./...` still needs no infrastructure.

### `canonicalAmount`

canonicalAmount is what core requires of every money field on this wire: a decimal STRING rendered at the 12-digit canonical scale.

It is a regex rather than a round trip through this service's own money type on purpose. The property being tested is that the BYTES core receives are parseable and canonical; re-rendering them with the producer's formatter would prove only that the producer agrees with itself.

### `peerActivationModes`

peerActivationModes is a LITERAL COPY of the mode set core's decoder accepts (billingattempt.Mode), not a call into this service's own ActivationState.Valid().

Checking the wire against the producer's own predicate proves only that the producer agrees with itself: if this service learned a sixth mode and started emitting it, that check would keep passing while core failed the read closed on a value its build does not know. A literal copy fails instead, which is the point at which somebody has to go and add the mode on the other side too.

### `peerClockSkew`

peerClockSkew and peerLeaseCeiling are core's defaults, restated here for the same reason — the assertions below are about what the PEER accepts.

### `statusHarness`

statusHarness is one throwaway schema, a store over it and the real router.

### `newStatusHarness`

- `now:    time.Now().UTC().Truncate(time.Second),`: Pinned, and ANCHORED to the wall clock rather than to a fixed date: the assertions below compare the issued expiries against `now`, and a fixed anchor would make every one of them measure the offset from today instead of the behaviour.
- `router, err := NewRouter(ctx, Config{`: The PRODUCTION constructor, so the route's mounting, its middleware and its fail-closed gating are exercised rather than reassembled by the test. The handler therefore samples the wall clock while the store samples the pinned one; the two differ by the test's own runtime, which is why every expiry assertion below is an INEQUALITY against a bound rather than an equality against an instant.

### `statusBody`

statusBody is the wire shape core decodes, transcribed from the contract rather than from this package's DTO on purpose: a test that reuses the producer's struct proves only that the producer agrees with itself.

### `statusBody.Status`

- `` BillingSubjectID string     `json:"billing_subject_id"` ``: AZ-32 puts the subject ON THE LEASE. Transcribed here because the lease is a value core retains and re-checks later (AZ-33), so it outlives this envelope — and once detached, a lease with no subject is bound only by whatever key its holder filed it under.

### `TestSubjectStatusAnswersTheContractShape`

TestSubjectStatusAnswersTheContractShape is the contract test.

It applies, verbatim, the checks core's StatusClient and activation cache make on the answer. Each one is a REFUSAL on that side, so a body that fails any of them is a deployment where the paid path 503s or the free path never admits — and neither is visible from this side unless the peer's rules are asserted here.

- `if body.BillingSubjectID != subject {`: The answer must be ABOUT the subject that was asked about. Core refuses one that is not, because a misrouted answer is otherwise an authorization: org A's request answered with org B's OK status and epoch.
- `if !peerActivationModes[body.Activation.Mode] {`: The activation half. An unrecognised mode is failed closed by core, and a missing or already-past valid_until is refused rather than defaulted.
- `if body.Status == nil {`: The lease half (ADR-0001 §10).
- `if body.Status.BillingSubjectID != subject {`: AZ-32's lease shape names the subject ON THE LEASE. The envelope's own copy does not stand in for it: core retains the lease and re-checks it later (AZ-33), by which point the envelope is gone, and a lease that certifies OK for the wrong subject is free inference billed to nobody.
- `if body.Status.NotAfter.After(*body.Activation.ValidUntil) {`: AZ-35 as core evaluates it: an ABSOLUTE comparison against the entry.
- `span := body.Status.NotAfter.Sub(*body.Status.IssuedAt)`: …and the consumer's ceiling on the lease's own lifetime.
- `refreshAt := body.Activation.ValidUntil.Add(-peerClockSkew)`: THE FREE PATH HAS NO HOLE. Core serves the lease out of the same cache entry it caches activation in and refreshes that entry at `valid_until − skew`, so a lease that expires before then leaves every free request in between refused 503 with a healthy billing service. This is the assertion that catches a sub-second truncation mismatch as well as a misconfigured pair.
- `if body.Status.IssuedAt.After(h.now.Add(time.Second)) {`: The lease is issued at or before the instant the snapshot was read, never after it: it certifies a state, and a certificate stamped later than the state it describes is one a stale replica cannot recognise as stale.
- `for name, amount := range map[string]string{`: Every amount is a DECIMAL STRING at the canonical scale, never a JSON number: core parses them with a decimal decoder and a float money value is a rounding error waiting for a large enough figure.

### `TestSubjectStatusIsNeverCached`

TestSubjectStatusIsNeverCached pins the response header.

The body carries an authority-issued expiry and a lease bound to an instant, so a copy served from an intermediary after either has passed is exactly the stale entry two-phase activation exists to make impossible.

### `TestSubjectStatusIsBehindTheServiceToken`

TestSubjectStatusIsBehindTheServiceToken pins that the route is on the cluster-private surface and behind the same credential as the money API. The answer names an org's balance, its freeze state and its enrolment.

### `TestSubjectStatusRefusesAnUnprovisionedSubjectWith503`

TestSubjectStatusRefusesAnUnprovisionedSubjectWith503 pins the row of the contract table that is easiest to get wrong.

404 is the tempting answer — "no wallet, so not enrolled, so proceed unbilled" — and it is exactly the reasoning that un-bills an enforced org during a routing mistake. Enrolment is the ACTIVATION STATE, and billing has none to report. Authorize already answers 503 here, and a status read that were more permissive than the authorization it precedes would be the hole.

### `TestSubjectStatusRefusesAMalformedSubject`

TestSubjectStatusRefusesAMalformedSubject pins BS-2 at the boundary. Core path-escapes the value because it comes out of a database column, and billing validates the shape for the same reason: a subject id billing does not recognise is a payer it cannot attribute money to.

### `TestSubjectStatusReportsFreezeAndDebtWithTheirEpoch`

TestSubjectStatusReportsFreezeAndDebtWithTheirEpoch walks the two states that make a free refusal SPECIFIC instead of opaque, and pins that the epoch moves with them.

### `TestAuthorizationResponseCarriesItsCurrency`

TestAuthorizationResponseCarriesItsCurrency is the second blocker, on the wire.

Core reads `currency` off the top level of the authorization response and FAILS CLOSED without it: an amount with no currency is not a money value, and a hold denominated in something else does not bound the request at all. The REPLAY half is asserted too, because AZ-12 makes a retry answer with the stored result and core validates that answer exactly like the first one.

- `if out.Reserved != "3.000000000000" {`: Core requires the granted ceiling to be canonically rendered AND exactly equal to what it asked for: a non-canonical rendering makes the peer's own retry compare DIVERGENT (§6 compares operations as strings), and a non-positive one bounds nothing (AZ-27).

## webhook_test.go

### `webhookRouter`

webhookRouter mounts the webhook handler alone, with no identity middleware — which is the production shape and therefore the shape the security properties below must hold in.

`Service` is nil on purpose for the tests that must never reach it. Every one of them asserts that the request is refused BEFORE ingestion, so a nil-pointer panic would be a test failure that says "this path reached the service", which is exactly the information wanted.

### `testStripeWebhookAPI`

testStripeWebhookAPI is a webhook handler over a test-band Stripe adapter holding `secret`, with no service behind it.

### `TestWebhookRefusesAnUnsignedRequest`

TestWebhookRefusesAnUnsignedRequest pins that the signature is the ONLY authenticator on this route, and that a failure is terse.

The reason is never echoed: a prober must learn nothing about the secret or the tolerance window from the response body.

- `for _, leak := range []string{"tolerance", "expected", "whsec"} {`: The refusal must not leak WHY. A body mentioning the tolerance, the expected signature or the secret would be free information about a route anyone can reach.

### `TestWebhookRefusesABandMismatchWith400`

TestWebhookRefusesABandMismatchWith400 pins the per-event livemode guard, its ORDER, and its status code.

It is 400 rather than 5xx because the event will never be applicable to this deployment: a 5xx would make Stripe retry it for days. And it runs AFTER the signature, which the "unsigned live event" case below asserts — an unsigned caller must get the same generic signature refusal, so it cannot probe which band this deployment is in.

- `w := httptest.NewRecorder()`: A correctly SIGNED live-mode event against a test-band deployment.
- `w = httptest.NewRecorder()`: The same event UNSIGNED must be indistinguishable from any other unsigned request, so the band cannot be probed.

### `TestWebhookRefusesAnOversizedBody`

TestWebhookRefusesAnOversizedBody pins the bound and the reason it is explicit.

A body that exactly fills the limit was probably TRUNCATED, and a truncated body cannot verify anyway — so refusing it as too-large means the log says "raise the limit" instead of sending an operator hunting for a key mismatch.

### `TestVerifyEventToleratesAnAPIVersionSkew`

TestVerifyEventToleratesAnAPIVersionSkew pins the decision that IgnoreAPIVersionMismatch encodes.

The SDK's DEFAULT rejects any event whose `api_version` differs from the version it pins. A Stripe account's API version moves independently of our dependency graph, so that default turns routine skew into a rejection on EVERY delivery — Stripe then retries for days and the money never lands. The signature is still fully verified either way.

- `if _, err := stripegw.VerifyEvent(payload, "t=1,v1=deadbeef", testWebhookSecret); err == nil {`: And the same payload with a BAD signature is still refused, so the tolerance is scoped to the version comparison alone.

### `TestVerifyEventRefusesAnEmptySecret`

TestVerifyEventRefusesAnEmptySecret pins the assertion behind presence-gates-mounting.

The route is not mounted without a secret, so this is unreachable in production — but "verify with an empty secret" is one refactor away from accepting anything, so the verifier refuses it outright rather than trusting the mount condition to stay correct.

### `signStripePayload`

signStripePayload builds a `Stripe-Signature` header the way Stripe does — `t=<unix>,v1=<hex HMAC-SHA256(secret, "<unix>.<payload>")>` — without importing the SDK: the SDK is fenced to the adapter package (B3), tests included, and the signature scheme is three lines.
