# tokevo-services/services/core/internal/domain/usage/usagetracking: tests

## durable_claim_test.go

Failure-path tests for the shared (claim) journal replay in durable_claim.go, against an in-memory ClaimJournal that models the database store's contract: Persist and Settle are all-or-nothing, only entries the lease still holds are processed, Fail counts an attempt and dead-letters on final or at the cap, Release never counts one. The PostgreSQL store itself is exercised in infra/usagejournal/db_pg_test.go.

### `claimFake.beforeTx`

- `beforeTx  func(lease string)`: runs before Persist locks (e.g. a takeover)

### `claimFake.Persist`

- `return err`: rolled back: nothing changes

### `claimFake.makeDue`

makeDue lets a backed-off entry be claimed again.

### `TestClaimReplayPoisonIsBisectedCountedAndRetriedAlone`

- `for attempt := 2; attempt <= 3; attempt++ {`: Due again: tried alone, once, with no retry ladder, until the cap.

### `TestClaimReplaySettleFailureKeepsPersistedEntryWithoutRewriting`

- `if call <= 3 {`: the whole ladder of the first tick

### `TestClaimReplayLostLeaseIsNotProcessed`

- `rig.journal.beforeTx = func(string) {`: Another replica takes the entry over between this claim and its commit.

### `TestClaimReplayClientTelemetryIsRetainedNeverMetered`

- `rig.journal.mu.Lock()`: An entry that bypassed intake (operator insert or a legacy drain).

## durable_test.go

### `TestReplayRetainsLegacyTelemetryWithoutDuplicatingPoolMetering`

- `writer.replayBatch(context.Background(), []JournalEntry{entries[0], entries[2]})`: Another pass containing only rejected evidence cannot reach any usage sink.

## entity_agent_test.go

### `TestBuildTokenUsageMapsAgentAttribution`

The agent classification admitted for a request reaches the row on the batch/journal path and stays nil when the key was unassigned — never derived, never defaulted to "".

## entity_analytics_test.go

### `TestNormalizeLowercasesModelIdentifiers`

- `if e.Provider != "OpenAI" {`: Provider is a display name, not a filter key — casing is preserved.

## execution_test.go

### `TestExecutionIDColumnIsCanonicalText`

TestExecutionIDColumnIsCanonicalText pins the text form written to the `uuid` column. PostgreSQL round-trips only the lower-case form, so a caller comparing its minted value against the stored one must find them identical.

### `TestExecutionIDColumnTreatsNilUUIDAsAbsent`

TestExecutionIDColumnTreatsNilUUIDAsAbsent is the cross-request guard.

A non-nil pointer to the zero UUID is what a zero-valued field or a forgotten assignment produces, and it is the one bad value every such caller SHARES. Written through it would land as all-zeros and hit uq_token_usage_execution_id on the second such request, so one handler's bug would start refusing OTHER requests' usage rows. Degrading it to NULL confines the damage.

### `TestRecordRepairsTheNilUUID`

TestRecordRepairsTheNilUUID pins the same rule through the funnel: uuid.Nil is treated as absent, so it is REPLACED rather than written. Writing it would collide across every request that made the same mistake, so one handler's bug would start refusing other requests' usage rows.

### `TestPoolServerUsageCannotBeDuplicatedByOTLP`

A pooled credential still uses server-observed inference metering. Client reports may enrich activity, but cannot become a second usage/quota event.

### `TestRecordWritesExecutionIDToTokenUsage`

TestRecordWritesExecutionIDToTokenUsage pins the join key A0 EX-3 depends on. Without this mapping the column is always NULL and no settlement can be matched to the usage row it settles.

### `TestRecordSynthesizesAMissingExecutionID`

TestRecordSynthesizesAMissingExecutionID is the double-count guard for a funnel that forgot to mint.

Writing such a row with execution_id = NULL looks conservative and is not: chat, messages and passthrough leave request_id NULL too, so the row would be covered by NO partial unique index and a retry after an ambiguous commit would insert a SECOND one — double-counting cost in token_usage and both rollups. An over-count is worse than a gap, because it is wrong data that looks right.

So the row is still recorded (dropping it would lose real provider spend) but with a synthetic id, minted ONCE before the retry loop so every attempt carries the same value.

### `TestRecordReusesTheSyntheticIDAcrossRetries`

TestRecordReusesTheSyntheticIDAcrossRetries is the half that actually closes the hole. A fresh id per attempt would defeat uq_token_usage_execution_id just as thoroughly as NULL, so the mint must happen once per Record call.

### `idWitnessRepo`

idWitnessRepo records the execution_id of EVERY insert attempt, including the failed ones — which is the only way to see whether the mint is per-call or per-attempt.

### `idWitnessRepo.CreateBatchWithRollups`

CreateBatchWithRollups is the write path RecordUsage actually takes since the rollup triggers were retired. It delegates row-by-row so this fake keeps witnessing every ATTEMPT, which is the property under test.

### `TestIsDuplicateTokenUsageKey`

- `{"otlp request_id index", errors.New(`: The responses funnel sets both request_id and execution_id, so a re-insert violates two indexes and PostgreSQL may name either. Both must classify the same way or the same event would be called "already recorded" or "lost" depending on which index the server picked.
- `{"an INSERT echoed in an unrelated error", errors.New(`: Both halves are required. A name alone must not match text that merely quotes the failing statement.

### `duplicateKeyRepo`

duplicateKeyRepo always reports the unique violation.

### `duplicateKeyRepo.CreateBatchWithRollups`

CreateBatchWithRollups reports the violation the same way, because the real batch statement's ON CONFLICT DO NOTHING is turned back into this error by tokenusage.RecordUsage when a SINGLE row inserted nothing — and the driver text is what the classifier reads.

### `TestRecordReportsADuplicateWithoutGuessingOwnership`

TestRecordReportsADuplicateWithoutGuessingOwnership is the money-safety guard.

The tempting shortcut is to read a duplicate on a retry as "my own earlier attempt committed" and report success. An attempt can fail before ever reaching PostgreSQL, so that inference is unsound — and reporting success would finalize this request's reservation while its usage was never recorded. So a duplicate is a failure, it abandons the retry schedule immediately, and the reservation is left to the caller's error branch.

- `"uq_token_usage_proxy_request_id",`: The responses funnel can have PostgreSQL name this one instead.
- `if finalizer.calls != 0 {`: Record must not finalize on a failed write; the caller does that.

### `TestWithRetryAbandonsANoRetryError`

TestWithRetryAbandonsANoRetryError keeps the sentinel's contract independent of the one caller that currently raises it.

- `calls = 0`: The converse: a plain error still exhausts the schedule.

## funnel_conformance_test.go

### `coreInternalRoot`

coreInternalRoot is where the discovery walk starts, relative to this package.

### `excusedSite`

excusedSite is one allowlist entry.

### `excusedSite.Count`

Count is how many unminted literals that file is allowed to contain.

Load-bearing, not decoration. Keyed by path alone, an allowlist entry excuses the WHOLE FILE — so a second, genuinely billable UsageEvent added to an excused file would be waved through by the entry that was only ever meant to cover a prospective estimate. Pinning the count makes any new literal in an excused file fail until someone looks at it.

### `excusedSites`

excusedSites are the UsageEvent literals that legitimately carry no ExecutionID.

An allowlist rather than a heuristic, because "which funnels bill" is a product decision that has to be stated by a human and reviewed when it changes — not inferred from whatever the code happens to look like. Adding an entry here is the reviewable act.

- `}`: The settlement builders (C2). A SECOND kind of excuse from the one above: these sites do persist a billable row, and it does carry an execution id — but the id is the ATTEMPT's, stamped by the settler inside the settle transaction (A0 EX-3), not minted here. Minting at these sites would produce an id that is immediately overwritten, and a reader who found it would reasonably conclude it mattered.

  What keeps this excuse honest is not the sentence: it is that the settle path cannot write a row without one. uq_token_usage_execution_id is NOT NULL-tolerant for inference rows, so a settlement that failed to stamp the id fails its transaction rather than writing an unjoinable row.

### `usageTrackingImportPath`

usageTrackingImportPath is the package whose UsageEvent the walk looks for.

### `literalSite`

literalSite is one usagetracking.UsageEvent composite literal found in the tree.

### `literalSite.Path`

Path is slash-separated and rooted at services/core, so it is stable across machines and usable as an allowlist key.

### `TestEveryUsageEventSiteSetsAnExecutionID`

TestEveryUsageEventSiteSetsAnExecutionID is the funnel half of the C0 route conformance gate.

It is DISCOVERY-DRIVEN for the same reason billingroute's check is: a test that walks a hand-written list of funnel sites can only verify what someone already remembered to list, and the failure this guards against is a SEVENTH funnel site added by someone who never read A0. So the test parses the source tree, finds every construction of usagetracking.UsageEvent, and demands that each one either sets the ExecutionID field or appears in excusedSites with a reason.

WHAT IT PROVES IS SYNTACTIC, AND ONLY THAT. It checks that the field is ASSIGNED, not that the value is a freshly minted, valid, correctly owned id. All of these pass it: `ExecutionID: nil`, a pointer to uuid.Nil, an id derived from something the caller sent, and — after C1 admits an attempt — a second NewExecutionID() that disagrees with the attempt's. It also cannot see a literal written through a type alias, or one inside this package (such a file does not import itself), and pinned counts catch an ADDED literal in an excused file but not a REPLACED one.

Runtime covers part of the gap: Service.ensureExecutionID mints a stable id for any billable event that arrives without one and alerts, and executionIDColumn refuses uuid.Nil. So presence and non-zeroness are guaranteed at write time. OWNERSHIP is not — a caller-derived value, or a second valid mint that disagrees with the attempt's after C1, is indetectable both here and there. Only the C1 assertion that token_usage.execution_id == billing_attempts.execution_id can close that, and it needs attempts to exist first.

This gate exists to make an unclassified new funnel site visible at review time. It is not the thing that keeps the data correct.

What breaks without it: a new billable route records usage with no execution id. Nothing fails, no test goes red, and the row cannot be joined by the reconciliation that matches metering against money (A0 EX-3) — so the request is served, the provider is paid, and the charge is unattributable.

- `for path, entry := range excusedSites {`: A stale or under-counted allowlist is its own defect: an excuse for a site that no longer exists has stopped being true, and an excuse keyed only by path covers the WHOLE FILE — so the next UsageEvent added to an excused file would be waved through by an entry never written for it.

### `TestFunnelConformanceIsRedOnAnUnsetSite`

TestFunnelConformanceIsRedOnAnUnsetSite proves the check above can fail.

The gate's whole value is its redness, and a discovery walk that silently matched nothing would pass for every possible tree. So this rehearses the failure on a synthetic package: a UsageEvent literal with no ExecutionID must be reported, and the same literal with one must not be.

- `` const aliasedUnminted = `package fake ``: The alias case is the one a selector-only walk silently misses.

### `usageTrackingLocalName`

usageTrackingLocalName reports the identifier this file binds the usagetracking package to, honouring an alias, and whether it imports it at all.

A dot-import binds the package's names straight into file scope, so UsageEvent would appear with no selector and silently escape a selector-based walk. That is reported as an outright failure rather than tolerated: the repo uses no dot-imports, and a gate should say so out loud instead of going quiet.

- `return "", false`: Imported for side effects only; the type is not nameable here.

### `discoverUsageEventSites`

discoverUsageEventSites parses every non-test .go file under root and returns one entry per usagetracking.UsageEvent composite literal.

It matches on the SELECTOR rather than on a type resolved by go/types, so it needs no build step and cannot be defeated by a package that fails to compile — which is the state a tree is in while someone is adding a funnel site.

The naive form of that ("does the selector read usagetracking.UsageEvent") is fail-open: a file importing the package under an alias writes `ut.UsageEvent`, matches nothing, and gets no gate at all. So the local name is resolved PER FILE from the import declaration, which closes the alias hole without a type checker. A file that does not import the package cannot construct the type and is skipped outright.

- `if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {`: Test files are excluded: a fixture event in a test is not a funnel.
- `return nil`: A file that does not import the package cannot name the type.

## metrics_cache_ttl_test.go

### `counterValue`

counterValue reads one kind of tokevo_usage_tokens_total through a private registry, so the test needs no import beyond client_golang.

### `TestObserveEventSplitsCacheCreationByTTL`

TestObserveEventSplitsCacheCreationByTTL: tokevo_usage_tokens_total gains cache_creation_5m and cache_creation_1h next to cache_creation, and the two sum to it.

## p5_journal_failure_test.go

Failure-path tests for the durable usage journal replay (durable.go: replay / replayBatch). They pin the durable-usage contract:

- an entry is acknowledged only after its token_usage row is persisted and, when it carries a reservation group, that group is finalized;
- replaying an entry twice has one effect (row identity is the execution id, finalization settles only reserved reservations);
- a lost acknowledgement, lost commit receipt or failed finalization leads to a safe re-delivery rather than a double effect or a loss;
- a poison entry is isolated by bisection and does not starve its page; the bisection resumes across ticks, and isolated poisons are retried last;
- every step shares the caller's deadline.

The fakes model the idempotency the real stores provide: record_usage_batch deduplicates on execution_id (tokenusagerepo concurrency_pg_test) and usagelimitsrepo.FinalizeReservationGroup only settles rows still in status "reserved" (migrationtest usage_budget_test finalizes the same group twice).

### `p5Trace`

p5Trace records the cross-component order of durable effects.

### `p5Journal`

p5Journal is an in-memory EventJournal whose Ack and Pending can fail.

### `p5Repo`

p5Repo deduplicates on execution id like record_usage_batch. hook may fail a call, optionally after committing it (a lost commit receipt). block makes the call wait for its context, like a hung database.

### `p5Finalizer`

p5Finalizer settles a group at most once, like the status='reserved' filter in usagelimitsrepo.FinalizeReservationGroup. effects counts real settlements.

### `p5Rig.replay`

replay drives one tick of the durable loop: Pending → replayBatch → Ack.

### `TestP5JournalPersistenceOutageRetainsEverything`

- `require.Equal(t, (2*3-1)*(len(recordRetryBackoff)+1), rig.repo.calls)`: Observed: a full outage bisects down to every single entry, each with the full retry ladder — 2n-1 batch calls of 3 attempts each.

### `TestP5JournalFinalizeFailureRedeliversWithoutDoubleEffect`

- `if group == "g1" && call <= len(recordRetryBackoff)+1 {`: fail every attempt of the first pass

### `TestP5JournalLostAckRedeliversSafely`

- `require.Equal(t, 2, rig.finalizer.calls["g0"])`: Observed: the finalizer IS invoked again on re-delivery. Exactly-once settlement therefore relies on FinalizeReservationGroup being idempotent (it only settles status='reserved' rows).

### `TestP5JournalDuplicateExecutionInOnePageHasOneEffect`

- `rig.put(t, e, e)`: the same evidence journaled twice under two ids

### `TestP5JournalPoisonIsBisectedOut`

- `failed := func(size int) []int {`: Observed bisection over 8 entries with poison at index 5: [8]x  [4]ok  [4]x  [2]x  [1]ok [1]x  [2]ok — each failing call consumes its retry ladder.
- `rig.put(t, p5Event("late", "late", "0.002"))`: The retained poison keeps failing on later passes without blocking new evidence that arrives behind it.

### `p5PoisonTicks`

p5PoisonTicks replays a 64-entry journal holding four slow-failing, retried poisons, one tick at a time with the given per-tick deadline (the production deadline is flushTimeout). Like the file journal when the backlog fits in one page, Pending returns the same order every tick.

### `TestP5JournalRetriedPoisonsConvergeAcrossTicks`

Several retried poisons in one page can exhaust the shared deadline before the depth-first bisection reaches every sibling. When the budget covers one root-to-poison path (~log2(n)+1 failing calls), each tick acknowledges what it reached, the page shrinks, and the journal converges to only the poisons. Production: 200-entry page, ~1.2s retry backoff per failing call, 15s budget covers ~12 failing calls against a ~9-call path.

- `rig, _ := p5PoisonTicks(t, 400*time.Millisecond, 30)`: ~17ms per failing call (3 x 5ms + 2 x 1ms); 400ms covers the 7-call path.

### `TestP5JournalSlowPoisonsCanStallReplay`

When the per-tick budget is smaller than one root-to-poison path, the old replay made NO progress: the depth-first bisection always descended into the half holding the first poison, the deadline expired before any valid sibling was written, and Pending handed back the same page next tick (observed with an 80ms budget: 56 entries, 52 valid, pending after 30 ticks). Replay now keeps the smallest failing batch per entry across ticks, so each tick resumes the bisection where the last one stopped, and isolated poisons are retried last.

- `rig.put(t, p5Event("late", "late", "0.002"))`: Once isolated, the poisons wait at the back of the page: a new valid entry is written by the first call of the very next tick, even with a budget that covers fewer failing calls than there are poisons.

### `TestP5JournalQuarantinedEntriesDrainTogetherAfterOutage`

Quarantine is a hint, not a verdict: after a full outage every entry has failed alone, and recovery drains them in one batch.

### `TestP5JournalDeadlineFailureIsNotRecordedAsPoison`

A failure caused by the expired deadline is not evidence against the batch.

### `TestP5JournalSharedDeadlineBoundsReplay`

- `t.Run("failing_database", func(t *testing.T) {`: Real retry ladder (200ms + 1s): the deadline, not the ladder, must win.
- `require.Equal(t, 1, rig.journal.ackCalls["b.json"])`: Observed: an entry with no reservation group is acknowledged even after the deadline expired, because its required work (the row) is done.

## principal_team_test.go

### `TestPrincipalTeamID`

TestPrincipalTeamID pins that usage attribution reads the CREDENTIAL's container and nothing else.

The plan's rule, which both OpenRouter and Anthropic follow: attribution is resolved at admission and written onto the fact row, never reconstructed by joining membership tables. A user in two teams has no determinate team for a past request, and no join can invent one.

- `ctx := withPrincipal(`: The request says team 99; the credential says nothing. Usage must NOT be attributed to 99 — that value originates in caller-controlled input (path, body, query), which is why the gateway strips X-Tokevo-Team-ID and why this reads the principal instead.
- `ctx := withPrincipal(contract.Principal{ID: 1, OrgID: 7}, contract.ScopeRef{})`: A personal key with no default team, or a session caller. NULL is recorded and read as "unattributed" rather than guessed at.

## route_baseline_test.go

### `baselinePrices`

baselinePrices answers catalog prices for two models and nothing else.

### `TestNormalize_PricesARoutedRequestAtItsBaseline`

- `again := e.normalize()`: Idempotent: normalizing again prices it again, the same.

### `TestNormalize_AnOrgKeyRowRecordsNoBaseline`

A request an organization's own key served costs the organization's internal price; a catalog-priced baseline beside it would report its discount as a routing saving, so no baseline is recorded and the row stays out of both sides of the savings.

## service_test.go

### `TestServiceRecordKeepsAnExplicitZeroCost`

TestServiceRecordFinalizesUsageLimitReservation pins the revenue-critical hand-off: once the token_usage row lands, the reservation held by the pre-flight limit check is finalized with the ACTUAL usage so windows converge on real spend rather than the estimate. An organization can set its internal price to zero. The stored row keeps that zero; the catalog price would make usage reports disagree with usage limits.

- `if err := svc.Record(context.Background(), UsageEvent{`: Without an explicit price a zero still means "not worked out".

### `TestServiceRecordSkipsFinalizeWhenTokenWriteFails`

TestServiceRecordSkipsFinalizeWhenTokenWriteFails keeps the guard that a lost analytics row does not silently consume the caller's reservation.

### `TestServiceRecordRetriesTransientFinalizeFailure`

TestServiceRecordRetriesTransientFinalizeFailure mirrors the token_usage retry policy for the reservation finalize step.

### `recordingFinalizer`

recordingFinalizer captures the reservation finalization the usage tracker performs after a successful token_usage write.

### `recordingTokenRepo.CreateForSettlement`

CreateForSettlement is the AT-17 settle transaction's writer. These tests exercise the ANALYTICS path, which uses Create, so it records identically and the adoption behaviour is covered where it matters (the real repository).

### `flakyTokenRepo`

flakyTokenRepo fails the first `failures` Create calls with a transient error, then delegates to the embedded recording repo.

### `flakyTokenRepo.CreateBatchWithRollups`

CreateBatchWithRollups must repeat the flaky behavior explicitly: the promoted method from the embedded recording repo would bypass the Create override (embedding is not virtual dispatch).

## writer_test.go

### `syncRecordingRepo`

syncRecordingRepo is a mutex-guarded recording repo for tests that read while a goroutine may still be writing (the no-writer fallback path). The embedded recordingTokenRepo only satisfies the rest of the interface — its storage is unused.

### `TestBatchWriterFlushesAndFinalizesReservations`

- `svc.Submit(UsageEvent{UserID: 7, Model: "m", Provider: "p"})`: Not recorded: RecordTokenUsage=false events never persist.

### `TestSubmitWithoutWriterFallsBackSynchronously`

- `deadline := time.Now().Add(2 * time.Second)`: The fallback is a fire-and-forget goroutine; poll briefly.

### `TestBatchWriterSettlesReservationsOfUnrecordedEvents`

- `ok := svc.Submit(UsageEvent{`: RecordTokenUsage deliberately false: no row is written, but Submit returns true, so the pipeline owns the reservation and must settle it.

### `TestLegacyFallbackSettlesReservationsOfUnrecordedEvents`

TestLegacyFallbackSettlesReservationsOfUnrecordedEvents is the same guarantee as the batch writer's, on the path Submit takes before Start() is called — the one gateway-mode binaries run. Record returns nil for an event it deliberately does not persist, so a nil error there must not be read as "the reservation settled".

- `svc := NewService(tokenusage.NewService(repo), finalizer, nil, zerolog.Nop())`: No ConfigureWriter/Start: Submit falls through to the legacy goroutine.
