# tokevo-services/services/core/internal/infra/database/repository/insights/clientsessionsrepo: tests

## insights_custom_plan_pg_test.go

### `TestInsightsEventsCustomPlanDoesNotLeakPostgres`

The production wrapper must not leak its planner setting to a pooled connection, whether the read commits or fails.

## insights_event_equivalence_pg_test.go

### `TestInsightsEventEquivalencePostgres`

One migrated schema, isolated rollback-only subtests, and no parallelism: this is a correctness fixture, not a benchmark. Expected results are independent of the SQL under test, so a baseline and a candidate cannot agree on a regression.

- `for i, change := range []string{`: Each decoy differs in exactly one session dimension. Dropping any individual scope predicate therefore changes the explicit result.
- `f.event(insightsEventRow{model: "selected-model", client: "unknown"})`: Both rotated and unattributed credentials, another client label and another model still belong to the selected session's event history.
- `wrongTeam := uint(99)`: TeamIDs replaces TeamID, rather than intersecting with it.
- `f.session("other-user", 910001, 920002, "shared", "codex-cli", 0, 60)`: Same client and session label, but another user or organization.
- `f.session("ends-at-start", 910001, 920001, "ends-at-start", "codex-cli", 20, 30)`: Session overlap is last_seen >= report start, started \< report end.
- `f.check(tokenusage.AnalyticsScope{OrganizationID: &org}, 0, 60, clientsessions.Insights{`: JSON null and an empty string are separate SQL groups, but Scan exposes both as an empty Go string. Preserve both rows and counts.
- `for i := 14; i >= 1; i-- {`: Reverse insertion order must not break ties.
- `org := uint(910002)`: A pinned org's feature admission belongs to the handler, not this repository predicate; agent exclusion still applies to pinned scopes.
- `f.session("first", 910001, 920001, "shared", "codex-cli", 0, 60)`: Ingest normally derives one stable ID, but the schema only enforces uniqueness on id, not (organization_id, user_id, session_id). Do not silently turn the existing JOIN into EXISTS or DISTINCT in a rewrite.

### `insightsEventFixture.event`

Defaults intentionally differ from the selected session's client/key/team. Empty model is preserved so exclusion of model-less API requests is testable.

### `insightsEventFixture.check`

- `var planned clientsessions.Insights`: The production path plans the same statement per request inside a read-only transaction; it must return exactly the same aggregates.

## repository_pg_test.go

### `TestIngestFoldsSessionsAndReadsBackPostgres`

TestIngestFoldsSessionsAndReadsBackPostgres drives the real path: two exports (one replayed) through the telemetry repository, then the Insights reads over the projection they produced.

- `key := "0d1b8c1e-7f2a-4c3b-9e5d-6a7b8c9d0e1f"`: token_usage.api_key_id is a uuid; the session carries the same id as text.
- `if err := ingest.Ingest(context.Background(), scope, []clienttelemetry.Event{`: A later export of the same session adds to the counters and widens the window.
- `if err := ingest.Ingest(context.Background(), clienttelemetry.Scope{UserID: bee, OrganizationID: &org}, []c...`: Bee: a second member, one session, no key.
- `` if err := db.Exec(`INSERT INTO token_usage (user_id, organization_id, api_key_id, client_name, client_sessi... ``: Routed usage: one request of Ann's key inside the session window (window tier), one three hours later that names the session in its body (session tier), and one of Bee's with no telemetry at all but a known client, from which the reconciler builds a request-derived session.
- `if annSession.Attribution.Method != clientsessions.LinkNone || annSession.Source != clientsessions.SourceOT...`: Before the reconciler runs nothing is joined: the read side never consults token_usage itself.
- `linker := insightlink.NewService(insightlinkrepo.NewRepository(db), insightlink.Config{}, zerolog.Nop())`: The reconciler links only organizations with Insights on: nothing yet.
- `if got.LinkQuality != clientsessions.LinkSession || got.Source != clientsessions.SourceMixed || got.Metered...`: Best tier wins the label; both rows roll up.
- `page, err = svc.List(context.Background(), q, clientsessions.ListOptions{})`: Bee's request without telemetry became a request-derived session.
- `if stats, err := linker.RunOnce(context.Background()); err != nil || stats.Linked != 0 {`: A second run changes nothing: every link is already decided.
- `if people.Members[0].WorkingOn != "" || len(people.Members[0].Themes) != 0 {`: Nothing summarised yet: the Working on column is empty, never invented.
- `` if err := db.Exec(`INSERT INTO client_session_summaries (session_row_id, organization_id, user_id, summary,... ``: A generated summary on Ann's session surfaces as her Working on text and themes; Bee, unsummarised, stays blank.
- `codex := q`: The client filter narrows every reader to one coding tool.
- `platform := tokenusage.AnalyticsQuery{StartDate: q.StartDate, EndDate: q.EndDate}`: The platform operator's cross-tenant aggregate honours each organization's opt-in: everything while the organization has Insights on, nothing once it switches it off.
- `if _, err := svc.Get(context.Background(), tokenusage.AnalyticsScope{UserID: fmt.Sprintf("%d", bee)}, annSe...`: Scope wall: Bee's own view never sees Ann's session; another org sees nothing.
