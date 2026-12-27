# tokevo-services/services/core/internal/handlers/usage/usage

## handler.go

### `AgentDirectory`

AgentDirectory answers which organization an agent's backing principal belongs to (auth's service-principal directory). Agents have no membership row in core, so an agent budget's target is checked here instead.

### `OrgDirectory`

OrgDirectory is the organization read side the usage handlers need: the per-organization feature switch that opens the member-facing active-org usage routes (organization.FeatureMemberUsageTransparency), the default organization, and lookups by id for the per-organization routes and exports.

### `OrgDirectory.FeatureEnabled`

FeatureEnabled reports whether the organization has the feature on (orgID == 0 resolves to the default organization).

### `OrgDirectory.GetOrganizationByPublicID`

GetOrganizationByPublicID lets the per-organization routes accept the `org_…` id clients actually hold; (nil, nil) means no such organization.

### `OrgDirectory.GetOrganizationByID`

GetOrganizationByID names an organization for exports; (nil, nil) or an error both leave the row's account name empty rather than failing it.

### `UsageHandler`

UsageHandler handles token usage API requests

### `UsageHandler.budgetAlerts`

budgetAlerts reads budget events and their delivery logs; nil answers an empty list.

### `UsageHandler.teamService`

teamService answers the two containment questions the team analytics surface asks — is this team in the caller's org, is the caller on it — and lists the caller's teams for the picker. Nil disables that surface (404) rather than failing boot.

### `UsageHandler.valueReader`

valueReader answers the analytics value view (spend against reported outcomes). Nil answers 503 on that one route rather than failing boot.

### `UsageHandler.sessionReader`

sessionReader answers the Insights session views (handler_sessions.go). Nil answers 503 on those routes rather than failing boot.

### `UsageHandler.summaryReader`

summaryReader answers the generated-text views (handler_insights.go). Nil, or one that reports itself disabled, answers 503 on those routes.

### `UsageHandler.routingReader`

routingReader answers the tokevo/auto routing report (handler_routing.go). Nil answers 503 on that route.

### `UsageHandler.agentDirectory`

agentDirectory verifies agent budget targets; nil refuses agent budgets.

### `ProvideUsageHandler`

ProvideUsageHandler is the Wire provider: NewUsageHandler plus the budget alert service, which only the budget event reads need.

### `NewUsageHandler`

NewUsageHandler creates a new UsageHandler

### `UsageHandler.GetLeaderboard`

- `internalOnly := parseBoolQuery(c, "internal_only", false)`: Default to ALL users; callers opt in to the internal-only view (BUG 3 fix).

### `toAdminPlatformUsageResponse`

- `if !usage.TotalUsage.EstimatedCostUSD.IsZero() {`: Surface owner cost from the pre-computed estimated cost in usage summaries

### `toAdminLeaderboardResponse`

- `Performance:           e.AvgTokensPerRequest,`: Deprecated alias; drop after v2.6 (2026-09-01).

### `toAdminUserUsageDetailEnhanced`

- `var peakUsageDay *AdminDailyUsageDetail`: Convert peak usage day

### `UsageHandler.enrichAllUsersWithEmail`

- `if userProfile.Username != nil {`: Also set username if available

### `UsageHandler.enrichLeaderboardWithEmail`

- `if userProfile.Username != nil {`: Also set username if available

### `UsageHandler.enrichUserUsageDetailEnhanced`

- `if userProfile.Username != nil {`: Also set username if available
- `if userProfile.CreatedAt.Year() > 1 {`: Set joined date from user profile

### `maxDateRange`

maxDateRange is the maximum allowed date range for usage queries (1 year)

### `parseDateTime`

parseDateTime attempts to parse a date/time string in multiple formats Supports: ISO 8601 (RFC3339), date-only (YYYY-MM-DD) Returns the parsed time and whether it was a date-only format

- `if parsed, err := time.Parse(time.RFC3339, s); err == nil {`: Try ISO 8601 / RFC3339 format first (e.g., "2026-02-04T18:19:47.214Z")
- `if parsed, err := time.Parse(time.RFC3339Nano, s); err == nil {`: Try RFC3339Nano for higher precision
- `if parsed, err := time.Parse("2006-01-02", s); err == nil {`: Try date-only format (e.g., "2026-02-04")

### `parseBoolQuery`

parseBoolQuery parses a bool query param using strconv.ParseBool semantics (accepts 1/t/T/TRUE/true/True and 0/f/F/FALSE/false/False). Missing or unparseable values fall back to defaultValue. Tighter than the previous `c.Query("k") == "false"` pattern, which silently accepted any other input as `true`.

### `parseDateRange`

parseDateRange extracts start and end dates from query parameters It validates that startDate is before endDate and limits the maximum range to 1 year Supports both ISO datetime (for realtime queries) and date-only (for daily queries)

- `startDate := now.AddDate(0, 0, -30)`: Default to last 30 days
- `startDate = parsed`: For date-only, use start of day
- `startDate = parsed`: For datetime, use exact time
- `endDate = parsed.Add(24 * time.Hour)`: For date-only, use end of day
- `endDate = parsed`: For datetime, use exact time
- `if startDate.After(endDate) {`: Ensure startDate is before endDate
- `if endDate.Sub(startDate) > maxDateRange {`: Limit maximum range to prevent performance issues

## handler_analytics.go

Usage analytics (analytics A10) — one handler family mounted at five scope levels. A level is an analyticsSurface: how the scope is resolved from the request, which query filters it honours, which breakdown dimensions it offers, and whether it exposes the raw request listing. The handlers themselves are level-agnostic closures over a surface, so every level answers with the same shapes and validates with the same rules (R3).

Where each level mounts and what gates it:

```text
me        /v1/usage/me/analytics/*                 caller auth; scope = the caller
team      /v1/usage/teams/:teamId/analytics/*      caller auth; caller must be ON the team (active org)
org       /v1/usage/active-org/analytics/*         caller auth; active org must resolve member_usage_transparency ON (default; opt-out per org)
org admin /v1/admin/active-org/usage/analytics/*   gateway: org.usage_limits.manage at the active org
platform  /v1/admin/analytics/*                    gateway: admin.workspace.manage at platform scope; aggregates only
```

Filters honoured by a level always narrow INSIDE its scope — an org admin's team_id is a conjunct on organization_id, so a team from another org simply matches nothing. Nothing here widens a scope, and the platform level stops at cross-organization aggregates: no member dimension, no raw requests.

### `analyticsSurface`

analyticsSurface is one mount of the family.

### `analyticsSurface.requests`

requests reports whether the raw generation listing is exposed. Member and team views deliberately omit it: an aggregate of a colleague's spend is the transparency the home org opted into; their individual requests are not.

### `analyticsSurface.costToServe`

costToServe reports whether the price-charged-versus-provider-cost view is exposed. Only surfaces whose caller has administrative standing carry it; what the platform pays its providers is not a member's figure.

### `analyticsSurface.insights`

insights reports whether the Insights views mount on this surface at all. Insights is an organization-ADMINISTRATOR view (org.usage_limits.manage at the active organization, the gateway gate of the org-admin surface) plus the platform aggregate; the member-facing me, team and org-member surfaces do not carry it, so a member's session timing is never a colleague's figure. Each organization also has to switch the feature on (organization.FeatureInsights, off by default).

### `analyticsSurface.sessions`

sessions reports whether the Insights session views carry a MEMBER dimension here: the sessions list, the detail and timeline reads and the member_hour heat map. The platform level is aggregates only, so it answers the summary and the hour/day heat maps and nothing that names a tenant's member (the Platform -> Organization wall, AGENTS.md R7).

### `filterAgent`

filterAgent narrows to one agent identity as recorded at request time: a validated agentattr identity or "none". It is answered from the fact table, so the window is bounded like reliability.

### `filterTag`

filterTag narrows to the requests carrying one caller X-Tokevo-Tag label, in usagemeta.NormalizeTag form, or "none" for untagged requests. A label, never authorization: it narrows inside the surface's scope. Answered from the fact table, bounded like agent_id.

### `filterClient`

filterClient narrows client-session reads (Insights) to one coding tool by the client name the telemetry carries. Only session surfaces accept it; the billing rollups have no client dimension.

### `analyticsRequestsMaxLimit`

analyticsRequestsMaxLimit keeps the raw listing bounded the same way /me/requests is; the client pages through the cursor.

### `callerUserID`

callerUserID is the acting core user: the resolved app user when the gateway stamped one, else the delegation principal.

### `UsageHandler.MeAnalyticsSurface`

MeAnalyticsSurface: the caller's own traffic across every credential. An optional organization filter only narrows that user predicate; it never grants access to another member or an organization aggregate.

### `UsageHandler.MeInsightsSurface`

MeInsightsSurface: the caller's OWN client sessions inside their active organization. It is the one member-facing surface that carries Insights: the scope is pinned to the caller's user id, so nothing here is a colleague's figure, and the organization is the gateway-asserted active one so the organization's FeatureInsights and prompt-summary switches still apply. Home reads it for "your day so far"; the member sees their own sessions, their own day digest and their own rhythm and nothing else. No user_id or team_id filter is honoured: the scope IS the member.

### `UsageHandler.OrgAdminAnalyticsSurface`

OrgAdminAnalyticsSurface: the caller's active organization, behind the gateway's org.usage_limits.manage gate. Drills into teams, members and keys.

### `UsageHandler.OrgMemberAnalyticsSurface`

OrgMemberAnalyticsSurface: the same organization view for ordinary members of an organization that opted in to member usage transparency — the surface handler_scoped.go's DATA-EXPOSURE DECISION describes.

### `UsageHandler.TeamAnalyticsSurface`

TeamAnalyticsSurface: one team of the caller's active organization, for the team's own members. Aggregates only.

### `UsageHandler.PlatformAnalyticsSurface`

PlatformAnalyticsSurface: every organization, for platform operators — AGGREGATES ONLY. The organization_id filter narrows to one tenant's totals and model/provider mix, which is one row of the by-organization directory with a trend; it never reaches that tenant's members or its raw requests. Those are the organization's internals, and under the Platform -> Organization wall (AGENTS.md R7) platform standing does not read them: an operator who needs them goes through impersonate-owner and the org surface.

### `UsageHandler.resolveTeamScope`

resolveTeamScope admits a caller to a team's analytics when the team is in their active organization and they are on its roster. A team outside the active org is indistinguishable from one that does not exist (404), and a non-member is refused (403) — the roster is the gate, not a role name.

### `UsageHandler.parseAnalyticsQuery`

parseAnalyticsQuery is parseScopedQuery for reads of recorded usage, which have no client dimension: the client filter belongs to sessions (Insights).

### `UsageHandler.parseScopedQuery`

parseScopedQuery resolves the surface's scope and layers the request's filters onto it. A filter the surface does not honour is a 400 rather than silently ignored: an ignored filter reports the wrong number as the answer.

- `if raw != tokenusage.UnattributedBreakdownKey && !agentattr.ValidIdentity(raw) {`: Validated at the boundary: a stable identity or "none". Never a display label, which would be both ambiguous and untyped.
- `if raw == tokenusage.UnattributedBreakdownKey {`: Normalised exactly as ingest stores it (lower-cased, trimmed, the same shape), so `Exp-42` finds the rows `exp-42` landed as.
- `if c.Query("include_descendants") == "true" && scope.TeamID != nil && *scope.TeamID != 0 && scope.Organizat...`: include_descendants=true widens a team scope or filter to the team and every team beneath it. Off by default so an existing client keeps getting exactly the rows attributed to the one team; the People and team pages send it explicitly. Only meaningful with a team.
- `if scope.AgentID != "" && !rawDimensionWindowOK(c, q, tokenusage.BreakdownAgent) {`: An agent or tag filter is answered from the fact table (no rollup column), so it carries the raw-scan window bound whatever endpoint it lands on.

### `parseAnalyticsWindow`

parseAnalyticsWindow reads start_date / end_date (RFC 3339 or YYYY-MM-DD; a date-only end means the end of that day), defaulting to the last seven days. Unlike the legacy parseDateRange, a value that does not parse is a 400: silently answering a default window for `?start_date=garbage` reports the wrong period as if it were the one asked for (R3).

### `validateAnalyticsWindow`

validateAnalyticsWindow applies the family's window rules on top of the v2 range check: the end comes after the start, the window spans at least a minute (the finest bucket is five), and a window whose bounds are not UTC day edges — answered from the 5-minute rollup — is at most 31 days.

### `rawDimensionWindowOK`

reliabilityWindowOK refuses a reliability window wider than the raw-scan bound (MaxReliabilitySpan). The aggregate endpoints have no such cap because they read the rollups; reliability reads raw token_usage with percentile sorts, so an unbounded window is an unbounded scan on every request. rawDimensionWindowOK caps the window for a dimension that is read from the raw fact table rather than the rollups — workload_class is not a rollup column (their conflict keys are frozen), so its breakdown and its grouped series scan token_usage. Same span as reliability, for the same reason: a day-aligned window has no other upper bound, and a decade of rows grouped by class is not an interactive query.

### `parseOffset`

parseOffset reads a non-negative row offset; anything else is a 400 rather than page zero.

### `parseEntityFilter`

parseEntityFilter reads a team_id / organization_id filter: a positive id, or the literal "none" selecting rows recorded without that dimension.

### `parseAnalyticsGranularity`

parseAnalyticsGranularity reads the granularity, deriving one from the window when absent, and refuses a window too long for the bucket size.

### `allowedDimensions`

- `order := []tokenusage.BreakdownDimension{`: Fixed order so the message (and its tests) are stable.

### `parseRouteFilter`

parseRouteFilter reads the auto-routing filters of the request listing: routed=true, route_tier (a tier name) and route_reason (a decision reason). Tier names are the administrator's, so any short label is accepted; the reason vocabulary is the router's.

### `routeReasons`

routeReasons is the router's decision vocabulary.

### `UsageHandler.GetMyTeams`

- `var tree *team.Tree`: The path needs the organization's whole tree, not just the caller's teams: a member of engineering/platform/infra may be on none of the two ancestors. Both reads are org-scoped and cheap; a failure degrades to a flat list rather than failing the picker.

## handler_cost_to_serve.go

### `UsageHandler.AnalyticsCostToServe`

- `if !tokenusage.ReliabilityAvailable(q.StartDate, q.EndDate) {`: The same window rule as reliability: this reads the fact table, and a year of rows is not an interactive query. Its own message, though — the caller asked about cost to serve, not reliability.

## handler_export_focus.go

### `UsageHandler.AnalyticsExportFocus`

- `q.ExportByOrganization = !s.dimensions[tokenusage.BreakdownAPIKey]`: A surface that offers no key breakdown is an aggregate per organization, so its export names no team, key or tag either.
- `c.Header("X-Focus-Truncated", "true")`: A CSV has no envelope to say that its last days are missing.
- `if !tokenusage.ReliabilityAvailable(q.StartDate, q.EndDate) {`: The export reads each request's record, because the daily sums have no cache tokens.

### `UsageHandler.focusInputs`

focusInputs resolves the names the rollups do not carry — the organization's public id and name, the team's name — once per distinct id, then maps rows.

## handler_insights.go

The Insights redesign adds the People table, the daily trend, the Advanced-depth insights and the generated summaries to the sessions family. Every route here shares handler_sessions.go's rules: the surface's scope, the organization's `insights` switch, no provider/agent filters, ≤92-day windows. The summary routes additionally consult the organization's `insights_prompt_summaries` switch and answer 503 when the organization has no summary model (a platform administrator picks its internal model in the console; TOKEVO_INSIGHTS_SUMMARY_MODEL is the deployment default).

### `SummaryReader`

SummaryReader answers the generated-text views. The insightsummary service is the one implementation; tests stub it.

### `SummaryReader.Enabled`

Enabled reports that a generator is constructed at all.

### `SummaryReader.EnabledFor`

EnabledFor reports that the organization has a model to summarise with: the internal model chosen for it in the console, or a deployment default.

### `PeopleReader`

PeopleReader is the SessionReader extension for the redesign; the clientsessions service satisfies both.

### `UsageHandler.summariesEnabled`

summariesEnabled applies the switches a summary read needs on top of the surface gate: a constructed generator (503 otherwise), the organization's insights_prompt_summaries feature (403 otherwise) and a model for that organization (503 otherwise, naming the fix). The organization is the resolved scope's, never a request parameter.

### `digestRequest`

digestRequest maps the surface's resolved query onto a digest scope: a user_id filter is the member digest, a team_id filter the team digest, neither is the organization's. Any other narrowing (model, key) is refused — a digest is about people and teams, not a slice of their traffic.

- `if q.Scope.UserID != "" && q.Scope.TeamID != nil {`: One scope per digest: a member digest inside a team is not a shape this answers, and silently preferring one filter would report the other as applied (R3, the same rule as the ignored-filter 400 above).

## handler_metrics.go

One organization's usage for Prometheus ([ADR-0025](../../../../../../../adr/0025-metrics-per-organization.md)).

### `metricsLabels`

The splits a caller may ask for. People and tags are left out on purpose, and agents because that split reads the request table for the whole month on each scrape.

### `usageMetrics`

What one scrape shows, read once and kept for 30 seconds. It is a collector of constant metrics in a registry of its own, so nothing from the service's own registry can reach a customer.

### `usageMetrics.Collect`

- `strings.ToValidUTF8`: a model id comes from a client, and one invalid byte would make the whole answer fail.
- `"other"`: errors without a class. It is sent as zero when there are no errors at all, so an alert on the series has something to read.

### `UsageHandler.loadUsageMetrics`

The month ends tomorrow at midnight, because a window of whole days reads the small daily tables.

## handler_routing.go

### `RoutingReader`

RoutingReader answers the routing quality report.

### `UsageHandler.AnalyticsRouting`

- `report, err := h.routingReader.Report(c.Request.Context(), q, g, routinginsights.Options{RecentCorrections:...`: The corrected follow-ups one by one only where the surface lists individual requests anyway; elsewhere the report stays aggregates.

## handler_scoped.go

Scoped usage analytics for the delegated org/team dashboards. Org variants ride the gateway's org.usage_limits.manage gate on /v1/admin/active-org/usage\*; team variants are gated core-side by ResolveTeamRef + RequireTeamPermission(team.usage_limits.manage).

Org (active-org) variants

Platform variants (any organization by id) Mounted on the internal-email platform usage surface so platform admins can inspect a specific organization from the organizations management page without switching their active org.

Active-org member variants Read-only org usage for ordinary members, gated on organization.FeatureMemberUsageTransparency — ON by default, switched OFF per organization by a platform operator (PATCH /v1/admin/organizations/:id/features). Org admins keep using the gateway-gated /v1/admin/active-org/usage\* surface; this exists so every member can see what the organization is spending without being handed org-admin standing.

DATA-EXPOSURE DECISION: the /members variant and the analytics breakdowns return per-member usage (email + tokens + cost), so every member of an organization that has not opted out can see every other member's spend. That is what the switch means. It is also the SOLE barrier: these routes are AuthzAuthOnly, so requireMemberOrgUsageAccess below is the only gate — it must stay a real per-organization lookup. Do not widen it with a "default org" exception or platform standing, and do not let a lookup failure fall through to allow.

History. Until September 2026 this surface was open to every member of the platform DEFAULT organization with no switch at all — in a large deployment that meant every member of the home organization reading each colleague's spend while the People page told them usage was restricted. The switch first defaulted OFF and was then flipped back ON deliberately, with the opt-out as the control: shared spend is shared information, and the organizations that want it admin-only store an explicit false. The People page copy has to agree with whichever way this resolves.

### `UsageHandler.requirePathOrg`

requirePathOrg reads the organization from the path. It accepts both forms a caller can hold: the numeric internal id, and the `org_…` public id that every organization listing returns as the stable identifier. The admin console displays and searches on the public id, so that is the form it hands this route — and until this accepted it, the route answered 400 "invalid orgId" to the id the rest of the API had just given out.

- `c.JSON(http.StatusServiceUnavailable, gin.H{"error": "organization resolver unavailable"})`: Wire always injects the directory; this is a test-time shape. It is still named for what it is — the resolver is missing, the id is not malformed — so a misconfigured deployment is not read as a bad client.

### `UsageHandler.requireMemberOrgUsageAccess`

- `responses.HandleError(c, err, "failed to resolve organization")`: HandleError maps a domain NotFound (unknown org) to 404 and everything else to 500, so callers never see a 500 for a bad id.

## handler_sessions.go

### `SessionReader`

SessionReader answers the Insights views — client sessions reconstructed from nonbilling telemetry — for the scope an analytics surface resolved. The clientsessions service is the one implementation; tests stub it.

### `UsageHandler.sessionQuery`

sessionQuery is parseScopedQuery plus the sessions family's own rules: the telemetry has no provider or agent dimension, so those filters are a 400 here even on a surface that honours them for usage (R3: a silently ignored filter reports the wrong number as the answer).

### `UsageHandler.insightsEnabled`

insightsEnabled refuses an organization that has not switched Insights on. The switch is the organization's (FeatureInsights, off by default, toggled from the platform console) and is read on every request so turning it off takes effect immediately. A scope without an organization (the platform level with no organization_id filter) has no switch to consult.

### `parseTZOffset`

parseTZOffset reads the caller's UTC offset in minutes (JavaScript's -getTimezoneOffset(), so +420 is UTC+7). Absent or malformed means UTC.

### `UsageHandler.roster`

roster is who is IN the scope, when the surface can say: a team's members when the query is narrowed to one team (the org-admin surface with a team_id filter, or the team surface), nothing otherwise (the organization roster is a directory read the usage surfaces deliberately do not make). A query also narrowed by model, key, client or person reads only part of what the members sent, so a member missing from it did not go silent: there is no roster then either. Nil keeps coverage "unavailable" rather than implying 100 %.

- `if len(q.Scope.TeamIDs) > 1 {`: A scope widened to the team's subtree (include_descendants) has the subtree's people as its roster, collapsed by user: someone on two of the sub-teams is one person for coverage.

### `UsageHandler.sessionScope`

sessionScope resolves the surface's scope without a window (a detail read has none) and applies the same reader guard as the windowed views.

## handler_v2.go

Usage API v2 (analytics A6): caller-facing generation detail, filtered activity, per-key aggregates, and the recent-generations listing. Every endpoint is scoped to the authenticated caller; org- and platform-scoped analytics stay on their separately gated surfaces.

### `maxRangeDays`

maxRangeDays bounds every v2 date range so a single request cannot demand an unbounded scan (R3: validate before the service call).

### `parseCallerWindow`

parseCallerWindow reads the caller routes' window, defaulting to the last defaultDays. A date that does not parse, a reversed window and one longer than maxRangeDays are 400s: answering for another period would report it as the one asked for. Writes the 400 itself.

### `parseKeyFilter`

parseKeyFilter reads the optional api_key_id query filter. Empty means "all"; otherwise the value must be a UUID or the literal "none" (unattributed traffic). Writes the 400 itself and reports whether to continue.

### `validKeyFilterValue`

validKeyFilterValue validates a non-empty key filter or path value.

### `validateRange`

validateRange enforces the sanity every v2 range query shares (R3). Writes the error response itself and reports whether to continue.

### `encodeCursor`

encodeCursor/decodeCursor wrap the keyset position in an opaque token: base64("\<RFC3339Nano>|\<id>"). Opaque so callers cannot construct offsets, stable because (created_at, id) is the listing's sort key.

## handler_value.go

### `ValueReader`

ValueReader is the slice of the outcome service the analytics family needs: the value view for one scope and window.

### `UsageHandler.AnalyticsValue`

- `report.Recent = []outcome.Outcome{}`: Single outcomes name the person, key and repository behind them, so they are shown only where single requests are.

## limits.go

### `usageLimitPolicyRequest.TagMatch`

TagMatch and TagKey: agent budgets only (usagelimits/tags.go).

### `usageLimitPolicyRequest.toPolicy`

- `thresholds := append([]int64(nil), usagelimits.DefaultAlertThresholds...)`: Omitted means the defaults; an explicit [] means no alerts.

### `usageLimitPolicyPatchRequest.TagMatch`

TagMatch and TagKey: agent budgets only (usagelimits/tags.go).

### `usageLimitPolicyPatchRequest.UnmarshalJSON`

Explicit null clears a nullable field; omission leaves it untouched.

- `if _, sent := fields["organization_id"]; sent {`: A budget keeps the organization it was created in.

### `usageLimitPolicyPatchRequest.toUpdate`

- `if r.RollingDays != nil || r.cleared["rolling_days"] {`: Changing the period kind usually means dropping the previous kind's fields; null clears each, and so does a model list sent as null.

### `usageLimitPolicyResponse`

usageLimitPolicyResponse keeps the policy fields at the top level (the pre-hierarchy response shape) and adds optional write warnings.

### `writeUsageLimitWriteError`

writeUsageLimitWriteError maps hierarchy clamp violations to 422 so the form can render per-field errors, typed validation errors to 400 with their message, and keeps anything else (persistence failures) opaque — raw driver errors like "SQLSTATE 22003" must not reach the client.

### `UsageHandler.platformAgentTargetOK`

platformAgentTargetOK checks an agent budget written through the platform routes the way the tenant routes do: the target must back a live agent of the budget's organization. Other scopes pass through to the repository's own checks. It writes the refusal and returns false.

### `UsageHandler.GetEffectiveUsageLimits`

GetEffectiveUsageLimits resolves the merged (min-wins) limits that apply to a scope, with the source scope per dimension. Platform-admin variant; scoped variants validate containment before delegating here.

### `parseUintQuery`

parseUintQuery reads a positive integer nomination from the QUERY STRING only. GET /v1/usage/limits/current used to read the X-Tokevo-\*-ID headers too (parseUintHeaderOrQuery): nothing upstream authenticates those, the gateway strips them, and a direct cluster-internal caller setting one was the last forgery channel into a usage subject. Zero and garbage are "no nomination".

### `UsageHandler.ResetUsageLimitWindow`

- `responses.HandleInternalError(c, err, "failed to reset usage limit window")`: The id parsed and the service has no not-found for a window, so this is the store's own error.

### `UsageHandler.GetCurrentUsageLimitStatus`

- `orgID, ok := h.currentStatusOrg(c, user.ID)`: UNTRUSTED SUBJECT NOMINATION — CLOSED.

  The nomination channel is validated against the caller's MEMBERSHIPS rather than trusted, which is the same membership validation Phase 3's P3 specifies and the same check the org-admin variants make through orgContainment / policyInOrg (limits_scoped.go).

  Both halves of the old hole are closed, and they were different holes. The HEADER channel (`X-Tokevo-Organization-ID`, `X-Tokevo-Team-ID`) no longer exists in core at all: the gateway strips those headers inbound, so they were only ever reachable by a direct cluster-internal call, and a header nobody upstream authenticates is not a nomination but a forgery channel. The QUERY channel stays, validated below, because it is the one a multi-org caller legitimately uses; it was never shut before, since the gateway forwards query strings untouched and this route had no policy entry, so `?organization_id=<victim>` reached ResolveSubject and returned that tenant's spend caps and consumption. The `/v1/usage` policy rows stop the parameter reaching the AUTHORIZATION scope as well — but the rows alone would not have closed this handler, because the parameter still arrives on the request either way.

  The legacy team_id query remains accepted but never nominates a budget subject. Only credential-bound team attribution is eligible here. Organization budget administrators use the separately scoped workspace.

  The gateway's cross-module drift guard (server/caller_scope_headers_test.go) walks core's source for X-Tokevo-\*-ID reads; it now expects to find NONE, and it proves its own pattern against a fixture so an empty result cannot be the guard going quietly green. A new header read here would fail it.
- `if raw := strings.TrimSpace(c.Query("budget_team_id")); raw != "" {`: Read-only preview of a default-team key. This separate, membership-checked parameter never influences inference and preserves legacy team_id behavior.

### `UsageHandler.currentStatusOrg`

currentStatusOrg resolves which organization's spend caps and consumption GET /v1/usage/limits/current answers about, from the VERIFIED principal.

It returns the nil-able org id ResolveSubject takes, plus false when it has already written a refusal.

\# Why a nomination is validated rather than dropped

The org-admin variants take the active org and nothing else (requireActiveOrg + orgContainment). This route cannot: it is the member-facing read the dashboard calls, and a user who belongs to several organizations has a legitimate reason to ask about one that is not the one they last switched to — the same reason `?organization_id=` was accepted in the first place. Dropping the parameter outright would silently change what a multi-org caller sees rather than refusing them, which is the worse failure: they would read another org's caps as their own with no error to notice.

So a nomination is answered only when the caller is a MEMBER (limitService.UserInOrg, the same predicate policyInOrg uses at user scope), and a miss is a 403 rather than a 404. A 403 is right here and would be wrong on the generation read: the subject of the refusal is the CALLER's membership, which they already know about, so it is not an oracle over anybody else's data — the same distinction requireActiveOrg already draws with "no active organization".

\# Why the ACTIVE org is checked too

Auth clears the active organization when a person is removed from it, but an id in a token is not proof of membership here, so both branches go through UserInOrg.

An active org the caller is not in is not refused, it is DROPPED: nil lets ResolveSubject fall back to the caller's sole organization (ResolveSingleOrganizationForUser), which reads the caller's own live memberships. A 403 is right for a nomination because the caller CHOSE that id; a request that asked for nothing in particular still gets an answer about the organization the caller has.

### `UsageHandler.currentStatusMember`

currentStatusMember is the one membership predicate both branches of currentStatusOrg share. It returns false in its second result when it has already written the refusal.

A membership check that could not be answered is NOT a pass, on either branch: the nomination is an id the caller chose, and the active org is an id whose whole problem is that it may no longer be true.

## limits_adjustments.go

Budget window adjustments: an organization's budget administrators extend a member's open window by an amount of USD, or reset it, and read the log of both. Same permission and containment as the rest of /v1/admin/active-org/usage-limits.

### `bindOptionalJSON`

bindOptionalJSON decodes the body when there is one; an empty body leaves out untouched.

### `actorUserID`

actorUserID is the caller who made the adjustment (callerUserID), nil when none is known so the log never names user 0.

### `UsageHandler.ExtendOrgUsageLimitWindow`

ExtendOrgUsageLimitWindow adds amount_usd to one open window of a budget in the caller's active organization.

### `UsageHandler.ListOrgBudgetAdjustments`

ListOrgBudgetAdjustments is a budget's extend/reset log, newest first.

## limits_budgets.go

Budgets v2 reads: a budget's alert log and spend breakdown for its administrators, and "your budgets" for a member.

### `UsageHandler.orgPolicy`

orgPolicy loads a policy the active organization manages, answering 404 for one it does not — the same answer as a missing policy, so ids of another tenant's budgets are not probeable.

### `UsageHandler.ListOrgBudgetEvents`

ListOrgBudgetEvents is a budget's threshold events with each delivery attempt: the notification delivery log.

### `UsageHandler.GetOrgBudgetBreakdown`

GetOrgBudgetBreakdown is a budget's current-period spend by member and model. Per-member figures are for budget administrators only (D4).

### `myBudget`

myBudget is one budget as the member it applies to sees it: the totals, the caller's own spend in it, and never another member's.

### `myBudget.AppliesVia`

AppliesVia says why it applies: "organization" (every request in the organization), "team" (requests from a key attributed to Team), or "member" (the caller's own budget).

### `UsageHandler.GetMyBudgets`

GetMyBudgets lists every budget that applies to the caller's requests in an organization: its caps, each team they belong to (a team budget binds the requests of keys attributed to that team), and their own. It explains; it never nominates a subject for admission.

- `if d.SubjectKey == usagelimits.SharedSubjectKey {`: A per-member allowance is already the caller's own spend.

## limits_scoped.go

Delegated usage-limit policy administration.

Org variants serve /v1/admin/active-org/usage-limits/\* — the gateway gates them on org.usage_limits.manage at org scope and forwards the caller's active org in the principal. Team budgets are managed here by organization budget administrators; teams have no separate wallet or management route.

Every write re-checks scope containment here (not only at the gateway): an org admin may only touch policies for their org, its teams, and its members. Team roles alone do not grant budget management. Hierarchy clamping from the usagelimits domain service applies to all variants.

Org (active-org) variants

### `activeOrgIDFromContext`

activeOrgIDFromContext returns the caller's active organization id as forwarded by the gateway (contract.Principal.OrgID); 0 when none is pinned.

### `UsageHandler.policyInOrg`

policyInOrg reports whether a policy targets the org itself, one of its teams or one of its members. Platform policies are never org-managed.

### `UsageHandler.agentInOrg`

agentInOrg reports whether principalUserID backs a live agent of orgID. Without a directory no agent can be verified, so none is in scope.

### `UsageHandler.createScopedPolicy`

- `if policy.ScopeKind == usagelimits.ScopeUser || policy.ScopeKind == usagelimits.ScopeTeam || policy.ScopeKi...`: Tenant-created member/team budgets are bound by server-asserted context; caller-supplied organization_id cannot broaden the target audience.

### `UsageHandler.updateScopedPolicy`

- `update := req.toUpdate()`: Both the current row and the patched result must stay inside the caller's scope — a patch may not adopt a foreign policy nor move one out of reach.

### `UsageHandler.scopedWindow`

scopedWindow loads the :windowId window and its policy, answering 404/403 itself when either is missing or the policy is outside the caller's scope.

### `UsageHandler.resetScopedWindow`

- `var body windowAdjustmentRequest`: The body is optional: older clients post nothing.

### `UsageHandler.scopedEffectiveLimits`

- `orgID := activeOrgIDFromContext(c)`: Containment reuses the policy check with a synthetic policy at the requested scope; platform-wide effective queries are platform-admin only.

### `UsageHandler.UpdateOrgBudgetSettings`

UpdateOrgBudgetSettings sets the organization's default time zone for new budgets. Existing budgets keep the zone they were written with.

## route.go

The platform-admin usage surface (/v1/usage, /statistics, /trends/daily, /leaderboard, /users/\*, /by-organization, /pm/\*) is NOT registered here — it mounts in bootstrap admin_route.go on the internal-email-gated /usage group. A RegisterAdminRouter method that duplicated a stale subset of those routes lived here unused until 2026-06; add platform usage routes in admin_route.go.

### `UsageRoute`

UsageRoute handles usage-related routes

### `NewUsageRoute`

NewUsageRoute creates a new UsageRoute.

The BillingStatusWired marker is not used; it is consumed here so Wire keeps the provider that attaches the settlement lookup to the usage service, which is what makes /v1/usage/me/requests carry billing_status.

### `UsageRoute.RegisterRouter`

RegisterRouter registers usage routes on the given router.

- `reg.Register(http.MethodGet, "/me", policy, r.handler.GetMyUsage, mw)`: User's own usage — requires app-user auth to resolve internal user ID.
- `reg.Register(http.MethodGet, "/me/activity", policy, r.handler.GetMyActivityV2, mw)`: v2 activity supersedes the legacy shape additively: same route, same buckets, plus estimated_cost_usd and model/provider/granularity params.
- `reg.Register(http.MethodGet, "/me/requests", policy, r.handler.ListMyRequests, mw)`: Usage API v2 (analytics A6): recent generations + per-key aggregates.
- `registerAnalyticsSurface(reg, "/me/analytics", policy, r.handler, r.handler.MeAnalyticsSurface(), mw)`: Usage analytics (A10): the same family at every scope level, see handler_analytics.go. The caller's own view, their teams (roster-gated in the handler), and the member view of an organization that opted in to member usage transparency (feature-gated in the handler). The org-admin and platform mounts live in admin_route.go behind the gateway's permission gates.
- `reg.Register(http.MethodGet, "/active-org", policy, r.handler.GetActiveOrgMemberUsage, mw)`: Active-org usage for ordinary members — the handler answers only for an organization with member_usage_transparency resolving on (the default; an organization opts out explicitly). An organization that has opted out stays admin-only on the gateway-gated /v1/admin/active-org/usage\* surface.
- `}`: /v1/generation and /v1/generations belong to handlers/inference/generation; gin panics on a second registration of a path.

### `registerMeInsights`

registerMeInsights mounts the caller's OWN Insights reads next to the me analytics family: their sessions, one session's detail, timeline and generated summary, their activity summary and heat map, and their day digest. The surface pins the scope to the caller (MeInsightsSurface), so this is the Home page's "your day so far" and never a colleague's row. The member listing, the series and the advanced insights stay admin-only: a member has no roster to list. Regenerate is not mounted, but a read is not cache-only either: Service.Digest refreshes stale day texts and the period text on read, bounded by DigestMinAge and DayMinAge, so a member opening Home can cost one model call per digest window per ten minutes. The client caches the digest for five minutes on top; if that spend ever matters, a cache-only read for this surface is the place to add it.

### `registerAnalyticsSurface`

registerAnalyticsSurface mounts the analytics family under prefix for one surface. The raw request listing is registered only where the surface exposes it, so a member view has no such route rather than a refusing one.

- `reg.Register(http.MethodGet, prefix+"/value", policy, h.AnalyticsValue(s), mw...)`: The value view: this scope's spend against the outcomes reported in it.
- `reg.Register(http.MethodGet, prefix+"/routing", policy, h.AnalyticsRouting(s), mw...)`: The tokevo/auto routing report: aggregates of the routing record, so it mounts wherever the aggregates do.
- `if s.insights {`: Insights: client sessions reconstructed from nonbilling telemetry (handler_sessions.go). Mounted on the organization-admin surface (the gateway's org.usage_limits.manage gate) and, aggregates only, on the platform surface; the member-facing surfaces carry none of it. The handlers additionally refuse an organization whose FeatureInsights is off.
- `reg.Register(http.MethodGet, prefix+"/activity/members", policy, h.SessionsMembers(s), mw...)`: The People table, the daily trend and the Advanced insights name members, so they mount only where the surface has that dimension.
- `reg.Register(http.MethodGet, prefix+"/sessions/:sessionId/summary", policy, h.SessionSummaryDetail(s), mw...)`: Generated text (handler_insights.go): behind the organization's insights_prompt_summaries switch and a configured model.

### `RegisterAnalyticsSurface`

RegisterAnalyticsSurface is registerAnalyticsSurface for callers outside this package (the admin route tree mounts the org-admin and platform levels).
