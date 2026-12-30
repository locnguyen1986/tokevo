# tokevo-services/services/core/internal/domain/insights/outcome

## github.go

### `GitHubRepository.GitHubJobs`

GitHubJobs takes the due refreshes of the approved installations (installation id to organization id). Work of any other installation stays queued and takes no slot.

## model.go

Package outcome records what AI spend PRODUCED — the Tokevo half of the Tokenomics Foundation's "link spend to business outcomes".

Metering answers what a request cost. An outcome is a business event a customer's own tooling reports — a merged pull request, a closed ticket, a completed agent task — with the executions or the usage window that produced it. Attribution (how much of the metered spend that outcome consumed) is computed once, when the outcome is reported, and stored on the row; the analytics value view then divides spend by outcomes without touching the partitioned fact table.

Outcomes are NOT a dimension of token_usage. The rollups' conflict keys are frozen, and a usage row cannot know at write time which future outcome it will belong to. This is a separate fact with its own table.

### `Attribution`

Attribution says how the attributed_\* figures on an outcome were computed.

### `AttributionNone`

AttributionNone: the report carried no linkage; the outcome counts, its spend is unknown.

### `AttributionRuns`

AttributionRuns: asynchronously projected from the linked workload runs.

### `AttributionExecutions`

AttributionExecutions: the sum over the execution ids the report named.

### `AttributionWindow`

AttributionWindow: the sum over the reporter's own usage inside the window the report named.

### `Metrics.Value`

Value implements driver.Valuer: an empty map is `{}`, never NULL.

### `Metrics.Scan`

Scan implements sql.Scanner for the jsonb column; pgx hands jsonb back as either bytes or text depending on the code path, so both are accepted.

### `Metrics.LinesChanged`

LinesChanged is the metric the "cost per thousand lines" figure divides by: loc_added + loc_deleted, when the reporter provided either.

### `Metrics.Keys`

Keys returns the metric names in a stable order, for tests and listings.

### `Outcome.TableName`

TableName is the schema table.

### `Attributed`

Attributed is what the fact table says a set of executions, or a window of one reporter's usage, cost.

### `ratio`

ratio is n/d as a 6-place decimal, or nil when d is zero — the value view never prints a division by nothing as a zero, because "spend per outcome" with no outcomes is not zero dollars, it is undefined.

## report.go

### `MaxExecutionIDs`

Limits a report must respect. They bound the attribution query (a set of executions or a window, never both unbounded) and keep the row a fact, not a document.

### `ExecutionLookback`

ExecutionLookback bounds how far before occurred_at an execution may lie and still be attributed. The fact table is partitioned by time; this is what lets the attribution query prune partitions instead of scanning the year for 500 ids.

### `KindPRMerged`

Well-known kinds. A reporter may use any name matching the shape; these are the ones the console labels and the docs describe.

### `Actor`

Actor is the reporter, as the signed principal describes it.

### `Report.normalize`

normalize trims, lower-cases what is case-insensitive, defaults source and occurred_at, and validates every field against the same shapes the schema's CHECK constraints enforce, so a bad report is a 400 with a reason rather than a database error.

### `Report.linkage`

linkage says which attribution the normalized report asks for.

## repository.go

### `ListQuery`

ListQuery pages one reporter's outcomes.

### `Aggregate`

Aggregate is what the outcomes table says about one scope and window.

### `Aggregate.Attributed`

Attributed counts the outcomes whose attribution is not "none".

### `Repository`

Repository is the persistence port.

### `Repository.Upsert`

Upsert inserts the outcome or, when (organization, kind, external_id) already exists, replaces that row's report and attribution. On return o carries the stored row and created says whether it was new.

### `Repository.ListByReporter`

ListByReporter is the reporter's own outcomes (their user, or the key they hold), newest first.

### `Repository.AttributeExecutions`

AttributeExecutions sums the fact table over the named executions inside the organization, bounded to [since, until).

### `Repository.AttributeWindow`

AttributeWindow sums the reporter's own usage inside the organization over [start, end): by key when the reporter is a key, else by user.

### `Repository.Aggregate`

Aggregate reads the outcomes inside an analytics scope and window.

### `Repository.Recent`

Recent lists the newest outcomes inside the scope and window.

## runs.go

### `Actor.Namespace`

Namespace is derived exclusively from the authenticated principal.

### `Service.Reconcile`

Reconcile is restart-safe: the repository claims durable queue rows inside the same transaction as their refreshed projection.

### `Service.RunForAdmission`

Admission reads only run ownership/state. It never aggregates usage on the inference path.

## service.go

### `SpendReader`

SpendReader is the slice of the usage service the value view needs: the window's metered spend, which outcomes are divided into.

### `Service`

Service records outcomes and answers the value view.

### `NewService`

NewService wires the service for production.

### `NewServiceWith`

NewServiceWith is the test constructor: any spend reader, any clock.

### `Service.Record`

Record validates a report, attributes its spend from the fact table and stores it — idempotently when it names an external id.

- `case AttributionExecutions:`: outcomerepo.Upsert (evidence.go) preserves projected amounts until run reconciliation.
- `attributed, err = s.repo.AttributeExecutions(ctx, actor.OrganizationID, r.ExecutionIDs,`: Bounded to the lookback before the outcome and a day after it, so the partitioned fact table is pruned rather than scanned.
- `}`: values not listed above need no handling here

### `Service.ListMine`

ListMine pages the reporter's own outcomes, newest first. The window defaults to the last 30 days.

### `RecentLimit`

RecentLimit bounds the recent-outcomes list on the value view.

### `Service.Value`

Value reads the scope's spend and outcomes for the window and its predecessor, and derives the ratios.

### `finalizeGroups`

finalizeGroups derives each group's ratios and orders groups by attributed cost, then count, then key — a stable order the console can render as is.

## verification.go

### `Service.Verify`

Verify is called only after org.outcomes.verify authorization at the route.

## results.go

### `ResultsOf`

A status that is not known is treated as pending: it is counted there and its cost is left out, so a new status cannot change a cost per result by accident.

## runs.go

### `Service.RunBudgetReached`

Called before every request of a run. A run without a budget costs no read.

### `Service.ListRuns`

A run belongs to its reporter, and only that reporter reads its details. The list is for organization administrators and has totals only.
