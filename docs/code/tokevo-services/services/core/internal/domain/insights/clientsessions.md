# tokevo-services/services/core/internal/domain/insights/clientsessions

## fold.go

### `Delta`

Delta is what one ingest batch adds to one session row. Counters are additive; StartedAt takes the minimum and LastSeenAt the maximum on upsert; the string attributes fill a blank column and never overwrite a set one.

### `Delta.LaunchID`

LaunchID is the `tokevo launch` process id the events carried, when they did; the reconciler joins requests carrying the same id to this row (launch tier).

### `RowID`

RowID is the projection's primary key: the session identity inside the authenticated tenant and owner. Two credentials of one owner exporting the same session (a key rotation mid-run) fold into one row; two owners with a colliding client id never do.

### `Fold`

Fold aggregates ACCEPTED events (those the event insert actually stored — replays and duplicates must be excluded by the caller) into per-session deltas. Events without a session id contribute nothing. Only delta-temporality sums feed the reported counters: a cumulative export re-states a running total on every flush and would be double counted.

Everything is counted by the event's canonical Kind (the adapter registry's vocabulary), never by a client's own names: a Codex codex.user_prompt, a Cowork cowork.user_prompt and an OMP run.completed are all one prompt. Events written before Kind existed are classified from their name on the way through.

### `foldEvent`

foldEvent counts one occurrence of an event kind. A span classified as an inference call or a tool run (OpenCode exports traces only) counts like the log event another client would have written.

- `}`: values not listed above need no handling here

### `foldMetric`

foldMetric adds a delta-temporality numeric point to the counter its kind names; the class attribute is read through CanonicalType so a row written with a client spelling (cacheRead) folds like a canonical one.

- `}`: values not listed above need no handling here

### `foldTokens`

foldTokens adds a log record's per-response token breakdown (Codex's response.completed) to the session that record belongs to. The classes are already disjoint: the adapter removed cache reads from the input count.

## model.go

Package clientsessions reads coding-tool sessions (Insights) out of the nonbilling client telemetry stream: one session per (organization, user, client-declared session.id), its liveness, its counters and when it ran.

It is a router-vocabulary domain — a member's tool activity inside the organization that already sees their usage — and is not a work-tracking feature (AGENTS.md R12): there is no issue, board, project or prompt text here, and nothing in this package writes to token_usage, pricing, quota or billing. The attributed cost a reader sees beside a session is computed from token_usage at read time by owner, key and time window, and is labelled as exactly that.

People, trend and insight shapes (Insights redesign)

### `LiveWindow`

LiveWindow is how recently a session must have reported to count as live. The exporter cadence is the heartbeat: Claude Code flushes logs every 15 s and metrics every 30 s under the launcher's settings, so five minutes is several missed exports, not one.

### `AttributionSlack`

AttributionSlack extends a session's window when attributing token_usage to it: the last export lands after the last request it describes.

### `MaxWindow`

MaxWindow bounds every read: the projection and the events it is folded from live 93 days (usage_partition_job), so a wider window has nothing to read.

### `MaxListLimit`

MaxListLimit caps a sessions page the same way the raw generation listing is.

### `DefaultListLimit`

DefaultListLimit is the page size when the caller does not say.

### `Grain`

Grain names one heat-map shape.

### `GrainHourWeekday`

GrainHourWeekday: 7 × 24 cells — when the scope works.

### `GrainMemberHour`

GrainMemberHour: one row per member × 24 hours — who works when. Not offered on the platform surface (no member dimension across tenants).

### `GrainDay`

GrainDay: one cell per calendar day — the contribution calendar.

### `SourceOTel`

Session sources and link tiers (the schema CHECKs).

### `LinkRequest`

- `LinkRequest = "request"`: joined on the request id the client saw on the response

### `LinkSession`

- `LinkSession = "session"`: joined on the client session id the agent sent with its requests

### `LinkLaunch`

- `LinkLaunch  = "launch"`: joined on the launch id from `tokevo launch`

### `LinkWindow`

- `LinkWindow  = "window"`: matched by owner, key and time window (upper bound when sessions overlap)

### `LinkNone`

- `LinkNone    = "none"`: no metered requests joined

### `ConversationSessionPrefix`

ConversationSessionPrefix names the session id core derives for a request that sent no session id and no launch id, from the conversation it continues (handlers/inference/usagemeta). It is weaker evidence than an id the client sent: the reconciler tries such requests against telemetry sessions by owner, key and time first, and only then builds the conversation's session.

### `ListOptions`

ListOptions shapes a sessions page.

### `ListOptions.Sort`

Sort is "last_seen" (default), "started", "prompts", "duration" or "cost".

### `Roster`

Roster is what the handler could learn about who is IN the scope (a team's members, an organization's members). Nil means unknown, and coverage is then reported as unavailable rather than as 100 %.

### `Warnings`

Warnings every response carries: the reading rules, stated where the numbers are.

### `ValidClientFilter`

ValidClientFilter accepts a client name as the telemetry records it: lowercase letters, digits, dot, dash and underscore, at most 64 runes.

### `LengthBuckets`

LengthBuckets and PromptBuckets are the fixed edges of the two distributions, chosen so a launch-and-exit session, a quick question, a working session and an all-day one each land in their own bar. Upper bounds are exclusive.

### `MembersSort`

MembersSort names the People table orders.

## service.go

### `Repository`

Repository is the read side over client_sessions / client_telemetry_events and the read-only attribution join on token_usage. Every method narrows by the AnalyticsScope the handler resolved; none widens it.

### `Repository.Summary`

Summary counts sessions, prompts and members with telemetry in scope.

### `Repository.List`

List pages sessions in scope, newest activity first unless sorted otherwise.

### `Repository.Get`

Get returns one session by row id, only when it lies inside scope.

### `Repository.Timeline`

Timeline returns the per-minute buckets of one session's events.

### `Repository.Heatmap`

Heatmap answers one grain; member rows carry only members with telemetry.

### `Repository.Attribute`

Attribute fills Attribution on the given sessions from token_usage.

### `Repository.Totals`

Totals is the comparable KPI subset over one window, attributed cost included; the service asks twice (this window, the one before).

### `Repository.Members`

Members is one row per member with telemetry in scope, sparkline included; previous-window active time is filled from a second call.

### `Repository.MemberActiveSeconds`

MemberActiveSeconds is active time per member over a window (the previous-period figure on a People row).

### `Repository.Series`

Series is active time, sessions and prompts per local day.

### `Repository.Insights`

Insights answers the Advanced-depth breakdowns from the projection and the event table.

### `Service`

Service applies the read rules: bounded windows, the grain vocabulary, the roster merge that turns "no rows" into "no telemetry", and the shares the heat map is painted with.

### `ValidateQuery`

ValidateQuery clamps a future end to now and refuses a window the retained data cannot answer. Provider and agent are usage-fact filters; telemetry has neither, so a query carrying one is a 400 rather than a silently wrong number (R3).

### `Service.Summary`

- `totals, tokens, err := s.repo.Totals(ctx, q)`: The comparable totals, this window and the one before it. The previous window is offered only when it lies inside the retained telemetry; a delta against a partially retained window would understate the past.

### `previousWindow`

previousWindow is the window of the same length ending where q starts, when that whole window is still inside the retained telemetry.

### `Service.Members`

Members is the People table: every member with telemetry in scope, most active first unless sorted otherwise, each with a per-day sparkline and the previous window's active time for the change column.

### `Service.Series`

Series is the daily trend of this window beside the previous one; both are zero-filled to the window's local days so the lines align point for point. The previous line is empty when that window falls outside retention.

### `Service.Insights`

Insights answers the Advanced-depth breakdowns; the distributions are bucketed here so the edges live in one place (LengthBuckets, PromptBuckets).

### `BucketLength`

BucketLength and BucketPrompts place one session on the fixed edges; the repository counts with them so the SQL and the labels cannot drift apart.

### `CompleteBuckets`

CompleteBuckets orders counted buckets on the fixed labels, zero-filling the empty ones, so a bar chart always has every bar.

### `LengthLabels`

LengthLabels and PromptLabels expose the fixed orders to the repository.

### `localDays`

localDays lists the local calendar days (YYYY-MM-DD) a window touches.

### `Service.SummaryWithRoster`

SummaryWithRoster is Summary plus the roster members who sent nothing, which needs the ids that DID send something. Repositories answer that through Heatmap(member_hour); the handler calls this variant when it has a roster so the coverage list is exact.

### `Service.Heatmap`

Heatmap answers one grain. For member_hour a roster, when known, is merged in so members who sent nothing appear as rows flagged has_telemetry=false.

### `finish`

finish derives the display fields the row does not store.

### `completeDays`

completeDays fills every local calendar day of the window so the calendar has a cell for a day with nothing in it.
