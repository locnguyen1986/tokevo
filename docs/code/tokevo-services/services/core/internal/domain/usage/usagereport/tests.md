# tokevo-services/services/core/internal/domain/usage/usagereport: tests

## fakes_test.go

### `monthData`

monthData is one month of fake usage.

### `fakeStore`

fakeStore is an in-memory Store.

### `fakeStore.delivered`

delivered and notifyLease model the announcement claim. The fake does not model lease expiry; the PostgreSQL tests do.

### `fakeStore.Create`

- `if x.OrganizationID == r.OrganizationID && x.Month == r.Month && x.Trigger == TriggerSchedule && r.Trigger ...`: One scheduled report per organization and month, in any state.

## p5_report_ownership_test.go

P5 report pipeline: ownership, lease, settle-lag and announcement decisions of Service and Job, driven against an in-memory store whose individual operations can be scripted. The PostgreSQL behaviour of the same decisions is in infra/database/repository/usage/usagereportrepo/p5_report_\*_pg_test.go.

### `p5Store`

p5Store is fakeStore with scriptable lease and announcement hooks.

### `p5Store.finishOK`

- `finishOK    *bool`: nil: delegate to fakeStore

### `p5Store.schedulePanic`

schedulePanic makes ScheduleCandidates panic (a phase panic in Job.tick).

### `p5Mailer`

p5Mailer fails for the listed recipients and records every delivery.

### `TestP5ReportRunOnceFencesOnTheClaimedLease`

The lease a worker writes on claim is the exact fencing token it presents to Finish: now + lease, truncated to PostgreSQL's microsecond precision, so a nanosecond clock can never make the worker fence itself out.

### `TestP5ReportRunOnceTakenOverLeavesRowToNewOwner`

A worker whose lease was taken over learns it from Finish and leaves the row alone: it does not record a failure over the new owner's run.

### `TestP5ReportRunOnceFinishErrorFailsUnderSameLease`

A store error on Finish is recorded as a failure under the SAME lease, so the fence still applies to the failure write.

### `TestP5ReportRunOnceErrorsDoNotSpin`

A claim error stops the drain loop (RunOnce false) instead of spinning, and a failure that cannot be recorded still lets the loop advance: the row stays leased and is only reclaimable after the lease expires.

### `TestP5ReportPartialFollowsGenerationTime`

Partial is decided at generation time, not at request time: a month-to-date request generated after the six-hour settle lag becomes a full report, and a full request can never be generated as month to date.

### `TestP5ReportScheduleSettleLagBoundary`

The settle lag boundary is inclusive: the schedule queues last month at exactly end + 6 h and not one nanosecond earlier.

### `TestP5ReportScheduleIsolatesPerOrganizationErrors`

One organization's store error does not stop the others; already-queued and invalid organizations are skipped silently.

### `TestP5ReportNotifyWindowAndCapArePassedToStore`

The announcement read is bounded by the seven-day window and the five-try cap the service passes to the store.

### `TestP5ReportNotifyWithoutRecipientsConsumesTheAnnouncement`

An organization that emails its admins but has no owner or admin with an address consumes the announcement: it is marked notified with no email sent.

### `TestP5ReportNotifyMarkErrorIsAtLeastOnce`

A MarkNotified error aborts the pass after the email was delivered; the next pass sends it again (at-least-once delivery).

### `TestP5ReportNotifyPartialFailureDoesNotResendDelivered`

One bouncing recipient fails the announcement, and every retry sends only to the recipients no earlier attempt reached: the healthy recipient gets exactly one email (docs/reference/usage-reports.md: "It is sent once").

- `store2 := newP5Store()`: Once the bouncing mailbox recovers, a retry within the cap reaches only it.

### `TestP5ReportNotifyStopsWhenLeaseExpires`

A notifier whose lease ran out mid-send stops before the next recipient and its fenced mark records nothing once another worker holds the lease.

### `TestP5ReportRunOnceRecoversPanickingBuild`

A build that panics ends in 'failed' under its lease, and the job keeps draining the queue.

### `TestP5ReportBuildTimeoutInsideLease`

The build runs under a deadline inside the lease, leaving time for the fenced Finish or Fail.

### `TestP5ReportSnapshotScopeAndReadiness`

Snapshot and Get are scoped to the caller's organization in every state.

### `TestP5ReportDecodeRefusesUnknownSchema`

Stored snapshots outside the readable schema range are refused rather than rendered with a layout this build does not know.

### `TestP5ReportJobDrainsQueueAndStops`

The job drains every queued report on its first tick, then Stop ends the loop and is idempotent.

### `TestP5ReportRunOnceAbandonsAfterAttemptCap`

A report whose worker keeps dying is reclaimed at most maxGenerateAttempts times: the claim after the last one fails it without building, RunOnce reports it handled (the drain continues), and nothing claims it again.

- `got, err := store.Claim(ctx, now, now.Add(defaultLease), maxGenerateAttempts)`: A worker claims and dies before Finish or Fail.

### `TestP5ReportNotifyPanicRecordsTheAttempt`

A notifier that panics mid-attempt does not lose the attempt: the panic becomes the attempt's error, the recipients reached before it are recorded (and not sent again), and the lease is released by MarkNotified.

### `TestP5ReportJobPhasePanicStillGenerates`

A panic while scheduling does not stop the same tick from generating the queued reports.

## usagereport_test.go

### `fixture`

fixture is a month pair with uneven coverage: August carries no key, team or latency, September does.

- `models := []string{"anthropic/claude-opus-5", "claude-opus-5", "openai/gpt-6-sol", "gpt-6-sol", "m3", "m4",...`: Fourteen model ids → twelve public models (two pairs merge).

### `TestBuildReconcilesEverySection`

- `teamSum := s.Teams.NoTeam.CostUSD`: Teams, models, members and days each sum to the summary cost.
- `require.Equal(t, 12, s.Summary.Models)`: Fourteen ids, twelve public models: ten listed, two folded.

### `TestBuildMarksPreviousMonthGapsNotRecorded`

- `require.InDelta(t, 0, *s.Summary.CostPerDayChange, 1e-9)`: Per day: 300/30 = 10 vs 310/31 = 10, no change.

### `TestScheduleAndNotify`

- `svc, store, mail := newService(t, time.Date(2026, 10, 1, 3, 0, 0, 0, time.UTC))`: Before the settle lag on the 1st nothing is scheduled.
- `store.recipients = []string{"owner@example.com", "admin@example.com"}`: Email is opt-in: nothing is sent until the organization asks.

### `TestFeatureKeyMatchesOrganization`

- `require.Equal(t, "usage_reports", FeatureKey)`: organization.FeatureUsageReports; the string is repeated to keep the domain free of the organization package.

### `TestMonthToDateRateUsesTheDaysSoFar`

$100 over the first ten days and $310 over the 31 days before are the same daily rate; dividing by the whole month would report a fall that is not there.

- `time.Date(2026, 9, 1, 0, 5, 0, 0, time.UTC):   1,`: the first hours are one day
- `time.Date(2026, 10, 1, 3, 0, 0, 0, time.UTC):  30,`: over, not settled yet
