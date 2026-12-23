# tokevo-services/services/core/internal/infra/database/repository/usage/usagereportrepo: tests

## p5_report_fixture_pg_test.go

P5 usage-report pipeline fixtures. Opt-in, serial and database-local: the DSN must name the disposable tokevo_perf531_tests database, the actual database is verified before AutoMigrate or any mutation, every test runs in a random schema dropped on cleanup, every id is synthetic, and no role is created. Run them only with TOKEVO_TEST_ALLOW_PIPELINE_FIXTURES=1.

### `p5ReportOrgOne`

- `p5ReportOrgOne      uint = 910131`: feature on, emails admins

### `p5ReportOrgTwo`

- `p5ReportOrgTwo      uint = 910132`: feature on, separate tenant

### `p5ReportOrgManual`

- `p5ReportOrgManual   uint = 910135`: feature on, monthly_auto off

### `p5ReportOrgNew`

- `p5ReportOrgNew      uint = 910136`: feature on, created after September

### `p5ReportGoneAdmin`

- `p5ReportGoneAdmin uint = 920135`: soft-deleted admin of org one

### `p5ReportSettled`

p5ReportSettled is the first instant September 2026 counts as final.

### `p5ReportTestDB`

- `` p5ReportOK(t, db.Exec(`INSERT INTO organization_members(public_id, organization_id, user_id, role) VALUES ``: The owner of org two is also a plain member of org one: membership in another tenant must never make them a recipient of org one's report.

### `p5ReportDisposable`

p5ReportDisposable admits only the databases kept for these fixtures: the shared tokevo_perf531_tests database, or a dedicated disposable perf_\* one.

### `p5ReportOK`

- `t.Fatalf("%s failed: error_type=%T", operation, err)`: Do not render DSNs or SQL parameters.

### `p5ReportFixture.queue`

queue inserts a queued report with an explicit created_at (claim order).

### `p5ReportFixture.row`

row reads the stored row directly (no organization scope), for assertions.

### `p5ReportFixture.usage`

usage inserts one synthetic metered request. cost is an exact decimal string.

### `p5ReportFixture.service`

service is the real Service over the real repository; reliability and routing readers are absent, so the build reads only this repository.

### `p5ReportMail`

p5ReportMail captures announcements; nothing is delivered anywhere.

## p5_report_lifecycle_pg_test.go

### `p5ReportMaxAttempts`

p5ReportMaxAttempts is the service's generation cap (maxGenerateAttempts).

### `TestP5ReportClaimSingleWinner`

Many workers claim at once: exactly one wins each due report, and with several due reports every one is claimed by exactly one worker.

- `due := map[string]bool{}`: Six more due reports, six concurrent workers, repeated until drained: every report is claimed once and only once.

### `TestP5ReportClaimOrderAndLiveLease`

Claim order is oldest first, and a live lease is never claimed again.

### `TestP5ReportLeaseExpiryTakeoverAndFence`

Lease expiry and takeover: the lease is reclaimable only strictly after it ends; the takeover keeps the first start time and writes a new token; the expired worker can neither finish nor fail the row, before or after the new owner completes it; and completing twice is a no-op.

### `TestP5ReportExpiredButUncontestedWorkerCompletes`

The fence is the lease token, not wall-clock validity: a worker whose lease expired but was not taken over still completes its own run.

### `TestP5ReportReclaimIsCappedAtMaxAttempts`

Generation is capped: every claim counts one attempt (the worker that dies mid-build included), so a report whose worker keeps dying is reclaimed p5ReportMaxAttempts times and the next claim fails it instead of leasing it. The abandoning claim clears the lease, so the last holder's late Finish or Fail is fenced out, the one-per-month slot frees like any failure, and the report is never claimed again.

- `now = now.Add(p5ReportLease + time.Second)`: the worker died; its lease runs out
- `` ok, err := f.repo.Finish(ctx, r.ID, lastLease, []byte(`{"schema_version":1}`), false, now.Add(time.Second)) ``: The last holder wakes up after all: its lease is gone, so it records nothing.

### `TestP5ReportAttemptCapIsPerReport`

The cap does not cost a live worker anything: a report claimed once and finished never comes near it, and the counter of a queued report starts at zero whatever the cap.

### `TestP5ReportAbandonedScheduledReportKeepsItsSlot`

A scheduled report abandoned at the cap keeps its month's schedule slot: the schedule does not queue the month again, exactly as for a build failure.

### `TestP5ReportFailIsTerminalAndUnblocks`

A build failure is terminal: the row is failed with the message, its lease cleared, it is never claimed again, it no longer blocks a new full-month request, and the stored message is bounded.

### `TestP5ReportFailTruncatesOnRuneBoundary`

Fail truncates the message to 2000 BYTES; a multi-byte character straddling the cut leaves invalid UTF-8, which PostgreSQL refuses, so the failure is not recorded and the row stays leased until it is reclaimed and rebuilt.

### `TestP5ReportMarkNotifiedTruncatesOnRuneBoundary`

MarkNotified has the same byte-cut on notify_error; with many owners and admins the joined per-recipient SMTP errors easily exceed 2000 bytes. Invalid UTF-8 and NUL bytes from a transport are made storable too.

### `TestP5ReportIdempotentRerunAndRegenerate`

Re-running a finished month is idempotent per request: a plain request is refused while a full report exists, regenerate adds a new row and keeps the old one, the newest becomes LatestComplete, and partial (month-to-date) reports are never deduplicated and never count as the month's report.

- `oct := usagereport.Month{Year: 2026, Month: time.October}`: Month to date: October is not settled on 2026-10-01T07:00Z.

### `TestP5ReportSettleLagAgainstPostgres`

The six-hour settle lag decides partial at request time and again at generation time: requested one microsecond before it, the report is month to date; generated after it, the stored row becomes a full report.

### `TestP5ReportExactCostAndTenantIsolation`

Usage cost stays an exact decimal from token_usage through the jsonb snapshot, and each organization's report holds only its own rows.

### `TestP5ReportOrganizationScope`

No report, snapshot, listing or setting crosses organizations.

- `_, err = svc.Request(ctx, p5ReportOrgTwo, p5ReportSep, false, nil, usagereport.TriggerManual)`: Org two's own full month is not blocked by org one's report.

### `TestP5ReportNoArtifactExpiry`

Reports have no retention: nothing expires, deletes or archives a generated snapshot, and an old report stays downloadable. HTML and CSV are rendered on each download, so there is no stored artifact to expire.

### `TestP5ReportCreateRefusesReusedID`

Create refuses a reused id instead of silently replacing a report.

## p5_report_notify_pg_test.go

### `p5ReportFixture.doneReport`

doneReport inserts a finished report row directly, for announcement filters.

### `TestP5ReportPendingNotificationsFilters`

Announcements are due only for finished SCHEDULED reports of organizations that email their admins, not yet notified, under the try cap, and finished within the window (inclusive at its start), oldest first.

- `f.doneReport(t, p5ReportOrgOff, m(1), sched, "done", now.Add(-time.Hour), 0, nil)`: no settings row: email is off

### `TestP5ReportNotifyAttemptCap`

Against PostgreSQL: a failing mail transport is retried up to five tries and then stops, recording the error and leaving notified_at empty.

### `TestP5ReportNotifySendsOncePerRecipient`

A healthy transport sends one email per live owner and admin, then nothing.

### `TestP5ReportNotifyWindowExpires`

Past the seven-day window a finished scheduled report is not announced.

### `TestP5ReportScheduleCandidatesAndOnce`

The schedule picks organizations with the feature on, monthly generation on, not archived and existing before the month ended — once per month. A failed scheduled report is not retried. A manual full report still queued when the schedule runs defers the scheduled one to a later pass.

- `for {`: Org two's scheduled build fails: claim it and fail it under its lease.

### `p5HookStore`

p5HookStore runs a hook between a read and its return, to interleave a second worker with the real Service code deterministically.

### `TestP5ReportConcurrentNotifiersSendOnce`

Two core replicas each run the usage-reports job. Announcements are read without a claim and marked without a fence, so a second replica that read the pending list before the first marked it emails every recipient again. The documented contract is "It is sent once".

### `TestP5ReportConcurrentSchedulersQueueOnce`

Two replicas schedule the same month. Replica B reads its candidates; before it inserts, replica A queues, generates and finishes the same organizations' scheduled reports. B's insert is not stopped by the one-per-month index (it covers only queued/running rows) and ScheduleOnce passes regenerate=true, so a second scheduled report — and a second announcement — is created.

### `p5ReportBounceMail`

p5ReportBounceMail fails for the listed recipients and counts deliveries.

### `TestP5ReportNotifyRetriesOnlyUndelivered`

Against PostgreSQL: one bouncing recipient is retried within the cap while the recipients already reached are not sent again; the stored delivery set holds keys, not addresses.

### `TestP5ReportNotifyLeaseFence`

The announcement lease: a live lease refuses a second claim, an expired one is taken over with a new token, the stale owner's mark is refused and cannot overwrite the new owner's outcome, and the cap counts each claim.

- `past := leaseB.Add(time.Hour)`: every lease has expired; only the cap refuses

### `TestP5ReportScheduledSlotKeepsManualRegenerate`

Overlapping schedulers queue a month once even after the first report finished or failed, while an admin's regenerate still adds manual reports.

## p5_report_tick_bench_pg_test.go

Statement-count baseline for one usage-reports job tick. Baseline only: it records what one tick costs today and does not tune cadence or batch sizes.

### `p5ReportStatementProbe`

p5ReportStatementProbe counts statements that reached PostgreSQL. Repository Raw(...).Scan goes through GORM's Row callback and Exec through the Raw callback; both are registered after the database operation.

### `p5ReportStatementKind`

p5ReportStatementKind labels a statement by verb and first table, e.g. "update org_usage_reports" or "select token_usage".

### `p5ReportTick`

p5ReportTick is one iteration of usagereport.Job's loop: on a periodic tick ScheduleOnce then NotifyOnce, then RunOnce until the queue is empty.

### `TestP5ReportTickStatementBaseline`

Logs the statements of each tick shape. Two organizations are scheduled.

- `for day := 1; day <= 30; day++ {`: One manual report over a month of synthetic usage.

### `BenchmarkP5ReportGenerateTick`

BenchmarkP5ReportGenerateTick queues one month-to-date report per iteration (never deduplicated) and runs one non-periodic tick; statements/op is the per-report statement cost including the empty claim that ends the drain.
