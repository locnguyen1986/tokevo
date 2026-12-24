# tokevo-services/services/core/internal/domain/insights/insightlink: tests

## conversation_link_test.go

### `TestConversationIdsYieldToTheTelemetryWindow`

A derived conversation id is weaker than telemetry: a launched client whose telemetry carries no launch id (no request header slot) still joins its telemetry session by window. Only without one does the conversation build its own request-derived session, one per conversation, never a gap lump.

- `conv(1, "k", "conv:aaaa"),`: telemetry window exists: joins it
- `conv(2, "k2", "conv:bbbb"),`: no telemetry: its conversation's session
- `conv(3, "k2", "conv:cccc"),`: a parallel conversation: a separate session
- `conv(4, "", "conv:dddd"),`: no key: still its conversation's session

## p5_link_cursor_test.go

The scan cursor that lets a quiet tick skip the full anti-join. The in-memory repository models the contract (ids above the floor, opt-in filter, frontier read before the scan); insightlinkrepo's p5_link_cursor_pg_test.go proves the same against PostgreSQL with real out-of-order commits.

### `TestP5LinkCursorQuietTicksReadAboveTheFloor`

The first tick is a full scan; the floor takes the observed ceiling only after a later drained scan started at least the commit slack after it was read; from then on a quiet tick reads only ids above the floor.

- `if want := []int64{0, 0, 0, 3, 3}; !reflect.DeepEqual(repo.unlinkedAfter, want) {`: t0: full, pending 3@t0. +2m and +11m: incremental from 0; +11m promotes. +13m, +15m: incremental from 3.
- `clock = p5T0.Add(DefaultFullRescan)`: The periodic rescan: 30 minutes after the first full scan.

### `TestP5LinkCursorOutOfOrderCommits`

An id drawn before a higher one became visible, committed within the slack, is read by an incremental scan; one committed after the floor passed it waits for the full rescan, and is never lost.

- `repo.usage = append(repo.usage, p5CursorRow(4, clock))`: Ids 2 and 4 are drawn; 4 commits first.
- `p5CursorTick(t, svc)`: incremental above 1: links 4; pending stays 1@+11 (not ripe)
- `repo.usage = append(repo.usage, p5CursorRow(2, clock))`: 2 commits within the slack of the ceiling that saw 4.
- `p5CursorTick(t, svc)`: incremental above 1: links 2; promotes 1; pending 4@+22
- `clock = clock.Add(11 * time.Minute)`: Id 3 was drawn before 4 became visible but stays uncommitted past the slack: the floor moves to 4 without it.

### `TestP5LinkCursorBackdatedRows`

A backdated row (an old created_at on a new id) is read by the next incremental scan; a row older than the retention never is.

### `TestP5LinkCursorOptInChangeForcesFullScan`

Switching Insights on changes the opt-in fingerprint, and the next tick backfills that organization's whole window below the floor; switching it off and on again between ticks still backfills what arrived while off.

- `repo.off, repo.optIn = map[uint]bool{8: true}, "orgs:7"`: Off, a tick, a row arrives, on again: the off tick saw a different set (full), so does the on tick.

### `TestP5LinkCursorBacklogKeepsTheCursor`

A tick that stops on the pass budget saves nothing: the next tick resumes in the same mode from the same floor until the backlog drains.

- `if len(repo.links) != 10 || repo.cursorSaves != saves {`: Drained, but the pending floor is not ripe: nothing moved, nothing is written. Once the slack passes the floor reaches the new ceiling.

### `TestP5LinkCursorResetAndClockSkew`

A cursor the table no longer matches (ids below its floor are all there is: token_usage was restored or truncated) vouches for nothing.

- `repo.cursor.FullScanAt = clock.Add(time.Hour)`: A full-scan time in the future (the database clock moved back) is due.

### `TestP5LinkTickPanicIsAnError`

A panic inside the tick is returned as its error; the cursor is untouched.

## p5_link_service_test.go

Correctness tests for the Insights reconciler (linker). The fake below keeps state across ticks so RunOnce can be exercised the way the job drives it: backfill, re-evaluation of weak links, budgets and ordering. It mirrors the documented repository contract (model.go Repository) and never stands in for the SQL itself; insightlinkrepo/p5_link_\*_pg_test.go does.

Scope isolation through Resolve

Idempotency and re-evaluation through RunOnce

Single owner and write economy

### `p5MemRepo.leakAPISessions`

Leak makes APISessions ignore its owner filter, to prove the domain never links across scopes even if the repository were to over-return.

### `p5MemRepo.held`

held makes Exclusive report another process mid-tick.

### `p5MemRepo.cursor`

cursor is the stored scan cursor; optIn the current opt-in fingerprint (a test changes it to model an organization switching Insights on or off); unlinkedAfter the id bound of every Unlinked.

### `p5MemRepo.off`

off lists organizations with Insights off: Unlinked skips their rows.

### `p5MemRepo.panicUnlinked`

panicUnlinked makes Unlinked panic.

### `p5MemRepo.sessionWrites`

sessionWrites and linkWrites count what Apply rewrote; linkRefreshes what it only re-stamped (an unchanged decision).

### `TestP5LinkTierPrecedenceLadder`

- `builtID string`: session id of a request-derived row expected in Sessions
- `if tc.tier.Rank() < TierLaunch.Rank() && len(repo.launchAsked) != 0 {`: A row decided by a stronger tier is never offered to a weaker lookup.

### `TestP5LinkStrongVersusWeakTargets`

- `{ID: 1, CreatedAt: p5T0, OrganizationID: org, UserID: user, APIKeyID: "k", ClientName: "claude-code", Clien...`: Session tier onto telemetry: used as is, nothing built.
- `{ID: 2, CreatedAt: p5T0.Add(5 * time.Minute), OrganizationID: org, UserID: user, APIKeyID: "k", ClientName:...`: Session tier onto an existing request-derived row: extended (earlier start).
- `{ID: 3, CreatedAt: p5T0, OrganizationID: org, UserID: user, APIKeyID: "k", ClientName: "pi", LaunchID: "L"},`: Launch: a telemetry match wins over building launch:L.
- `{ID: 4, CreatedAt: p5T0.Add(time.Minute), OrganizationID: org, UserID: user, APIKeyID: "k", ClientName: "pi...`: Same launch id, no telemetry match for this row: launch:L is built.
- `{ID: 5, CreatedAt: p5T0, OrganizationID: org, UserID: user, APIKeyID: "k2", ClientName: "droid"},`: Window telemetry wins over a gap session.
- `{ID: 6, CreatedAt: p5T0, OrganizationID: org, UserID: user, APIKeyID: "k2", UserAgent: "python-requests/2.3...`: Unknown client with a key and no telemetry: usage, not a session.
- `{ID: 7, CreatedAt: p5T0, OrganizationID: org, UserID: user, APIKeyID: "k3", ClientName: "droid"},`: Known client with a key and no telemetry: a gap session.
- `t.Fatalf("existing api row payload: %+v", a)`: ensure() builds from the request alone; the upsert (LEAST/GREATEST) widens the stored window, so the payload carries only this request.

### `TestP5LinkSessionizeGapBoundaryIsInclusive`

- `p5Req(2, p5T0.Add(gap), o),`: exactly the gap: continues
- `p5Req(3, p5T0.Add(2*gap+time.Nanosecond), o),`: one nanosecond over: new session
- `var chain []Request`: The window grows with each request, so a chain of sub-gap silences is one session however long it lasts.

### `TestP5LinkSessionizeExistingWindowBounds`

- `two := append(existing, APISession{SessionID: "api:later", OrganizationID: 7, UserID: 3, APIKeyID: "k", Sta...`: Several qualifying windows: the one seen last wins.

### `TestP5LinkSessionizeIsOrderIndependentAndStable`

- `at = at.Add(time.Hour)`: one silence: two sessions
- `reqs = append(reqs, p5Req(100, p5T0, o))`: Same-instant requests are ordered by id.
- `shifted := append([]Request(nil), reqs...)`: The id depends on the first request's second only.
- `if got := p5Group(Sessionize(reqs, nil, 0)); !reflect.DeepEqual(got, want) {`: gap \<= 0 falls back to the default.

### `TestP5LinkSessionizeNeverCrossesOwners`

- `{OrganizationID: 8, UserID: 3, APIKeyID: "k"},`: same user and key string, other organization
- `existing := []APISession{{SessionID: "api:foreign", OrganizationID: 9, UserID: 3, APIKeyID: "k", StartedAt:...`: Another organization's session covering the same instant must not be continued.

### `TestP5LinkResolveNeverLinksAcrossOrganizationsOrUsers`

- `telRow := clientsessions.RowID(7, 3, "shared")`: A telemetry session and an api gap session in org 7 / user 3 only.
- `if a, ok := built[foreignGap]; ok {`: An existing gap session APISessions returned that no request joined is not carried for upsert: Resolve writes a session only when the pass widened it or added to it (formerly every returned row was rewritten per pass). Even the leaky fake's foreign row therefore stays untouched.

### `TestP5LinkRunOnceIsIdempotentWithinAnInterval`

- `for _, d := range []time.Duration{0, 2*time.Minute - time.Second} {`: Same instant and just under one interval later: nothing to do, no writes.
- `clock = p5T0.Add(4*time.Hour + 2*time.Minute + time.Second)`: Past the interval: weak links (none, window, or into a request-derived row) are re-evaluated and decided the same way.
- `if stats.Reevaluated != 6 || stats.Linked != 0 {`: 2 (session into api row), 3 (launch into api row), 4, 5 (window gap), 6, 7 (none).

### `TestP5LinkWeakTierReevaluationUpgrades`

- `{ID: 1, CreatedAt: base, OrganizationID: 7, UserID: 3, APIKeyID: "k", ClientName: "droid"},`: gap → later telemetry window
- `{ID: 2, CreatedAt: base, OrganizationID: 7, UserID: 3, APIKeyID: "k2", UserAgent: "curl/8", UpstreamRequest...`: none → later request ref
- `{ID: 3, CreatedAt: base, OrganizationID: 7, UserID: 3, APIKeyID: "k", ClientSessionID: "conv"},`: session into api row
- `{ID: 4, CreatedAt: base, OrganizationID: 7, UserID: 3, APIKeyID: "k", ClientName: "x", LaunchID: "L"},`: launch into api row
- `repo.addTelemetry("tel", 7, 3, "k", "late")`: Telemetry arrives late: a session covering request 1, and an event recording request 2's id.
- `repo.reevaluatedIDs = nil`: Upgraded links to telemetry are strong now; request-derived targets stay weak for the whole lookback, so 3 and 4 keep being re-evaluated every interval.
- `if !reflect.DeepEqual(repo.reevaluatedIDs, []int64{1, 3, 4}) {`: 1 is window into telemetry (window is always weak), 3 and 4 target api rows.
- `clock = base.Add(48*time.Hour + time.Second)`: Past the lookback nothing is re-evaluated, however weak.

### `TestP5LinkBacklogIsOldestFirstNotPerOwnerFair`

- `for i := 0; i < 50; i++ {`: owner A: a large, older backlog, one minute apart
- `const bID = 1000`: owner B, another organization: one newer row
- `clock = clock.Add(time.Second)`: stay inside the interval: no re-evaluation noise
- `if !reflect.DeepEqual(perTick, []int{20, 20, 11, 0}) || firstB != 3 {`: OBSERVED: global oldest-first FIFO bounded by Batch×MaxPasses per tick. Owner B waits until owner A's older backlog is drained: ceil(51/20) = 3 ticks.
- `var aSessions int`: A's backlog spanned five passes yet stays one gap session (APISessions continuity across passes and ticks).

### `TestP5LinkStaleBudgetRotatesOldestDecisionFirst`

- `for i := 0; i < 30; i++ {`: 30 'none' links: no key

### `TestP5LinkBackfillPassBudget`

- `repo2 := newP5MemRepo(&clock)`: An exactly-full last page costs one extra (empty) Unlinked read.

### `TestP5LinkRunOnceSkipsWhileAnotherProcessHoldsTheTick`

Every core replica runs the job: while another process holds the tick, RunOnce reads and writes nothing and says it skipped.

### `TestP5LinkReevaluationWritesOnlyChangedDecisions`

Re-evaluating unchanged evidence rewrites no decision and no gap session: the links are only re-stamped (so the rotation advances), and a changed decision is still written.

- `if got := repo.sessionWrites - sessionWrites; got != 2 {`: Only the session- and launch-tier request-derived rows (built from the requests, not read back) are carried; the gap session 4 and 5 already hold is not. The repository's upsert skips the carried rows when they would not change.
- `repo.byWindow[4] = "tel"`: Late telemetry moves request 4 (window gap) onto a telemetry session: exactly that decision is written.

### `TestP5LinkGapSessionCarriedOnlyWhenExtended`

A gap session a new request extends is still carried, with its widened window.

## service_test.go

### `fakeRepo`

fakeRepo answers the lookups from maps and records what Apply received.

### `TestResolveLinksStrongestEvidenceFirst`

- `{ID: 1, CreatedAt: t0, OrganizationID: 7, UserID: 3, APIKeyID: "k", ClientName: "claude-code", UpstreamRequ...`: Request tier: the telemetry recorded this request id.
- `{ID: 2, CreatedAt: t0.Add(time.Minute), OrganizationID: 7, UserID: 3, APIKeyID: "k", ClientName: "claude-co...`: Session tier onto an existing telemetry session.
- `{ID: 3, CreatedAt: t0.Add(2 * time.Minute), OrganizationID: 7, UserID: 3, TeamID: &team, APIKeyID: "k", Cli...`: Session tier with no session row yet: a request-derived row is built.
- `{ID: 4, CreatedAt: t0.Add(3 * time.Minute), OrganizationID: 7, UserID: 3, APIKeyID: "k", ClientName: "oh-my...`: Launch tier onto a telemetry session.
- `{ID: 5, CreatedAt: t0.Add(4 * time.Minute), OrganizationID: 7, UserID: 3, APIKeyID: "k", ClientName: "oh-my...`: Launch tier with no telemetry: the launch session is built.
- `{ID: 6, CreatedAt: t0.Add(5 * time.Minute), OrganizationID: 7, UserID: 3, APIKeyID: "k", ClientName: "claud...`: Window tier onto a telemetry session.
- `{ID: 7, CreatedAt: t0.Add(6 * time.Minute), OrganizationID: 7, UserID: 3, APIKeyID: "k2", ClientName: "droi...`: No identity, known client: a gap session.
- `{ID: 9, CreatedAt: t0.Add(8 * time.Minute), OrganizationID: 7, UserID: 3, APIKeyID: "k2", ClientName: "", U...`: No identity, unknown client: usage, not a session.
- `{ID: 11, CreatedAt: t0.Add(8 * time.Minute), OrganizationID: 7, UserID: 3, APIKeyID: "k2", ClientName: "", ...`: No label but a User-Agent that names the client: joins the gap session.
- `{ID: 10, CreatedAt: t0.Add(9 * time.Minute), OrganizationID: 7, UserID: 3, ClientName: "claude-code", Prior...`: No key at all.
- `built := map[string]APISession{}`: Built sessions: conv-9 (session tier), launch:L3, one gap session for k2.
- `touched := map[string]bool{}`: Touched covers new targets and the prior session of a re-evaluated row.

### `TestSessionizeSplitsOnSilenceAndContinuesExistingSessions`

- `mk(4, t0.Add(65*time.Minute)),`: 36 minutes of silence: a new session
- `again := Sessionize(reqs, nil, gap)`: Stable: the same requests name the same sessions on a second pass.
- `existing := []APISession{{SessionID: out[1].SessionID, OrganizationID: 7, UserID: 3, APIKeyID: "k", Started...`: An existing session is continued when the new request is within the gap of its window, and a request beyond it opens a new one.
