# packages/analytics/src/insights

## bars.tsx

### `BarRow.hint`

Secondary text under or beside the label.

### `BarRow.figures`

Right-hand figure(s); the first is what the bar encodes.

### `BarList`

A horizontal bar list in ONE hue: rows are one series (teams, models, tools), so every bar takes the primary colour and length alone carries the value (no value-ramp on nominal categories).

### `columns`

How many figure columns to reserve so rows align.

### `HourOfDayBars`

A compact 24-column column chart of one hour-of-day profile, single hue.

### `Histogram`

A small column histogram with the count on each cap, single hue.

## digest-panel.tsx

Generated text is shown as generated text: where it came from, when, from how many sessions, and that the prompts are gone. Each of the three "no text" states gets its own sentence so an administrator knows whether to configure a model, ask a platform administrator, or simply wait.

The digest has two layers and the panel mirrors them: the period (a headline and its main threads of work) on top, then one entry per day. Every day's counters are live; its text is cached, and a day that has ended keeps the text it was given, so the timeline reads the same tomorrow.

### `DigestGenerating`

The generating state: a caption the reader can act on, over a text-shaped skeleton.

### `localToday`

The reader's local date as YYYY-MM-DD.

### `dayLabel`

Day lines carry calendar dates, so they are formatted as UTC dates, not instants.

### `shortDay`

"Mon 21" — weekday first, whatever the locale's part order.

### `HighlightList`

The period's threads, always all of them: the server bounds them to six.

- `function HighlightList({ highlights, onDay }: { highlights: InsightsHighlight[]; onDay?: (date: string) => ...`: Without `onDay` (no day list on the page) the day chips are plain text.

### `CoverageNote`

A plain note under the headline: what share of the period the text actually draws on.

### `dayStats`

Every counter for a day, for the expanded row.

### `compactStats`

The two figures that fit on the collapsed row.

### `DayRow`

- `<span className="hidden h-1 w-10 overflow-hidden rounded-full bg-muted sm:block" aria-hidden>`: How busy the day was next to the busiest in view.

### `SHOWN_DAYS`

How many days show before "Show all".

### `OPEN_DAYS`

How many of the newest days start expanded.

### `jump`

The day a highlight asked for; a new object for every click.

### `DayTimeline`

- `const [open, setOpen] = useState<Set<string>>(() => {`: The two newest days start open, and the newest day with text too when neither of them has any; older days are one line each until clicked.
- `const handled = useRef<{ date: string } | null>(null);`: Lands on the asked-for day with its bullets open. A day behind "Show all" has no row yet, so the list expands first and the effect runs again.

### `loading`

No digest to show yet (first read).

### `fetching`

A read is in flight while an earlier digest is still shown (range change, refresh).

### `onThemeClick`

A theme chip was clicked; the caller turns it into a filter or search.

### `note`

One line under the description, e.g. that active filters do not narrow the digest.

### `compact`

Headline, highlights and themes only; no day-by-day list (Home's one-day digest).

## filter-bar.tsx

### `InsightsFilterOption`

One option in a filter dropdown, with how many sessions carry it in range.

### `InsightsFilterOption.path`

Where the option sits in a structure ("Engineering / Platform"), shown muted.

### `InsightsFilterBarProps.filters`

The filters the view carries; only `model`, `teamId` and `client` are edited here.

### `InsightsFilterBarProps.keys`

Which of the three dropdowns the surface honours; the others are hidden.

### `InsightsFilterBarProps.search`

Client-side name search across the People and Sessions tables.

### `InsightsFilterBarProps.theme`

Client-side theme filter on the People table, set by a theme chip.

### `modelOptionLabel`

A model's dropdown label: the short name, or the raw id when shortening loses nothing.

### `FilterSelect`

- `const known = options.some((o) => o.value === value);`: A value the range no longer carries still shows, so a stale link explains itself.

### `InsightsFilterBar`

The Insights filter bar: model, team and client dropdowns that narrow every panel on the page through the URL, plus a name search that narrows the People and Sessions tables in the browser. The dropdowns list only what the range carries, with a session count beside each option, so an empty result is never one click away.

### `matchesPerson`

Case-insensitive match of a name search against a person's name and email.

## format.ts

### `formatActive`

"16.7 h" for long spans, "42 min" under an hour, "12 s" under a minute.

### `formatLines`

"+957 −77" for a lines-changed cell.

### `formatShare`

Share as a whole percentage, "—" when the whole is zero.

### `cacheHitRate`

Cache hit rate from the client's reported tokens: cache reads over all input-side tokens.

### `hourProfile`

Sums 24-hour cells of a member×hour heat map into one hour-of-day profile.

### `hourShare`

The share of active minutes falling in [from, to) local hours, wrapping past midnight.

## heatmap.tsx

### `STEPS`

Sequential encoding: ONE hue (the brand primary), light -> dark, six steps. Cells read as magnitude, never identity, so no categorical palette is used here. Step 0 is "nothing recorded", drawn as a muted surface rather than a pale tint so an empty hour reads as empty, not as a small value.

### `Cell`

One focusable, titled cell. A button so it is reachable without a pointer.

### `HeatLegend`

Legend for every Insights heat map: fewer -> more, in the map's own steps.

### `HourWeekdayHeatmap`

Hour-of-day × weekday grid: when the scope works. Rows are weekdays (Monday first), columns the 24 local hours after the caller's offset.

### `MemberHourHeatmap`

Member × hour grid: who works when. Rows with no telemetry are drawn but labelled, never painted as zero activity. Members are already ordered by the server (active first, then by minutes, then by name).

### `DayCalendar`

Contribution calendar: one cell per local day, weeks as columns. Used on a member's page (their 92-day rhythm) and as the compact org calendar.

- `` const first = new Date(`${cells[0].date}T00:00:00Z`); ``: Pad the first week so Monday is always row 0.

## insights-panels.tsx

Advanced-depth panels. Every list is one series in one hue; the figures on the right carry the values, the bar carries the first.

### `BY_MEMBER_ROWS`

How many people By member lists before "Show all".

### `ByMemberPanel`

Active time per person, most active first — By team's bars one level down. It reads the People table's rows (no extra request); a row opens the person in the side panel.

## insights-sheet.tsx

### `InsightsSheet`

The right-hand panel Insights opens details in: a session, a person. It sits over the page instead of growing it, so the table the reader came from stays where it was; the body scrolls on its own. Full width on a phone, 640px from `sm` up.

### `actions`

Buttons beside the title (step between sessions, open the full page).

## insights-workspace.tsx

### `LIVE_REFRESH_MS`

Live sessions refresh on this cadence while the tab is visible; the server treats five minutes of silence as "gone", so fifteen seconds is well inside.

### `InsightsViewState.session`

Selected session row id; the detail opens for it.

### `InsightsViewState.search`

Name/email search over the People and Sessions tables (client-side).

### `InsightsViewState.theme`

Theme label narrowing the People table to members whose summaries carry it (client-side).

### `InsightsWorkspaceProps.depth`

Information depth (the navbar's Simple / Advanced). Simple is the summary: who is here, the digest, the People table with the essentials. Advanced adds comparisons, the trend, the counters, cost, rhythm and reliability. It grants nothing: a figure that is unavailable stays unavailable.

### `InsightsWorkspaceProps.allowMemberGrain`

The member × hour grain needs a member dimension; the platform level has none.

### `InsightsWorkspaceProps.onMemberClick`

Where a member's name should lead (the Insights person page).

### `InsightsWorkspaceProps.onTeamClick`

Where a team's bar should lead (the team scope).

### `InsightsWorkspaceProps.singleMember`

Hide the member column when the source is one person.

### `InsightsWorkspaceProps.roster`

Roster members (from the directory, when the caller can read it) so the People table can name who sent nothing. Never passed at the platform level.

### `InsightsWorkspaceProps.teams`

The organization's teams, for the Team filter (organization scope).

### `InsightsWorkspaceProps.summaries`

Whether the organization switched prompt summaries on; drives the digest panels.

### `InsightsWorkspaceProps.view`

Which page this is. `overview` (Insights) is the figures, digest, charts and people; `activities` is the sessions list alone, with the same range, filters and search, each session opening in the side panel.

### `LiveNowStrip`

The live strip: one card per session seen in the last five minutes. The card names the person and opens their page when the caller can; the session's own timeline is behind the Details button, never the card.

### `onSelect`

Opens the session's timeline (the Details button).

### `onMemberSelect`

Opens the person's page (the card).

### `useInsightsData`

Hooks the workspace and the member page share: summary, live list, sessions page, timeline and (when a session is selected) its summary.

### `useAdvancingWindow`

The page's window, moved up to now by `advance`. The page resolves a range once, so "24 hours" would otherwise keep the end it had when it was opened. A new window from the page always wins over an advanced one.

### `useDigest`

The digest query plus a regenerate action that swaps the cached answer.

- `const forced = useRef<string | null>(null);`: Set by regenerate and used up by the one request it starts: every other read, including a later range or filter, asks for the stored digest.

### `InsightsWorkspace`

- `const wideQuery = useMemo<InsightsQuery>(() => {`: The same window without the model, client and key filters. The digest reads it because the server refuses those filters for digests, and the filter dropdowns read it so a picked model still lists the others.
- `const [personId, setPersonId] = useState<number | undefined>();`: The person open in the side panel (a People row's Details). Local, not in the URL: the full page is the shareable view of a person.
- `const digestNarrowedBy = ([`: Name the filters that actually narrow the page but not the digest, so the note explains the disagreement a viewer sees rather than a generic one.
- `const optionSummary = useAnalyticsQuery(`: Option lists for the Model and Client dropdowns. When one of those filters is set, the page's own summary and insights only carry the chosen value, so the lists come from a second, unnarrowed read.
- `series.refetch();`: A panel this view does not show has no query, and refetching it is a no-op.
- `const sessionList = useMemo(() => {`: The panel steps through the list the session was opened from.
- `const f = state.filters;`: Under a filter the rows are only the people who match it, so everyone else would be named as silent: who sent nothing is answered only without one.
- `const silent = useMemo<SilentMember[]>(() => {`: Roster members with no row: the directory minus everyone with telemetry.
- `const workingOn = summaries && !singleMember;`: The Working on column reads each member's latest session summary and themes off the members response; it only exists once summaries are on.
- `const modelOptions = useMemo<InsightsFilterOption[]>(() => {`: Options come from the data in range: models and clients from the summary and insights, teams from the directory when the caller has it (else from the members rows), each with a session count where the source has one.
- `if (narrowed) return [];`: No insights (Simple depth, or still loading): the members rows name the models, but only when they are not themselves narrowed by a model.
- `{canListSessions ? (`: Live now shows on both pages, empty or not: an empty strip says

  ```text
  nobody is coding right now, which is itself the answer.
  ```
- `{!singleMember && (summaries || advanced) ? (`: The digest takes two thirds of the row; the trend, the heat map,

  ```text
  By team and By member stack in the column beside it (Advanced). The column is
  top-aligned: the digest's height depends on the text the model
  wrote, and stretching the charts to match left mostly empty cards.
  ```
- `{(!advanced && !canListSessions) || (advanced && singleMember) ? heatmapPanel : null}`: Without a sessions list (the platform level) the heat map is the

  ```text
  page's main figure, so it shows at Simple depth too; one person's
  scope (My sessions) shows it at Advanced below their people-free view.
  ```

## member-workspace.tsx

### `InsightsMemberWorkspaceProps.source`

The organization-admin surface pinned to this member.

### `InsightsMemberWorkspaceProps.orgSource`

The organization-wide source, for the member's share of the whole.

### `InsightsMemberWorkspace`

One person: their sessions, what they worked on (when summaries are on), their rhythm, and every session with its timeline and request lines. Simple shows the summary and the sessions; Advanced adds rhythm, tools, models and the comparison against the previous period.

- `const end = new Date();`: The rhythm calendar always shows the last 13 weeks, whatever the range.
- `const sessionList = useMemo(() => {`: The panel steps through the list the session was opened from.
- `` {summaries ? <DigestPanel title={`What ${memberName} worked on`} digest={digest.data} loading={digest.isLoa... ``: Digest on its own row (see InsightsWorkspace): the rhythm and tools

  ```text
  panels otherwise stretch to the height of whatever the model wrote.
  ```

## people-table.tsx

### `SilentMember`

A roster member with no session in the window (from the directory, when the caller can read it).

### `PeopleTableProps.silent`

Roster members who sent nothing; listed under their own tab, never as zero rows.

### `PeopleTableProps.workingOn`

Show the Working on column: each member's latest session summary with their theme chips, from the members response. On when the organization has prompt summaries on; the cell is a dash until something is summarised.

### `PeopleTableProps.onThemeClick`

A theme chip was clicked; the workspace turns it into a search.

### `PeopleTableProps.search`

Client-side name/email search; rows that do not match are hidden, never removed from the counts.

### `PeopleTableProps.theme`

Client-side theme filter: only members whose themes carry this label.

### `PeopleTableProps.onSelect`

Opens the person's page; silent members open it too, with nothing in range.

### `PeopleTableProps.onDetails`

The row's Details button: the person in the side panel, without leaving the page.

### `PeopleSortControl`

Sort control for the table header; the workspace owns the state.

### `PeopleTabs`

The two-tab switch for the People panel: who sent telemetry, who did not.

### `SilentMembersGrid`

The roster members with no session in the range, as a compact grid of person cards. Each opens the person's page, like a table row does; the page then says plainly that nothing arrived in range.

### `PeopleTable`

The People table: everyone with telemetry in the window, most active first. Simple shows who, a sparkline, active time and what they are working on; Advanced adds the counters, cost, change against the previous period, models and last seen. Rows are buttons that open the person's page; the Details button opens the person in the side panel instead (every figure, what they are working on, their latest sessions). The roster members who sent nothing sit under their own tab, as a card grid.

- `useEffect(() => {`: A tab with nothing behind it is not offered; fall back to the table.
- `const colSpan = (advanced ? 7 : 4) + (showWorkingOn ? 1 : 0) + (onDetails ? 1 : 0) + 1;`: Advanced shows the counters a manager scans (sessions, prompts, cost) and gives the freed width to Working on; wall time, API calls, errors, lines, commits, the change against the previous period and the models are in the side panel behind each row's Details button.

## person-sheet.tsx

### `RECENT_SESSIONS`

How many of the person's sessions the panel lists.

### `PersonSheet`

One person at a glance, in the side panel: their figures for the range, what they are working on, and their latest sessions — each of which opens in the same panel. The full page stays one click away.

- `{ scope: source.key, keepPrevious: false },`: Another person's sessions must never stand in while this one's load.

### `query`

The page's query; the person's sessions are read with it plus their id.

## session-detail.tsx

### `TokenLedgers`

The two token ledgers side by side: what the gateway metered (usage and billing show this) and what the client reported about itself. The labels name the side so the two are never read as one figure.

### `SessionDetail`

One session, expanded: its facts, the per-minute timeline, and — when the organization opted in — the generated summary with one line per request. Replaces SessionTimeline where summaries exist; the per-minute bars and the "counts only" footnote are unchanged from it. The `sheet` variant drops the card chrome and the person's name (the sheet's title carries it) and stacks into one column for the panel's width.

## session-sheet.tsx

### `SessionSheet`

A session's details in the side panel. `sessions` is the list the reader opened it from (newest first); the panel steps through it with the Newer/Older buttons or `k` / `j`, the way a mail client steps messages.

- `const known = sessions[index] ?? (timeline?.session.id === sessionId ? timeline?.session : undefined);`: The row the reader clicked names the panel before the timeline arrives.

### `hideMember`

One person's page: the title names the client, not the person.

### `onSelect`

Opens another session, or closes the panel with undefined.

## session-timeline.tsx

### `collapseBuckets`

Collapses per-minute buckets into at most MAX_BARS bars so a two-day session still fits one row; each bar carries the minutes it covers.

## sessions-table.tsx

### `CLIENT_LABELS`

Human client labels for the bounded client vocabulary.

### `shortModel`

"anthropic/claude-opus-5[1m]" → "claude-opus-5[1m]" for chips.

### `LINK_QUALITY_LABELS`

Short names for the link tiers, for the tag beside a metered figure.

### `linkQualityOf`

The link tier of a session; falls back to the attribution method for an older server.

### `linkQualityExplanation`

One clause saying how metered requests were joined to the session.

### `costTag`

The tag beside a cost figure: which side produced it, and whether it is an upper bound.

### `SourceBadge`

Marks a request-derived session: no client telemetry arrived for this work, so the row was built from the gateway's metered requests alone. Sessions with telemetry (otel, mixed) carry no badge.

### `LivePill`

The live pill: a pulsing dot beside the word. Reduced-motion users get a still dot.

### `SessionsTableProps.onSelect`

Opens the session's timeline. Behind the Details button, never the row.

### `SessionsTableProps.onMemberSelect`

Opens the person's page from the member cell, when the caller has one.

### `SessionsTableProps.hideMember`

Hide the member column when every row is the same person (the "me" and member pages).

### `SessionsTableProps.search`

Client-side name/email search; the page total is unchanged.

### `SessionsTable`

The sessions listing. A person's name opens their page; the session's own timeline (the CLI detail) opens only from the row's Details button, so a click on a person never lands on a session by accident.

### `MemberCell`

The member cell: a button to the person's page when the caller has one.

### `meteredCost`

The gateway-metered cost of the session (the attribution figure on an older server).

### `meteredTokens`

Metered tokens of every kind, summed.

### `attributionTitle`

The tooltip on a session's cost: which figure is shown, how the metered requests were joined to the session, and what the client reported beside it.

## source.ts

### `HttpInsightsSourceOptions.base`

Base of the analytics surface, e.g. `${API}v1/usage/me/analytics`; Insights routes hang under it.

### `HttpInsightsSourceOptions.supportsSessions`

The surface names members (every level but platform).

### `HttpInsightsSourceOptions.pinnedFilters`

Hidden filters applied to every query (a team pinned onto the org surface).

### `HttpInsightsSourceOptions.extraParams`

Fixed query parameters sent with every request (`include_descendants`).

### `INSIGHTS_FILTER_KEYS`

Insights never carries the usage-only filters; the server refuses them with a 400.

### `localTZOffset`

The browser's UTC offset in minutes, signed the way the server expects (+420 is UTC+7).

### `rethrowSummaryState`

The summary routes answer 503 `summaries_unavailable`, 403 `summaries_disabled`, 404 `summary_no_prompts` (nothing to summarise will arrive) or 404 `summary_pending`; the app's fetch helper surfaces the code on the error. Anything else propagates unchanged.

## sparkline.tsx

### `Sparkline`

A 7–90 point single-hue sparkline with a wash under the line and an end dot (green when the member is live). Pure SVG: the People table renders one per row, and a chart library per row would cost more than the table.

## trend-chart.tsx

Two series on ONE axis: this window in the accent hue, the previous window in the de-emphasis grey, aligned point for point (day 1 against day 1). A legend names both; the tooltip carries the exact figures.

## types.ts

Insights: coding-tool sessions reconstructed from the nonbilling client telemetry stream. Shapes mirror services/core domain/insights/clientsessions.

People, trend, insights and generated summaries (Insights redesign)

### `InsightsSessionSource`

Where a session's facts came from: client telemetry only (`otel`), the gateway's metered requests only (`api`: no telemetry arrived, so the session was built from requests with a 30-minute gap), or both (`mixed`).

### `InsightsLinkQuality`

How metered requests were joined to the session, strongest tier first: `request` = the upstream request id; `session` = the client session id the agent sent with its requests; `launch` = the launch id from `tokevo launch`; `window` = owner + key + time window (an upper bound when sessions overlap); `none` = no metered requests were found.

### `InsightsAttribution.method`

The link tier; the same value as InsightsSession.link_quality.

### `InsightsAttribution.requests`

Metered requests linked to the session (equals metered_requests).

### `InsightsAttribution.tokens`

Metered tokens of every kind linked to the session.

### `InsightsAttribution.usage_cost_usd`

Gateway-metered cost (equals metered_cost_usd).

### `InsightsAttribution.overlapping`

Only meaningful for `window`: another session of the same owner and key overlapped, so the split is an upper bound.

### `InsightsSession.launch_id`

The id `tokevo launch` minted for the process; absent when the agent was not launched through it.

### `InsightsSession.metered_requests`

Sums over the token_usage rows linked to this session: what the gateway metered, and therefore what usage and billing show. The reported_\* fields beside them are what the client said about itself.

### `InsightsCell.weekday`

0 = Monday … 6 = Sunday (hour_weekday grain).

### `InsightsCell.date`

YYYY-MM-DD (day grain).

### `InsightsCell.share`

active_minutes / max over the whole map, 0..1.

### `InsightsSource`

One mount of the Insights API (a scope level), the way AnalyticsSource is for usage.

### `InsightsSource.key`

Cache namespace; carries the principal identity so answers never cross sign-ins.

### `InsightsSource.filterKeys`

Filters this level honours; Insights never takes provider or agent.

### `InsightsSource.supportsSessions`

Whether the level names members: sessions list, detail, timeline, member_hour grain.

### `InsightsSource.members`

The People table (member surfaces only).

### `InsightsSource.series`

Daily active-time trend against the previous window.

### `InsightsSource.sessionSummary`

Generated text; rejects with InsightsSummaryError when off, pending or unconfigured.

### `InsightsMemberStats.active_seconds`

Client-reported active time; wall is the clipped span sum.

### `InsightsMemberStats.attributed_cost_usd`

Gateway-metered cost summed over the member's linked sessions.

### `InsightsMemberStats.attribution_overlapping`

Some of the member's sessions were joined by time window and overlapped on one key, so the metered sum is an upper bound.

### `InsightsMemberStats.working_on`

Generated summary of the member's latest summarised session in range; empty until summaries exist.

### `InsightsMemberStats.themes`

Distinct theme labels across their summarised sessions, most frequent first.

### `InsightsMemberStats.daily_active_seconds`

Active seconds per local day across the window, oldest first.

### `InsightsActivitySeries.previous`

Empty when the previous window falls outside retention.

### `InsightsSummaryTotals.attributed_cost_usd`

Gateway-metered cost summed over the window's linked sessions.

### `InsightsSummaryExtras`

Fields the summary gained in the redesign; optional so an older server still renders.

### `InsightsTeamStat.path`

Structure: where the team sits, when the server knows.

### `InsightsDayStatus`

Where a day line's text came from: `final` (the day has ended; its text is kept), `live` (today, refreshed as summaries land), `unsummarised` (sessions but no summaries — counters only), `pending` (not written yet; a later read fills it), `failed` (generation failed and nothing was cached).

### `InsightsDayLine.headline`

The day's main thread in one sentence; `summary` repeats it for older readers.

### `InsightsHighlight`

One thread of work across the period.

### `InsightsHighlight.days`

Dates (YYYY-MM-DD) of the day lines the thread appears on, newest first.

### `InsightsDigest.headline`

The period in one sentence; `summary` repeats it (or, from an older server, is a paragraph).

### `InsightsDigest.stale`

Some text could not be refreshed; an earlier cached version is shown.

### `InsightsDigest.error`

Nothing cached to fall back on after a failed generation; the counters are still current.

### `InsightsSummaryState`

Why a summary read answered nothing: the deployment has no model (`unavailable`), the organization did not opt in (`disabled`), or the session has no summary yet (`pending`).

## stacked.ts

Below the `md` width a row of the People and Sessions tables becomes a block: the person and the button first, then one line for each figure, named by its `data-label`. CSS that changes `display` removes a table's meaning for screen readers, so the tables, rows and cells carry their `role`.
