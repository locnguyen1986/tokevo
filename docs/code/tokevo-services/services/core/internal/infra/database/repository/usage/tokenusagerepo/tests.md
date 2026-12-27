# tokevo-services/services/core/internal/infra/database/repository/usage/tokenusagerepo: tests

## analytics_pg_test.go

### `TestAnalyticsTagFilterPostgres`

TestAnalyticsTagFilterPostgres pins the tag filter against hand-counted fixtures rather than applyRawScope, which the exhaustive test above uses as its reference and which carries the same predicate.

- `day := time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC)`: A day-aligned window reads the rollups when unfiltered, so a tag filter must switch it to the fact table; the 13:25:40 rows straddle a five-minute edge as well.
- `{other, pq.StringArray{"exp-42"}, false},`: Another organization's exp-42 must never leak into this scope.
- `inLate   int64`: inside the second window, which starts after the first row
- `query := tokenusage.AnalyticsQuery{Scope: tokenusage.AnalyticsScope{OrganizationID: &orgScope, Tag: "exp-42...`: by=tag under a tag filter lists the tags the matching requests carry: the filtered tag at 100% and its co-occurring tags.
- `rows, _, err = repository.GetAnalyticsBreakdown(ctx, query, tokenusage.BreakdownModel, tokenusage.Breakdown...`: A tag filter combines with a rollup dimension breakdown (model) by reading the fact-table projection.

## analytics_rewrite_oracle_pg_test.go

### `TestRoutingSnapshotSQLPlaceholders`

The routing statement binds the window and the scope once per read of token_usage: the scan and the primary-key re-read.

- `known := map[string]bool{}`: The two branches together produce each grouping the snapshot files exactly once, over known columns.

### `TestRoutingSnapshotMatchesLegacyPostgres`

TestRoutingSnapshotMatchesLegacyPostgres compares the single-scan routing statement with the per-grouping statements it replaced, snapshot for snapshot, over records of every shape the report guards against: typed and mistyped fields, absent and JSON-null model_route, a model_route that is not an object, double-encoded (jsonb string) decisions, rejected lists that are not arrays, NULL organizations and other organizations, and sources outside the routed share. Confidences are dyadic so the mean is exact in any order.

- `full, err := repository.RoutingSnapshot(ctx, tokenusage.AnalyticsQuery{Scope: scopes[0], StartDate: windows...`: The fixture reaches every list, so the comparison above is not of empty reports.
- `var shapes struct{ Strings, Nulls, Scalars int64 }`: The double-encoded and non-object records exist, and stay outside the routed requests exactly as before.

### `seedRoutingOracleFixture`

seedRoutingOracleFixture writes ~1,100 requests over 41 days through the batch writer, then turns some decisions into jsonb strings the way the batch writer stored them before its payload fix. Rows stay unsettled.

### `TestToolInferenceMatchesLegacyPostgres`

TestToolInferenceMatchesLegacyPostgres compares the per-owner fold with the statement it replaced over the Tools fixture (every client alias, shared and distinct owners and keys, NULL keys, statuses and durations, an excluded source, a second organization) for each scope and window, an empty one included.

## analytics_rewrite_restored_pg_test.go

### `TestRestoredAnalyticsRewrites`

TestRestoredAnalyticsRewrites runs only against a local restored copy of production (TOKEVO_LOCAL_RESTORED_BENCH_DSN, a READ-ONLY session; the test refuses a writable one). For the two busiest organizations and the 7-, 30- and 90-day windows it checks that the routing snapshot and the Tools inference read equal the statements they replaced, then times both the way they were deployed and the way they are now: two warm-ups each, then five alternating runs, medians logged. It logs ranks and timings only, never identifiers or rows.

### `roundRoutingMeans`

roundRoutingMeans rounds the confidence means, the one float the two statements may sum in a different row order.

### `alternateMedians`

alternateMedians warms both reads twice, then times five alternating runs of each and returns the medians in milliseconds.

## batch_columns_agent_test.go

### `TestBatchInsertCarriesAgentAttribution`

TestBatchInsertCarriesAgentAttribution pins the three agent columns by position, the same way execution_id and the Claude Pool columns are pinned: listed-but-misaligned is the failure mode the lockstep test alone cannot see, and a column dropped from the batch path is NULL on every live row while the row-at-a-time path keeps working.

- `blank := batchRowArgs(&tokenusage.TokenUsage{CreatedAt: time.Now()})`: Unassigned rows write NULL, never "".

## batch_columns_test.go

### `TestBatchColumnsAndArgsStayInLockstep`

TestBatchColumnsAndArgsStayInLockstep is the guard the execution_id regression needed and did not have.

`batchInsertColumns` and `batchRowArgs` are two hand-maintained lists that must agree in LENGTH and ORDER. Nothing enforces that: a column omitted from the first is simply never written — no error, no NULL violation, no failing test — and a value omitted from the second silently shifts every later column into the wrong slot, which is worse.

That is exactly how the A0 EX-3 fix reached production doing nothing: `execution_id` was written by the row-at-a-time `Create` (and by every test that used it) while `Submit()` -> the batch writer -> `CreateBatchWithRollups`, the path real traffic takes, dropped it on every insert.

### `TestBatchInsertCarriesExecutionID`

TestBatchInsertCarriesExecutionID pins the specific column, by position rather than by presence — a column can be listed and still receive the wrong value if the two lists drift.

### `TestBatchInsertCarriesCredentialSource`

TestBatchInsertCarriesCredentialSource pins the Claude Pool's two attribution columns by position, the same way execution_id is pinned: listed-but-misaligned is the failure mode the lockstep test alone cannot see.

### `TestBatchInsertCarriesInsightsLinkIdentities`

TestBatchInsertCarriesInsightsLinkIdentities pins the three client-attached identities Insights joins telemetry by by position: launch id, client session id and the request id the client saw. Listed-but-misaligned is the failure the lockstep test alone cannot see.

### `TestBatchInsertCarriesCacheCreation1h`

TestBatchInsertCarriesCacheCreation1h pins the one-hour cache-write column by position.

### `TestBatchPayloadKeepsRoutingDecisionAnObject`

TestBatchPayloadKeepsRoutingDecisionAnObject: the jsonb payload must carry routing_decision as the JSON object it is, not as a string of escaped JSON — record_usage_batch's jsonb_to_recordset stores whatever JSON value it finds.

### `TestBatchInsertCarriesTags`

TestBatchInsertCarriesTags pins the caller-tags column by position.

## duplicate_key_test.go

### `TestAsDuplicateKey_OnlyMapsTokenUsageIndexes`

TestAsDuplicateKey_OnlyMapsTokenUsageIndexes is the guard against telling the funnel "already recorded" about a conflict that was not one.

A 23505 raised inside an AFTER INSERT trigger propagates as the error of the outer INSERT, and token_usage has two such triggers maintaining the rollups. So "Create is the only write" does not prove every 23505 on this statement names a token_usage index. If an unrecognised one were mapped, the whole insert would have been rolled back while the service reported usage_record_key_conflict and pointed an operator at a conflicting row that does not exist.

- `{"a rollup table constraint", "token_usage_5min_pkey", false},`: A conflict from somewhere else in the statement's blast radius.
- `if !errors.Is(got, error(in)) {`: The driver error must stay reachable either way: otlpingest matches the index name in the text.

### `TestAsDuplicateKey_IgnoresOtherSQLSTATEs`

TestAsDuplicateKey_IgnoresOtherSQLSTATEs keeps the mapping narrow: only a unique violation means the key is taken.

## exact_window_bounds_test.go

### `TestEdgeRollupLiteralBoundsContainWindow`

The literal edge bounds only narrow the scan: rounded outward to microseconds, they must contain the caller's exact half-open window.

## preview_pg_test.go

### `TestOfferingUsageReaderPostgres`

The preview reader attributes rows through the routing decision first and falls back to model and provider name for rows without one; it leaves out old rows, other offerings and bring-your-own-key rows.

- `{RequestID: ptrString("fallback"), Model: "acme/m", Provider: "Alpha", PromptTokens: 20, Source: "realtime"...`: A Realtime turn: the row carries its source to the preview. It reported no usage: the row carries usage_reported = false.
- `{RequestID: ptrString("secondary-key"), Model: "acme/m-legacy", Provider: "Alpha", PromptTokens: 40, UsageR...`: Recorded under the offering's own routing key, not the model's id.
- `{RequestID: ptrString("secondary-key-other-provider"), Model: "acme/m-legacy", Provider: "Beta", PromptToke...`: The secondary key on a provider that does not serve it.
- `` require.NoError(test, db.Exec(`ALTER TABLE token_usage DISABLE TRIGGER USER`).Error) ``: "decided" carries a settled charge. A real seal needs a settlement resolution, which migrationtest covers; in this throwaway schema the seal triggers are disabled so the row can be marked settled directly. Every other row stays unsettled: its estimated_cost_usd is an estimate, not a charge.
- `require.Nil(test, got[0].UsageReported, "a row without the flag reads as nil")`: usage_reported reaches the preview from both branches, NULL as nil.
- `require.Equal(test, "acme/m", got[1].ModelKey)`: Each fallback row carries the key of the pair it matched.

### `TestOfferingUsageReaderMarksSharedProviderNamesPostgres`

Fallback rows are matched by provider display name. When two live providers with that name both offer the key, affected or not, the reader marks the key's fallback rows ambiguous; a same-named provider without an offering under the key does not.

- `offer("pmdl_shared_2", second, "acme/shared")`: unaffected, same name and key
- `offer("pmdl_shared_3", third, "acme/only")`: same name, another key
- `got, err := NewOfferingUsageReader(db).UsageForOfferings(ctx, []uint{affected},`: Previewing the first provider's offering: its key is served by two providers named Shared, so its fallback row is ambiguous.
- `got, err = NewOfferingUsageReader(db).UsageForOfferings(ctx, []uint{affected},`: The third provider alone offers acme/only, so its row is not.
- `res, err := offeringprice.NewPreviewer(NewOfferingUsageReader(db)).Preview(ctx, []offeringprice.PreviewOffe...`: Through the previewer, the ambiguous row is counted and left out.

## routing_insights_legacy_test.go

The routing report as it read before the single-scan statement (2026-10). It is kept verbatim as the oracle the current statement is compared against: the same snapshot from the same rows, group for group.

## tool_insights_custom_plan_pg_test.go

### `TestToolInsightsCustomPlanPostgres`

Tools reads run in a read-only transaction that pins custom planning. The session here prefers generic plans and the pool has one connection, so every read reuses the same cached statements: each execution must still be planned for its own bounds, results must equal the same SQL executed directly under both plan modes, and the setting must not leak whether the read commits or fails.

- `const executions = 7`: past PostgreSQL's five custom plans before a generic one is considered
- `for _, statement := range []struct{ name, pattern string }{`: Checked before the direct executions below, which reuse the same cached statements on the same connection under a generic plan.
- `require.NoError(test, db.WithContext(ctx).Exec("SET plan_cache_mode = force_generic_plan").Error)`: The direct executions reset the session; restore the generic preference the leak checks below compare against.
- `pool.SetMaxOpenConns(2)`: The service overlaps both reads on separate pooled connections; with a second connection available it must return the same report as the repository reads above.

### `directToolInsights`

directToolInsights executes the Tools statements outside the wrapper under a session plan mode. It reuses the repository's own SQL text through a repository bound to a plain session, so it checks the transaction wrapper, not a second copy of the SQL.

### `seedToolInsightsFixture`

seedToolInsightsFixture writes usage and telemetry for every client branch, shared and distinct owners/keys, null and failing statuses, null durations, an excluded source and a second organization, spread over 93 days so each window cuts through data. Rows stay unsettled: a seal needs a real settlement resolution, and the statements under test are unchanged text, so the settled filter needs no new coverage.

## tool_insights_legacy_test.go

The Tools inference statement as it read before the per-owner fold (2026-10), kept verbatim as the oracle the current statement is compared with.

## tool_insights_test.go

### `TestEveryNormalizedAliasHasItsSQLBranch`

TestEveryNormalizedAliasHasItsSQLBranch is the reverse direction of the test above, which only checks that each SQL branch agrees with Normalize: an alias added to clientidentity and forgotten here would pass it, and the Tools panel would then group that client's historical rows as unknown. Both checks run over the one alias table Normalize itself reads.

### `TestToolInsightsSQLMatchesOriginalStatements`

The Tools statements moved into builders; these are the original inline statements. Activity is still generated unchanged. Inference was rewritten (per-owner fold); its original text survives as legacyToolInferenceSQL, the oracle TestToolInferenceMatchesLegacyPostgres compares results against, so this pins that oracle to the original and checks the rewrite binds the same placeholders once each.

## export_pg_test.go

### `TestFocusExportSplitsCostsAtTheRecordedPricePostgres`

A price that changed during a day gives two lines, a request whose price is not known keeps its recorded cost, and the billed costs add up to the records.
