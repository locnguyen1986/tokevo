# tokevo-web/src/components/insights

## insights-access.ts

### `useInsightsAccess`

Who may see what, for the Insights pages. Nothing is available before the organizations and the permissions have loaded. A change of person or organization empties the shared report cache, so a late answer cannot appear under another account. `readFor` remembers for whom the cache was filled: a change of tab mounts the hook again and must not read every report twice.

## insights-model.ts

### `linked`

One calculation for every place that shows the cost of a result.

- Only outcomes linked to requests have a cost, so the cost of a result is the linked cost, never the whole spend, divided by the results that stand.
- The cost includes rejected and reverted work. Without a standing result there can be a cost and no unit cost.
- A `pull_request` (the GitHub path) stands only when it is accepted; a `pr_merged` also when it is only reported. `Outcomes` in core's `projectrepo/costs.go` counts the same way, so a project and the organization agree.
- `reports` counts every report, also those with no linked request. It tells "nothing reported" from "reported, but not linked".

### `weekSignals`

At most three, in the order in which somebody would act: a budget, the project that grew most, the largest reason of flagged spend, cost in no project. One project appears once. A signal says what happened and never why.

### `sortProjects`

A project without a cost per pull request sorts last, not first.

## insights-week.tsx

### `InsightsWeekPage`

The frame of the weekly tabs: who may see them, one read of the week, and one window for every report. A tab gets a week that has loaded.

### `useWeekReport`

The keys match those of the panels in `@tokevo/analytics`, so a tile and a panel share one read.

## insights-delivery.tsx

- A project's count and unit cost come from the server. They are not added up to the organization's, because one result can belong to two projects.
- `const loaded = useLoaded(() => Promise.all(`: GitHub evidence is the newest rows only, in the order in which they were refreshed. The panel never counts them.
- `reportedTwoWays`: The report has no key that joins a pull request from the GitHub App with the same one reported by a pipeline, so the page says that it counts twice.

## insights-efficiency.tsx

The waste, cache and forecast panels are those of Analytics → Tokenomics, for the week. The forecast is the exception: it is always the current month.

`changeParts` in `insights-model.ts` keeps the server's three parts, also when they point in different directions. The bars start in the middle for that reason; a stacked bar would hide it.

## insights-overview.tsx

One completed week, Monday to Sunday in UTC, for the whole organization. Filters of the team activity stay in the address for the way back, and no report here reads them.

- Cost, results and flagged spend need `org.admin` only, so an administrator sees them on the first day ([ADR-0037](../../../../adr/0037-insights-opens-with-the-week.md)). What needs the organization's `insights` feature says so and leaves the rest of the page.
- `const wholeDays = useMemo(`: The digest endpoint reads whole days up to the day of the end it gets. A date-only end is the next midnight, which would add the Monday after, so this window ends one second earlier.
- The digest is stored for each time zone offset. Offset 0 gives all administrators the same text, written once.

## use-live-sessions.ts

### `useLiveSessions`

Only the live sessions of today. `useInsightsData` also reads a page of the session list, which the Overview does not show.

## insights-search.ts

### `insightsView`

An address from before the views carries activity filters and no `view`. It keeps opening the team's activity.

### `memberSearch`

A person's page keeps where the reader came from in its own address, so Back works after a reload and in a copied link. `from` names one of three pages and `from_…` holds the filters. An address in `from` is never followed.

## insights-member-page.tsx

### `ScopedMemberInsights`

- `const members = useOrgMembers(authority.canViewDirectory ? activeOrg?.id : null, authority.canViewDirectory);`: Identity from the directory where readable; the sessions carry name and email too, so a usage administrator without directory access still sees who this is.
- `const firstPage = useAnalyticsQuery(`: The member's own name from their sessions, for the header when the directory is not readable.

## insights-page.tsx

Insights (formerly Pulse): who is coding through Tokevo right now, and when the organisation, a team or one person works. The Team activity tab, and Activities. An ADMINISTRATOR view the organisation has to switch on: it renders for holders of org.admin (owners and admins — not billing administrators) at the active organisation, once the organisation's `insights` feature resolves ON (a platform administrator toggles it in the platform console). Every scope is the organisation-admin analytics surface narrowed by a pinned filter, and the controls live in the URL so a drilled-in view is a link:

```text
/insights?scope=org
/insights?scope=team&team=3&grain=member_hour
/insights?scope=org&filter_team=3&model=claude-opus-5&client=claude-code&q=james
/insights?scope=me&session=<row id>
/insights/members/<user id>          — one person (insights_.members.$userId.tsx)
/activities?scope=org&session=<row id> — the sessions list alone (activities.tsx)
```

Activities is the same page at view="activities": the same scopes, range, filters and search in the same URL shape, showing only the Sessions list; a session opens in the side panel on either page.

The navbar's Simple / Advanced depth decides how much of each view shows: Simple is who is here, the digest and the People table; Advanced adds the trend, the counters, cost, rhythm and reliability.

### `serializeState`

- `if (state.filters.teamId) out.filter_team = String(state.filters.teamId);`: `team` is the Team scope's picker; the organization-scope Team filter travels as `filter_team` so the two never collide in one link.

### `InsightsPage`

- `const captureOn = orgFeatureOn(orgFeatures.features, ORG_FEATURE_DATA_CAPTURE) && authority.canViewInsights;`: Captured data joins the Insights tabs for administrators once the organization's `data_capture` feature is on (/insights/captures).
- `const directory = useTeamsDirectory(authority.canViewOrgUsage ? activeOrg?.id : null);`: Teams for the picker: administrators read the directory.
- `const orgMembers = useOrgMembers(authority.canViewDirectory ? activeOrg?.id : null, authority.canViewDirect...`: The roster names who sent nothing; read only where the caller may read the directory (usage authority alone does not open it).

## insights-runs.tsx

- The total and the number of stopped runs come from the server and count every run of the week; the list has the latest 100.
- A run that is "Not closed" may be working or may have been left open. The server cannot tell, so the page does not say "running".
- `runResult`: the address of a result comes from whoever reported it, so only `http` and `https` become a link.
