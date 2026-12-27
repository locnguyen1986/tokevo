# tokevo-services/services/core/internal/infra/database/repository/usage/tokenusagerepo

## exact_window.go

### `edgeRollup`

- `outerStart := start.UTC().Truncate(time.Microsecond)`: Each raw edge is its own branch, bounded on both sides in literals, so a cached generic plan (which cannot see the caller's start/end parameters) still uses two narrow index ranges. A single OR-ed edge predicate was only applied as a filter after scanning the whole window (on a large 30-day window, over ten times slower than split branches). The outer bounds are rounded outward to PostgreSQL's microsecond precision, so this fragment never excludes a row; the caller's exact half-open predicate still decides membership.

### `rawRollup`

Present individual facts in the same shape as a rollup so all dimensions, totals and series share exact predicates for partial five-minute windows. PostgreSQL can push the scope and time predicates into this simple subquery.

### `exactLegacyQuery`

Legacy readers share exact edge selection while retaining their wire shapes.

## internal_users.go

### `internalEmailDomains`

internalEmailDomains returns the deployment's internal email domains, the same INTERNAL_EMAIL list the core RequireInternalEmail middleware reads, falling back to invite.InternalEmailDomains (empty by default). With nothing configured no address is internal.

### `internalUserPredicate`

internalUserPredicate builds the "internal or invited" condition used by the internal_only leaderboard and stats readers. It expects the query to join users as u, and returns an " AND (...)" fragment with its bind arguments. A user is internal when the email or username ends with @\<domain> for a configured domain (case-insensitive), or invited when a live invite request for their email is approved. The invite is tested, not joined: an email can have several rows, and each would count usage again.

## preview.go

### `OfferingUsageReader`

OfferingUsageReader reads the usage a catalog price preview re-rates.

### `NewOfferingUsageReader`

NewOfferingUsageReader returns a reader on the given handle.

### `offeringUsageQuery`

offeringUsageQuery has two branches.

- Rows whose routing decision chose one of the offerings. The id is compared as text, so a decision without the key never reaches the cast.
- Rows with no chosen offering whose model and provider column (the provider's display name at record time) match one of the fallback (provider, model key) pairs: each affected offering's own routing key, which can differ from its model's public id. A name two providers share counts once per key, for the lowest id, and is marked ambiguous when more than one live provider of that name has an offering under the key, affected or not: the row cannot tell which of them served it. Each row carries the pair's key, so the preview attributes it per provider and key.

Each row carries its source, so the preview can tell a Realtime turn, whose token columns sum every class, from a text request, and the billing dialect settlement rated it under (offeringprice.UsageDialect); and its usage_reported, so a row whose upstream reported no usage, which settlement does not rate, is not re-rated as a zero-token request.

Bring-your-own-key rows (org_credential_id set) are never charged at the catalog's price, so both branches leave them out.

estimated_cost_usd is a settled customer charge only on a row the settle transaction sealed (settled_at set; the seal trigger requires it to equal the settlement's customer charge). On any other row (billing bypassed or not enabled, a shadow or free settlement, one not settled yet) it is an analytics estimate that may never be charged, so each row carries settled and the preview keeps the two apart.

### `OfferingUsageReader.UsageForOfferings`

UsageForOfferings implements offeringprice.UsageReader.

## escalation_spend.go

### `EscalationSpend`

The organization index bounds the read to one day of its rows. A caller without an organization is summed by user.

## routing_insights.go

conf_bucket: width_bucket puts 1.0 in an 11th bucket, so LEAST closes the top one — but LEAST ignores NULLs, so a decision without a confidence must be kept NULL explicitly rather than land in the top bucket.

### `NewRoutingInsightsRepository`

NewRoutingInsightsRepository reads the routing quality report from the fact table.

### `answeredRow`

answeredRow leaves out attempts a fallback abandoned. A request then counts once, under the model that answered it, and a failure the next model recovered is not an error in the report.

### `scannedRows`

scannedRows is the statement's one pass over the window's requests in scope: the request count the routed share is taken of, and the ids of the auto-routed ones. Testing a routing record for model_route is cheap; the rest of the record is parsed only for the routed rows (routedRows), which are re-read by primary key under the same predicates, so they are exactly the requests of the window and scope that carry a model_route.

### `routedRows`

routedRows projects each auto-routed request of the window once: its outcome columns, the fields of its routing record the report groups by, and its rejected candidates. Every cast is guarded by the JSON type so a damaged record reads as NULL instead of failing the report. A record stored as a JSON string (the double-encoded rows the batch writer stored before its payload fix) has no model_route under ->, so it is not a routed request here, as before; none of those rows holds one in practice. (No `?` appears in the SQL text — it is gorm's placeholder — hence jsonb -> IS NOT NULL rather than the ? operator, and {0,1} rather than ? in the regex.)

OFFSET 0 keeps the inner query from being flattened into the projection, so model_route is extracted (and the record detoasted) once per row rather than once per field read from it. Only the columns the report reads are carried, keeping the materialized set narrow.

### `routingGroupColumns`

routingGroupColumns are the GROUPING() arguments, in order; the bitmask a row carries says which of them it is grouped by.

### `groupingMask`

groupingMask is GROUPING(routingGroupColumns...) for a set grouped by cols: a bit is 1 for each argument NOT in the set, the first argument highest.

### `routingMetric`

routingMetric is one aggregate column of the report. Light marks the metrics the narrower groupings (reasons, confidence, policies, series, classifiers, picked-by, previous routes) read; only the totals, tiers, models and tasks read the rest, among them every percentile.

### `routingDimensionTypes`

routingDimensionTypes are the SQL types of routingGroupColumns, in order.

### `routingEventColumns`

routingEventColumns carry the rejected candidates and corrected follow-ups, which share the statement's row shape: ord keeps each list's own order.

### `routingFullSets`

The groupings that read every metric, and the narrower ones that read only the light metrics. Aggregating the narrow groupings without the percentile and mean columns spares a sorted pass per grouping.

### `routingBranch`

routingBranch is one SELECT of the snapshot's UNION ALL: the given columns, every other column of the shared shape a typed NULL.

### `routingGroupedBranch`

routingGroupedBranch aggregates the routed rows over sets. GROUPING() only accepts the branch's own grouping columns, so g is composed bit by bit into the same mask GROUPING(routingGroupColumns...) gives, absent columns being always "not grouped".

### `routingSnapshotSQL`

routingSnapshotSQL reads the report in one statement and one pass over the window (scannedRows): the routed requests' records are parsed once, into a materialized set every grouping, the rejected candidates and (when recent) the latest corrected follow-ups are read from, and the window's request count comes from the same pass. The scope fragment is bound twice, once per read of token_usage. Rows are ordered so each list keeps the order the per-grouping statements it replaced returned: groups by key, rejections by requests then model, corrections newest first.

### `routingGroupRow.At`

A rejected candidate or corrected follow-up row (routingSnapshotSQL).

### `TokenUsageGormRepository.RoutingSnapshot`

RoutingSnapshot implements routinginsights.Repository: one read-only snapshot holding the routed side of the report (routingSnapshotSQL) and the window's request count the routed share is taken of.

The transaction pins a custom plan and turns JIT off. The planner cannot tell how few requests carry a model_route (a small fraction on real data), so it costs the many-column GROUPING SETS as if every request in the window were routed; past jit_optimize_above_cost PostgreSQL then spent seconds compiling it. On a large organization's data the previous grouped statement was several times slower with JIT than without, JIT compilation costing more CPU across the parallel workers than the query itself. A cached generic plan cannot see the window and walked the organization index serially. SET LOCAL semantics (set_config(..., true)) confine both settings to this transaction.

### `addRoutingGroup`

addRoutingGroup files one GROUPING SETS row under the list its mask names.

## tokenusage_repository.go

### `TokenUsageGormRepository`

TokenUsageGormRepository implements tokenusage.Repository using GORM

### `TokenUsageGormRepository.tx`

tx resolves an ambient transaction from the context. It is nil for callers constructed the old way, and Create then behaves exactly as it did.

### `NewTokenUsageGormRepository`

NewTokenUsageGormRepository creates a new TokenUsageGormRepository

### `TokenUsageGormRepository.Create`

Create stores a new token usage record, JOINING THE CALLER'S AMBIENT TRANSACTION when there is one.

It used to write on the base handle, and it was the only billing-adjacent repository in the tree that did — billingattemptrepo, usagelimitsrepo and organizationrepo all resolve the ambient transaction. That made it the one writer the AT-17 settle transaction could not include, and the consequence is worse than untidiness: `estimated_cost_usd` is summed into `token_usage_5min` and `token_usage_daily` by INSERT triggers, so a row written for a settlement that then rolled back double-counts cost in two rollups that cannot be recomputed from the source rows.

Outside a transaction the behaviour is unchanged: transaction.Database.GetTx returns the base handle when the context carries none.

### `TokenUsageGormRepository.CreateForSettlement`

CreateForSettlement is Create with the one conflict the settle transaction must survive: a row this execution already has.

See tokenusage.Repository for why that case exists at all (the C1-to-C2 upgrade path) and why the UPDATE touches only the cost and the seal.

- `return fmt.Errorf(`: No execution id, no conflict target. A settlement always has one (A0 EX-3), so this is a caller error rather than a row to insert blindly: without the id the row cannot be joined to the money half at all.
- `sealed := time.Now().UTC()`: THE SEAL IS STAMPED IN THE SAME STATEMENT AS THE CHARGE, on both paths.

  It is what makes this the ONE permitted mutation of a settled usage row: the database refuses every later update, so the adoption has to carry the seal with it rather than setting it afterwards — a second statement would be a window in which the row was settled and not yet sealed.
- `res := r.conn(ctx).Model(&tokenusage.TokenUsage{}).`: ADOPT BY UPDATE, NOT BY ON CONFLICT, and the reason is the schema.

  This was an upsert with `ON CONFLICT (execution_id)`. Partitioning token_usage made that conflict target STOP EXISTING: a partitioned table requires the partition key in every unique index, so `uq_token_usage_execution_id` became `(execution_id, created_at)` and Postgres refuses the specification outright — "there is no unique or exclusion constraint matching the ON CONFLICT specification". Every settlement of a pre-C2 attempt failed, which is the one case this function exists for.

  Matching the new index instead would be worse than the error. The settler is adopting a row ANOTHER path wrote and does not know that row's created_at, so `ON CONFLICT (execution_id, created_at)` would miss the existing row and insert a SECOND one — two usage rows for one generation, which is precisely what EX-3 forbids and what the error at least made visible.

  THE SEAL AND THE CHARGE STILL LAND IN ONE STATEMENT, which is the invariant the upsert was chosen for: the database refuses every later update of a settled row, so a seal applied separately from the cost would be unreachable. The update below sets both. It runs inside the settle transaction, so the lookup and the write cannot be observed apart from each other either.
- `return r.usageInsert(ctx, usage).Create(usage).Error`: No row to adopt: this settlement is writing the metering half itself, which is the normal C2 path.

### `TokenUsageGormRepository.conn`

conn resolves the ambient transaction, falling back to the base handle.

### `uniqueViolation`

uniqueViolation is PostgreSQL's SQLSTATE for a unique-index violation.

### `tokenUsageUniqueIndexes`

tokenUsageUniqueIndexes are the only constraints whose violation means "a token_usage row with this key already exists".

THE CONSTRAINT NAME IS CHECKED, not just the SQLSTATE, and "Create is the sole write" is not a good enough reason to skip it. An error raised inside an INSERT trigger propagates as the error of the outer INSERT, and token_usage carries two AFTER INSERT triggers that write the rollup tables. Those use ON CONFLICT DO UPDATE for their expected collision, but any other unique constraint reached through them — now or later — would surface as a 23505 on this statement while the whole insert was rolled back. Mapping it to ErrDuplicateKey would then send an operator looking for a conflicting token_usage row that does not exist, and tell the funnel the data was already recorded when nothing was.

So an unrecognised 23505 stays an ordinary failed write: retried, and reported as a loss if it persists. That is the correct treatment for a conflict nobody has classified.

- `"idx_token_usage_request_id": true,`: the earlier global index, which the composite one replaces. Kept for the rollout window.

### `asDuplicateKey`

asDuplicateKey translates the driver's structured unique-violation code into tokenusage.ErrDuplicateKey.

This is the boundary that exists so no caller has to grep an error string.

Both drivers are handled because both are in play — GORM's postgres driver uses pgx, while the migration harness and some tooling use lib/pq, and a mapping that knew only one would silently stop recognising conflicts wherever the other is wired.

The original error is kept in the chain, and that is load-bearing rather than tidy: otlpingest identifies an expected OTLP redelivery by matching the index NAME, which only the driver's own message carries.

### `TokenUsageGormRepository.GetByID`

GetByID retrieves a token usage record by ID

### `TokenUsageGormRepository.GetUserUsage`

GetUserUsage retrieves aggregated usage for a user within a date range

### `TokenUsageGormRepository.GetDailyAggregates`

GetDailyAggregates retrieves daily aggregated usage based on filters

### `applyPlatformFilters`

applyPlatformFilters adds the source filter used by aggregated usage APIs.

### `TokenUsageGormRepository.GetTopUsers`

GetTopUsers retrieves top users by token usage within a date range

### `TokenUsageGormRepository.GetTotalUsage`

GetTotalUsage retrieves total platform usage within a date range

### `TokenUsageGormRepository.GetUsageByModel`

GetUsageByModel retrieves usage grouped by model within a date range

### `TokenUsageGormRepository.GetUsageByProvider`

GetUsageByProvider retrieves usage grouped by provider within a date range

### `TokenUsageGormRepository.GetAllUsersUsage`

GetAllUsersUsage retrieves aggregated usage for all users within a date range (admin)

- `err := r.db.WithContext(ctx).`: Count total distinct users with usage in the period
- `err = r.db.WithContext(ctx).`: Get paginated user usage summaries

### `TokenUsageGormRepository.GetUserUsageDetail`

GetUserUsageDetail retrieves detailed usage for a specific user (admin)

- `err := r.db.WithContext(ctx).`: Get total usage for the user
- `var byModel []tokenusage.UsageSummary`: Get usage by model
- `var byProvider []tokenusage.UsageSummary`: Get usage by provider

### `TokenUsageGormRepository.GetUsageStatistics`

GetUsageStatistics retrieves min/mean/max statistics for the date range. Reads the pre-aggregated token_usage_daily rollup rather than the raw token_usage table, so the scan stays cheap over long ranges.

- `type dailyStats struct {`: Query to get daily aggregates first

### `TokenUsageGormRepository.GetUsageStatisticsWithGranularity`

GetUsageStatisticsWithGranularity retrieves min/mean/max statistics with specified granularity

- `switch granularity {`: Sub-day granularities read the pre-aggregated token_usage_5min rollup.
- `}`: daily granularity uses the query below

### `TokenUsageGormRepository.GetPlatformTrendsWithGranularity`

GetPlatformTrendsWithGranularity retrieves trend data with specified granularity

- `var query string`: Sub-day granularities read the pre-aggregated token_usage_5min rollup.
- `}`: daily granularity uses the query below

### `TokenUsageGormRepository.GetPlatformDailyTrends`

GetPlatformDailyTrends retrieves daily trend data for platform-wide charts from the pre-aggregated token_usage_daily rollup.

### `getSortExpression`

getSortExpression returns the SQL expression for the given sort key daily_avg needs the days parameter so it can't be a static map

### `TokenUsageGormRepository.GetLeaderboard`

GetLeaderboard retrieves paginated leaderboard entries with optional sorting

- `internalFilter := ""`: Build internal+invited user filter condition: users on an INTERNAL_EMAIL domain OR users with approved invites.
- `providerFilter := ""`: Build provider filter condition
- `if filter.InternalOnly {`: Count total distinct users (with optional internal/invited filter)
- `days := int(filter.EndDate.Sub(filter.StartDate).Hours()/24) + 1`: Calculate number of days in range for daily average (capped at 366 for reasonable averages)
- `sortExpression := getSortExpression(filter.SortBy, days)`: Get sort expression (uses whitelist to prevent SQL injection) Must use actual expressions since window function ORDER BY cannot reference SELECT aliases
- `var query string`: Build query with row number for ranking Note: Window function ORDER BY must use expressions, not SELECT aliases
- `Performance:           row.Performance,`: Deprecated alias; drop after v2.6 (2026-09-01).

### `TokenUsageGormRepository.GetUserDailyUsageForLeaderboard`

GetUserDailyUsageForLeaderboard retrieves daily usage for multiple users (for mini charts)

### `TokenUsageGormRepository.GetPlatformStats`

GetPlatformStats retrieves aggregated platform statistics for stats cards

### `TokenUsageGormRepository.GetUserEnhancedDetails`

GetUserEnhancedDetails retrieves enhanced user details for the user modal

- `type usageRow struct {`: Get basic user usage
- `var mostUsedModel string`: Get most used model
- `mostUsedModel = ""`: Ignore error, model is optional
- `type dailyRow struct {`: Get daily usage for chart
- `var byModel []tokenusage.UsageSummary`: Get usage by model
- `var byProvider []tokenusage.UsageSummary`: Get usage by provider
- `var dailyAvgTokens float64`: Calculate daily average tokens

### `TokenUsageGormRepository.usageInsert`

Omit an absent optional presence flag, leaving the database default NULL. This also keeps older producer/schema fixtures compatible with unknown flags.

## tokenusage_repository_analytics.go

Analytics A10 — the scope-generic query family. Two predicate builders spell the scope once for each table shape (the rollups store sentinels for "unattributed"; the raw fact table stores NULL), and every reader below goes through one of them so a level can never be half-applied.

### `applyRollupScope`

applyRollupScope adds the scope's predicates against a rollup table (token_usage_5min / token_usage_daily), whose dimension columns are NOT NULL with sentinels: organization_id 0, team_id 0, api_key_id all-zeros.

- `switch scope.AgentID {`: agent_id is not a rollup column: a scope carrying it is only ever answered from rawRollup, whose projection spells the sentinel ''. The source selectors (sourceForWindow / sourceForSeries) guarantee that.
- `switch scope.Tag {`: tags, like agent_id, exists only on rawRollup's projection, which keeps the fact table's text[] (NULL when untagged).

### `tagContainsSQL`

tagContainsSQL is the one-tag predicate on a text[] tags column. It is spelled as containment, not `? = ANY(tags)`, so a GIN index on the column (none today; see the schema) could serve it.

### `applyRawScope`

applyRawScope adds the scope's predicates against token_usage, where an unattributed dimension is NULL rather than a sentinel.

### `rollupSource`

rollupSource is the rollup table a window is best answered from, with the column that carries its time.

### `rollupForWindow`

Complete UTC days use daily rollups, complete five-minute ranges use five-minute rollups, and partial buckets use exact raw facts with the same scope predicates.

### `timeBounds`

timeBounds selects exact half-open bounds. A raw projection is used when a window cannot be represented by complete rollup buckets.

### `rollupForSeries`

Series use the same exact window as totals; only the output bucket size changes.

### `sourceForWindow`

sourceForWindow is rollupForWindow with the scope in hand: a predicate the rollups cannot express (the agent identity) is answered from the fact-table projection, which carries the same shape and the same exact predicates, so an agent's totals reconcile with the unfiltered rollup figures they are a part of.

### `sourceForSeries`

sourceForSeries is rollupForSeries with the scope in hand; see sourceForWindow.

### `bucketExpr`

bucketExpr is the SQL that buckets a rollup row's time at a granularity. The daily table's usage_date is already day-grained; the 5-minute table's bucket_time is truncated to the requested grain (including day, for the non-aligned series above). An empty alias reads the bare column, which the gorm-built readers need.

### `rawBucketExpr`

rawBucketExpr buckets token_usage.created_at at a granularity; the 5-minute form mirrors the batch writer's bucketing exactly.

### `TokenUsageGormRepository.GetAnalyticsTotals`

GetAnalyticsTotals implements tokenusage.Repository from the rollups.

- `Joins("LEFT JOIN (SELECT id::text AS uid FROM users WHERE auth_provider = 'service_account') agents ON agen...`: Agents are counted apart from people. The agent set is small, so this is a hash join against a handful of ids, not a lookup per row.

### `breakdownColumn`

breakdownColumn maps a dimension to its rollup column, the expression that yields the row's Key, and the label join when core owns the entity. Every value here is a literal from this switch, never caller input, so interpolating it into SQL is safe.

- `return "r.user_id", "r.user_id", "COALESCE(NULLIF(MAX(u.email), ''), MAX(CASE WHEN u.auth_provider = 'servi...`: The group key fixes one user per group, so MAX() is only the aggregate Postgres requires for a column outside GROUP BY. An organization's agent has no email; its backing principal carries the agent's name (mirrored from the delegation) and the row is marked by principalKindExpr, so it never reads as a person.
- `}`: dimensions without a rollup column are unsupported

### `principalKindExpr`

principalKindExpr marks a member row whose principal is an organization's agent rather than a person: "agent", else "". Only the user dimension joins users; every other dimension has no principal.

### `normalizeBreakdownKey`

normalizeBreakdownKey folds the rollup sentinels into the caller-facing "none" so a row's Key round-trips as a filter value.

- `}`: the remaining dimensions keep their key unchanged

### `rollupScopeSQL`

scopeSQL renders the scope as a raw WHERE fragment for the hand-written queries below (grouped series and breakdown need joins and CTEs gorm's builder does not express cleanly). Column names are prefixed for the aliased rollup table.

- `switch scope.AgentID {`: Only reachable on rawRollup (see applyRollupScope), where the projection spells "no agent" as ''.

### `TokenUsageGormRepository.GetAnalyticsBreakdown`

GetAnalyticsBreakdown implements tokenusage.Repository from the rollups: one page of groups plus the distinct-key total for pagination.

### `TokenUsageGormRepository.GetAnalyticsGroupedSeries`

GetAnalyticsGroupedSeries implements tokenusage.Repository: the activity series split by the top N groups of a dimension (by tokens over the whole window), from the rollups.

- `windowArgs := append(append([]interface{}{}, timeArgs...), scopeArgs...)`: Arguments appear twice: once in the top-N CTE, once in the series.

### `TokenUsageGormRepository.GetAnalyticsReliability`

GetAnalyticsReliability implements tokenusage.Repository from the raw fact table: outcomes, latency percentiles and cache traffic, plus the error classes seen. Ordered-set aggregates skip NULL, so rows that could not measure latency do not drag the percentiles down.

- `var row struct {`: Scanned into a flat row first: gorm reads the domain type's Errors slice as a relation and refuses to scan into it.
- `` AvgTTFTMS *float64 `gorm:"column:avg_ttft_ms"` ``: gorm derives avg_ttftms from AvgTTFTMS; the aliases say avg_ttft_ms.

### `TokenUsageGormRepository.GetAnalyticsReliabilitySeries`

GetAnalyticsReliabilitySeries implements tokenusage.Repository: outcomes and latency per bucket from the raw fact table.

## tokenusage_repository_batch.go

### `batchInsertColumns`

batchInsertColumns is every token_usage column the writer persists, in the exact order batchRowArgs emits values. created_at is explicit because raw SQL bypasses GORM's autoCreateTime.

- `"org_credential_id", "list_cost_usd",`: Bring your own key: which org credential served the row and the list value beside the internal price in estimated_cost_usd.
- `"agent_type", "agent_id", "agent_revision",`: Manual agent classification as admitted. Pinned by position in batch_columns_test.go like execution_id, for the same reason.
- `"launch_id", "client_session_id", "upstream_request_id",`: Client-attached identities Insights joins by. Pinned by position in batch_columns_test.go: absent from this list they would silently be NULL on every live row, exactly the execution_id failure below.
- `"cache_creation_1h_tokens",`: The one-hour part of cache_creation_tokens. Pinned by position in batch_columns_test.go like the columns above.
- `"tags",`: Caller tags. Pinned by position in batch_columns_test.go.
- `"execution_id",`: execution_id is on the BATCH path too, and its absence here was the whole A0 EX-3 fix failing to reach production. Submit() -> the batch writer -> CreateBatchWithRollups is the real write path; the row-at-a-time Create is the fallback. A column missing from this list is silently dropped — no error, no NULL constraint to catch it — so every live row landed with execution_id NULL while the synchronous path (and every test that used it) wrote the value correctly.

### `TokenUsageGormRepository.CreateBatchWithRollups`

CreateBatchWithRollups implements tokenusage.Repository.

- `payload, err := json.Marshal(batchPayload(usages))`: THE WRITE GOES THROUGH record_usage_batch, an owner-owned SECURITY DEFINER procedure, rather than touching the tables directly.

  D2's usage-maintenance boundary revokes ALL DML on the rollups from the runtime role. Its stated premise was that nothing writes them directly — true when the AFTER INSERT triggers on token_usage maintained them, and false since that schema change retired those triggers and moved the arithmetic here. Writing them from this role would have been refused the moment the boundary was installed: every usage write in production.

  Granting this role DML on the rollups would have fixed that and removed most of what the boundary is for. Executing the same arithmetic as the OWNER keeps both: the hot path works, and this role still cannot reach an aggregate by any other route.

  The rows travel as jsonb because the column set has changed three times in this train alone, and a procedure signature that changes with it is one every caller has to be redeployed against in lockstep.
- `var inserted int64`: SET LOCAL still, and inside the same transaction: the schema's guard refuses an undeclared bucket write regardless of which role makes it, and the procedure is the declared writer rather than an exempt one.
- `if err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {`: conn joins an ambient transaction (as a savepoint) when the caller holds one: the database usage journal writes these rows and acknowledges its entries in one transaction, so the two commit together or not at all.
- `_ = json.Unmarshal([]byte(receipt), &ids)`: Older schema versions have no receipt. All-new batches remain unambiguous.
- `delete(fresh, *row.ExecutionID)`: repeated identities within a batch count once

### `batchRowArgs`

batchRowArgs returns one row's values in batchInsertColumns order. Nil pointers become NULLs.

### `batchPayload`

batchPayload renders a batch as the jsonb record_usage_batch decodes.

The field names are the COLUMN names, because the procedure's jsonb_to_recordset names them: a rename on either side has to be a rename on both, and this is the one place that is visible.

- `if u.RoutingDecision != nil && json.Valid([]byte(*u.RoutingDecision)) {`: routing_decision is already a JSON document. Carried as a Go string it would be marshalled as a JSON STRING, and jsonb_to_recordset would store a jsonb string holding escaped JSON — which every row written through this path did, so `routing_decision -> 'key'` found nothing. Raw bytes keep it an object. A value that is not valid JSON keeps the old string encoding rather than failing the batch.

## tokenusage_repository_export.go

### `TokenUsageGormRepository.GetDailyExportRows`

GetDailyExportRows aggregates token_usage_daily for an export. Same scoping as every rollup-backed analytics read (rollupScopeSQL); day bounds are inclusive on usage_date. The day-aligned window rule is the caller's: the analytics query parser has already normalised start/end to whole days.

A scope the rollups cannot express — the agent identity — is answered from the fact-table projection instead, which carries the same day-grained shape (usage_date, the rollup keys, request_count) and the same predicates; the parser has already bounded such windows to the raw-table horizon. Without this the agent predicate would name a column the daily rollup does not have.

## tokenusage_repository_scoped.go

Scoped query family for the delegated org usage dashboards. All queries hit raw token_usage: the 5min/daily rollups carry organization_id (since that schema change) but not the cache token columns these summaries report.

### `TokenUsageGormRepository.scopedUsageGroupedBy`

- `if column != "model" && column != "provider" {`: column is concatenated into the SELECT/GROUP BY as an identifier, so it must never carry caller input — whitelist the two internal values.

### `TokenUsageGormRepository.GetScopedTrends`

- `unit := "day"`: unit is interpolated into date_trunc as an identifier; it is only ever one of the three literals below regardless of caller input.
- `}`: daily granularity keeps the default unit

### `TokenUsageGormRepository.GetUsageByOrganization`

GetUsageByOrganization groups platform usage by owning org for the platform-admin breakdown. Unattributed rows (organization_id IS NULL) surface as organization_id 0 with an empty name so totals still match the platform-wide numbers; the service layer labels and flags that bucket (tokenusage.OrgUsageSummary.Unattributed) so nothing downstream has to know that zero is the sentinel.

## tokenusage_repository_v2.go

Usage API v2 queries (analytics A6). Every query here is scoped to one user id — the caller — so the surface cannot leak other tenants' rows.

### `TokenUsageGormRepository.GetGenerationByRequestID`

GetGenerationByRequestID implements tokenusage.Repository. The lookup is index-backed (unique partial index on request_id) and owner-scoped: a row belonging to another user reads as not-found.

### `TokenUsageGormRepository.GetActivityPoints`

GetActivityPoints implements tokenusage.Repository against the rollups: token_usage_5min for 5-minute buckets (and hour buckets, aggregated at query time), token_usage_daily for days. The filter's scope predicates (user, org, team, key) decide whose activity it is.

- `scope := tokenusage.AnalyticsScope{`: The table and the bucket expression both follow the window: a day series over a day-aligned window reads the daily rollup, otherwise it aggregates the 5-minute rollup to whole days so it matches the exact totals. Buckets that overlap the window are selected by timeBounds — a bucket stamped at the end instant belongs to the next window.
- `q = applyRollupScope(q, scope)`: Scope predicates (user / org / team / key / agent / model / provider) — shared with the analytics family so every rollup reader spells them once.

### `TokenUsageGormRepository.ListUserRequests`

ListUserRequests implements tokenusage.Repository: keyset pagination on (created_at, id) descending, returning up to Limit+1 rows so the service can signal a next page without a COUNT. The filter's scope predicates decide whose rows are listed; the caller-facing handlers always set one.

- `if filter.Route.Narrows() {`: `routing_decision -> 'model_route' IS NOT NULL` rather than the jsonb ? operator, which gorm would read as a placeholder.

### `TokenUsageGormRepository.GetUserKeyUsage`

GetUserKeyUsage implements tokenusage.Repository. The NULL api_key_id group collects session traffic and pre-attribution history.

### `TokenUsageGormRepository.GetUserKeyTotals`

GetUserKeyTotals implements tokenusage.Repository: GetUserKeyUsage's aggregate narrowed to one credential. A key with no recorded traffic yields the zero summary — usage reports what was recorded, nothing more.

## tokenusage_repository_workload.go

Breakdown and grouped series by a FACT-TABLE dimension: workload class and agent identity.

Both live on token_usage only: the rollups' eight-column keys are frozen and their writer is mirrored by a fold trigger, so a new rollup dimension is not a column but a migration project. The fact table answers the question for the windows people ask about, the way reliability and cost to serve already do. Both functions produce the same row shapes as their rollup-backed siblings so the analytics workspace renders them with the same components.

### `tagKeyExpr`

tagKeyExpr reads the lateral unnest in tagFactFrom: one row per tag, and one NULL row for an untagged request so it still counts.

### `factDimensionFrom`

factDimensionFrom is the FROM clause a fact-table dimension reads; only tags need the lateral unnest.

### `factDimensionKeyExpr`

factDimensionKeyExpr maps a fact-table dimension to the SQL expression that yields the row's Key. Every value is a literal from this switch, never caller input, so interpolating it into SQL is safe.

- `}`: only the fact-table dimensions are supported here

### `rawScopeSQL`

rawScopeSQL is applyRawScope as a WHERE fragment for Raw queries, with the same NULL semantics (an organization or team of 0 means "unattributed", which on the fact table is NULL).

## tool_insights.go

### `clientExpr`

Fixed vocabulary caps cardinality even for historical unvalidated headers. It mirrors clientidentity.Normalize: every alias there needs its branch here, which tool_insights_test.go checks in both directions.

### `TokenUsageGormRepository.Inference`

- `query := toolInferenceSQL(where)`: One statement gives totals and tool groups the same PostgreSQL snapshot. Distinct owners/keys and percentiles must be aggregated independently for the total; summing per-tool values would double-count shared owners.

### `TokenUsageGormRepository.customPlanRead`

customPlanRead plans a Tools read for this request's bounds. pgx caches each statement per pooled connection, and after five executions PostgreSQL may keep a generic plan that cannot see the window or scope. On a large organization's data the generic Activity plan lost its parallel scan (several times slower) and the generic Inference plan walked the organization index serially (roughly twice as slow). SET LOCAL confines the setting to one read-only transaction, so it never leaks to the pool; the pattern matches clientsessionsrepo.insightsEventsCustomPlan.

### `toolInferenceSQL`

toolInferenceSQL takes the time window as its first two placeholders, followed by rawScopeSQL's scope fragment.

The window's requests are first folded per (raw client name, owner, key) — a hash of a few hundred groups where the window holds hundreds of thousands of requests — and every figure is then taken from those groups: counts and sums add up, owners and keys stay distinct because each group carries exactly one of each, and the mean is the summed durations over their count, the same numeric division AVG performs. The p95 still sees every duration: each group keeps its durations in an array the percentile reads unnested. Normalizing the client name once per group rather than per request, and counting distinct owners and keys over those groups rather than over every request, made the 30- and 90-day reads about 1.4 times faster on a large organization's data.

### `toolActivitySQL`

toolActivitySQL takes the same placeholders as toolInferenceSQL.

## tokenusage_repository_waste.go

### `wasteFactsSQL`

Only answered requests are compared with each other, so sending a request again after an error is not a repeat. The first request of a window has no earlier one to compare with, because the read does not look before the window. All parts come from one statement, so they add up.

### `wasteSessionsSQL`

A client session id is chosen by the client. Two people or two organizations can have the same one, so they are separate rows.

### `TokenUsageGormRepository.GetAnalyticsWaste`

Uses a custom plan for the same reason as the Tools read.

## tokenusage_repository_cache.go

### `TokenUsageGormRepository.GetCacheGroups`

Groups by price version, so one group was charged at one price and its summed tokens can be priced at once.

### `TokenUsageGormRepository.GetPriceHistory`

Superseded prices are read too, because the window can be older than the current price. The platform level has no organization and reads the prices of all of them.
