# tokevo-services/services/core/internal/handlers/usage/usage: tests

## failures_test.go

### `unreadableLimits`

unreadableLimits is a budget store: failing, or empty when err is nil.

### `TestLimitReads_AStoreFailureIsNotAMissingBudget`

A budget that could not be read is not a budget that does not exist: the answer is a 500 with an id to trace and none of the cause.

### `TestLimitPatch_RefusesAnOrganization`

A budget keeps the organization it was created in, so a change that names one is refused rather than answered as if it had been made.

### `TestCallerUsageRoutes_RefuseAWindowTheyWouldNotAnswer`

The caller's own routes answer for the period asked for or not at all.

## handler_analytics_agent_test.go

### `TestAgentFilterAndDimension`

The agent dimension and filter are accepted on the caller-facing surfaces, validated as identities rather than labels, bounded to the fact-table window, and refused where the surface does not offer them.

- `c, rec = analyticsContext("/v1/usage/me/analytics/breakdown?by=agent&start_date=2026-01-01&end_date=2026-06...`: Fact-table reads carry the raw-scan window bound, on the dimension and on the filter alike.
- `c, rec = analyticsContext("/v1/admin/active-org/usage/analytics/summary?agent_id=custom:0123456789abcdef", ...`: The org-admin surface honours it inside the organization scope.
- `c, rec = analyticsContext("/v1/admin/analytics/summary?agent_id=codex", 9, 0, nil)`: The platform surface stops at cross-organization aggregates.

## handler_analytics_tag_test.go

### `TestTagFilter`

The tag filter (X-Tokevo-Tag) narrows inside every surface that offers the tag dimension, normalises like ingest, is bounded to the fact-table window, and is refused where the data carries no tags.

- `c, rec = analyticsContext("/v1/usage/me/analytics/summary?tag=%20Task:Pick-And-Place%20", 9, 0, nil)`: Normalised exactly as ingest stored it.
- `c, rec = analyticsContext("/v1/usage/me/analytics/summary?tag=exp-42&start_date=2026-01-01&end_date=2026-06...`: A fact-table read: the long window is refused for the filter as it is for the dimension.
- `c, rec = analyticsContext("/v1/admin/active-org/usage/analytics/breakdown?by=model&tag=exp-42", 9, 42, nil)`: Org, team-scoped and platform surfaces keep their own scope.
- `c, rec = analyticsContext("/v1/usage/me/insights/summary?tag=exp-42", 9, 42, nil)`: The insights surface has no tag dimension and refuses the filter.
- `c, rec = analyticsContext("/v1/admin/active-org/usage/analytics/sessions/members?tag=exp-42", 9, 42, nil)`: Client sessions come from telemetry, which carries no request tags.

## handler_analytics_test.go

### `recordingAnalyticsRepo`

recordingAnalyticsRepo captures the scope every analytics query resolved to, so the surface tests can assert the containment rules rather than only the status code.

### `fakeTeamStore`

fakeTeamStore is the smallest team.Store the team surface needs: one team, one roster.

### `analyticsContext`

analyticsContext builds a request with query params, optionally stamping an app user (the caller) and an active org.

### `TestMeSurfaceRejectsUnauthenticatedAndForeignFilters`

- `for _, q := range []string{"user_id=4", "team_id=2", "organization_id=-1"} {`: A filter the surface does not honour is refused, never silently ignored: an ignored user_id would report the caller's own numbers as somebody else's.

### `TestReliabilityWindowIsCappedButAggregatesAreNot`

- `long := "?start_date=2026-01-01&end_date=2026-09-02"`: A day-aligned window well past the reliability cap (~244 days): it clears the general validation (date-only bounds may span the year) but the reliability endpoints, which scan the raw table, must refuse it.
- `for _, fn := range []gin.HandlerFunc{h.AnalyticsSummary(me), h.AnalyticsSeries(me), h.AnalyticsBreakdown(me...`: The rollup-backed aggregates answer the same long window fine.
- `c, rec := analyticsContext("/x?start_date=2026-08-01&end_date=2026-09-02", 9, 0, nil)`: A window within the cap is served.

### `TestOrgAdminSurfaceConjoinsDrilldownsWithTheActiveOrg`

- `c, rec = analyticsContext("/x?by=team&team_id=none", 9, 5, nil)`: "none" selects the unattributed rows, encoded as a pointer to zero.
- `c, rec = analyticsContext("/x", 9, 0, nil)`: No active org: the org surfaces refuse rather than widen.
- `c, rec = analyticsContext("/x?status=error&limit=10", 9, 5, nil)`: The org admin listing is org-scoped, never user-scoped by default.

### `TestOrgMemberSurfaceHasNoRequestListing`

- `h := newAnalyticsTestHandler(&recordingAnalyticsRepo{}, stubOrgDirectory{defaultID: 1, features: map[uint]b...`: Org 1 has opted in to member usage transparency; org 7 has not.

### `TestTeamSurfaceIsRosterGated`

- `none := newAnalyticsTestHandler(repo, nil, nil)`: Without a team service the surface is simply absent.

### `TestPlatformSurfaceAcceptsOrganizationFilter`

- `for _, q := range []string{"team_id=3", "user_id=7", "api_key_id=none"} {`: The wall: platform standing reads cross-organization AGGREGATES. A tenant's members and raw requests are its internals, reached only by impersonating its owner — so the member filter, the member dimension and the listing are refused here rather than honoured.

### `TestAnalyticsRefusesMalformedInputsInsteadOfDefaulting`

- `c, rec := analyticsContext("/x?by=model&start_date=2026-08-20&end_date=2026-08-26", 9, 0, nil)`: A date-only end is the whole day; an RFC 3339 end is taken as given. (Breakdown issues exactly one query, so the recorded scope is the current window rather than the summary's trailing previous-window call.)
- `for _, target := range []string{`: Day-aligned windows keep the general ceiling; an unaligned one inside a month is fine.

### `TestGetMyTeams`

- `newHandler := func() *UsageHandler {`: Org 5 holds Platform, org 8 holds Research; the caller belongs to both. Org 12 is one they do not belong to.
- `c, rec = analyticsContext("/x?organization_id=8", 9, 5, nil)`: The nomination is the point of the parameter: the key-creation forms let a caller pick a payer organization that is NOT the one they last switched to, and the team has to come from that one.
- `c, rec = analyticsContext("/x?organization_id=12", 9, 5, nil)`: A nomination the caller does not belong to is refused, not answered empty: an empty list reads as "that org has no teams", which is a claim about someone else's organization.
- `c, rec = analyticsContext("/x", 9, 0, nil)`: No active org → empty list, not an error.
- `c, rec = analyticsContext("/x", 9, 12, nil)`: An active org the caller has been removed from is DROPPED rather than refused: the token's organization_id survives removal (PB-8), so it is not proof of membership, but a request that nominated nothing should not fail either.

### `TestSurfaceCapabilities`

The surfaces are the security model; pin their shape so a widening is a deliberate diff rather than a drive-by.

- `{h.MeAnalyticsSurface(), []string{filterModel, filterProvider, filterAPIKey, filterOrganization, filterAgen...`: The agent dimension/filter is an ORGANIZATION-internal view: every caller-facing surface carries it, the platform surface does not. The tag filter follows the tag dimension: every surface that breaks down by tag can narrow to one, the platform surface included.
- `{h.OrgAdminAnalyticsSurface(), []string{filterModel, filterProvider, filterAPIKey, filterUser, filterTeam, ...`: The client filter (Insights) narrows client-session reads to one coding tool; every surface that lists sessions carries it, the platform and "me" surfaces do not.

### `TestMeOrganizationFilterCannotWidenCaller`

Personal organization selection is a conjunction with the caller, even for historical organizations where the caller no longer holds membership.

### `fakeTeamStore.WithTreeLock`

Hierarchy — the analytics tests do not exercise structure; the stubs keep fakeTeamStore a team.Store.

## handler_export_focus_test.go

### `exportRepo`

exportRepo is the stub repo with one exportable day so the handler has rows to shape; everything else keeps the stub's answers.

### `TestAnalyticsExportFocus_CSVIsAnAttachmentWithTheSpecHeader`

- `if !strings.Contains(lines[1], "org_test,Test Org,Organization,") {`: The org directory resolves the account name; the sentinel key stays out of the tags; the sole cost column value is the price charged.

### `TestAnalyticsExportFocus_PlatformNamesNoTeamOrKey`

The platform reads aggregates per organization: its export is summed over teams and keys, as its breakdown refuses both. An organization's own is not.

### `TestAnalyticsExportFocus_ATruncatedCSVSaysSo`

A CSV cut at the row limit says so in a header.

## handler_insights_test.go

### `peopleReader`

peopleReader is fakeSessionReader plus the redesign's reads.

### `fakeSummaryReader.noModel`

noModel makes EnabledFor false: a generator exists but this organization has not chosen a model and there is no default.

### `fakeSummaryReader.noPrompts`

noPrompts answers ErrNoPrompts: nothing to summarise will arrive.

### `featureDirectory`

featureDirectory answers both Insights switches per organization.

### `orgSurface`

orgSurface is the org-admin surface with the active organization pinned to id, the way the gateway would have resolved it.

### `TestSessionsMembersParsesSortAndTZ`

- `c, w = valueRequest("/?" + window + "&client=Codex-CLI")`: The client filter narrows to one coding tool, lower-cased; anything that is not a client name is refused at the boundary.
- `c, w = valueRequest("/?" + window)`: The organization's insights switch gates every read in the family.
- `plain := insightsHandler(&fakeSessionReader{}, nil, map[uint]map[string]bool{6: {organization.FeatureInsigh...`: A reader without the People reads answers 503, not a panic.

### `TestDigestNeedsBothSwitchesAndMapsScope`

- `c, w = valueRequest("/?" + window + "&model=opus")`: A model filter is not a digest scope.
- `c, w = valueRequest("/?" + window + "&client=codex-cli")`: Nor is a client filter: a digest is about everyone in scope.
- `sum.req = insightsummary.DigestRequest{}`: Both member and team is refused, never resolved by silently preferring one.
- `c, w = valueRequest("/?" + window)`: Insights on, summaries off: 403 with a code the UI can show.
- `noModel := insightsHandler(&peopleReader{}, &fakeSummaryReader{enabled: true, noModel: true}, on)`: Both switches on but this organization has no internal model and the deployment has no default: 503 that names the fix, after the feature check so a switched-off organization still sees 403.
- `off := insightsHandler(&peopleReader{}, &fakeSummaryReader{enabled: false}, on)`: No generator at all: 503 regardless of the switches.

### `TestSessionSummaryDetailChecksScopeThenSummary`

- `sum.id = ""`: The session read runs first: an out-of-scope session is a 404 before the summary store is consulted at all.
- `sum.noPrompts = true`: A session no prompt will ever reach says so instead of "pending".

## handler_me_insights_test.go

### `TestMeInsightsSurfacePinsCallerAndActiveOrg`

The me-insights surface is the one member-facing Insights mount: the scope is the caller inside their active organization, whatever the query says.

- `c, w := analyticsContext("/?"+window+"&tz_offset=420", 23, 6, nil)`: The digest is the caller's member digest; no user_id is needed or read.
- `c, w = analyticsContext("/?"+window, 23, 6, nil)`: The sessions list carries the same pin: user 23 in organization 6.
- `for _, bad := range []string{"user_id=99", "team_id=5"} {`: A user_id or team_id filter is not this surface's to honour: refused, never silently replaced by the caller's own id.
- `c, w = analyticsContext("/?"+window, 23, 7, nil)`: The organization's Insights switch still applies to the member's own view.
- `c, w = analyticsContext("/?"+window, 23, 0, nil)`: No active organization: nothing to scope to.
- `c, w = valueRequest("/?" + window)`: Anonymous: 401 before anything else.

## handler_scoped_test.go

### `stubTokenUsageRepo`

stubTokenUsageRepo is a no-op tokenusage.Repository whose scoped/org aggregation methods return small canned results so the scoped handlers can run their full success path without a database.

### `stubOrgDirectory`

stubOrgDirectory returns a configurable default org (or an error).

### `stubOrgDirectory.byPublic`

byPublic maps an `org_…` id to the internal id it resolves to.

### `stubOrgDirectory.features`

features holds the member-usage-transparency switch per org id; an absent org has it off, exactly like a real organization that never set it.

### `stubOrgDirectory.FeatureEnabled`

FeatureEnabled answers from the stub's per-org feature map; an org absent from it has the feature at its default, which for the member usage opt-in is off.

### `testContext`

testContext builds a gin context with an http.Request so handlers can read query params and c.Request.Context(); orgID > 0 stamps an active org.

### `TestRequirePathOrgAcceptsThePublicID`

TestRequirePathOrgAcceptsThePublicID pins the form callers actually hold. Every organization listing returns `public_id`, the admin console displays and searches on it, and this route used to answer 400 "invalid orgId" to exactly that value.

### `TestActiveOrgMemberUsageAllowsOptedInOrg`

TestActiveOrgMemberUsageAllowsOptedInOrg: an organization with member usage transparency switched on answers every member variant — whether or not it is the platform default organization.

### `TestActiveOrgMemberUsageGate`

- `c, rec := testContext(7, nil)`: org 7 never switched the feature on
- `h := newScopedTestHandler(stubOrgDirectory{defaultID: 1})`: Being the platform default org used to open this surface by itself; it no longer does — the switch is the only key.
- `c, rec := testContext(0, nil)`: no AuthorizedRequest -> no active org

## handler_sessions_test.go

### `TestSessionsSummaryUsesSurfaceScopeAndRefusesUsageOnlyFilters`

- `c, w = valueRequest("/?start_date=2026-09-01&end_date=2026-09-30&provider=openai")`: provider is an honoured usage filter on this surface but telemetry has no provider: the sessions family refuses it instead of ignoring it.

### `TestSessionsHeatmapGrainAndPlatformWall`

- `c, w = valueRequest("/?start_date=2026-09-01&end_date=2026-09-30&grain=member_hour")`: member_hour names a tenant's members; the platform surface has no member dimension, so it is refused rather than answered.
- `if w.Code == http.StatusOK {`: The org-admin surface resolves the active org from the delegation; a bare test context has none, so the surface refuses before the reader.

### `TestInsightsMountsOnAdminAndPlatformSurfacesOnly`

- `for _, s := range []analyticsSurface{h.MeAnalyticsSurface(), h.TeamAnalyticsSurface(), h.OrgMemberAnalytics...`: Member-facing surfaces never carry Insights: a member's session timing is an administrator's view, not a colleague's figure.

### `insightsDirectory`

insightsDirectory answers FeatureEnabled per key so the Insights switch can be tested apart from member usage transparency.

### `TestInsightsRefusesAnOrganizationWithTheFeatureOff`

- `c, w := valueRequest("/?start_date=2026-09-01&end_date=2026-09-30&organization_id=6")`: Platform surface narrowed to an organization: the organization's switch decides.
- `c, w = valueRequest("/?start_date=2026-09-01&end_date=2026-09-30")`: No organization in scope: the handler has no single switch to consult and lets the read through; the repository then restricts the cross-tenant aggregate to organizations that opted in (clientsessionsrepo.insightsOptInSQL), so an opted-out organization contributes nothing to the platform picture either (covered by the DB-backed repository test).
- `c, w = valueRequest("/?start_date=2026-09-01&end_date=2026-09-30&organization_id=none")`: The `organization_id=none` sentinel (rows recorded without an organization) is admitted like the aggregate: client_sessions has no such rows (organization_id is NOT NULL), so it answers an empty picture.

### `TestClientFilterIsForSessionsOnly`

Recorded usage has no client dimension, so a client filter there is refused; the same surface honours it for sessions.

### `TestSessionsRosterIsForTheWholeTeamOnly`

A team's members are the roster for the whole team only: under a filter the others are missing from the answer, not silent.

## handler_v2_test.go

### `TestDecodeCursorRejectsGarbage`

- `"bm9wZQ",`: base64 of "nope" — no separator
- `encodeCursor(time.Now(), 0),`: id must be positive
- `if _, _, ok := decodeCursor(""); !ok {`: Empty means "first page", not an error.

### `TestValidKeyFilterValue`

- `c, _ := gin.CreateTestContext(httptest.NewRecorder())`: Absent filter means "all", not an error.

## handler_value_test.go

### `TestAnalyticsValue_BadWindowIs400`

The value route is part of the family: the surface's own window rules apply before the reader is consulted.

### `TestAnalyticsValue_RecentOnlyWhereRequestsAreListed`

Single outcomes follow the rule for single requests: only the surfaces that list requests return them, and the others answer an empty list.

## handler_workload_window_test.go

### `TestWorkloadClassDimensionIsWindowCapped`

The workload-class dimension reads the raw fact table, so it carries the raw-table window cap; the rollup dimensions do not, on the same window.

- `wide := "start_date=2026-01-01&end_date=2026-08-31"`: Wider than the raw-table cap, inside the 366-day range check every route applies.

## limits_adjustments_test.go

### `TestAdjustmentActorFromGatewayPrincipal`

On /v1/admin/active-org routes the caller arrives only as the gateway's principal; the adjustment log must still name them.

## limits_agent_test.go

### `agentDirectoryStub`

agentDirectoryStub answers which organization an agent principal belongs to.

### `TestAgentBudgetContainment`

An agent budget is in scope only when auth says the agent belongs to the acting organization; core has no membership row to check instead.

### `TestCreateAgentBudgetStampsTheActiveOrganization`

A tenant cannot point an agent budget at another organization's agent by supplying organization_id: the active organization is stamped first.

## limits_test.go

GET /v1/usage/limits/current: the org comes from the principal

C2. The route used to let the CALLER nominate the organization: `?organization_id=<victim>` (or the X-Tokevo-Organization-ID header on a direct cluster-internal call) reached ResolveSubject unchecked, and the answer is another tenant's spend caps and their consumption against them. Nothing re-checked it, because the route had no gateway policy row either — the query parameter was the only gate there was.

### `TestWriteUsageLimitWriteErrorUnknownIsOpaque500`

- `rec := runWriteError(t, errors.New("ERROR: numeric field overflow (SQLSTATE 22003)"))`: Persistence errors (e.g. "ERROR: numeric field overflow (SQLSTATE 22003)") must not leak internals to the client.

### `limitRepoStub`

limitRepoStub is a usagelimits.Repository that records which subject it was asked about and controls the membership answer.

It records the QUERY rather than only answering it, because "the caller's own org reached the query" is the security property and a status code alone cannot demonstrate it.

### `limitRepoStub.memberOf`

memberOf is the set of orgs the caller genuinely belongs to.

### `limitRepoStub.memberErr`

memberErr makes the membership check unanswerable.

### `limitRepoStub.soleOrg`

soleOrg is what ResolveSingleOrganizationForUser answers, i.e. the pre-existing fallback for a caller who nominated nothing.

### `currentStatusRequest`

currentStatusRequest drives the handler with a verified principal (both the AppUser it authenticates on and the AuthorizedRequest the active org is read from), plus whatever nomination the caller supplied.

### `TestCurrentUsageLimitStatusResolvesTheOrgFromThePrincipal`

- `"a foreign org nominated by query is refused": {`: The defect, on the query channel: another tenant's id, from a caller who is not in it.
- `"a header is not a nomination and is ignored": {`: THE HEADER CHANNEL IS GONE, not merely validated. The gateway strips X-Tokevo-Organization-ID, so it only ever reached core on a direct cluster-internal call — a header nobody authenticates is a forgery channel, not a nomination. It is IGNORED: the answer is about the active org, and no membership check runs for a value that was never read. Before the read was deleted this case answered 403 (the header nominated, and was refused as a non-member), which is what a regression would look like. The caller is a live member of the active org: since round six the active org is not proof of membership, so the unnominated path checks it.
- `"a header does not override the query nomination": {`: And a header cannot smuggle a nomination past the query channel's membership check: a member org by query with a foreign org by header answers about the queried one.
- `"a foreign org nominated with no active org is refused": {`: A caller with NO active org could nominate freely, because there was nothing to compare against.
- `"no nomination answers about the active org": {`: Nominating nothing must keep answering about the caller's own org rather than about no org at all — a member read that silently widened would be its own defect.
- `"no nomination with a stale active org falls back to the sole org": {`: THE ACTIVE ORG IS NOT PROOF OF MEMBERSHIP. The JWT's organization_id survives the caller's removal from the org (it is the RBAC scope, PB-8; auth drops the billing subject and keeps this), so a former member who omitted the parameter used to read their old org's caps and consumption with no check at all. The stale id is dropped, not refused: the caller asked for nothing in particular, and the sole-org fallback reads their live memberships.
- `"no nomination with a stale active org and no sole org exposes nothing": {`: And with nowhere to fall back to, the answer is about NO org rather than about the one the caller was removed from.
- `"the stale active org nominated explicitly is refused": {`: Nominating the stale active org explicitly used to short-circuit the membership check because the two ids matched. Same id, same removed member, and this time the caller CHOSE it — so it is refused like any other nomination outside their access.
- `"another org the caller belongs to is allowed": {`: A NOMINATION THE CALLER IS A MEMBER OF IS ALLOWED. A multi-org caller asking about an org that is not the one they last switched to is the reason the parameter exists, and refusing it outright would change what they see instead of telling them.
- `"no active org and no nomination falls back to the sole org": {`: The pre-existing sole-org fallback is untouched: it reads the caller's own memberships, so it was never the hole.

### `TestCurrentUsageLimitStatusFailsClosedOnAnUnanswerableMembershipCheck`

TestCurrentUsageLimitStatusFailsClosedOnAnUnanswerableMembershipCheck — the check exists precisely because the caller chose the id (or, for the active org, because the id may no longer be true), so a check that could not be answered must not be a pass on either branch.

### `TestTheTeamNominationCannotReachALimitDecision`

Nominated teams must never reach a quota decision, even now that the trusted credential can carry an actual team subject.

## scoped_agent_label_test.go

### `TestScopedMemberRowCarriesAgentLabel`

The scoped member listing (the platform console's organization usage tab) carries an agent's name and kind: an agent has no email, so without them it reads as a nameless "User \<id>".
