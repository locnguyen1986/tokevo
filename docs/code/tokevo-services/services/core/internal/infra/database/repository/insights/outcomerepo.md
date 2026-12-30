# tokevo-services/services/core/internal/infra/database/repository/insights/outcomerepo

## comparison.go

### `Repository.ExperimentRows`

- `rows := []outcome.ComparisonRow{}`: Run starts are collected for 90 days; the extra usage day covers requests from a run started at the collection boundary without admitting later runs.

## evidence.go

### `Repository.Upsert`

- `if len(o.RunIDs) > 0 && len(o.ExecutionIDs) > 0 {`: Report validation enforces this too; independent sorted lock passes are safe only while run and execution linkage remain mutually exclusive.
- `` if err := tx.Exec(`SELECT 1 FROM outcome_reporters WHERE organization_id=? AND namespace=? FOR UPDATE`, o.O... ``: The namespace lock serializes first insert as well as amendments.
- `o.AcceptanceStatus = "reported"`: Any amendment invalidates a previous verification until reviewed again.
- `runIDs := append([]string(nil), o.RunIDs...)`: Allocation is additive across revisions. Keep the reported order as evidence, but acquire run locks in the same ascending order as usage batches.
- `executionIDs := append([]string(nil), o.ExecutionIDs...)`: Execution UUID order does not imply parent-run order. Lock the complete parent set first, then order allocations without changing report evidence.
- `q := tx.Table("token_usage").Where("execution_id=? AND organization_id=?", id, o.OrganizationID)`: Explicit IDs must already be observed under the reporting principal.
- `var total attributedRow`: Revisions add primary allocations; a new execution list may omit earlier IDs. Return the complete durable total, not a stale snapshot or just the newly submitted subset, before the async refresh runs.

### `Repository.ReconcileOutcomes`

- `` if err := tx.Raw(`SELECT o.id FROM usage_outcomes o WHERE o.id IN (SELECT outcome_id FROM outcome_projectio... ``: Reports lock their outcome before enqueueing. Claim outcomes in ID order first, skipping active amendments, then lock the queue entries.
- `` if err := tx.Exec(`SELECT 1 FROM outcome_projection_queue WHERE outcome_id=ANY(?::bigint[]) ORDER BY outcom... ``: Keep late-usage enqueueing blocked through projection and deletion so a notification arriving during this refresh survives as a new entry.

## github.go

### `Repository.NoticeGitHub`

- `` return tx.Exec(`INSERT INTO github_evidence_queue(installation_id,repository,pr_number) SELECT installation... ``: Head-check notifications can omit PRs. Refresh known PRs for that repository.

### `Repository.GitHubJobs`

- `` if err := tx.Exec(`INSERT INTO github_evidence_queue(installation_id,repository,pr_number) SELECT e.install... ``: Reconcile acceptance after the observation interval and update late costs. A settled pull request (accepted, rejected or reverted, or merged without green checks and refreshed after the interval) changes only through a webhook, which queues it itself.

### `Repository.SaveGitHub`

- `runIDs := append([]string(nil), p.RunIDs...)`: Match the report and usage-batch parent lock order without changing the received metadata used for the evidence hash.
- `var taken int64`: A primary allocation is immutable, even for a trusted installation.

## repository.go

Package outcomerepo persists usage_outcomes and reads the fact table for attribution.

### `Repository`

Repository is the gorm implementation of outcome.Repository.

### `NewRepository`

NewRepository wires the repository.

### `Repository.ListByReporter`

ListByReporter lists the reporter's own rows: by key when the reporter is a key, else by user.

### `Repository.AttributeExecutions`

AttributeExecutions sums the fact table over the named executions. The time bounds are what let the partitioned table prune; the organization is what keeps a foreign execution id from counting.

### `Repository.AttributeWindow`

AttributeWindow sums the reporter's own usage in [start, end).

### `scopeSQL`

scopeSQL is the analytics scope as a WHERE fragment on usage_outcomes, prefixed with alias when given. Model and provider are refused upstream (an outcome has neither); the other filters map onto the reporter columns.

### `metricNum`

metricNum reads one numeric metric from the jsonb, 0 when absent or not a number — a bypassing writer could store a string, and a sum must not fail.

### `Repository.Aggregate`

Aggregate reads the scope's outcomes: totals, by kind, by workload class, and the sum of every numeric metric.

### `Repository.Recent`

Recent lists the newest outcomes in the scope and window.

## runs.go

### `Repository.ReadRun`

ReadRun allows an owner session to inspect its own API-key runs in this org. Admission and mutation remain bound to the original reporter namespace.

## results.go

### `Repository.statusCosts`

One read by kind, class, status and team, and all four splits are summed from it, so they always agree. Only trusted linkage (`complete`, `pending`) is read.

### `Repository.failedRuns`

A run with an outcome is left out through its allocation, and an execution that another outcome holds is left out too, so no request is paid twice. The scope applies to the usage rows, because a run has no team.

## runs.go

### `Repository.BeginRun`

`sameBudget`: asking again with another budget is a conflict. Otherwise a run could raise its own limit.

### `Repository.ListRuns`

The usage table is split by day, so the lateral read has the bounds of a run's life. Without them it would read every day.
