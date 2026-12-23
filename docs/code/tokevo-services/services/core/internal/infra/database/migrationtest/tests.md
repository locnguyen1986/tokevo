# tokevo-services/services/core/internal/infra/database/migrationtest: tests

## agent_identity_analytics_test.go

### `TestAgentIdentityAcrossAnalytics`

TestAgentIdentityAcrossAnalytics drives an organization's agent (a service-account backing principal) through every per-member surface against a real schema: usage analytics, the scoped member list, the BYOK split, the monthly report, a budget breakdown and the directory stats name it and mark it as an agent (never as a nameless person), and Insights leave it out.

- `` `INSERT INTO users (id, issuer, subject, auth_provider, name) VALUES (50, 'tokevo-gateway', '50', 'service_... ``: Mirrored before the name claim existed: named by its sa_… id.
- `users := userrepo.NewUserGormRepository(gdb)`: The agent's next request renames its row; a person's row is never touched by the same call.

## baseline_test.go

000001_baseline is the squash of the former 000001..000158 chain. These tests pin what a fresh install must look like; the behaviour of the individual guards (billing state machine, outbox, sealed rows, budgets, capture, guardrails, member disable) is covered by the suites that run against it.

### `TestBaseline_FreshInstall`

- `h.MigrateTo(t, baselineVersion)`: Idempotent: a second Up is a no-change, not an error or a re-apply.
- `` require.EqualValues(t, 112, h.QueryInt(t, ` ``: 111 tables + the migrate driver's own schema_migrations (partitions excluded).

### `TestBaseline_SeedData`

- `` require.EqualValues(t, 14, h.QueryInt(t, `SELECT count(*) FROM billing_attempt_transitions`)) ``: Billing-attempt edge table the state machine reads.
- `` require.EqualValues(t, 1, h.QueryInt(t, ` ``: The in-house tokevo-1-preview provider/model with its editable rate.
- `` h.Exec(t, `INSERT INTO providers (public_id, display_name, kind) VALUES ('prov_after_seed', 'After', 'custo... ``: Serial sequences continue after the explicit seed ids.

### `TestBaseline_TokenUsagePartitioning`

- `` require.EqualValues(t, 2, h.QueryInt(t, ` ``: The current and the next UTC month, so the online sweep has somewhere to extend from.
- `for _, name := range []string{"uq_token_usage_execution_id", "uq_token_usage_otlp_request_id", "uq_token_us...`: Source-scoped dedup guards survive; the cross-funnel index must not exist.
- `` h.Exec(t, `SELECT ensure_usage_partition(date_trunc('month', now() AT TIME ZONE 'UTC') + interval '5 months... ``: The maintenance function can extend the set without a conversion.

### `TestBaseline_RemovedObjectsAreAbsent`

The objects the removed PM/chat/wiki surface left behind (old migration

000158. and the pgvector extension (old 000001/000141) must not exist.

- `` require.True(t, h.QueryInt(t, ` ``: The member trigger 158 kept must still be there.
- `` require.EqualValues(t, 0, h.QueryInt(t, ` ``: pgvector is unused: nothing in the schema may need it.

## billing_attempt_repo_test.go

### `repoHarness`

repoHarness wires the real Postgres repository against the migrated schema.

The concurrency properties this file tests are not expressible against an in-memory fake: FOR UPDATE, unique-constraint aborts and statement-level atomicity are all properties of the database, and a fake that modelled them would just be a worse Postgres.

- `h.MigrateTo(t, baselineVersion)`: The newest billing migration, so the repository is always exercised against the schema it will actually run on — the parent-state trigger and one-in-flight-child index, the provider-call identity, the provider-call lease, and the settlement columns.

  IT HAS TO MOVE WITH EVERY MIGRATION THAT TOUCHES THESE TABLES. Pinning it to an older version is what makes the tests pass while the repository writes a column production has and the test schema does not — a green suite over a schema nothing runs on. The baseline carries the settlement columns this repository writes, including usage_user_id.

### `TestAppendProvider_SerialisesSequentialFallbacks`

TestAppendProvider_SerialisesSequentialFallbacks is the reason AppendProvider locks the parent attempt.

Computing MAX(child_seq)+1 inside the INSERT is atomic per statement but not serialised across transactions: two appends can both read the same maximum and the second loses to uq_billing_attempt_providers_seq. That is not a retryable nuisance — a unique violation aborts the whole Postgres transaction, so the caller cannot loop — and the child that lost carries the provider request id, the pricing snapshot and the billability evidence for a provider that WAS contacted. AT-39 makes a customer charge require durable evidence attributable to the serving provider, so losing that child turns a real provider cost into an evidence-free release.

The fallbacks are SEQUENTIAL here — resolve, then append the successor — and that is not a weakening of the test. It is what AT-13 describes: a fallback succeeds a finished interaction. Six SIMULTANEOUS in-flight children are the duplication the schema forbids outright, and the test below asserts that instead.

- `require.NoError(t, repo.RecordProviderOutcome(ctx, billingattempt.ProviderOutcome{`: Resolve it, so the next append is a lawful successor rather than a second simultaneous interaction.

### `TestAppendProvider_RefusesASecondSimultaneousInteraction`

TestAppendProvider_RefusesASecondSimultaneousInteraction runs at the layer where it cannot be argued with.

A DISPATCHING child means "a provider call was issued and its outcome is unknown". Two of them means either two simultaneous calls under one credit authorization — which v1 does not have, since AT-13's fallback SUCCEEDS a resolved child and the single authorization covers the route-plan maximum — or, far more likely, a retry that minted a second identity for one call. That is the case that costs money: provider_request_key exists so a provider honouring request idempotency cannot bill the generation twice, and a second key throws exactly that away.

Six concurrent appenders, exactly one winner. Concurrency is the point: the exclusion has to be the DATABASE's, because two processes cannot agree with each other in Go.

### `TestClaimStaleProviderCall_HasExactlyOneWinner`

TestClaimStaleProviderCall_HasExactlyOneWinner runs against the real predicate.

Resuming an unresolved provider call used to be a read: the caller compared the child's age, decided no live caller could still own it, and returned its committed request key. Two retriers past the bound therefore both decided they had won — and the schema's unique index cannot stop them, because neither APPENDS anything. The exclusion has to be a WHERE clause, so this test is against Postgres rather than a fake: six concurrent takeovers, one winner.

- `expired := opened.Add(-time.Minute)`: The opening caller's lease, already expired: every retrier below is entitled to try, which is the only arrangement in which a read-then-act loses.
- `kids, err := repo.ListProviders(ctx, a.ExecutionID)`: The winner refreshed the lease, which is what refuses everyone else — now and for another full bound.
- `_, ok, err := repo.ClaimStaleProviderCall(ctx, billingattempt.ProviderCallClaim{`: And nobody may take it over again while that lease is live.

### `TestClaimStaleProviderCall_RefusesWhatIsNotResumable`

TestClaimStaleProviderCall_RefusesWhatIsNotResumable covers the rest of the predicate. Every clause is there because resuming under it would attribute one provider's interaction to another, or resurrect an interaction whose outcome is already recorded.

- `open := func(t *testing.T, withKey bool) *billingattempt.Attempt {`: open appends an already-expired DISPATCHING child and returns the attempt.

### `TestAppendProvider_ValidatesTheLockedParentState`

TestAppendProvider_ValidatesTheLockedParentState is the other half of finding 1: AppendProvider locked the parent and never looked at it, so a child could be appended to an attempt in any state at all.

Both layers are asserted, because they fail for different reasons and a future writer will only meet one of them: the repository's own check gives a readable state conflict, and the trigger is what a repair command or a second service cannot route around.

- `for _, state := range []billingcontract.AttemptState{`: Refused: every state where a provider call is either unauthorised or already accounted for.
- `billingcontract.AttemptLimitReserved,`: no admission: unmetered spend
- `billingcontract.AttemptUncertain,`: the finalizer is resolving from evidence
- `billingcontract.AttemptSettling,`: owned by a fence holder (AT-I11)
- `for _, state := range []billingcontract.AttemptState{`: Allowed: the states from which a provider call may be issued or resumed.
- `a := seedRepoAttempt(t, repo, uow)`: And the trigger holds against a writer that never goes through the repository at all.

### `TestAppendProvider_RefusesOutsideATransaction`

TestAppendProvider_RefusesOutsideATransaction. The FOR UPDATE lock is only meaningful inside a transaction — outside one it is taken and released by the same statement — so degrading silently would lose the serialisation the test above depends on, without anything failing to say so.

### `TestAppendProvider_RefusesAnOrphanChild`

TestAppendProvider_RefusesAnOrphanChild: without a parent the insert would fail on the foreign key anyway; reporting ErrNotFound distinguishes "the attempt is gone" from a constraint name.

### `TestClaimOneForCompensation_IsMutuallyExclusiveWithDispatch`

TestClaimOneForCompensation_IsMutuallyExclusiveWithDispatch runs against the real predicates.

The synchronous compensation paths read the state and then called billing, so a dispatcher could win ADMITTED -> DISPATCHING between the read and the release. The fix is a claim on the SAME row the dispatch transition updates, so Postgres serialises the two and exactly one wins. Asserting it here rather than only against a fake matters because the exclusion IS the two WHERE clauses.

- `row, claimed, err := repo.ClaimOneForCompensation(ctx, a.ExecutionID, claim("handler-1", time.Now()))`: NO age floor applies: this claim is taken by the worker that already owns the attempt, so a seconds-old admission is claimable — unlike the batch claim, which is speculatively picking rows that MIGHT be abandoned.
- `row, claimed, err = repo.ClaimOneForCompensation(ctx, a.ExecutionID,`: Re-claiming is write-once on both the instant and the owner, so a second compensator cannot erase the identity of one stuck mid-cancel.

### `TestApply_IsConditionalAndIdempotentAgainstPostgres`

TestApply_IsConditionalAndIdempotentAgainstPostgres exercises the three outcomes of the conditional transition against the real triggers, which is where the edge set and the terminal-state rule actually live.

- `out, err = repo.Apply(ctx, billingattempt.Transition{`: Idempotent: the same step again is a no-op, which is what makes every saga step safely retryable after a crash.
- `_, err = repo.Apply(ctx, billingattempt.Transition{`: A transition from a state the row is not in is a conflict, not a silent no-op: the caller's view of the world is wrong and it must not proceed.
- `raised := decimal.RequireFromString("999.000000000000")`: AT-12: the ceiling is frozen at admission. The database trigger is what enforces it, and the repository surfaces the failure rather than masking it.

### `TestApply_ReportsFenceLostBeforeAlreadyAtTarget`

TestApply_ReportsFenceLostBeforeAlreadyAtTarget pins the classification order.

A fenced-out worker MUST abort without retrying (AT-24). Reporting "already at target" invites the opposite — the caller reads it as success and carries on issuing writes under a token it no longer holds. The window is real because the re-read is a second statement: between the failed UPDATE and it, the winning worker can have moved the row to exactly this target.

- `StaleAfter: &dispatchStale,`: stale_after, because the schema makes it a CHECK on every post-dispatch state.
- `claimed, err := repo.ClaimFence(ctx, billingattempt.FenceClaim{`: A finalizer claims the fence at token 5.
- `later := time.Now().Add(2 * time.Minute)`: Another worker steals it at 6 and drives the row to UNCERTAIN. worker-1's lease has expired by this later "now", so worker-2 may take over with a strictly higher token (AT-23).
- `_, err = repo.Apply(ctx, billingattempt.Transition{`: worker-2 drives the row to the state worker-1 was about to write, through a legal edge (forcing the column would trip the transition trigger).
- `held := int64(5)`: The evicted worker now attempts the transition it was going to make, under its stale token, to the state the row has ALREADY reached. State-first classification would answer "already at target" and let it carry on.

### `TestClaimFence_HonoursTheADRPredicate`

TestClaimFence_HonoursTheADRPredicate covers AT-23 against the real table, including AT-23a's requirement that SETTLING be claimable — excluding it made crash point K11 unrecoverable, leaving the attempt in SETTLING forever with a dead owner and the customer's credit held.

- `claimed, err = repo.ClaimFence(ctx, billingattempt.FenceClaim{`: A live lease blocks a second claim.
- `later := time.Now().Add(2 * time.Minute)`: And once it expires, the token must still strictly increase: a claim at the CURRENT token would let a superseded worker become current again, which is the exact failure the fence exists to stop.
- `claimed, err = repo.ClaimFence(ctx, billingattempt.FenceClaim{`: A higher token after expiry does win — otherwise K11 would be unrecoverable and the attempt would hold credit forever.
- `for _, state := range []billingcontract.AttemptState{`: The pre-dispatch states are NOT claimable: there is no provider work to finalize (AT-23b).

### `walkTo`

walkTo drives an attempt from its birth state to target through LEGAL edges only. Forcing the column instead trips the schema's transition trigger — which is the trigger working — so the test walks, and the walk itself proves the claimable set is reachable.

- `staleAfter := time.Now().UTC().Add(11 * time.Minute)`: The DISPATCHING edge carries stale_after, exactly as Coordinator.markDispatching writes it (`now + max_request_duration + clock_skew`). It is not decoration here: the schema makes it a CHECK on every post-dispatch state, because a post-dispatch row without one is invisible to both the reaper and the finalizer — an invisible, permanently held customer credit. A test helper that skipped it would be writing a row the real coordinator cannot produce.

## billing_breaker_repo_test.go

### `breakerRepo`

breakerRepo builds the AZ-29 breaker repository against a live Postgres at the newest billing migration, so the repository is exercised against the schema it will actually run on — including the schema's write-once trigger and CHECKs.

- `gdb, err := gorm.Open(postgres.Open(BoundDSN(t)), &gorm.Config{})`: The search_path goes in the DSN, not in a SET statement: gorm pools connections, so a SET on one does not bind the others and an unqualified table name would resolve differently depending on which connection served the query.

### `nowUTC`

nowUTC is the instant the repository is handed. UTC because the column is timestamptz and comparing a local-zone value against a stored one is a source of test flakiness that has nothing to do with the code under test.

### `TestBreakerRepo_TripIsIdempotentOnTheKeyAndAccumulates`

TestBreakerRepo_TripIsIdempotentOnTheKeyAndAccumulates.

The UPSERT is ONE statement, and that is not a micro-optimisation: two settlements can exceed their ceilings on the same triple concurrently, and a read-then-write would have both read overages=3, both write 4, and lose one — understating how bad a mispricing is, in the counter an operator uses to judge urgency.

### `TestBreakerRepo_GetAndListReflectTheLiveState`

- `cleared, err = repo.Clear(ctx, k, nowUTC(), "ops@example.com")`: Clearing again reports false rather than pretending: an operator who cleared the wrong triple needs to be told.

### `TestBreakerRepo_ANewOverageRetripsAClearedRow`

TestBreakerRepo_ANewOverageRetripsAClearedRow. A new overage after a review means the review's conclusion was wrong, or the mispricing came back — and it is the only lawful way to re-arm.

### `TestBreakerRepo_RefusesAPartialKeyAndANonPositiveExcess`

TestBreakerRepo_RefusesAPartialKeyAndANonPositiveExcess. Both refusals are AZ-28j/ErrIncompleteKey enforced at the repository boundary as well as in the domain, because a repair command reaches the repository.

## billing_charge_repo_test.go

The charge outbox, against a real Postgres

The properties this file tests are not expressible against an in-memory fake. FOR UPDATE SKIP LOCKED, statement-level atomicity of the claim, and a fenced UPDATE matching zero rows are all properties of the DATABASE, and a fake that modelled them would just be a worse Postgres — one that agreed with whatever the test expected.

### `chargeHarness`

chargeHarness wires the real repositories against the migrated schema.

- `gdb, err := gorm.Open(postgres.Open(BoundDSN(t)), &gorm.Config{})`: The search_path goes in the DSN rather than in a SET statement: gorm pools connections, so a SET on one does not bind the others and an unqualified table name would resolve differently depending on which connection served the query.

### `seedSettledAttempt`

seedSettledAttempt inserts an attempt and drives it to SETTLED, which is the only state a resolution envelope legitimately hangs off.

### `TestChargeOutbox_AppendRoundTripsTheEnvelopeExactly`

TestChargeOutbox_AppendRoundTripsTheEnvelopeExactly.

The envelope is the unit of immutability (AT-19a/AT-I11a), so the bytes that come back have to be the bytes that went in — a round trip that reordered or dropped a field would make a redelivery divergent from the first send.

- `err = uow.Within(ctx, func(ctx context.Context) error { return outbox.Append(ctx, row) })`: AT-I11: a second envelope for the same attempt is a writer that LOST, not a broken database, so it surfaces as the sentinel the settle transaction knows.

### `TestChargeOutbox_TwoConcurrentClaimsNeverOverlap`

TestChargeOutbox_TwoConcurrentClaimsNeverOverlap is why ClaimBatch is one statement with FOR UPDATE SKIP LOCKED plus an UPDATE ... RETURNING.

SKIP LOCKED alone serialises one PASS, and the pass ends when the transaction commits — so two replicas whose passes do not overlap would both pick up the same row and both send it. The claim is what makes the exclusion outlive the transaction; the generation bump is what fences the loser's write.

### `TestChargeOutbox_AFencedWriteMatchesZeroRows`

TestChargeOutbox_AFencedWriteMatchesZeroRows.

A worker whose lease expired and was re-claimed cannot prove its own send is the one that landed. Marking the row delivered would tell the reconciler a message landed that this worker cannot prove landed — and the reconciler is the thing that would otherwise have caught the loss.

- `later := now.Add(2 * time.Second)`: The lease expires and worker B re-claims.
- `ok, err := outbox.MarkDelivered(ctx, a.ExecutionID, second[0].ClaimGeneration, later)`: The CURRENT holder's write lands.

### `TestChargeOutbox_ADeliveredRowIsTerminal`

TestChargeOutbox_ADeliveredRowIsTerminal.

Delivery is terminal because a delivered row that went back to pending would send a second CAPTURE for one settlement.

- `ok, err = outbox.MarkDelivered(ctx, a.ExecutionID, batch[0].ClaimGeneration, now)`: A second delivery under the same generation matches nothing: the predicate includes `dispatched_at IS NULL`, so re-delivering is not merely idempotent — it is refused, which is what makes the count of deliveries meaningful.
- `again, err := outbox.ClaimBatch(ctx, "worker-A", now.Add(time.Hour),`: And it is no longer claimable, so no pass re-sends it.
- `pending, err := outbox.PendingCount(ctx)`: A delivered row is not pending, so it leaves the lag SLO.

### `TestChargeOutbox_DeadLetterAndRedriveRoundTrip`

TestChargeOutbox_DeadLetterAndRedriveRoundTrip is the operator path back.

- `none, err := outbox.ClaimBatch(ctx, "worker-A", now.Add(time.Hour), now.Add(2*time.Hour), 10)`: A parked row is NOT claimable: the dispatcher must not keep retrying it, or the page that fired on entry would fire on every pass.
- `pending, err := outbox.PendingCount(ctx)`: It IS still counted as pending money, because it is money owed.

### `TestChargeOutbox_TheLagSLOSeesBothNumbers`

TestChargeOutbox_TheLagSLOSeesBothNumbers.

A backlog of many young rows is a throughput problem; one old row is a stuck resolution. An alert that can only see the first will not fire on the second.

- `oldRow.NextAttemptAt = now.Add(time.Hour)`: Not due for another hour, so a pass would not pick it up — which is exactly the row an age-based alert has to see.

### `TestChargeOutbox_AnUndecodableStoredEnvelopeIsParkedRatherThanSkipped`

TestChargeOutbox_AnUndecodableStoredEnvelopeIsParkedRatherThanSkipped.

A row whose envelope will not decode is a money message nobody can send. Skipping it would leave the hold standing with nothing in any log and a batch that quietly shrank; parking it puts it where a human looks.

- `` require.NoError(t, gdb.Exec(`ALTER TABLE billing_charge_outbox DISABLE TRIGGER trg_billing_charge_outbox_en... ``: The envelope column is immutable by trigger, so the only way to produce this state is a row written by a FUTURE build — which is exactly the case the guard exists for. It is simulated by disabling the trigger for one statement.
- `dlq, err := outbox.DeadLetterCount(ctx)`: It was PARKED rather than skipped, so it is in the DLQ where a human looks instead of quietly missing from a batch.
- `row, err := outbox.Get(ctx, a.ExecutionID)`: And Get REPORTS the decode failure rather than returning a half-built row a caller could send.

## billing_generation_repo_test.go

The generation read, against a real Postgres

This query is four tables, two OUTER joins and a LATERAL pick, and none of that is expressible against an in-memory fake — a fake would agree with whatever the test expected. What is actually under test:

1. THE SCOPE IS IN THE WHERE CLAUSE. A foreign subject's generation is not returned, and the test proves it by seeding one and asking for it.
2. The OUTER joins hold. An attempt with no settlement and no usage row still resolves, as `pending`, with no charge.
3. The LATERAL pick names the SERVING provider after a fallback, not the highest child_seq and not the first.
4. A request billing never admitted — no attempt row at all — is still reachable, scoped by the numeric organization id.
5. The correlation search returns a LIST, newest first, bounded.

### `seedGenerationAttempt`

seedGenerationAttempt inserts a freshly admitted attempt with the default ceiling.

### `seedGenerationAttemptWithCeiling`

seedGenerationAttemptWithCeiling inserts an attempt whose authorized amount the caller chooses.

The ceiling is a parameter because AT-12 freezes it at admission and migration the schema's trigger refuses to change it once non-NULL, so a test that needs a CAPPED capture — rated above the ceiling, which is the case where `rated_cost` and `total_cost` diverge — has to name it here rather than adjust it later.

### `advance`

advance walks an attempt through the legal edges to the target state.

The per-edge extras are the ones the repository requires on those specific edges — the ceiling is frozen on ADMITTED (AT-12), the two clocks start on DISPATCHING (AT-9, AT-34), first contact is stamped with PROVIDER_ACCEPTED, and SETTLED needs a positive fence token (AT-19). Passing them anywhere else is a caller error the repository refuses, which is why this is a switch and not a single literal.

- `}`: the remaining states need no extra transition fields

### `TestGenerationReadIsScopedToTheSubject`

- `foreign, err := gens.Get(ctx, scope, theirs.ExecutionID)`: 1. THE SCOPE IS IN THE WHERE CLAUSE.

### `TestGenerationReadJoinsTheSettlementAndTheUsageRow`

- `charge := decimal.RequireFromString("0.001234567891")`: A CAPPED CAPTURE: the rated cost exceeded the ceiling, so AT-28d makes the charge exactly the ceiling and books the excess as REALIZED platform loss. It is the interesting case for this endpoint, because it is the one where `rated_cost` and `total_cost` are different numbers — and publishing the larger one as the charge is the specific mistake AT-27 exists to prevent.
- `advance(t, attempts, a,`: THE PROVIDER CHILDREN GO ON BEFORE THE ATTEMPT SETTLES. The schema refuses a child appended to a SETTLED attempt — a child records a provider call, and one appended afterwards is an interaction the settlement either never accounted for or has already closed (AT-13, AT-15). Seeding them in the legal window is not test ceremony; it is the production ordering.
- `` require.NoError(t, gdb.Exec(` ``: A FAILED primary, a BILLABLE fallback, and a LATER failure — so "highest child_seq" and "the one that served" disagree, which is the whole point of the LATERAL pick.
- `stored, err := attempts.Get(ctx, a.ExecutionID)`: The latency span is derived from the timestamp the PROVIDER_ACCEPTED transition actually stamped, read back rather than assumed: the endpoint reports provider-first-contact to settlement, and a test that invented both ends would not be measuring the same thing the query does.
- `if err := resolutions.Insert(txCtx, billingsettle.Resolution{`: THE RESOLUTION FIRST, THEN THE USAGE ROW — the order the real settle transaction uses, and the only order that satisfies both guards. The seal check is SYNCHRONOUS (a sealed row must already have a matching resolution carrying the same charge), while the resolution's "exactly one sealed usage row" check is DEFERRED to commit. Writing them the other way round fails the first; writing them in separate transactions fails the second.
- `RatedActual:      rated,`: NO evidence kind on a CAPTURE. AT-19c makes it required on a RELEASE and omittable on a capture — whose figure IS its evidence — and the schema enforces the omission, so stating one here is refused.
- `require.Equal(t, "serving-provider", got.ServingProvider)`: 3. THE LATERAL PICK NAMES THE SERVING PROVIDER, not child 0 and not child 2.

### `TestAnUnbilledGenerationIsReachableByOrganization`

TestAnUnbilledGenerationIsReachableByOrganization is property 4. Every generation on a DISABLED deployment has no attempt row at all, and scoping only by the subject string would make all of them invisible to their own customer.

- `foreign, err := gens.Get(ctx, billinggeneration.Scope{OrganizationID: 1}, execID)`: And it is scoped: another org cannot read it.

### `TestAForeignAttemptIsNotReachableThroughTheUsageRow`

TestAForeignAttemptIsNotReachableThroughTheUsageRow is the tenancy boundary the usage-only fallback could have opened.

The fallback exists for a generation billing never admitted, and it is reached whenever the subject-scoped query finds nothing — WHICH INCLUDES THE CASE WHERE THE ATTEMPT EXISTS AND BELONGS TO SOMEBODY ELSE. Scoping it on `token_usage.organization_id` alone would then hand the caller another subject's generation, because that column is filled by a sole-membership lookup and by producers that resolve it separately from the billing subject: the two are not guaranteed to agree, and a tenancy boundary may not rest on their agreeing.

So the fallback requires that NO attempt exists, and this test seeds exactly the disagreement: a foreign subject's attempt beside a usage row carrying the caller's organization id.

- `got, err := gens.Get(ctx, billinggeneration.Scope{`: The caller's own subject, and the organization id the usage row carries.
- `got, err = gens.Get(ctx, billinggeneration.Scope{OrganizationID: uint(genOrgID)},`: And with no subject at all — the shape a caller has before enrolment — the answer is the same.

### `TestListByClientRequestIDIsScopedOrderedAndBounded`

- `seedGenerationAttempt(t, attempts, genOtherSubject, &crid, base.Add(2*time.Minute))`: Same correlation value, different subject: must not appear.
- `other := "something-else"`: Same subject, different correlation value: must not appear.
- `none, err := gens.ListByClientRequestID(ctx, billinggeneration.Scope{}, crid, 50)`: An empty scope matches nothing rather than everything.

### `TestACancelledAttemptReportsCancelled`

TestACancelledAttemptReportsCancelled — AT-8 makes CANCELLED a structural claim that no provider was contacted, which is a stronger statement than "not billed" and must not be collapsed into it.

### `TestAShadowGenerationPublishesNoCharge`

TestAShadowGenerationPublishesNoCharge is the case the endpoint's own invariant forbids and the repository nevertheless produced.

A SHADOW admission always resolves — `planShadow` writes a SHADOW_OBSERVATION row with `customer_charge = 0` — so `Resolution != nil` was true and the charge was copied. The result was a single object asserting both `billing_status: "not_billed"` and `total_cost: "0"`: two fields contradicting each other, and the zero is exactly the "claim rather than a silence" the DTO forbids. A structural zero is not a decided zero.

None of the sibling tests seeded this shape, which is why the contradiction survived: the settled test asserts a real charge, and the unbilled test has no attempt at all. This one has an attempt, a resolution, and no bill.

- `now := time.Now().UTC()`: Seeded SHADOW at INSERT, not updated afterwards: `admission_kind` is immutable in the database (AT-I8), and rightly so — an attempt that could change its admission kind after the fact could retroactively become billable. The guard refusing the UPDATE is the schema working.
- `ChargeEventID:    nil,`: NO charge_event_id. AT-3 makes it present if and only if the admission is CREDIT_AUTHORIZED — a shadow attempt authorises no charge, so it has no charge event to name.
- `AdmissionKind:   billingcontract.AdmissionShadow,`: SHADOW: observed, never debited, and authorising nothing.
- `AuthorizedAmount:        nil,`: NO ceiling either: AT-12 records one only for CREDIT_AUTHORIZED. A shadow attempt has nothing to be over, which is the same fact the settlement side relies on when it refuses to trip the overage breaker.
- `if err := resolutions.Insert(txCtx, billingsettle.Resolution{`: The resolution first, then its sealed usage row — AT-17/AT-30 require exactly one, and the ordering is the settle transaction's own.
- `AuthorizedAmount: zero,`: a shadow attempt authorises nothing
- `` return r.db.GetTx(txCtx).Exec(` ``: settled_at seals it. The charge column carries the structural zero — which is exactly the value the endpoint must NOT publish.

## billing_settlement_e2e_test.go

The settlement half, end to end, against a real Postgres

WHY THIS IS THE E2E AND NOT A LIVE BILLING SERVICE. `ee/services/billing` does not exist in this module: it is a separate Go module on a separate branch stack, so a test here cannot start it. What CAN be built faithfully is the half that matters for these invariants — the whole core-side transaction over real tables, with the peer replaced by a store-backed authorization the ADR-0001 protocol is driven against (see storeBackedBilling below). That is a fake of the TRANSPORT, not of the protocol: the state machine it applies is billingcontract's own, so a settlement that would be refused by the real peer is refused here too.

Everything else is real: the attempt repository, the resolution table with its CHECK constraints and immutability trigger, the token_usage insert with its three trigger-maintained rollups, the outbox with its claim and its fence, the dispatcher, and the reconciler reading it all back through four LEFT JOINs.

### `settlementStack`

settlementStack is every real component one settlement touches.

### `settlementStack.h`

h is kept so a test can derive the rollup buckets a raw seed cannot: the schema retired the AFTER INSERT triggers that used to make them.

### `storeBackedBilling`

storeBackedBilling is the peer, driven through the CONTRACT's own transition function rather than through a hand-written switch.

That is what makes it a fake of the transport and not of the protocol: AZ-22's fence precedence, AZ-13's divergence check and the idempotent redelivery of a stored result are all decided by billingcontract.TransitionAuthorization, so this peer refuses exactly what the real one refuses. A bespoke switch would agree with whatever the test expected.

### `storeBackedBilling.state`

state is the authorization as billing holds it, keyed on charge_event_id.

### `storeBackedBilling.fail`

fail makes the next N deliveries fail with a transport error, so the retry and dead-letter paths can be driven without a network.

### `peerAuthorization.applied`

applied is the envelope that resolved it, kept so a redelivery can be answered with the stored result rather than re-applied.

### `storeBackedBilling.authorize`

authorize is the B-side of admission: it is called by the test rather than by core, because C1's admission path is not what this file exercises.

### `storeBackedBilling.Resolve`

Resolve applies one envelope, or explains why it cannot.

EVERY DECISION COMES FROM billingcontract.TransitionAuthorization. That is what makes this a fake of the transport rather than of the protocol: AZ-22's fence precedence, AZ-13's divergence verdict and the idempotent stored-result answer are the contract's own table, so this peer refuses exactly what the real one refuses. A hand-written switch would agree with whatever the test expected, which is the failure mode a protocol fake exists to avoid.

- `return fmt.Errorf("the billing peer is unreachable")`: A TRANSPORT failure, which is emphatically not a statement about the message: it is the case retries exist for.
- `return b.answer(billingcontract.AuthorizationAbsent, op, billingcontract.PayloadNA, nil, e)`: No row at all. The contract answers this from AuthorizationAbsent, and the answer is a refusal rather than an invention.
- `if e.FenceToken < auth.fenceToken {`: AZ-22: FENCE PRECEDENCE IS EVALUATED FIRST, before any payload comparison. It is licensed to be first only because a lower fence proves a fenced-out writer rather than an artefact of re-derivation — which holds because AT-19a makes the envelope immutable, so nothing re-derives it.

### `storeBackedBilling.answer`

answer applies the contract's outcome, mutating the stored authorization only when the outcome says money moved.

- `if auth != nil {`: A 2xx. The state advances to whatever the table says, and the envelope is stored so a redelivery is answered with the stored result rather than applied twice.

### `peerRefusal`

peerRefusal is the peer's 4xx, classified for permanence the same way the real transport classifies it (infra/billing.permanentResolutionCodes).

fenced_out is deliberately NOT permanent: it means another worker holds a higher token, and the row this worker is holding will be superseded rather than needing a human.

### `noopLimits`

noopLimits stands in for the usage-limit service.

The reservation half is C0's and is covered by its own tests; what matters here is that the settler CALLS it inside the transaction, which the settler's unit tests assert. Wiring the real service would pull in policy and window tables that have nothing to do with the invariants under test.

### `breakerTripper`

breakerTripper adapts the real breaker, exactly as infra does.

### `usageWriter`

usageWriter is the real token_usage insert, joining the settle transaction.

### `usageWriter.Record`

- `CredentialSource: u.CredentialSource,`: Claude Pool attribution, exactly as infra/billing.SettlementUsageWriter copies it.

### `newSettlementStack`

- `h.MigrateTo(t, baselineVersion)`: LATEST, not a pinned version: the reconciler reads the schema's shortfall verb (B2) and the usage writer emits the v081 columns, so the stack has to be at least as new as both — and a stack pinned behind the schema the code was written for is how a repository change ships untested.

### `settlementStack.admit`

admit inserts an attempt and drives it to PROVIDER_ACCEPTED the way the saga does, so the settlement under test starts from a state the machine can reach.

- `for _, step := range []struct {`: ADMITTED, then DISPATCHING, then PROVIDER_ACCEPTED: the edges ADR-0002 §2 gives, walked rather than short-circuited, so the trigger that enforces the edge set is exercised too.
- `stale := s.clock.Now().Add(11 * time.Minute)`: stale_after, exactly as Coordinator.markDispatching writes it. Migration the schema makes it a CHECK on every post-dispatch state, because a row without one is invisible to both the reaper and the finalizer — a permanently held customer credit no sweep will ever look at.

### `TestSettlementE2E_OneTransactionThenDeliveryThenAGreenReconciliation`

TestSettlementE2E_OneTransactionThenDeliveryThenAGreenReconciliation is the happy path, asserted through the tables rather than through the return values.

- `Usage: billingsettle.UsageRow{CredentialSource: e2eStr("pool"), PoolCredentialID: e2eInt64(3)},`: The Claude Pool attribution the producer stamped; it must reach the row.
- `settled, err := s.attempts.Get(ctx, a.ExecutionID)`: The attempt is SETTLED with a RAISED fence, and the three rows agree (AT-25).
- `var usageCount int64`: The usage row went through the REAL insert, so its three trigger-maintained rollups were updated with the customer charge and nothing else (AT-30).
- `var credSrc *string`: The credential attribution survived the settlement writer (the projection used to drop both columns on every credit-gated request).
- `report, err := s.reconciler.Check(ctx)`: Nothing has been DELIVERED yet. For the first minute the dispatcher may simply not have had its turn, so the row waits: no finding, and no watermark past it.
- `s.clock.at = s.clock.at.Add(2 * time.Minute)`: After that, reconciliation is RED on AT-19b — the settlement is committed on this side and unknown on the other, which is exactly the state the check exists to catch.
- `report, err = s.reconciler.Check(ctx)`: NOW reconciliation is green, and the watermark advances past the row.
- `report, err = s.reconciler.Check(ctx)`: And a second pass sees nothing, because the cursor moved.

### `TestSettlementE2E_APreC2AttemptCanStillSettle`

TestSettlementE2E_APreC2AttemptCanStillSettle is the upgrade path, against the real unique index that used to block it.

PR C1 shipped admission WITHOUT settlement: its producers wrote the token_usage row from a fire-and-forget goroutine and left the attempt at PROVIDER_ACCEPTED for C2 to resolve. So on the day C2 deploys, every one of those attempts already has a usage row carrying its execution id — and a plain INSERT hits the schema's unique index, rolls the whole settlement back, and does so on every finalizer pass FOREVER. The customer's credit is never released.

The settlement adopts the row instead: it corrects the cost to the customer charge (AT-30 — the legacy value is an analytics estimate) and leaves every other column as the handler wrote it, because the handler's own observation is better than anything a settlement can reconstruct afterwards.

- `` require.NoError(t, s.gdb.Exec(` ``: The row C1's goroutine wrote: real analytics content, an ESTIMATED cost, and no settlement behind it.
- `s.h.DeriveRollups(t)`: C1's producer wrote this row through the batch writer, which derives the buckets with it. The raw insert above cannot — the schema retired the triggers that used to — and the settlement's cost correction REFUSES a row whose 5-minute bucket is missing, so without this the test would assert on a shape production never produces.
- `var rows int64`: STILL EXACTLY ONE ROW. Two would double-count the cost in three trigger-maintained rollups that cannot be recomputed.
- `var cost decimal.Decimal`: The COST is corrected to the customer charge (AT-30)...
- `var userAgent *string`: ...and NOTHING ELSE IS. The handler's own observation of the request is better than the finalizer's reconstruction, so the adoption leaves it alone.
- `out, err := s.dispatcher.DispatchPending(ctx)`: And the settlement is complete: delivered, and reconciliation is green.

### `TestSettlementE2E_RedeliveryIsExactlyOnceInEffect`

TestSettlementE2E_RedeliveryIsExactlyOnceInEffect.

The dispatcher is at-least-once by construction: a crash between the peer's 2xx and MarkDelivered leaves the row claimable. What makes the CHARGE exactly-once is that the redelivered bytes are identical, so the peer answers with its stored result rather than applying a second capture.

- `row, err := s.outbox.Get(ctx, a.ExecutionID)`: The peer accepts, and core "crashes" before recording it: the delivery is simulated by driving the peer directly with the stored envelope, then leaving the row unmarked.
- `out, err := s.dispatcher.DispatchPending(ctx)`: The next pass redelivers the SAME bytes. The peer recognises them and answers with the stored result, so the authorization is captured ONCE.

### `TestSettlementE2E_ADeadLetteredResolutionKeepsReconciliationRedUntilRedriven`

TestSettlementE2E_ADeadLetteredResolutionKeepsReconciliationRedUntilRedriven.

A dead-lettered envelope is money owed: billing has not been told, so the customer's hold is still standing. The reconciler must keep saying so — and the audited redrive is the only path back.

- `s.peer.fail = 3`: Three transport failures with MaxAttempts 3 parks the row.
- `ops := billingsettle.NewOps(s.outbox, s.settle, s.uow, s.clock, zerolog.Nop())`: THE AUDITED REDRIVE. The audit and the requeue commit together.
- `report, err = s.reconciler.Check(ctx)`: The watermark never advanced past the broken row, so this pass re-examines it and finds it clean.

### `TestSettlementE2E_AShadowSettlementNeverReachesTheAuthorizationSurface`

TestSettlementE2E_AShadowSettlementNeverReachesTheAuthorizationSurface is AT-4 / AT-I10 / AT-22 through the real tables.

- `report, err := s.reconciler.Check(ctx)`: Reconciliation is GREEN with no envelope, because AT-I10 says there must not be one. A checker that demanded an envelope for every settlement would be red here forever and would be turned off.

### `TestSettlementE2E_ACappedCaptureTripsTheRealBreaker`

TestSettlementE2E_ACappedCaptureTripsTheRealBreaker.

The trip commits INSIDE the settle transaction, so this asserts the breaker row exists after the settlement — which is the property a crash between the two would break.

- `stored, err := s.settle.Get(ctx, a.ExecutionID)`: The customer was charged the CEILING and no more (AT-28d), with the excess booked as realized platform loss.

### `TestSettlementE2E_TheReconcilerGoesRedOnAHandBrokenRow`

TestSettlementE2E_TheReconcilerGoesRedOnAHandBrokenRow.

A reconciler that has only ever been seen green is a reconciler nobody knows works. These are the three breaks an operator would actually produce with SQL, and each has to be caught with its rule named.

- `withoutTrigger(t, s, "billing_settlement_resolutions",`: The resolution is immutable BY TRIGGER (AT-38), so producing this state at all requires suspending it — which is the point worth stating: the reconciler is a SECOND line of defence, and the first one already refuses the write. A test that could break the row without this would mean the trigger was not there.
- `withoutTrigger(t, s, "token_usage", "trg_token_usage_settled_is_sealed", func() {`: A settled usage row is part of the financial record and the database refuses to delete it. Producing this state therefore needs the guard suspended — which is the same point the resolution and attempt cases make: the reconciler is a SECOND line of defence, for rows that arrive without going through a writer.
- `require.NoError(t, s.gdb.Exec(`: The unique index refuses a duplicate execution_id, which is the point — so the only way to produce this state is to disable it, and doing so here proves the reconciler is a SECOND line of defence rather than the only one.
- `withoutTrigger(t, s, "token_usage_5min", "trg_token_usage_5min_no_delete", func() {`: The fold trigger put the charge in the bucket at commit; taking it back out is what a lost fold looks like from the reconciler's side (B2). The bucket cannot be shrunk (the rollup guards refuse a shrink) and it cannot be deleted either (trg_token_usage_5min_no_delete), so producing the state needs a guard suspended — the same point every case here makes: the database refuses this first, and the reconciler catches the row that got there another way, which in B2's case is every database that settled a request before that schema change existed.
- `withoutTrigger(t, s, "billing_attempts", "trg_billing_attempts_guard", func() {`: SETTLED is terminal and immutable by trigger (AT-I1), so this break also needs the guard suspended. Same reading as above: the database refuses it first, and the reconciler is what catches a row that got there another way — a restore from a stale backup, a migration written by hand.
- `report, err := s.reconciler.Check(ctx)`: Green first, so the test proves the break is what turned it red.
- `` require.NoError(t, s.gdb.Exec(` ``: Rewind the cursor so the pass sees the row again, the way it would after a break that predates the last pass.

### `withoutTrigger`

withoutTrigger suspends one trigger for the duration of fn.

It exists ONLY for the hand-broken-row tests, and its necessity is itself an assertion: every state the reconciler is asked to catch is one the database already refuses to create. What the reconciler adds is coverage for the ways a row can arrive without going through a writer at all — a restore from a stale backup, a hand-written migration, a replication artefact.

### `TestSettlementE2E_OneCorruptedEnvelopeDoesNotBlindTheReconciler`

TestSettlementE2E_OneCorruptedEnvelopeDoesNotBlindTheReconciler.

Every jsonb extraction in the reconciliation query used to be a throwing cast, so ONE malformed stored envelope would abort the whole batch — and a checker that fails closed on its own input is worse than one that reports the corruption: every row behind the bad one goes unexamined, silently, for as long as it stays there.

The values here are the ones a cast cannot survive: a fence beyond bigint, a fractional version, and an epoch that is not a timestamp.

- `healthy := s.admit(t, billingcontract.AdmissionCreditAuthorized, "2.000000000000")`: A healthy settlement, delivered and consistent.
- `broken := s.admit(t, billingcontract.AdmissionCreditAuthorized, "2.000000000000")`: And one whose stored payload has been corrupted. The envelope is immutable by trigger, so producing this needs the guard suspended — which is the point: it is the shape a bad restore or a future writer would leave behind.
- `` require.NoError(t, s.gdb.Exec(` ``: Rewind so both rows are examined in one pass.
- `report, err := s.reconciler.Check(ctx)`: THE PASS COMPLETES. Before the guards it raised, and the healthy row behind the corrupt one was never looked at.
- `require.False(t, report.Clean())`: The corruption is a FINDING, named, and against the right row.

## budget_acceptance_test.go

### `TestBudgetSevenDayOpusTeamAcceptance`

- `` fixture.h.Exec(t, ` ``: Postgres sets the outbox timestamp on its clock, while the dispatcher checks its own clock. Make this fixture due even when those clocks differ.

## helpers_test.go

### `seedOrg`

seedOrg inserts one organization and returns its id.

## migration_000060_test.go

### `seedAttempt`

seedAttempt inserts one attempt in its birth state and returns its execution_id. Every field the CHECK constraints care about is passed explicitly so a test that wants to violate one can override just that field.

### `Test000060_TransitionTableMatchesTheContract`

Test000060_TransitionTableMatchesTheContract is the anti-drift check. The migration stores the edge set as data precisely so this comparison is possible: a lifecycle whose SQL trigger and whose Go contract disagree is a state machine with two definitions, and the one that decides money is whichever writer got there first.

### `Test000060_EnforcesTheEdgeSet`

Test000060_EnforcesTheEdgeSet proves the trigger refuses what the table does not list. The two edges checked are the ones the ADR argues about hardest: DISPATCHING -> CANCELLED (AT-8, removed in v1 because a client-side connection error cannot prove no byte reached the provider) and UNCERTAIN -> CANCELLED (AT-10, which would assert non-contact nobody established).

- `_, err := h.DB.Exec("UPDATE billing_attempts SET state = $1, stale_after = now() + interval '1 hour' WHERE ...`: Post-dispatch states must carry stale_after (a later CHECK).
- `require.NoError(t, step("ADMITTED"))`: Legal walk to DISPATCHING.
- `err := step("CANCELLED")`: AT-8: there is no path back to CANCELLED once the call may have gone out.
- `require.NoError(t, step("SETTLED"))`: AT-I1: SETTLED is terminal and immutable.

### `Test000060_EnforcesAdmissionInvariants`

Test000060_EnforcesAdmissionInvariants covers the constraints ADR-0002 says must be table checks rather than conventions: AT-3's biconditional and AT-6's birth state.

- `` _, err := h.DB.Exec(` ``: AT-3, forward direction: CREDIT_AUTHORIZED without a charge event.
- `` _, err = h.DB.Exec(` ``: AT-3, reverse direction — the half that gets forgotten when the rule is written as two one-way checks: a SHADOW attempt carrying a charge event.
- `` _, err = h.DB.Exec(` ``: AT-6: an attempt is born pre-admission.
- `` _, err = h.DB.Exec(` ``: A0 BS-2/BS-3: a numeric org id can never be written as the subject.

### `Test000060_FenceIsMonotoneAndAdmissionFieldsAreImmutable`

Test000060_FenceIsMonotoneAndAdmissionFieldsAreImmutable covers AT-23 and AT-I8. Both are invariants of the machine, so they are enforced where a repair command cannot route around them.

- `h.Exec(t, "UPDATE billing_attempts SET authorized_amount = 7.5 WHERE execution_id = $1", exec)`: authorized_amount may be written ONCE (frozen at admission, AT-12).
- `_, err = h.DB.Exec("UPDATE billing_attempts SET admission_kind = 'SHADOW' WHERE execution_id = $1", exec)`: AT-I8: reclassification is forbidden, which is what makes "dispatch-time state never reclassifies" enforceable.

## migration_000062_test.go

### `Test000062_ClaimBlocksDispatchAtTheDatabase`

Test000062_ClaimBlocksDispatchAtTheDatabase runs against the real predicate.

The claim exists so a reaper that has already released a hold cannot be beaten to ADMITTED -> DISPATCHING by a handler. Asserting it in the repository test rather than only against a fake matters because the exclusion IS the WHERE clause: a fake can be written to agree with the code by accident.

- `claimed, err := repo.ClaimForCompensation(ctx, billingattempt.CompensationClaim{`: The reaper claims it. Age it past the floor first, since a live admission is deliberately not claimable.
- `_, err = repo.Apply(ctx, billingattempt.Transition{`: Now the handler tries to dispatch. Its hold may already be gone.
- `current, err := repo.Get(ctx, a.ExecutionID)`: The row must not have moved.

### `Test000062_LiveAdmissionsAreNotClaimable`

Test000062_LiveAdmissionsAreNotClaimable is the other half. Without the age floor the claim makes things WORSE: every in-flight admission looks abandoned, gets claimed, has its hold cancelled, and its handler is then blocked from dispatching a request the customer is waiting on.

- `claimed, err := repo.ClaimForCompensation(ctx, billingattempt.CompensationClaim{`: A floor an hour wide: the attempt was created seconds ago.
- `staleAfter := time.Now().UTC().Add(11 * time.Minute)`: And it can still be dispatched, which is the point.

  stale_after travels on the edge exactly as Coordinator.markDispatching writes it. The schema makes it a CHECK on every post-dispatch state: a row without one is invisible to both the reaper and the finalizer, which is a permanently held customer credit no sweep ever looks at.

### `Test000062_ExpiredClaimIsTakenOverButNeverCleared`

Test000062_ExpiredClaimIsTakenOverButNeverCleared covers the takeover path and the write-once rule together.

A compensator that crashed mid-cancel must not leave the attempt stuck, so the lease expiring lets another worker re-run the idempotent cancels. But the claim itself is never cleared: clearing it would re-open the attempt for dispatch after core had already asked billing to release its hold.

- `second, err := repo.ClaimForCompensation(ctx, billingattempt.CompensationClaim{`: Inside the lease, nobody else gets it.
- `third, err := repo.ClaimForCompensation(ctx, billingattempt.CompensationClaim{`: Past it, another worker takes over — and the ORIGINAL claim timestamp survives, because the claim is write-once.
- `err = gdb.Exec(`: And the trigger refuses an attempt to clear it.

### `Test000062_StrandObligationSurvivesAndDischarges`

Test000062_StrandObligationSurvivesAndDischarges runs against the real predicate. A failed Strand that is only logged is forgotten: the reaper's recovery for an UNCERTAIN row is "finalize", never "strand again".

- `due := time.Now().Add(-time.Minute)`: The transition into UNCERTAIN carries the obligation and its schedule together — a pending obligation with no due time would either never be picked up or spin.
- `again, err := repo.ClaimStrandRetries(ctx, billingattempt.CompensationClaim{`: Inside the new lease it is not re-claimed, so two workers do not both retry.
- `none, err := repo.ClaimStrandRetries(ctx, billingattempt.CompensationClaim{`: Discharged, it is never retried again.

### `Test000062_ProviderChildStateAndKey`

Test000062_ProviderChildStateAndKey covers the child-before-call schema (findings 3, 4): a DISPATCHING child cannot be billable, and the request key is unique because it IS the identity of a provider interaction — two rows sharing one would be a single interaction recorded twice, and a settlement summing the children would double-count its cost.

- `walkTo(t, repo, a, billingcontract.AttemptAdmitted)`: A child may only be appended to a parent that admits one, and ADMITTED is where the first call is opened from.
- `err = gdb.Exec(`: A DISPATCHING child cannot be billable (AT-39): it has no evidence yet. Over-determined — it breaks the schema's billable_needs_evidence rule as well — so only the rejection is asserted here.
- `err = gdb.Exec(`: Isolated to the schema's own rule: a DISPATCHING child may not claim a rated figure either. Nothing has been observed yet, so a figure here would let a settlement rest on evidence nobody has (AT-28l), and billable stays false so the schema rule is satisfied.
- `reqID := "req_abc"`: Resolving it is exactly-once: the predicate requires DISPATCHING, so a retried annotation matches nothing rather than overwriting a resolution.
- `err = uow.Within(ctx, func(txCtx context.Context) error {`: The key is unique: reusing it is one interaction recorded twice, and a settlement summing the children would double-count its cost.

  Asserted AFTER the first child resolved, so the only rule that can refuse it is the request-key one. With the first child still DISPATCHING this insert breaks the schema's one-in-flight index as well, and which of two unique indexes reports the violation is not something a test may rely on.

## migration_000065_test.go

### `Test000065_BreakerKeyIsCompleteOrRefused`

Test000065_BreakerKeyIsCompleteOrRefused. An empty key component is the SQL spelling of a wildcard, and a wildcard trip either takes down routes that were never mispriced or matches nothing while looking like it worked.

### `Test000065_ALiveBreakerRequiresAGenuineOverage`

Test000065_ALiveBreakerRequiresAGenuineOverage is AZ-28j at the schema level.

A row whose accumulated excess is zero is a live breaker with no overage behind it — the state the rule forbids in as many words ("keyed on a genuine ceiling overage and nothing else"). Permitting zero would let a repair command or a console session take a route offline for no recorded reason.

### `Test000065_TrippedAtIsWriteOnceInTheDatabase`

Test000065_TrippedAtIsWriteOnceInTheDatabase.

The domain enforces it too, and both layers are wanted: the trigger is what a repair command cannot route around. "When did this start" is the first question an investigation asks and an overwritten answer destroys it.

- `` h.Exec(t, ` ``: The counters accumulate freely — that is a normal later overage.
- `h.ExecExpectError(t,`: tripped_at may not move.
- `` h.Exec(t, ` ``: A cleared breaker may not be un-cleared in place: the way to re-arm is a new overage, the way to disarm is a review.

### `Test000065_ClearRequiresAnActor`

Test000065_ClearRequiresAnActor. AZ-29's "until reviewed" is a statement about a person, so an unattributed clear is a re-arm nobody owns.

- `` h.ExecExpectError(t, ` ``: A clear that predates the trip is refused too: it would be a review of something that had not happened.

### `Test000065_ExposureQueryCountsOnlyLiveCreditAuthorizedAttempts`

Test000065_ExposureQueryCountsOnlyLiveCreditAuthorizedAttempts is the read the per-subject caps are evaluated against, run against the real index and the real rows.

The two exclusions are the ones that would break the cap if they were wrong: a SETTLED or CANCELLED attempt holds nothing, and a SHADOW attempt never held anything (AT-3 gives it no authorized_amount), so counting either would let an org's finished or unbilled traffic consume a cap that exists to bound live holds.

- `insert := func(kind, mode, state, amount string) {`: Every attempt is born CREATED and WALKED to its target state, because the schema's AT-6 trigger refuses a row born anywhere else and its edge table refuses an illegal jump. Seeding through the real transitions is what makes this a test of the query against rows the machine can actually produce.
- `` h.Exec(t, ` ``: CREATED -> ADMITTED is where the ceiling is frozen (AT-12).
- `insert("CREDIT_AUTHORIZED", "ENFORCED", "ADMITTED", "1.500000000000")`: Live and credit-authorized: counted.
- `insert("SHADOW", "SHADOW", "ADMITTED", "NULL")`: Shadow: no hold, never counted.
- `` require.Equal(t, int64(350), h.QueryInt(t, ` ``: COALESCE, because SUM over zero rows is NULL and a NULL scanned into a decimal is a decode error rather than a zero — which would surface as "exposure unknown" on every subject's first request.

  Scaled by 100 rather than cast to int, because the figure is MONEY: 1.5 + 2.0 = 3.5, and `::int` rounds it to 4. A test that rounded the exposure would pass while the cap it protects compared the wrong number.
- `` require.Equal(t, int64(0), h.QueryInt(t, ` ``: The zero-rows case: COALESCE is what makes it a zero rather than a NULL.

## migration_000077_test.go

### `seedOutbox`

seedOutbox inserts one envelope row for an attempt seeded by seedAttempt.

Every field a CHECK cares about is passed explicitly so a test that wants to violate one overrides only that field — the same shape seedAttempt uses, and for the same reason: a helper that hides the constrained columns makes the negative tests unwritable.

### `resolutionInsertSQL`

resolutionInsertSQL seeds one settlement resolution: $1 execution id, $2 charge event id, $3 rated actual, $4 customer charge, $5 authorized amount.

It is shared rather than repeated because the schema makes a resolution part of a TRANSACTION rather than a row: the deferred constraint trigger requires exactly one sealed token_usage row alongside it, so every seed of one now has to be paired with its usage row through Harness.ExecTx. A copy of this statement that drifted would read as a passing test of a rule it was no longer exercising.

### `Test000077_OneEnvelopePerAttempt`

Test000077_OneEnvelopePerAttempt is AT-I11 made structural.

Two envelopes for one attempt would be two money messages racing, and the loser would be indistinguishable from a redelivery — so the primary key refuses the second rather than the dispatcher having to notice.

- `exec2 := "aaaaaaaa-0000-4000-8000-000000000002"`: And one charge event cannot be resolved by two attempts' envelopes either. That is the join reconciliation reads the other way round, and a duplicate there would let two settlements claim the same authorization.

### `Test000077_TheEnvelopeIsImmutableAndDispatchStateIsNot`

Test000077_TheEnvelopeIsImmutableAndDispatchStateIsNot draws the AT-19a line exactly where the design puts it.

Every delivery, redrive and disaster replay sends the STORED bytes, because current attempt state changes after settlement and a re-derived envelope could silently differ from one already delivered. Dispatch bookkeeping — attempts, backoff, the claim — is not part of that promise and has to be writable, which is why the trigger names columns instead of refusing every UPDATE.

- `` h.Exec(t, ` ``: Dispatch bookkeeping IS writable, or the dispatcher could not back off.
- `` h.Exec(t, `UPDATE billing_charge_outbox SET dispatched_at = now() WHERE execution_id = $1`, exec) ``: A DELIVERED row cannot go back to pending — that would send a second CAPTURE for one settlement — and its TIMESTAMP cannot be moved either. The second half is the one that looked like bookkeeping and was not: `dispatched_at` is what the retention trigger measures the AZ-11 replay window from, so anything able to update this table could backdate it and immediately delete the evidence a disaster replay is reconstructed from.
- `h.ExecExpectError(t,`: And the claim fence is monotone, for the same reason the attempt's settlement fence is: a generation that went backwards would let a stale worker's release match again.

### `Test000077_ARowIsDeliveredOrDeadLetteredNeverBoth`

Test000077_ARowIsDeliveredOrDeadLetteredNeverBoth.

Both set would make "is this resolution outstanding" have two answers, and the reconciler asks exactly that question.

- `` h.ExecExpectError(t, ` ``: A dead-letter must carry its reason, and a row that is not dead-lettered must not carry one: an unexplained park is a money message an operator cannot triage, and a reason with no park is a row that reads as parked and is not.

### `Test000077_TheEnvelopeRequiresAPositiveFenceAndAKnownResolution`

Test000077_TheEnvelopeRequiresAPositiveFenceAndAKnownResolution.

AT-19 requires a positive fence token on every CAPTURE/RELEASE, and zero is the never-claimed value — so an envelope carrying it was written by a worker that never raised the fence, which is the writer AT-19a exists to exclude.

- `` h.ExecExpectError(t, ` ``: AT-22: only CREDIT_AUTHORIZED attempts produce CAPTURE/RELEASE, so a shadow observation has no spelling that reaches this table at all.
- `` h.ExecExpectError(t, ` ``: And the subject shape is checked here as it is everywhere else, so a mis-derived key cannot become a message addressed to nothing.

### `Test000077_AnEnvelopeCannotOutliveItsAttempt`

Test000077_AnEnvelopeCannotOutliveItsAttempt.

ON DELETE RESTRICT rather than CASCADE: an undelivered envelope is money owed, and cascading it away with its attempt would delete the obligation along with the record of it.

### `Test000077_ShadowObservationsCannotClaimAnUnknownFigure`

Test000077_ShadowObservationsCannotClaimAnUnknownFigure is AT-28l applied to the counterfactual.

"We never obtained a rated figure" and "the provider said it cost nothing" are different facts that both leave the column at zero. Letting the first one carry a non-zero would-have-charged is claiming to know what we would have billed for an interaction nobody priced.

- `` h.ExecExpectError(t, ` ``: A CREDIT_AUTHORIZED attempt has no business here: it is billable, so its settlement produces an envelope rather than a counterfactual.

### `Test000077_TheRepairLogIsAppendOnlyAndAttributed`

Test000077_TheRepairLogIsAppendOnlyAndAttributed.

AT-36 audits the discretionary release "precisely because it is a discretionary loss", and the same reasoning covers a redrive (it re-sends a money message) and a forced dead-letter (it stops one being sent). A log the operator can edit is not a log, and an unattributed repair is a money movement nobody owns.

### `Test000077_TheReconcileWatermarkIsASingleton`

Test000077_TheReconcileWatermarkIsASingleton.

There is ONE reconciliation cursor. A second row would give two workers two different ideas of what has been proved, and the one that ran last would win.

- `` require.Equal(t, int64(1), h.QueryInt(t, ` ``: The seeded cursor starts before every settlement, so the first pass examines every settled attempt rather than silently skipping the ones that predate it.

  IT IS THE EPOCH AND NOT '-infinity'. Postgres returns '-infinity' as the STRING "-infinity", which no Go driver scans into a time.Time — so the reconciler's very first read on a fresh install failed outright, and the check could never run on the deployments that most need it. This assertion is what keeps somebody from "tidying" the default back.

### `Test000077_AnUnresolvedEnvelopeCannotBeDeleted`

Test000077_AnUnresolvedEnvelopeCannotBeDeleted.

The immutability trigger guards UPDATE, which left the sharpest way to lose money wide open: a cleanup query, a retention job or a hand-run DELETE erases the only message that will ever tell billing about a settled attempt. After that the customer's hold stands forever, and reconciliation stays green because the row is behind its forward watermark.

- `` h.Exec(t, ` ``: A DEAD-LETTERED row is still money owed, so it is still undeletable — the remedy is an audited redrive, not a DELETE.
- `` h.Exec(t, ` ``: A DELIVERED row has done its job — but not YET. The table's retention rule is the ADR-0001 AZ-11 disaster-replay window, and a cleanup job that deleted a delivered envelope the same day would destroy the evidence that replay is reconstructed from. Stating the rule in a comment is not enforcing it.
- `old := "aaaaaaaa-0000-4000-8000-000000000071"`: Past the window it deletes, because past AZ-18's horizon billing would refuse the operation as outside_replay_horizon anyway — the envelope could not be replayed even if it were kept.

  THE OLD DELIVERY IS SEEDED WITH THE TRIGGER SUSPENDED, and that is the point rather than a convenience. `dispatched_at` is now written from the DATABASE clock on the first transition and is immutable after it, so there is no production path that can produce a delivery in the past — a test that reached this state through an ordinary UPDATE would be demonstrating the bypass instead of the rule.

### `Test000077_TheDeliveryInstantComesFromTheDatabaseClock`

Test000077_TheDeliveryInstantComesFromTheDatabaseClock.

Immutability alone protected the timestamp only AFTER it existed, which left the retention window walkable in one step: mark a fresh envelope delivered thirty-one days ago and delete it immediately. The instant the trigger writes IS the instant the row became delivered, and nothing upstream can propose another.

- `` h.Exec(t, ` ``: A caller proposing a delivery a year ago gets the real instant instead.
- `h.ExecExpectError(t,`: And the row is inside the replay window, so it is not deletable.

### `Test000077_ASettledUsageRowIsSealed`

Test000077_ASettledUsageRowIsSealed.

The seal is a column on the row rather than a cross-table lookup, and both earlier shapes were wrong the same way. Asking "does a resolution exist" protects the row only AFTER one is written — leaving every C1-era row awaiting adoption deletable in exactly the window where losing it strands the settlement — and it cannot tell the settlement's own correction from a later rewrite, because the settle transaction writes the resolution first.

- `` h.ExecExpectError(t, ` ``: A SEAL IS EARNED. Without a settlement behind it the row is frozen against the very correction a real settlement would make, so the guard refuses it — and this is the shape the previous version of this test had, which is how the hole was demonstrable.
- `h.ExecTxExpectError(t, "EXACTLY one sealed token_usage row",`: A RESOLUTION WITHOUT ITS SEALED ROW DOES NOT COMMIT. This is the reverse invariant, and it is the half a seal check alone cannot carry: the seal stops a sealed row being rewritten, and this stops a settlement existing over a row that was never sealed at all — a customer-facing charge anything can still move, which the forward watermark would never re-examine.
- `h.ExecTx(t,`: The settle transaction writes the resolution FIRST and seals after it, which the DEFERRED check accommodates — it runs at COMMIT, when both statements are in.
- `h.ExecExpectError(t,`: Every later rewrite is refused — including one that would have been faithfully propagated into both rollups, leaving the immutable resolution recording one charge and the customer's own view another.

### `Test000077_AnUnsettledUsageRowOfALiveAttemptIsNotDeletable`

Test000077_AnUnsettledUsageRowOfALiveAttemptIsNotDeletable.

This is the window a resolution-existence check could not see: a C1-era row waiting for C2 to adopt it. Losing it strands the settlement that was going to correct it.

- `orphan := "aaaaaaaa-0000-4000-8000-0000000000f2"`: A row with no billing attempt behind it is ordinary analytics and deletes.

### `Test000077_ARollupBucketCannotBeDeleted`

Test000077_ARollupBucketCannotBeDeleted.

The correction trigger REFUSES when a bucket is missing, which is right for tampering and wrong to leave reachable: a deleted bucket would abort every finalizer pass deterministically, holding a customer's credit over an analytics aggregate. The way to make that unreachable is to make the deletion impossible.

### `Test000077_ASettledUsageRowIsPartOfTheFinancialRecord`

Test000077_ASettledUsageRowIsPartOfTheFinancialRecord.

`token_usage.estimated_cost_usd` is what AT-30 makes the customer's charge, and the reconciler compares it against the resolution. Deleting the row after the attempt passes the forward watermark removes the charge from every rollup and from the customer's own view, with nothing that would ever look again.

- `plain := "aaaaaaaa-0000-4000-8000-0000000000b1"`: Before a settlement exists it is ordinary analytics and deletes.
- `h.ExecTx(t,`: Once the settlement SEALS it, it does not. The seal is what the guard reads — see Test000077_ASettledUsageRowIsSealed for why a resolution-existence check could not do this job.

### `Test000077_AUsageRowCannotBeMovedBetweenRollupBuckets`

Test000077_AUsageRowCannotBeMovedBetweenRollupBuckets.

The 5-minute and daily aggregates are maintained by INSERT triggers and cannot be recomputed, so moving a row leaves the original bucket overstated and the new one understated — and the forward watermark guarantees no pass ever looks again. The guard fires on ANY update of those columns, not only when the cost changes with them.

- `` before5 := h.QueryInt(t, ` ``: The ONE correction the settle transaction makes is still permitted, and it reaches both aggregates.
- `` h.Exec(t, `ALTER TABLE token_usage_5min DISABLE TRIGGER trg_token_usage_5min_no_delete`) ``: And a correction whose bucket has been removed is REFUSED rather than silently skipped: an UPDATE that matches nothing succeeds, which is how an aggregate drifts with nothing to notice.

  Producing that state now needs the bucket's own DELETE guard suspended, which is the point: the refusal is a backstop for tampering, and tampering is what it takes to reach it.

### `Test000077_AnUnsettleableAuthorizationCannotBeStored`

Test000077_AnUnsettleableAuthorizationCannotBeStored.

billingceiling refuses to COMPUTE a ceiling above what a settlement can represent. This is the same rule where an administrative write, a later repository or a row that predates the check cannot route around it: such a hold is deterministically unsettleable, so the settler and every finalizer pass refuse it forever.

- `` h.ExecExpectError(t, ` ``: The amount is FROZEN at admission by the schema's own trigger (AT-12/AT-I8), so it can only ever be stored on the way in — which is where this CHECK sits. The two together mean an unsettleable hold cannot be created by any writer, in any order.

  int64's ceiling at the 12-digit storage scale is 9223372.036854775807.
- `` h.Exec(t, ` ``: And exactly at the bound is fine: the settlement can represent it.

### `Test000077_SettlementFactsCannotBeDeleted`

Test000077_SettlementFactsCannotBeDeleted.

Reconciliation runs FORWARD from a watermark, so a row removed after it was proved consistent is never re-examined and every later pass stays green over the gap. The schema made a resolution immutable against UPDATE; DELETE was open on it and on the shadow observation.

- `h.ExecExpectError(t,`: the schema's own immutability trigger is BEFORE UPDATE OR DELETE, so the resolution is already covered. Asserting it here rather than adding a second trigger is the point: two guards saying the same thing is two places to keep in step, and the first to fire decides the message.

### `Test000077_APostDispatchAttemptMustCarryItsStaleAfter`

Test000077_APostDispatchAttemptMustCarryItsStaleAfter.

stale_after is what makes an abandoned attempt findable: the reaper strands past it and the finalizer settles past it, and BOTH queries require it to be non-null because a post-dispatch row without one cannot be told apart from a request that is still streaming. Excluding NULL from the queries is right; without this constraint it would turn a row that should not exist into an invisible, permanently held customer credit that no sweep ever looks at.

- `` h.Exec(t, `UPDATE billing_attempts SET state = 'ADMITTED' WHERE execution_id = $1`, exec) ``: A pre-dispatch state legitimately has none.
- `h.ExecExpectError(t,`: Every post-dispatch state must have one.

### `Test000077_TheLegacyMergeIsTheOneDeclaredException`

Test000077_TheLegacyMergeIsTheOneDeclaredExceptionToTheUsageGuards.

The guards on `token_usage` and its rollups exist to stop UNATTRIBUTED mutation of a financial record. Exactly one operation in this system mutates it legitimately: the admin legacy-user merge, which re-points a duplicate account's history onto the real one and moves the rollup buckets alongside — so it changes WHO a row belongs to and never what it cost.

Without this exception the guards would have broken that feature outright, which is the failure mode of a rule written from one side of the system.

- `` h.Exec(t, ` ``: The surviving account's own history, in the same period for the same model and provider. This is what makes the merge a FOLD rather than a move, and it has to be produced the way the system produces buckets — through token_usage — because a bucket cannot be written directly any more.
- `` h.Exec(t, ` ``: And one bucket the surviving account has NO counterpart for, which the merge moves rather than folds. Both halves of the merge are exercised because they meet different guards: the fold meets the value rule, the move meets the key one.
- `h.ExecExpectError(t,`: Undeclared, the sealed row cannot be re-attributed and the bucket cannot go.
- `tx, err := h.DB.Begin()`: DECLARED — the shape the merge runs in — all three statements are permitted. The declaration is transaction-local, so it cannot outlive the statement block that set it.
- `` _, err = tx.Exec(` ``: The fold: the destination GROWS by EVERY total the source held. All five, and the organisation in the predicate, because the conservation check added in section 13 compares them all — which is how it found that the real merge was dropping the 5-minute aggregate's cost and matching without organization_id.
- `` _, err = tx.Exec(` ``: … and only then does the source go.
- `` _, err = tx.Exec(`UPDATE token_usage_daily SET user_id = '901' WHERE user_id = '900'`) ``: A bucket with no counterpart is MOVED rather than folded, which is the third statement of the real merge.
- `` require.Equal(t, int64(18), h.QueryInt(t, ` ``: The fold arrived: the surviving account carries both accounts' gpt-5 usage and its own bucket for the model only the duplicate had.
- `h.ExecExpectError(t,`: And the declaration did NOT survive the transaction.

### `Test000077_TheDeclaredWindowGrantsOwnershipAndNothingElse`

Test000077_TheDeclaredWindowGrantsOwnershipAndNothingElse.

The declaration is a bearer flag — any session on the runtime role can set it — so what it GRANTS is the only part of it a migration can make safe. Round seven found the grant was still "everything": it disabled the bucket-key guard entirely, the totals guard entirely, and the delete guard entirely, so one flag turned every financial guard in this file off at once.

Each case below is a thing the merge never does and therefore may not do.

- `h.DeriveRollups(t)`: The bucket this test then tries to mutate. The schema retired the INSERT triggers that used to create it, so without this the UPDATEs below match zero rows and the transaction commits — the test would pass by finding nothing to refuse.
- `for _, mutation := range []string{`: THE BUCKET'S PERIOD, MODEL, PROVIDER AND PROJECT ARE FROZEN OUTRIGHT. The merge re-points an owner; it never restates what a customer used or when.
- `h.ExecTxExpectError(t, "may only grow inside it",`: A TOTAL MAY GROW INSIDE THE WINDOW AND MAY NEVER SHRINK, because the merge's one value change is a fold. Erasure is the loss that matters.
- `h.ExecTxExpectError(t, "a fold must CONSERVE",`: A BUCKET CANNOT BE DELETED WITHOUT BEING FOLDED. Nothing grew to absorb it, so the removal has no counterpart and the transaction does not commit.
- `h.ExecTxExpectError(t, "re-points a row's OWNER",`: AND THE SEALED ROW'S OWN GRANT IS user_id ALONE — checked as a whitelist, so the primary key and every column added later are covered without being listed.

### `Test000077_AFoldMustConserve`

Test000077_AFoldMustConserve.

"A total may grow" and "a bucket with a sibling may go" are row-local rules, and a pair of row-local rules is not a conservation law: a declared transaction could still delete a source nothing had absorbed, grow a destination by less than the source and pocket the difference, or grow one out of nothing. Each falsifies an aggregate the forward watermark guarantees nobody re-examines.

The two halves are recorded as they happen and matched at COMMIT. Every case below is a fold that does not add up.

- `` h.Exec(t, ` ``: Two accounts with usage in the same day, model and provider — the shape a merge folds. Produced through token_usage, because a bucket cannot be written directly.
- `` h.ExecTxExpectError(t, "a fold must CONSERVE", fold(` ``: A fold that moves the token counts and drops the COST — which is precisely what the real merge was doing to the 5-minute aggregate before this check existed.
- `` h.ExecTxExpectError(t, "a fold must CONSERVE", fold(` ``: A fold that moves LESS than the source held.
- `h.ExecTxExpectError(t, "a fold must CONSERVE",`: A growth with no removal behind it is usage invented from nothing.
- `` h.ExecTx(t, fold(` ``: And the honest fold commits, moving every total across intact.
- `require.Equal(t, int64(2), h.QueryInt(t,`: Both halves are on the record, and the record cannot be edited afterwards.
- `` h.Exec(t, ` ``: AND THE COMMITTED PROOF CANNOT SATISFY A LATER TRANSACTION. The two rows above now sit in an append-only table that outlives every transaction, so a check scoped by anything a restore can duplicate — the server's txid counter was the first attempt — would let this pair vouch for a fold that never happened.

  Set up the same shape again and delete WITHOUT folding: the historical match is worth nothing.

### `Test000077_TwoIdenticalFoldsInOneTransactionAreStillAFold`

Test000077_TwoIdenticalFoldsInOneTransactionAreStillAFold.

The conservation check began as a per-row pairing and that was too narrow in two directions at once: two folds with identical figures gave every row two counterparts and were refused, and a fold of several sources into ONE destination — one growth of the combined total — had no single counterpart at all. Conservation does not care how a movement was split, only that it adds up per bucket.

- `` h.Exec(t, ` ``: Three accounts with IDENTICAL usage in the same day, model and provider: two duplicates to fold and one survivor to fold them into.
- `h.ExecTx(t,`: ONE growth of the combined total, TWO removals of equal halves.
- `` h.Exec(t, ` ``: And the same shape with the growth SHORT by one token does not commit.

### `Test000077_ARollupBucketCannotBeFabricated`

Test000077_ARollupBucketCannotBeFabricated.

The value guard covered UPDATE, which left the easier route open: INSERT a bucket with arbitrary totals and the next legitimate `ON CONFLICT DO UPDATE` from the token_usage triggers adds its delta to that base — the same permanent corruption, reached by the one verb the guard did not name.

- `h.ExecTxExpectError(t, "cannot be written directly",`: Not even inside the declared window: no maintenance creates a bucket.
- `` h.Exec(t, ` ``: The derived path still works: a token_usage row creates both buckets.

### `Test000077_AFalseSealIsRefused`

Test000077_AFalseSealIsRefused.

The seal FREEZES the row, so one set by anything other than a settlement is a row that can never be corrected again — including by the adoption the C1-to-C2 upgrade path depends on. It would strand a live hold with no way back short of disabling a trigger, which is why the seal has to be earned rather than asserted.

- `` h.ExecExpectError(t, ` ``: On the way IN.
- `` h.ExecExpectError(t, ` ``: And a settled row must carry the execution id its settlement is keyed on.

### `Test000077_ARollupBucketCannotBeMoved`

Test000077_ARollupBucketCannotBeMoved.

Changing a bucket's identity removes the original key just as effectively as deleting it — and the correction trigger then raises on every later settlement, so the "abort forever" state was reachable by an ordinary UPDATE rather than by the DDL-level action the delete guard implies.

- `` h.Exec(t, ` ``: The VALUES stay updatable, because the INSERT triggers maintain them.

### `Test000077_ADeliveredEnvelopeCannotBeInsertedBackdated`

Test000077_ADeliveredEnvelopeCannotBeInsertedBackdated.

Round four normalised the first UPDATE; an INSERT that arrived already "delivered" thirty-one days ago created a retention-eligible envelope in one statement.

## migration_000080_test.go

### `boundaryOwnerRole`

The two roles the boundary is made of. They are cluster-global objects, so the helper below drops whatever a previous run left behind before creating them.

### `Test000080_TheMergeProcedureDoesTheWholeFold`

Test000080_TheMergeProcedureDoesTheWholeFold.

The procedure has to be the merge, not a slice of it: it re-points the base rows, folds the buckets that collide, removes the folded sources and moves the rest. The schema's deferred conservation check is what proves the fold balanced, so a procedure that got any half of it wrong fails this test at COMMIT rather than in an assertion — which is the point of having written the check first.

- `require.Equal(t, int64(1), h.QueryInt(t,`: Conservation, read off the aggregate rather than off the fold log: the surviving account now holds both accounts' totals, in one bucket.
- `require.Equal(t, int64(4), h.QueryInt(t,`: Both halves of both folds are in the audit trail.

### `Test000080_TheDeclarationNoLongerLeaksPastTheProcedure`

Test000080_TheDeclarationNoLongerLeaksPastTheProcedure.

The caller of the merge used to issue `SET LOCAL tokevo.usage_maintenance = 'on'` in its own transaction, which left the window open for everything the merge did afterwards — the audit-log re-point and the soft-delete. The declaration is now a function attribute, so it is restored on every exit path.

### `Test000080_BoundaryIsReportedNotInstalledBeforeTheDBAStep`

Test000080_BoundaryIsReportedNotInstalledBeforeTheDBAStep.

The migration cannot install the boundary — it runs as the application role and cannot create a role it is not allowed to become. What it CAN do is say so, and a deploy gate that reads `installed` gets `false` until a human has acted.

### `Test000080_TheBoundaryHoldsAgainstTheRuntimeRole`

Test000080_TheBoundaryHoldsAgainstTheRuntimeRole.

THIS IS THE RELEASE BLOCKER'S TEST, and it runs on a real connection authenticated as the runtime role — not on a SET ROLE, which would prove nothing about assumability because SET ROLE is checked against session_user.

What it asserts, in the order it matters:

1. the runtime CANNOT perform any maintenance verb, with or without the flag;
2. setting the flag grants it nothing — the predicate is false in its session;
3. the hot path still works: insert usage, watch both rollups be derived, seal a settlement;
4. the merge still works, through the procedure, executed BY the runtime.

- `for _, tc := range []struct{ name, stmt string }{`: 1 + 2. The verbs, with the flag set. Every one of these is a statement the bearer-flag version of the guard would have permitted.
- `tx, err := runtimeDB.Begin()`: The flag is set and means nothing: the predicate reads the OWNER, and the runtime is not it.
- `` _, err = runtimeDB.Exec(q(` ``: And the guards are not replaceable by the party they constrain. TWO independent refusals stand in the way now — the runtime does not own the function, and it cannot create in the schema at all — and the schema-level one answers first because it is checked first. Either message is a pass; what would not be is a success.
- `` _, err = runtimeDB.Exec(q(` ``: And it cannot add an OVERLOAD of one either, which is the subtler route: an overload the installer had not seen would be handed to the maintenance owner and marked SECURITY DEFINER on the next install.
- `` _, err = runtimeDB.Exec(q(` ``: 3. The hot path. This is the half a boundary drawn one verb too wide

  would have broken, and it would have been found by an outage. THE HOT PATH IS record_usage_batch NOW, not a bare INSERT.

  This used to insert into token_usage directly and assert the 5-minute bucket appeared, because the AFTER INSERT triggers derived it. The schema retired those triggers and the application took over the arithmetic — so a bare insert produces no bucket, and the runtime cannot write one itself because this boundary revokes exactly that. The procedure is what closes the gap: owner-owned, EXECUTE granted to the runtime, no DML.
- `` _, err = runtimeDB.Exec(q(` ``: AND THE RUNTIME STILL CANNOT REACH THE AGGREGATE ANY OTHER WAY. This is the half that makes the grant above a boundary rather than a hole.
- `` _, err = runtimeDB.Exec(q(` ``: The settlement's one permitted UPDATE: the charge and the seal, together.
- `var touched int64`: 4. The merge, run BY the runtime, THROUGH the owner.

### `Test000080_InstallRefusesAnOwnerTheRuntimeCanAssume`

Test000080_InstallRefusesAnOwnerTheRuntimeCanAssume.

A runtime role that is a member of the owner installs a boundary it can SET ROLE straight through, and every privilege check would then pass while nothing was actually enforced. The installer refuses rather than producing a report that reads "installed".

- `` h.Exec(t, fmt.Sprintf(`ALTER ROLE %s NOINHERIT`, boundaryRuntimeRole)) ``: AND A NOINHERIT MEMBERSHIP IS STILL A MEMBERSHIP. This is the case the first version missed: it asked pg_has_role(..., 'USAGE'), which answers "are the owner's privileges available WITHOUT SET ROLE" — false for a NOINHERIT member. That member can still SET ROLE into the owner and perform every maintenance write with the flag set, so the boundary would have installed, verified, and protected nothing.
- `` h.Exec(t, fmt.Sprintf(`ALTER ROLE %s SUPERUSER`, boundaryRuntimeRole)) ``: A SUPERUSER RUNTIME BYPASSES EVERY PRIVILEGE CHECK, so a boundary over one would verify green and enforce nothing.
- `` h.Exec(t, fmt.Sprintf(`ALTER ROLE %s CREATEROLE`, boundaryRuntimeRole)) ``: AND A RUNTIME THAT CAN CREATE ROLES CAN OFTEN GRANT ITSELF ONE.

### `Test000080_AColumnGrantIsNotATableGrantAndIsRevokedAnyway`

Test000080_AColumnGrantIsNotATableGrantAndIsRevokedAnyway.

A privilege can be held at COLUMN level, and PostgreSQL keeps those grants in pg_attribute.attacl rather than in the table's ACL. Two consequences, and both were live before this: `REVOKE ALL ON TABLE` does not remove them, and has_table_privilege cannot see them — so a deployment that had ever narrowed the runtime's access with `GRANT UPDATE (user_id) ON token_usage_5min` would keep exactly the privilege this boundary exists to take away, while the report read clean.

`user_id` is the column the merge moves, so this is not a hypothetical shape: it is the grant a thoughtful operator would write.

- `` h.Exec(t, fmt.Sprintf(`REVOKE ALL ON TABLE %s.token_usage_5min FROM %s`, ``: The state the installer has to cope with: a deployment that had already narrowed the runtime to just the column the merge moves. `user_id` is not a hypothetical shape — it is the grant a thoughtful operator would write.
- `require.False(t, queryBool(t, h.DB, fmt.Sprintf(`: THE TRAP: the table-level view cannot see the grant, and it is real.
- `for _, verb := range []string{"SELECT", "INSERT", "UPDATE"} {`: And the hot path survives the column sweep: token_usage's own columns were walked too, and the table-level grants are re-applied after.
- `` h.Exec(t, fmt.Sprintf(`GRANT UPDATE (user_id) ON %s.token_usage_5min TO %s`, ``: THE ONGOING PROTECTION, and the reason the report asks the column question rather than the table one. A boundary is installed once and lives for years; the grant that undoes it is the one somebody adds afterwards, in good faith, to fix something. A table-level check would never see it.
- `require.Contains(t, checks, "runtime_holds_no_maintenance",`: THE CHECK NAME HAS TO BE ONE THE REPORT ACTUALLY EMITS. A missing map key reads as false in Go, so asserting on a name nothing emits makes this pass no matter what the migration does — the assertion that was supposed to prove "and it must be THAT check that fails" proved nothing at all.

### `Test000080_InstallRefusesARouteThroughAnAssumableRole`

Test000080_InstallRefusesARouteThroughAnAssumableRole.

The runtime itself passes every direct check and can still reach everything:

```text
CREATE ROLE escalator SUPERUSER NOLOGIN;
GRANT escalator TO runtime WITH INHERIT FALSE, SET TRUE;
```

`pg_has_role(runtime, escalator, 'USAGE')` is FALSE — nothing is inherited — and the runtime is not itself a superuser, so a check that looked only at the runtime's own attributes and its own privileges would install a boundary the runtime walks around with one SET ROLE.

The first version of the sweep excluded superusers explicitly, on the reasoning that a superuser is somebody else's problem. It is not: a runtime that can BECOME one has a total bypass, and this sweep was the only thing that would have said so.

- `if _, err := h.DB.Exec(fmt.Sprintf(`: `WITH INHERIT FALSE, SET TRUE` is PostgreSQL 16's per-membership form, and it is the shape that matters: nothing is inherited, so pg_has_role(..., 'USAGE') is false, and SET ROLE still works. The membership option takes precedence over the role's own rolinherit from 16 on, so `ALTER ROLE ... NOINHERIT` is not equivalent.
- `drop()`: A role it can become that holds NOTHING is not a problem. The check is about capability, not about membership.

### `Test000080_InstallRefusesASchemaTheRuntimeCanWrite`

Test000080_InstallRefusesASchemaTheRuntimeCanWrite.

Table ownership is undone by schema ownership: a schema's owner may DROP anything in it whoever owns the object. And CREATE on the schema is the escalation surface for both remaining routes — shadowing an unqualified reference inside a SECURITY DEFINER guard, and pre-creating an OVERLOAD of one that the installer would then hand to the maintenance owner and mark SECURITY DEFINER.

Both are REFUSED rather than fixed. Taking the schema away from the runtime stops core's AUTO_MIGRATE from creating anything at all, which is a deployment decision with a blast radius far outside this boundary.

- `createBoundaryRoles(t, h)`: grants CREATE, as a self-migrating runtime holds
- `` h.Exec(t, fmt.Sprintf(`ALTER SCHEMA %s OWNER TO %s`, SchemaName, boundaryRuntimeRole)) ``: And a runtime that OWNS the schema is refused even with CREATE revoked, because ownership carries the right back.

### `Test000080_InstallRefusesAGuardOverloadItDidNotWrite`

Test000080_InstallRefusesAGuardOverloadItDidNotWrite.

The escalation: pre-create `correct_token_usage_rollups(text)`. Matched by NAME, the installer transfers it to the maintenance owner and marks it SECURITY DEFINER, leaving its default PUBLIC execute grant — and the runtime then calls its own code as the owner. Matched by SIGNATURE, it is a stranger wearing a guard's name, and the installer says so and stops.

- `require.False(t, boundaryChecks(t, h.DB, boundaryRuntimeRole)["no_unexpected_guard_overloads"])`: The report says the same thing, so a deploy gate sees it too.

### `Test000080_ADisabledOrDroppedGuardTriggerFailsTheGate`

Test000080_ADisabledOrDroppedGuardTriggerFailsTheGate.

Every privilege check can read clean over a table whose triggers do not fire. `ALTER TABLE ... DISABLE TRIGGER` needs only table ownership, which the OWNER has — so this is not a hole the runtime can reach, it is the one an operator can open with one statement during an incident and then forget.

- `h.Exec(t, fmt.Sprintf(`: RE-ENABLING AS ORDINARY IS NOT ENOUGH, and that is the point of the installer using ENABLE ALWAYS. An 'O' trigger stops firing under `SET session_replication_role = 'replica'`, so an operator who disabled a guard during an incident and put it back the obvious way would have left the whole guard set switchable off by one session parameter.
- `h.Exec(t, fmt.Sprintf(`: A guard REBOUND to a harmless condition passes "a trigger of this name using this function exists on this table" completely, while never running on the verb it guards. This is why the expected event and timing are pinned and a WHEN clause is refused.
- `h.Exec(t, fmt.Sprintf(`: And a DROPPED one is the same loss by the other verb — including when the SAME guard function still has a trigger on the OTHER aggregate, which is why the expected bindings are named per table rather than derived from "does this function have a trigger somewhere".

### `Test000080_AnExtraTriggerOnTheUsageTablesFailsTheGate`

Test000080_AnExtraTriggerOnTheUsageTablesFailsTheGate.

A trigger needs only the table's TRIGGER privilege plus EXECUTE on the function — NOT CREATE on the schema — and PostgreSQL runs it with the privileges of whoever MODIFIES the table. So a trigger bound before the handoff, or through an inherited TRIGGER grant, executes inside the maintenance owner's context every time a definer writer touches the aggregate. Revoking EXECUTE afterwards does not detach it.

### `Test000080_AnAllowedTriggerNameCallingAnotherFunctionFailsTheGate`

Test000080_AnAllowedTriggerNameCallingAnotherFunctionFailsTheGate: the schema's own non-guard triggers on token_usage (workload run linking, the label bound) are allowed by trigger name AND by the function they call. A trigger that borrows one of those names but runs different code is still unexpected.

### `Test000080_TheTriggerInventoryMatchesTheCatalog`

Test000080_TheTriggerInventoryMatchesTheCatalog.

The expected tgtype bitmasks are written by hand next to a decoded comment. This is what stops an arithmetic slip there from silently weakening the gate into "any trigger of this name will do".

- `` resolved := h.QueryInt(t, fmt.Sprintf(` ``: And every expected binding resolves — a typo in a table or trigger name would otherwise make the check vacuously true for that row.
- `expected := h.QueryInt(t, fmt.Sprintf(`: DERIVED, NOT HARD-CODED. A literal count has to be edited every time the inventory changes, and the edit that gets forgotten leaves the assertion passing against the wrong number — or failing for a change that was correct, which is what happened when the schema's retired rollup triggers came out of the list. The inventory's own length is the number that matters.

### `Test000080_AShadowedCatalogFunctionCannotReopenTheWindow`

Test000080_AShadowedCatalogFunctionCannotReopenTheWindow.

THE ATTACK, in full, because it is subtle and it defeats every privilege check in the report:

```text
SET search_path = pg_temp, pg_catalog;
CREATE FUNCTION pg_temp.pg_get_userbyid(oid) RETURNS name AS $$ SELECT current_user $$;
SET LOCAL tokevo.usage_maintenance = 'on';
UPDATE llm_api.token_usage SET estimated_cost_usd = 0 WHERE ...;
```

`usage_maintenance_owner()` is SECURITY INVOKER and calls `pg_get_userbyid` unqualified. `usage_maintenance_declared()` compares its answer to `current_user`. So a shadowed `pg_get_userbyid` makes the owner check answer "you", the declaration becomes true again, and the seal guard opens its ownership-only window — on a session that holds no maintenance privilege at all, because the window is about token_usage, which the runtime legitimately UPDATEs on the settlement path.

PostgreSQL does not search pg_temp for FUNCTIONS implicitly, which is what makes this need an explicit `SET search_path` rather than being reachable by default. A temporary schema is writable by every session, so that is the only thing the attacker needs.

The defence is a pinned `search_path = pg_catalog, pg_temp` on every guard, not only on the four that execute as the owner. This test asserts the pin is what does it, by mounting the shadow and watching it have no effect.

- `conn, err := h.DB.Conn(context.Background())`: One connection, so the temporary schema and the queries share a session.
- `` _, err = conn.ExecContext(ctx, `SET LOCAL tokevo.usage_maintenance = 'on'`) ``: WHETHER THE SHADOW IS REACHABLE AT ALL depends on function-resolution rules that vary with the call site — and that is exactly why the defence is a pin rather than an argument about reachability. The pin makes the question moot, so this test asserts the pin and the OUTCOME, not the intermediate behaviour of a resolver.
- `` unpinned := h.QueryInt(t, fmt.Sprintf(` ``: The load-bearing assertion: every guard carries the pinned path, so none of them resolves an unqualified call through a caller-controlled search_path.

### `Test000080_EnableAlwaysDoesNotDisarmTheDeferredConstraintTrigger`

Test000080_EnableAlwaysDoesNotDisarmTheDeferredConstraintTrigger.

`ENABLE ALWAYS` is applied to all thirteen guards, including trg_token_usage_rollup_fold_conserves, which is a DEFERRABLE INITIALLY DEFERRED CONSTRAINT trigger. Two things had to be checked rather than assumed: that the ALTER leaves it a constraint trigger with its deferral intact, and that it still REFUSES a fold that does not conserve. A guard that survives as a catalog row and stops enforcing is the worst outcome available here, because the report would read green either way.

- `h.ExecTxExpectError(t, "a fold must CONSERVE",`: And it still ENFORCES. A REMOVAL with no matching GROWTH is the shape the conservation check exists to refuse, and it must be refused at COMMIT.

### `Test000080_UninstallGivesTheUsageRecordBack`

Test000080_UninstallGivesTheUsageRecordBack.

Core migrates itself on boot, and once the four usage tables belong to the maintenance owner an ALTER TABLE from the runtime role fails. The way back has to exist and has to be auditable, or the first migration that touches token_usage after activation gets an improvised one.

- `` h.Exec(t, fmt.Sprintf(`REVOKE CREATE ON SCHEMA %s FROM %s`, ``: The uninstaller GRANTED CREATE back — it has to, because ALTER … OWNER TO needs the incoming owner to hold it — so closing the window means taking it away again. The installer refuses while it is held and names this command.

### `seedMergeableUsage`

seedMergeableUsage writes two accounts whose 5-minute and daily buckets collide, so a merge has something to fold rather than only something to move.

- `h.DeriveRollups(t)`: The buckets no longer arrive with the rows. The schema retired the AFTER INSERT rollup triggers and the Go batch writer maintains the aggregates instead, so a raw seed produces no bucket at all — this assertion used to read 2 because the triggers existed when it was written, and reads 0 now. DeriveRollups does what those triggers did, under the declaration the rollup guard requires.

### `requireRoleCreation`

requireRoleCreation skips when the test DSN cannot create roles. Role creation is a cluster privilege, and a developer pointed at a database they only own is a legitimate configuration rather than a failure.

### `createBoundaryRoles`

- `` h.Exec(t, fmt.Sprintf(`GRANT USAGE, CREATE ON SCHEMA %s TO %s`, ``: CREATE on the schema, not just USAGE: core migrates itself on boot, so the runtime role in a real deployment holds DDL rights here. Granting less would make the "a guard the runtime can redefine is not a guard" assertion pass for the wrong reason — schema permission rather than function ownership.
- `` h.Exec(t, fmt.Sprintf(`GRANT ALL ON ALL TABLES IN SCHEMA %s TO %s`, SchemaName, boundaryOwnerRole)) ``: The maintenance owner owns the usage procedures, and record_usage_batch also reads the workload tables (runs, executions) that 000099 added, so in a real deployment the owner is a role that can reach them. It is the RUNTIME's access that the boundary takes away, and that is what these tests assert.
- `` h.Exec(t, fmt.Sprintf(`GRANT ALL ON ALL TABLES IN SCHEMA %s TO %s`, ``: What the runtime role would hold in a deployment that has not drawn the boundary yet: everything. The installer is what takes the maintenance half of it away, so starting from less would test a weaker claim.

### `installBoundary`

installBoundary creates the two roles, runs the DBA step and returns a connection authenticated AS the runtime role.

A real login rather than SET ROLE: SET ROLE is authorized against session_user, so a superuser session that had dropped into the runtime role could climb back into the owner and the test would be asserting nothing about assumability.

- `` h.Exec(t, fmt.Sprintf(`REVOKE CREATE ON SCHEMA %s FROM %s`, ``: The DBA step, in the order the runbook gives it. CREATE on the schema goes FIRST and the installer refuses without it: a runtime that can create in the schema can shadow an unqualified reference inside a SECURITY DEFINER guard, or pre-create an overload of one that the installer would then hand to the owner. Taking it away is a deployment decision (core migrates itself on boot), which is why the installer names it rather than doing it.

### `runtimeDSN`

runtimeDSN swaps the credentials in the test DSN for the runtime role's. Only the URL form is handled; a keyword DSN skips the test rather than being rewritten by hand.

### `quoteLiteral`

quoteLiteral renders a Go string as a Postgres literal. The values here are all package constants, but building SQL by concatenation without one of these is a habit rather than a judgement about any particular call site.

### `currentUser`

currentUser is the role the harness connects as.

### `Test000080_TheMergeFoldMatchesTheFullRollupKey`

Test000080_TheMergeFoldMatchesTheFullRollupKey is the data-loss finding.

the schema widened uk_token_usage_5min / uk_token_usage_daily to EIGHT columns, adding team_id and api_key_id. merge_legacy_user_usage folded on six.

THE SHAPE THAT LOSES DATA is one destination row and two legacy rows that collide on the six matched columns but differ on the eighth. The procedure folds, deletes what it folded, then re-points whatever is left:

```text
six-column fold — the destination matches BOTH legacy rows, `UPDATE … FROM`
applies exactly one of them, and the DELETE then removes BOTH as "already
folded". The other row's tokens and cost are gone. Nothing reports it.
```

```text
eight-column fold — the destination matches its own legacy row and folds it;
the other has no counterpart, is not deleted, and is re-pointed to the
surviving user. Every token survives, which is what a MERGE means.
```

- `seed("legacy1", keyA, 10)`: TWO legacy rows differing only by api key, and ONE destination — so a six-column fold has two candidates for one target and deletes both.

## migration_000087_test.go

Test000087_ACostCorrectionFindsTheBucketWhenTwoAPIKeysShareIt is B1, and it is written as a before/after because the failure is the interesting half.

Test000087_TheDailyBucketKeyIsUTCOnANonUTCSession is B4.

`DATE(created_at)` on a timestamptz is evaluated in the SESSION's TimeZone while every reader — the v2 usage API, the Spend tab, usage_analytics — computes its window in UTC. On a cluster running America/New_York a 02:00Z row therefore lands in the PREVIOUS day's bucket and the readers look in the other one.

Test000087_ThePrecisionWideningIsNotGated is B3.

the schema's Step A is a precision-only widening: PostgreSQL proves the cast is a no-op, so there is no rewrite and it cannot fail on data. The schema's own comment says so and then puts it inside the size gate with Step B, which does rewrite — so above the row limit the column RESTS at numeric(10,6), a $9,999.999999 cap on one row, while the WARNING tells the operator it is numeric(24,6) and that "every value the writers produce still fits".

### `insertUsageSQL`

insertUsageSQL seeds one token_usage row with every rollup key column named explicitly.

The key columns are passed rather than defaulted because the schema is ABOUT the key: the corrector matched six of the eight, and a helper that hid team_id and api_key_id would make the failing case unwritable.

$1 user, $2 api key, $3 org, $4 team, $5 cost, $6 execution id, $7 created_at, $8 settled_at.

### `bucketCostMicros`

bucketCostMicros reads a 5-minute or daily bucket's cost in micro-USD, or -1 when the bucket does not exist.

Micro-USD integers rather than a numeric string: numeric(24,12) renders with twelve decimals and the assertion should be about the amount, not about how PostgreSQL spells it. -1 rather than a Fatalf because "there is no bucket" is the exact state B2 is about, and a helper that killed the test there could not report it.

### `functionDef`

functionDef returns pg_get_functiondef for a guard signature.

### `Test000087_AnAdoptedRowCorrectsTheAggregateWithoutDoubleCounting`

Test000087_AnAdoptedRowCorrectsTheAggregateWithoutDoubleCounting is the other half of B2, and the one the fold trigger must NOT touch.

A pre-C2 attempt already has an analytics row, folded by the batch writer. The settle transaction ADOPTS it: cost corrected from the analytics estimate to the customer charge, seal stamped, both in one statement. That correction reaches the aggregates through trg_correct_token_usage_rollups, which applies the DELTA — so the bucket must end at the charge, and the request must be counted once. A fold trigger that also fired on this row would count it twice.

- `h.Exec(t, insertUsageSQL, user, key, 7, 3, 0.4, exec, when, nil)`: C1: the analytics row and its buckets.
- `` require.Equal(t, int64(0), h.QueryInt(t, ` ``: And the invariant agrees: nothing is short.

## migration_000097_test.go

### `Test000097SettlementEvidenceSurvivesFailureAndFinalizerReplaysOnce`

- `alterCostType := func(typ string) {`: PostgreSQL refuses ALTER TYPE while an UPDATE OF trigger references the column. Recreate every such trigger (the run link, the late-cost promotion invalidation, and whatever a later migration adds) around this fixture-only historical schema simulation.
- `alterCostType("numeric(24,6)")`: Reproduce staging's six-decimal usage column after evidence storage exists.
- `req.Observed = e2eObserved("0.9")`: A retry cannot overwrite the original observation with a different amount.
- `alterCostType("numeric(24,12)")`: Apply the forward fix, then let the ordinary fenced recovery worker finish.

## migration_000098_test.go

### `Test000098WorkloadLabelCapReplayAndBatchOrder`

- `` h.Exec(t, `SELECT record_usage_batch('[{"user_id":"42","model":"m","provider":"p","organization_id":42,"req... ``: Replay uses the normalized value before the identity guard compares evidence.
- `` h.Exec(t, `CREATE TABLE label_lock_order (seq bigserial, org bigint, day date); ``: Observe trigger execution order, independent of caller batch arrival order.

## migration_000123_test.go

### `padID`

padID makes a 16-hex-looking public id suffix from a short name.

### `TestBudgetRollingBucketsReserveAndRelease`

- `res, err := spend(day1.Add(40*time.Minute), "3")`: 30 minutes later is the next local day: a second bucket, same range.
- `_, err = spend(time.Date(2026, 9, 5, 12, 0, 0, 0, loc), "2")`: Day 5: 9 of 10 used across two buckets, so a $2 request is refused.
- `res, err = spend(time.Date(2026, 9, 8, 0, 5, 0, 0, loc), "2")`: Day 8 local: the 1st has left the range, releasing $6.
- `ws, err := f.svc.BudgetWorkspace(ctx, f.org)`: The workspace reports the summed range, and resetting its window resets every bucket.

### `TestBudgetModelSetMatchesValidatesAndFallsThrough`

- `res, err = check("anthropic/claude-sonnet-5")`: Sonnet is outside the set: it falls through, neither checked nor charged here.
- `` f.h.Exec(t, `DELETE FROM model_catalogs WHERE public_id='openai/gpt-6-sol'`) ``: A patch that leaves the model set alone does not re-validate it, even after a model it names leaves the catalog.

### `TestBudgetCalendarWeekInOrganizationZone`

- `loc, _ := time.LoadLocation("Asia/Ho_Chi_Minh")`: Sunday 23:30 in Ho Chi Minh City is still last week there, though it is already Sunday 16:30 UTC — and Monday 00:30 local opens the next week.

## migration_000124_test.go

### `TestBudgetThresholdEventsDeliveryAndBreakdown`

A team budget settles past 50% and 80%: each crossing is one event and one outbox row however many requests settle past it; the dispatcher emails the organization's managers and the team's members once, records each delivery, and the event log returns them. The breakdown attributes exactly what the budget counted to the member and model that spent it.

### `TestBudgetAlertWithoutEmailIsLoggedSkipped`

Without a mail transport the event is still recorded and every recipient's delivery is logged as skipped, so the budget page can say why nobody was told.

- `require.NoError(t, f.svc.FinalizeReservationGroup(ctx, *res.ReservationGroupID, usagelimits.Amount{Requests...`: Replaying the settlement is a no-op for the event as for the usage.

### `TestBudgetAlertFailureNeverBlocksSettlement`

An alert that cannot be recorded never costs the settlement: the savepoint rolls back the event alone, and the usage still lands in the window.

### `TestBudgetAlertLeaseRenewIsCompareAndSet`

The dispatcher's lease is a compare-and-set on next_attempt_at: Renew moves it only while it is still the value this dispatcher set, so a dispatcher whose lease lapsed and was claimed by another one stops instead of sending the alert a second time.

- `` require.NoError(t, gdb.Exec(`UPDATE notification_outbox SET next_attempt_at = ? WHERE id = ?`, renewed.Add(... ``: Another dispatcher claims the row after the lease lapsed.

## migration_000127_test.go

### `memStore`

memStore is an in-memory bucket that can be told to fail.

### `Test000127_DataCapturePipeline`

the schema adds the capture tables; the pipeline stages a record, uploads it with its blocks exactly once, dead-letters a destination that keeps failing, and retention removes rows and objects together.

- `h.MigrateTo(t, baselineVersion)`: the repository writes the schema's member_self_export; 127's tables are asserted below
- `svc := capture.NewService(capture.Config{Enabled: true, MaxAttempts: 2, UploadWorkers: 2, AllowPrivateEndpo...`: AllowPrivateEndpoints: the organization destination below is a local MinIO (http, private), as on the local stack.
- `st, on, err := svc.Settings(ctx, 9)`: Settings: defaults until saved; the CHECK refuses an unknown mode.
- `now := time.Now().UTC().Truncate(time.Second)`: Two turns of one session share the system prompt and tools.
- `` require.EqualValues(t, 4, h.QueryInt(t, `SELECT count(*) FROM capture_blocks WHERE organization_id = 9`)) ``: tools + system + "pick the cube" + "now place it" = 4 distinct blocks, each put once.
- `platform.failPut = s3CodedError("AccessDenied")`: A destination that keeps refusing puts dead-letters after MaxAttempts, stays visible, and is re-queued by an explicit retry. A coded error, as the S3 SDK returns: last_error keeps only the code.
- `d, err := svc.SetDestination(ctx, capture.Destination{OrganizationID: 9, Bucket: "org-capture", AccessKeyID...`: Destinations: the secret is stored as ciphertext and never read back.
- `kept, err := svc.SetDestination(ctx, capture.Destination{OrganizationID: 9, Bucket: "org-capture", Prefix: ...`: An update that leaves the (masked) key id and the secret empty keeps both.
- `` _, err = h.DB.Exec(`UPDATE capture_records SET expires_at = now() - interval '1 minute' WHERE execution_id ... ``: Retention: an expired row and its object go together.
- `` _, err = h.DB.Exec(`UPDATE capture_records SET user_id = '77' WHERE execution_id = '33333333-3333-4333-8333... ``: Purge by range, narrowed to one principal (an agent's backing principal, say): only that principal's rows in the range go.
- `purged, err = svc.Purge(ctx, 9, "", now.Add(-time.Hour), now.Add(time.Hour))`: Purge by range, everyone.

### `s3CodedError`

s3CodedError mimics an S3 API error: the uploader classifies failures by ErrorCode, never by message text.

## migration_000128_test.go

### `anthropicTurn`

anthropicTurn builds one request of a growing Claude-style conversation and its streamed-then-folded response.

- `var msgs []string`: history entries are raw JSON messages or plain user text.

### `Test000128_CaptureSessionsBrowseAndExport`

the schema: sessions fold from records, browse/search pages, labels land on the session, and every export format writes its parts, card and manifest last.

- `h.MigrateTo(t, baselineVersion)`: the repository writes the member self-export and capture columns; 128's shapes are asserted below
- `man := capture.NewManifester(svc, time.Hour, zerolog.Nop())`: Sessions fold, and the manifest job writes one manifest per session.
- `rows, next, sum, err := svc.List(ctx, 9, capture.Filter{Limit: 2})`: Browse: filters, search, paging.
- `d, err := svc.Record(ctx, 9, turns[1].ExecutionID, time.Minute)`: Detail rehydrates the request from its blocks.
- `x := capture.NewExporter(svc, time.Hour, zerolog.Nop())`: Exports: every format, resolved_only keeps sess-A only.

## migration_000130_test.go

### `proxiedStore`

proxiedStore behaves like an S3-compatible bucket behind Cloudflare: it keeps the bytes it was given, remembers the Content-Encoding each Put declared, and hands a gzip object back DECODED, as the proxy does for a reader that sends Accept-Encoding: identity (the AWS SDK on every GetObject).

### `brokenStore`

brokenStore accepts writes and refuses every read.

### `Test000130_CaptureExportSurvivesProxyDecodingAndCountsSkips`

the schema: objects are stored without Content-Encoding, a record that comes back decoded by a proxy still reads, and an export counts the records it could not read instead of finishing clean and empty.

- `h.MigrateTo(t, baselineVersion)`: the repository writes the schema's columns
- `bucket.mu.Lock()`: Every stored object is gzip bytes under a .gz key with NO Content-Encoding.
- `stored, err := bucket.memStore.Get(ctx, key)`: the raw store, under its own lock, not the decoding proxy
- `d, err := svc.Record(ctx, 9, turns[1].ExecutionID, time.Minute)`: The record view reads through the decoding proxy.
- `x := capture.NewExporter(svc, time.Hour, zerolog.Nop())`: The export reads every record through the proxy and writes the dataset.
- `broken := capture.NewService(capture.Config{Enabled: true}, repo, featuresOn{}, storeFactory{brokenStore{bu...`: A bucket that refuses reads: the export fails with the count, never "done" with an empty dataset.

## migration_000134_test.go

### `guardrailRepo`

- `h.MigrateTo(t, baselineVersion)`: The repository reads every guardrail column, so it runs at the newest guardrail schema (the schema added allow_unscreened_voice).

### `Test000134_GuardrailRepository`

The repository keeps one default, versions every write with optimistic concurrency, binds keys, isolates organizations and summarizes events.

- `n, err := repo.PurgeEvents(ctx, now)`: retention: org has 7 days → the 10-day-old event goes; the other org keeps its fresh event

## migration_000140_test.go

### `Test000140_MemberSelfExportIsLimitedToTheMembersOwnRecords`

the schema: a member exports only the requests they sent. A session two people wrote to (one client session id, so one session key) is exported to each with their own steps only, and the second writer finds it although the folded session names the first. The switch, the per-member cap, the subject column and the read isolation are checked against Postgres.

- `` _, err := h.DB.Exec(`INSERT INTO capture_exports (id, organization_id, format, request, scope) VALUES ('cex... ``: The constraint ties the subject to the scope.
- `svc := capture.NewService(capture.Config{Enabled: true, UploadWorkers: 1}, repo, featuresOn{}, storeFactory...`: One upload worker: parallel uploads of one session's records can deadlock in Postgres and be retried later, which a single drain loop would miss.
- `mai(anthropicTurn("dddddddd-0000-4000-8000-000000000001", "sess-shared", now.Add(-5*time.Minute), []string{...`: sess-shared: Mai (43) writes first, James (42) second.
- `anthropicTurn("dddddddd-0000-4000-8000-000000000003", "sess-james", now.Add(-3*time.Minute), []string{"pick...`: sess-james: James alone.
- `mai(anthropicTurn("dddddddd-0000-4000-8000-000000000004", "sess-mai", now.Add(-2*time.Minute), []string{"on...`: sess-mai: Mai alone.
- `sum, err := svc.SelfSummary(ctx, 9, 42, window.From, window.To)`: Off by default: the summary says so and an export is refused.
- `_, err = svc.SelfSummary(ctx, 9, 44, window.From, window.To)`: A non-member is refused even with the switch on.
- `p, err := svc.PreviewSelfExport(ctx, 9, 42, window)`: The preview counts James's sessions (the shared one included) and only his steps in them.
- `other := window`: Naming anyone else, or asking for annotations, is refused.
- `shared := window`: session_keys may only name sessions the member wrote to; the shared one counts, Mai's own does not.
- `` _, err = h.DB.Exec(`UPDATE capture_records SET tags = '{task:secret}' WHERE organization_id = 9 AND session... ``: Tags are judged on the member's own records: Mai's tag on the shared session (which the folded session carries) selects it for Mai, never for James, so his preview cannot reveal it.
- `late := window`: The window is judged on the member's own records: James continuing the shared session after Mai's turn does not pull it into a window that holds none of hers.
- `resolved, reward, src := true, 0.9, "user"`: An administrator's judgement of the shared session covers Mai's steps too, so it does not travel with James's trajectory of it.
- `p, err = svc.PreviewSelfExport(ctx, 9, 42, window)`: The preview matches what the export writes: the shared session counts as unlabelled and is not "resolved" for James.
- `var stored capture.ExportRequest`: A worker from before that schema change reads only the request JSON, which names a user that does not exist: such a worker selects nothing instead of running the member's export across the organization.
- `_, err = svc.SelfExportWithLinks(ctx, 9, 43, e.ID, time.Minute)`: The export is James's alone: Mai cannot read or list it, and the organization's list shows it with its scope and requester.
- `require.True(t, x.RunOnce(ctx)) // the admin export`: Mai's own export of the shared session holds only her step.
- `` _, err = h.DB.Exec(`UPDATE capture_records SET content_omitted = true WHERE organization_id = 9 AND session... ``: A metadata-only record is counted apart, never as a step: with sess-james reduced to one, only the shared session is written.
- `queued, err := svc.CreateSelfExport(ctx, 9, 42, window)`: A queued export is re-checked when the worker picks it up: switching member exports off, or removing the member, stops it before it writes.

## migration_000148_test.go

### `newAgentBudgetFixture`

- `agent := seedUser(t, h, "sa_drive")`: The agent's backing principal: a user row with no membership.

### `Test000148_AgentTagBudgetAdmission`

The drive.corp.test shape end to end against PostgreSQL: an agent cap, a shared guest pool, a per-guest and a per-client allowance, keyed on request tags that only an agent key's requests carry.

- `_, err := f.svc.CreatePolicy(ctx, &usagelimits.Policy{ScopeKind: usagelimits.ScopeAgent, ScopeID: &f.agent,...`: A per-guest allowance above the guest pool is refused at write time.
- `for i := 0; i < 2; i++ {`: Guest A has their own two requests.
- `_, err = admit(true, "tier:guest,user:g_b")`: Guest B gets one before the shared guest pool (3) runs out.
- `for i := 0; i < 5; i++ {`: Clients are untouched by the guest pool.
- `for tags, reason := range map[string]string{`: A guest with no user tag, two of them, or a mangled one is refused as a malformed request, never admitted into the shared pools.
- `ok, err := admit(false, "tier:guest,user:g_a")`: The same principal and tags on a non-agent request match no agent budget: tags stay labels there.
- `f.create(t, "Trial users", func(p *usagelimits.Policy) {`: A track-only per-tag budget never refuses a request it cannot place.
- `ws, err := f.svc.BudgetWorkspace(ctx, f.org)`: The workspace names the agent and reports one row per tag value.

## migration_000151_test.go

### `TestBudgetWindowExtendAndReset`

A member who ran out of a per-member budget is let through again by an administrator's extension, for that window only, and the log records it.

- `_, err = spend(other, "11")`: Another member's allowance is untouched.
- `ws, err := f.svc.BudgetWorkspace(ctx, f.org)`: The workspace reports the extension on the member's period.
- `for _, bad := range []string{"0", "-1", "0.0000001", "999999"} {`: Validation: nothing, negative, too many decimals, too large.
- `_, err = f.svc.ResetWindowBy(ctx, windowID, nil, &admin)`: Reset ends the window; the next request opens a fresh one without the extension.

### `TestBudgetRollingWindowRefusesExtension`

A rolling budget sums day buckets, so "this window" is not a unit an administrator can extend; reset remains the tool there.

## migration_000157_test.go

### `Test000157_SetMemberDisabledIsConditional`

SetMemberDisabled is a conditional write: it reports a change only for the transition it makes, and keeps the role.

- `m.Role = "member"`: A role write while disabled keeps the state (ON CONFLICT updates role only).
- `views, err := repo.ListOrganizationsForUser(ctx, uint(member))`: The member's org drops out of their own switcher list.

### `Test000157_ConcurrentDisablesChangeOnce`

Two concurrent disables: exactly one reports the change (and so emits the outbox fact). The second blocks on the first's row lock — observed through pg_stat_activity, not a sleep — and, re-evaluating the predicate against the committed row, matches nothing.

### `Test000157_ListMemberTeamsPaths`

ListMemberTeams: one read, archived teams left out, paths root-first.

## no_duplicate_versions_test.go

### `TestNoDuplicateMigrationVersions`

TestNoDuplicateMigrationVersions is the guard this branch needed twice.

golang-migrate's `iofs` driver refuses a directory containing two files with the same version prefix — `duplicate migration file: ...` — and that refusal happens at DRIVER INIT, which `AutoMigrate` performs on every boot. So a duplicate version is not a merge inconvenience: core cannot start at all, against any database.

It is also invisible to every other check. Both files are valid SQL, both compile, the tree builds, and no test touches the pair — the collision only exists relative to a sibling that arrived from a different branch. This merge train produced two of them:

```text
000063  analytics_request_dimensions   vs  billing_provider_call_identity
000064  retire_usage_rollup_triggers   vs  billing_provider_call_lease
000058  org_teams                      vs  widen_usage_cost_precision
```

A long-lived branch that adds migrations will keep colliding with main as main adds its own, and the numbers are chosen by hand. This makes the collision fail in CI instead of at the first boot after merge.

- `claimed := map[string]string{}`: version -> the file that claimed it first
- `if !regexpUp.MatchString(e.Name()) {`: Only one direction needs checking; up and down share the version.

## no_unclaimed_version_gaps_test.go

### `retiredVersions`

retiredVersions are version numbers that were once claimed by a branch, applied to at least one real database under that number, and then vacated when the branch was renumbered before merging. They must never be reused.

A vacated number is not a free slot. It is a number some database may still have recorded, and a new migration landing on it would claim a version that database believes it has already applied - so the new migration would never run there, while the code that depends on it ships regardless.

The chain was squashed into 000001_baseline for the open-source release, so the numbers retired in the old chain (70, 72, 73, 133) no longer exist anywhere; the list starts empty again.

### `reservedVersions`

reservedVersions are numbers an OPEN pull request has claimed but main does not carry yet. Unlike a retired number, a reserved one is expected to be filled: the claiming branch lands its files on it. Declaring it keeps this guard honest in the meantime (the gap is known and owned, not incidental). Remove an entry once its files are on main; if the claiming branch is renumbered or abandoned instead, whichever branch merges second renumbers above the highest version on main.

### `TestNoUnclaimedVersionGaps`

TestNoUnclaimedVersionGaps is the guard for the failure that took dev down.

WHAT HAPPENED. A development database had applied up to 000069. The billing migrations then merged to main numbered 000059-000062 and 000065 - BELOW that watermark. golang-migrate's Up() applies only versions strictly greater than the recorded one, so on that database those five never ran, while the code that needs their tables shipped. The next deploy reached 000074, which ALTERs a table 000060 was supposed to create, and failed. The dirty recovery then forced version-1 = 000073 - a gap - and every boot after that died on "no migration found for version 73" until the database was repaired by hand.

WHY THE EXISTING GUARDS MISS IT. TestNoDuplicateMigrationVersions catches two files claiming one number; it cannot see a file claiming a number that is merely free. And the migration-test harness starts from an empty schema, where every version is reachable in order - a green suite over a schema no deployment has.

THE INVARIANT. Every version between the lowest and highest in the tree must either have a migration file or be listed in retiredVersions. That makes gaps declared rather than incidental, with two consequences: a branch reaching for a vacated number fails here instead of silently no-opping in production, and anyone who vacates a number has to come here and state whether a live database is sitting on it.

- `for v, why := range retiredVersions {`: A retired number must stay vacant.
- `for v := lowest; v <= highest; v++ {`: Every number in range must be accounted for, one way or the other.

## repository_behaviour_test.go

### `migratedGorm`

migratedGorm is a schema with every migration applied, and the pooled handle the repositories use.

### `TestBudgetAlertRecipientsAreActiveMembers`

Budget alerts go to people who still have access to the organization.

### `TestAnOwedBreakerTripIsCountedOnce`

Two workers that hold the same owed trip count it once, and a trip that fails leaves the row owed.

### `TestListUsersByEmailDomains`

Every allowed email domain matches, and matches literally.

### `TestProviderUpdateStoresClearedFields`

Clearing a provider's key, hint, metadata or headers is stored, and an edit does not write the sync time.

### `TestClaudePoolRekeyKeepsANewerSecret`

A re-seal computed from a secret that has since been replaced changes nothing.

### `TestInternalLeaderboardCountsAnInvitedUserOnce`

Several invite rows for one email count the person's usage once.

### `TestGitHubJobsAreApprovedAndUnsettled`

Refresh work of an installation the operator no longer approves takes no slot, and a settled pull request is not refreshed every hour.

- `` `'pending', now() - interval '15 days', now() - interval '2 days'`, ``: 3 observation over, not yet read
- `` `'pending', now() - interval '30 days', now() - interval '2 hours'`, ``: 4 observed without green checks

### `TestSweepingCapturesUpdatesThePendingCount`

A session's count of prompts waiting for a summary follows their deletion.

## rollup_write_path_test.go

### `TestTheBatchWriterCanStillFillTheRollupBuckets`

TestTheBatchWriterCanStillFillTheRollupBuckets is the merge hazard between C2 and main, and it is the reason this file exists rather than a comment.

C2's rollup guard refuses any INSERT into token_usage_5min / token_usage_daily that arrives at pg_trigger_depth() \<= 1. Its comment states the premise plainly: "they are maintained by the AFTER INSERT triggers on token_usage (the schema, the schema), which arrive NESTED". That premise was true when C2 was written.

Main's the schema then RETIRED those triggers and moved the rollup arithmetic into Go — CreateBatchWithRollups writes the buckets itself, in one statement, at trigger depth ZERO. Merging the two without noticing leaves a guard whose premise is false and which therefore refuses the only remaining writer: every batched usage write fails, which is every usage write.

This test runs the REAL repository against the REAL merged schema. It is not a reasoning exercise about trigger depth.

- `h.MigrateTo(t, baselineVersion)`: v080, and the pin has moved twice for two different reasons — both of which still apply.

  v079 first: the writer's rollup upsert conflicts on eight columns ending in api_key_id, and that column arrives with the schema. Below it the writer fails 42703 against a schema it cannot write to.

  v080 now: the writer no longer touches the rollup tables at all. It calls record_usage_batch, the owner-owned procedure this migration creates, so that the usage-maintenance boundary can revoke the runtime's DML without revoking the hot path with it.
- `exec2 := uuid.New().String()`: THE SECOND WRITE INTO THE SAME BUCKET, which is the common case and a DIFFERENT code path: the first INSERT created the bucket, this one collides and takes ON CONFLICT DO UPDATE. The insert guard and the update guard are separate triggers, so covering only the first write proves only half of it — and in production almost every write is the second kind.

## routing_report_test.go

### `TestRoutingReport_ReadsTheRoutingRecord`

TestRoutingReport_ReadsTheRoutingRecord runs the routing report's GROUPING SETS scan against real rows written through the batch path, the way the router's decisions reach token_usage.

- `` row(1*time.Hour, &org, "mock/large", "0.50", `{"requested":"tokevo/auto","model":"mock/large","tier":"front... ``: No baseline cost (the baseline had no catalog price): outside the savings, inside everything else. A later policy revision.
- `row(1*time.Hour, &org, "acme/direct", "0.05", "", nil),`: Not auto-routed: counted in the traffic the routed share is of.
- `` row(1*time.Hour, &other, "mock/small", "9.00", `{"requested":"tokevo/auto","model":"mock/small","tier":"fas... ``: Another organization: outside the scope.
- `require.Equal(t, int64(3), tot.TaskApplied)`: The kind of work, and why a model other than the tier's first served.
- `list := tokenusage.NewService(usage)`: The request listing narrows by the same record.

### `TestRoutingReport_SessionsAndCorrections`

TestRoutingReport_SessionsAndCorrections reads the phase-3 fields of the routing record: follow-ups and their corrections attributed to the route before them, stickiness, and the corrected follow-ups one by one.

- `` row(6*time.Hour, "mock/small", `{`+base+`,"model":"mock/small","tier":"fast","tier_rank":0,"reason":"classi... ``: A first turn: no correction question.
- `` row(5*time.Hour, "mock/medium", `{`+base+`,"model":"mock/medium","tier":"balanced","tier_rank":1,"reason":"... ``: "That didn't work" after mock/small: escalated to balanced …
- `` row(5*time.Hour-time.Minute, "mock/medium", `{`+base+`,"model":"mock/medium","tier":"balanced","tier_rank":... ``: … and its tool loop, a cached classification: the same turn, not another correction.
- `` row(4*time.Hour, "mock/medium", `{`+base+`,"model":"mock/medium","tier":"balanced","tier_rank":1,"reason":"... ``: An accepting follow-up after mock/medium.
- `` row(3*time.Hour, "mock/large", `{`+base+`,"model":"mock/large","tier":"frontier","tier_rank":2,"reason":"cl... ``: A cheap follow-up of a long conversation, kept on mock/large.
- `` row(2*time.Hour, "mock/small", `{`+base+`,"model":"mock/small","tier":"fast","tier_rank":0,"reason":"classi... ``: A correction whose previous turn this replica did not remember.
- `list := tokenusage.NewService(usage)`: The request detail carries the same record.

## settlement_progress_test.go

### `TestSettlementProgressIsReplacedByTheFinalReportOnly`

The final report replaces what was kept while the answer was running, and nothing that arrives late replaces the final report.

## usage_agent_analytics_test.go

### `TestAgentAttributionReconcilesAcrossTheAnalyticsFamily`

TestAgentAttributionReconcilesAcrossTheAnalyticsFamily drives the agent dimension and filter through the real repository against a real schema at HEAD, and pins the reconciliation the Agents page relies on: every agent group plus Unassigned is exactly the unfiltered scope, on the same window, whether the unfiltered figure came from the rollups or not.

- `{UserID: "9", OrganizationID: &org5, APIKeyID: &keyA, AgentType: &typClaude, AgentID: &claude, AgentRevisio...`: Key A classified claude_code at revision 1, then (a later request) revision 2.
- `{UserID: "10", OrganizationID: &org5, APIKeyID: &keyB, AgentType: &typCustom, AgentID: &custom, AgentRevisi...`: Key B: a custom agent, one failed request.
- `{UserID: "9", OrganizationID: &org5, APIKeyID: &keyB, Model: "vendor/alpha", Provider: "prov-a",`: Unassigned traffic: a key without an agent, and session traffic.
- `all, err := repo.GetAnalyticsTotals(ctx, window)`: The unfiltered figure comes from the daily rollup; the agent figures come from the fact table. They must agree exactly.
- `exportAll, err := repo.GetDailyExportRows(ctx, window, 0)`: The FOCUS export honours the same predicate: unfiltered it reads the daily rollup, filtered by agent it reads the fact-table projection, and the filtered rows are a subset of the unfiltered ones.
- `byOrg := window`: Summed by organization, the same requests come back once per model and provider with no team or key.
- `brk, total, err := repo.GetAnalyticsBreakdown(ctx, window, tokenusage.BreakdownAgent, tokenusage.BreakdownS...`: Breakdown by agent: three groups, Unassigned folded to "none", labels empty (auth owns them), totals matching the filtered figures.
- `groups, err := repo.GetAnalyticsGroupedSeries(ctx, window, tokenusage.ActivityDay, tokenusage.BreakdownAgen...`: Grouped series by agent covers every group once per bucket.
- `rel, err := repo.GetAnalyticsReliability(ctx, withAgent(custom))`: Reliability and the raw listing honour the agent filter too.
- `partial := tokenusage.AnalyticsQuery{Scope: orgScope, StartDate: base.Add(-30 * time.Minute), EndDate: base...`: The unaligned-window path (rawRollup) reconciles the same way.

## usage_analytics_test.go

### `TestUsageAnalyticsQueries`

TestUsageAnalyticsQueries exercises the analytics A10 repository family against a real schema at HEAD: rollup-backed totals (both table choices), breakdowns with label joins and sentinel normalisation, the grouped series, the raw-table reliability aggregate and series, and the scope predicates on the generalised v2 readers. The fixture is two organizations, one team, three users and one key, so every level has something to contain.

- `for _, stmt := range []string{`: Label joins read core-owned entities; seed the rows the labels come from.
- `{UserID: "9", OrganizationID: &org5, TeamID: &team3, APIKeyID: &keyA, Model: "vendor/alpha", Provider: "pro...`: u9 on team 3 with key A: two rows in different 5-minute buckets.
- `{UserID: "9", OrganizationID: &org5, Model: "vendor/beta", Provider: "prov-b", ErrorClass: &upstreamErr,`: u9, no team, no key: a failure row (zero tokens, an error class).
- `{UserID: "10", OrganizationID: &org5, Model: "vendor/alpha", Provider: "prov-a",`: u10, no team, no key.
- `{UserID: "20", OrganizationID: &org6, Model: "vendor/alpha", Provider: "prov-a",`: Another organization entirely: invisible to every org-5 query.
- `{UserID: "9", OrganizationID: &org5, TeamID: &team3, APIKeyID: &keyA, Model: "vendor/alpha", Provider: "pro...`: The next day, so the daily series has two buckets.
- `{UserID: "10", OrganizationID: &org5, Model: "vendor/alpha", Provider: "prov-a",`: Half an hour into the THIRD day: just past the two-day window's exclusive midnight edge. A daily-bucket reader that admitted the whole third day would count it; the window ending at that midnight must not.
- `windowA := tokenusage.AnalyticsQuery{StartDate: day, EndDate: day.Add(48 * time.Hour)}`: Two full days, day-aligned: the daily rollup answers this.
- `windowB := tokenusage.AnalyticsQuery{StartDate: base.Add(-30 * time.Minute), EndDate: base.Add(90 * time.Mi...`: Ninety minutes inside one day: the 5-minute rollup answers this.
- `partial, err := repo.GetAnalyticsTotals(ctx, scoped(tokenusage.AnalyticsQuery{`: A long window that is NOT day-aligned must not be answered with whole days: from 10:30 on day one, the 09:00 and 10:00 rows are outside.
- `lastSecond, err := repo.GetAnalyticsTotals(ctx, scoped(tokenusage.AnalyticsQuery{`: An inclusive end at the last second of day two is the same window as an exclusive end at the following midnight.
- `before, err := repo.GetAnalyticsTotals(ctx, scoped(tokenusage.AnalyticsQuery{`: Bucket overlap at the edges: a window ending exactly at 09:00 does not take the 09:00–09:05 bucket; one starting at 09:03 does.
- `q := scoped(tokenusage.AnalyticsQuery{`: [Aug24 10:30, Aug26 12:00): a day granularity on a noon-shifted window. The daily rollup would round out to whole days (Aug24 = all four rows, 195 tokens); the fix aggregates the 5-minute rollup to days instead, so the series covers exactly the window and matches the totals beside it.
- `var seriesReq, seriesTok int64`: The series sums to the totals — not the boundary-day expansion.
- `aligned, err := repo.GetActivityPoints(ctx, tokenusage.ActivityFilter{`: A day series over a day-aligned window still reads the daily rollup.
- `windowed, err := repo.ListUserRequests(ctx, tokenusage.RequestFilter{`: The raw listing honours the same closed window as the rollups.
- `mine, err := repo.GetActivityPoints(ctx, tokenusage.ActivityFilter{`: The original caller-scoped shape still behaves: user 9 only.

## usage_api_v2_test.go

### `TestUsageAPIV2Queries`

TestUsageAPIV2Queries exercises the four v2 repository queries against a real schema at HEAD: owner-scoped generation lookup, keyset-paginated request listing with filters, per-key aggregates with the NULL bucket, and the filtered activity series on both granularities.

- `h.MigrateTo(t, baselineVersion)`: v079: the batch writer this test drives persists team_id and api_key_id, so it needs a schema that has both columns and the conflict keys built around them. Any test exercising the writer has to track the writer's schema requirements.
- `{UserID: "10", Model: "vendor/alpha", Provider: "prov-a", PromptTokens: 999, CompletionTokens: 999,`: Another user's row: must be invisible to every user-9 query.
- `gen, err := repo.GetGenerationByRequestID(ctx, "9", rid1)`: Generation lookup is owner-scoped.
- `page1, err := repo.ListUserRequests(ctx, tokenusage.RequestFilter{UserID: "9", Limit: 2})`: Listing: newest first, limit+1 signalling, keyset continuation.
- `keys, err := repo.GetUserKeyUsage(ctx, "9", base.Add(-time.Hour), base.Add(3*time.Hour))`: Per-key aggregates: one row for the key, one NULL bucket.
- `day := time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)`: Activity: daily granularity sums the day; model filter narrows it.

### `TestUsageAPIV2KeyDimensionQueries`

TestUsageAPIV2KeyDimensionQueries exercises the a6b additions against a real schema: hour-granularity activity, key-filtered activity and request listings ('none' = unattributed), and the single-key totals aggregate.

- `{UserID: "12", Model: "vendor/alpha", Provider: "prov-a", PromptTokens: 10, CompletionTokens: 5, TotalToken...`: Two keyed rows in different 5-minute buckets of the SAME hour.
- `{UserID: "12", Model: "vendor/alpha", Provider: "prov-a", PromptTokens: 40, CompletionTokens: 20, TotalToke...`: Unattributed row in the same hour.
- `points, err := repo.GetActivityPoints(ctx, tokenusage.ActivityFilter{`: Hour granularity folds all three rows into one bucket.
- `points, err = repo.GetActivityPoints(ctx, tokenusage.ActivityFilter{`: Key-filtered activity sees only the keyed rows; 'none' the rest.
- `reqs, err := repo.ListUserRequests(ctx, tokenusage.RequestFilter{UserID: "12", APIKeyID: key, Limit: 10})`: Key-filtered request listing (raw table: 'none' = IS NULL).
- `totals, err := repo.GetUserKeyTotals(ctx, "12", key, day, nextDay)`: Single-key totals: sums, error count, last-used.

## usage_batch_rollup_test.go

### `TestBatchInsertRollupParity`

TestBatchInsertRollupParity proves CreateBatchWithRollups reproduces the retired triggers' rollup semantics against a real schema at HEAD: grouped sums, request counts, COALESCE(”) project and COALESCE(0) org dimensions, request_id dedup that skips rollups for skipped rows, and additive upserts across consecutive batches.

- `h.MigrateTo(t, baselineVersion)`: Run at v068, not v064: v068 rebuilds both rollup conflict keys around team_id, and Postgres index inference needs an exact match, so a stale ON CONFLICT list fails with 42P10 at runtime. Pinning this test at an older version is what let that ship unnoticed.
- `base := time.Date(2026, 8, 25, 10, 2, 0, 0, time.UTC)`: Two rows in the same 5-minute bucket + one in the next bucket, same grouping dimensions; plus a request_id duplicate that must be skipped entirely (raw and rollups).
- `mk(base, 100, 10, 0.10, &rid),`: replay of the same request_id and evidence — skipped
- `require.Equal(t, int64(2), h.QueryInt(t,`: 5-minute rollup: bucket 10:00 holds two rows, bucket 10:05 one.
- `require.Equal(t, int64(1), h.QueryInt(t,`: Daily rollup: one row (project '' / org 0 dimensions), all three rows.
- `inserted, err = repo.CreateBatchWithRollups(ctx, []*tokenusage.TokenUsage{`: A second batch upserts additively — the trigger's += semantics.

### `TestBatchInsertRollupTeamDimension`

TestBatchInsertRollupTeamDimension covers the half of v068 the parity test above cannot reach: every row it inserts has a nil TeamID, so the writer's COALESCE(ins.team_id, 0) path and the team columns inside the rebuilt 7-column conflict keys are never exercised. A regression that dropped team_id from a SELECT/GROUP BY while leaving it in the ON CONFLICT target would keep that test green.

Two properties matter and they pull in opposite directions: rows from DIFFERENT teams must not fold together, and rows from the SAME team must.

- `inserted, err := repo.CreateBatchWithRollups(ctx, []*tokenusage.TokenUsage{`: Same user, model, provider, org and bucket — team is the ONLY thing separating these rows, so if the dimension is not in the grouping they collapse into one rollup row.
- `require.Equal(t, int64(3), h.QueryInt(t,`: Three distinct daily rows: team 41, team 42, and the unattributed rows that COALESCE to 0. A missing team_id in the GROUP BY yields 1.
- `require.Equal(t, int64(2), h.QueryInt(t,`: Within team 41 the two rows DO fold: 110 + 220.
- `require.Equal(t, int64(3), h.QueryInt(t,`: Same split in the 5-minute rollup, whose conflict key was rebuilt too.
- `inserted, err = repo.CreateBatchWithRollups(ctx, []*tokenusage.TokenUsage{`: A second batch must upsert additively onto the EXISTING team row rather than inferring a different index or inserting a duplicate.

### `TestBatchRollupKeyDimensionUpsert`

TestBatchRollupKeyDimensionUpsert proves the writer splits rollup rows by api_key_id, folds unattributed rows into the all-zeros sentinel, and upserts additively per key across batches.

- `require.Equal(t, int64(3), h.QueryInt(t,`: One 5-minute rollup row per key (sentinel included), same bucket.
- `inserted, err = repo.CreateBatchWithRollups(ctx, []*tokenusage.TokenUsage{`: A second batch on keyA upserts additively into keyA's rows only.

## usage_budget_agent_labels_test.go

### `TestBudgetWorkspaceLabelsAgentsHoldingPerMemberWindows`

A per-member budget meters the organization's agents too, keyed user:\<id> on their service-account principal. Agents have no membership row, so before this the workspace only labelled agents with their own agent budget and the rest rendered as "Former member #\<id>" on the budget detail page.

## usage_budget_member_names_test.go

### `TestBudgetWorkspaceMemberDisplayNames`

The spending-target picker labels members with memberDisplayNameSQL. Its email step is load-bearing: every account provisioned since June 2026 arrives through the gateway delegation, whose claim set carries an email but no name and no preferred_username, so core's self-heal writes a row with nothing else to show. Before this fallback those members rendered as "Member 193934" — on a production directory that was the majority of them.

- `type seed struct {`: One row per branch of the chain, plus the cases that must NOT change.
- `var noAddress int64`: A member with no address at all still needs some label. Inserted separately because email is NOT NULL for ordinary rows on some deployments; skip the case rather than assert a shape the schema forbids.
- `h.MigrateTo(t, baselineVersion)`: Seeded at 106, read at the version the repository queries.
- `for id, label := range got {`: Nothing in the directory should surface a raw address: the whole point is that an operator reads a person, not a mailbox or a row id.

## usage_budget_test.go

### `TestBudgetTeamCalendarReservationAndOrganizationIsolation`

- `h.MigrateTo(t, baselineVersion)`: Seeded at 92, driven at the version the repository writes.
- `for _, subject := range []usagelimits.Subject{{UserID: user, OrganizationID: &orgA}, {UserID: user, Organiz...`: Same member in another organization, an unbound key and a forged org/team pair do not consume this team's pool.
- `next := req`: New month gets a fresh pool; late settlement stays in the original one.
- `memberLimit := int64(0)`: Named-member budgets are now confined to the creating organization.
- `_, err = svc.CreatePolicy(ctx, &usagelimits.Policy{ScopeKind: usagelimits.ScopeTeam, ScopeID: &team, Organi...`: Cross-tenant targets are refused even through the platform repository path.
- `resetAt := now.Add(10 * time.Second)`: Reset uses the policy/subject lock and opens a fresh calendar allowance.
- `one := int64(1)`: Tightening the parent warns about existing descendants, and a new team policy cannot exceed its own organization's comparable parent.
- `_, err = svc.CheckAndReserve(ctx, req)`: The parent is also enforced at runtime, even though the existing child was deliberately left intact by the tightening operation.

## usage_consistency_test.go

### `TestUsageConsistencyAdoptsHistoryAndReturnsExactBatchReceipts`

- `other := makeRow()`: Exactly one receipt for an identity repeated within a batch.
- `newer := makeRow()`: A conflicting batch is atomic and cannot publish a successful receipt.

## usage_history_test.go

### `TestUsageHistorySharedCursorLockRetryAndWrap`

- `require.NoError(t, s.uow.Within(ctx, func(ctx context.Context) error {`: now() is transaction-stable: these state transitions really share a timestamp, exercising the SQL UUID tie breaker across page boundaries.
- `sort.Strings(expected)`: All five settlements share the same timestamp.

## usage_partition_online_test.go

### `TestUsagePartitionOnlineCreationDoesNotLockLiveParentExclusively`

- `` _, err = live.Exec(`LOCK TABLE ONLY token_usage IN ROW EXCLUSIVE MODE`) ``: An active writer holds this parent lock. It conflicts with ACCESS EXCLUSIVE but not the SHARE UPDATE EXCLUSIVE required by ATTACH PARTITION.
- `require.NoError(t, live.Rollback())`: Even with another DDL operation holding SUE, an already-created partition is a catalog-only no-op and cannot queue behind that operation.

### `TestUsagePartitionOnlineDefersBusyAndPopulatedDefault`

- `` _, err = h.DB.Exec(`SELECT ensure_usage_partition('2038-01-01T00:00:00Z')`) ``: Historical DEFAULT facts must not cause a full scan under an exclusive lock even when the requested future month itself contains no rows.
- `` h.Exec(t, `ALTER TABLE token_usage ENABLE ALWAYS TRIGGER token_usage_identity_guard`) ``: Preserve ALWAYS modes during explicit maintenance relocation.

## usage_routing_decision_test.go

### `TestBatchInsertStoresRoutingDecisionAsAnObject`

TestBatchInsertStoresRoutingDecisionAsAnObject: record_usage_batch's jsonb_to_recordset stores whatever JSON value the payload carries, and the batch payload used to carry routing_decision as a JSON string — so every row held a jsonb STRING of escaped JSON and `routing_decision -> 'model_route'` matched nothing. The document must arrive, and stay, an object.

## usage_settlement_dimensions_test.go

### `TestSettledRequestDimensionsReachAnalytics`

- `` h.Exec(t, `INSERT INTO teams (id, public_id, organization_id, name, slug, kind_id) ``: kind_id is required since that schema change; the seeded "team" kind is the default.

## usage_tag_analytics_test.go

### `TestTagBreakdownCountsEachTagAndKeepsUntagged`

TestTagBreakdownCountsEachTagAndKeepsUntagged drives the tag dimension through the real repository: a request with two tags counts under both, an untagged request folds into the unattributed row, and the grouped series reads the same lateral unnest.
