# tokevo-services/services/core/internal/infra/database/repository/insights/clientsessionsrepo

## insights_events.go

### `Repository.insightsEventsCustomPlan`

insightsEventsCustomPlan runs insightsEvents planned for this request's bounds. Once a connection caches the statement, PostgreSQL may switch to a generic plan that assumes a couple of events per session; on a large organization's data that plan was about three times slower. SET LOCAL confines the setting to one read-only transaction, so it never leaks to pooled connections or to other queries.

## repository.go

Package clientsessionsrepo is the read side of Insights: client_sessions, one session's events for its timeline, and the read-only attribution join on token_usage. It writes nothing.

### `insightsOptInSQL`

insightsOptInSQL is the organizations that switched Insights on (organization.FeatureInsights, off by default: a missing key is off).

### `scopeSQL`

scopeSQL narrows on the session row. Provider and agent never reach here (the service refuses them); model matches any model the session used.

Agents' sessions never match (see the first predicate).

A scope with NO organization is the platform operator's cross-tenant aggregate. The handler cannot consult a switch there, so the predicate does: only organizations that opted in contribute, and an organization that switched Insights off disappears from the platform picture as well as from its own. A scope pinned to one organization was already admitted by the handler against that organization's switch.

- `parts := []string{"NOT EXISTS (SELECT 1 FROM users ua WHERE ua.id = " + col("user_id") + " AND ua.auth_prov...`: Insights describe how people work: an organization's agents are left out of every view, people table, heatmap, sessions and digest alike. Their usage stays in usage analytics and on /agents.

### `windowSQL`

windowSQL selects sessions that OVERLAP [start, end): still running at the start, or started before the end.

### `sessionRow.toSession`

- `s.Attribution = clientsessions.Attribution{Method: row.LinkQuality, Requests: row.MeteredRequests, Tokens: ...`: The reconciler's figures, in the shape older readers expect.

### `Repository.Timeline`

Timeline reads one session's own events; the session row fixes the owner, tenant and window so the query stays on the partial (user, session, time) index and never crosses into another owner's identical session id.

### `Repository.Heatmap`

Heatmap places each session's span into local hour slots (the caller's UTC offset applied), so a cell's active minutes are the minutes of sessions that overlapped that slot and its sessions are the distinct sessions that touched it. Reading the projection rather than the event table keeps a 92-day organization heat map to one index range scan.

- `` spans := `WITH spans AS ( ``: Every span is clipped to the window so a session that started before it does not paint hours the caller did not ask about.
- `var perUser []struct {`: Distinct sessions per member are counted once, not per hour.

### `kindSQL`

kindSQL matches events of one canonical kind. Rows written before that schema change carry kind 'unknown' and are matched by their client name's tail instead, so a timeline of an older session does not go blank.

### `Repository.Attribute`

Attribute completes the metered figures the rows already carry (the reconciler's rollup) with the one thing the rollup cannot know per row: whether a WINDOW-matched session overlapped another session of the same owner and key, which makes its share an upper bound. It reads client_sessions only and writes nothing.

## repository_people.go

### `sessCTE`

sessCTE is the sessions in scope and window with the columns every aggregate below reads, the reconciler's metered rollup included (metered_cost_usd is SUM(token_usage.estimated_cost_usd) over the session's links, maintained by the insights-link job — never a join on token_usage at read time).

### `overlappingWindowSQL`

overlappingWindowSQL names the sessions in `sess` whose metered share is an upper bound: window-matched, and overlapping another telemetry session of the same owner on the same key.

### `Repository.Totals`

Totals is the KPI subset over one window with attributed cost.

### `Repository.Members`

Members is one row per member with a session in the window. The sparkline is active seconds per local day, apportioned from each session's reported active time across the days its span covers.

- `` err := r.db.WithContext(ctx).Raw(sessCTE(where)+` ``: team: the member's most recent session's team, so a person who moved teams shows where they are now.
- `var overlapping []struct {`: The upper-bound flag: a member with a window-matched session that overlapped another on the same key.
- `var daily []struct {`: Sparkline: reported active seconds apportioned over local days by the share of the (clipped) span that fell on each day.

### `Repository.MemberActiveSeconds`

MemberActiveSeconds is reported active time per member over a window.

### `Repository.Series`

Series apportions each session's reported active time over the local days its span covers, and counts sessions and prompts on the day they started.

### `Repository.Insights`

Insights: team shares from the projection; models and tools from the event table (bounded by the 92-day window and the org/time index); distributions from the projection on the service's fixed edges.

### `localDayIndex`

localDayIndex maps each local day of the window to its sparkline slot.
