# tokevo-services/services/core/internal/domain/people/persondirectory

## authfacts.go

The facts AUTH owns about a person, as the console shows them.

They live in the domain rather than beside the HTTP client that fetches them because two packages on opposite sides of a fence need the same shapes: the client in internal/infra/auth, and the handler in internal/handlers/people/adminusers, which depguard forbids from importing internal/infra/auth at all (core never sees the user JWT). Declaring them here lets the handler state its port without reaching across that fence, the same way the RBAC admin port is stated in terms of domain/people/rbac types.

Nothing here is an authorization input. Core gates the operator on admin.users.manage before it calls, and auth re-checks the service token on arrival; these are display facts on the far side of both gates. No hash, no token and no secret appears in any of them.

### `AuthAPIKey`

AuthAPIKey is one API key a person owns.

### `AuthSession`

AuthSession is one credential lease: a sign-in that produced a refresh token. Revoked and expired rows are included, because "last signed in three weeks ago and never came back" is usually the answer being looked for.

### `AuthCLILogin`

AuthCLILogin is one command-line device-flow row. These are swept shortly after they expire, so an empty list means "none in flight", never "never used the CLI" — the console says so rather than implying the stronger claim.

### `AuthSessions`

AuthSessions bundles the two lease views the person page shows.

### `AuthOrg`

AuthOrg is auth's mirror of a membership. Core's organization_members is the writer and the console's primary source; this travels beside it so a sync gap between the two is visible rather than silently collapsed.

### `AuthSummary`

AuthSummary is the per-row roll-up the directory list needs, fetched for a whole page in one call.

### `AuthSummary.PlatformAdmin`

PlatformAdmin is auth's batched answer to "does this person hold an admin-tier platform grant". The per-user permission snapshot the list used before issued one round trip per row.

### `AuthSummary.PlatformRoles`

PlatformRoles are the person's direct, unexpired platform-scope roles. Nil when auth predates the field.

## filters.go

### `OrgRoleOwner`

Organization roles the People list filters on. Owner is not a roster role: it is organizations.owner_id, so a person matches `owner` through that column and matches the roster roles only when they are NOT the organization's owner — every row has exactly one organization role, the same one the console shows.

### `PlatformRoleNone`

PlatformRoleNone is the Platform role filter value for "holds no direct platform-scope role".

### `ValidOrgRole`

ValidOrgRole reports whether role is one the org_role filter accepts.

### `PlatformRoleFilter`

PlatformRoleFilter is the Platform role filter after the caller resolved it against auth's COMPLETE holder set (platform roles are auth's fact, like suspension). Exclude=false keeps only IDs (an empty IDs set matches nobody); Exclude=true drops IDs (an empty set drops nobody).

### `ResolvePlatformRoleFilter`

ResolvePlatformRoleFilter turns the requested roles and auth's holder map (user id -> that user's direct platform roles, for EVERY platform role) into the id predicate the query applies:

- roles only:        people holding one of roles           -> IN
- "none" only:       people holding no platform role        -> NOT IN (every holder)
- roles and "none":  holders of roles, or nobody's holder   -> NOT IN (holders of only other roles)

holders must be the complete map; a partial map would turn into a wrong page, which is why the handler refuses with 502 instead of calling this with what it has.

### `OrgTeam`

OrgTeam is one team of an organization as the console's Team picker needs it: identity, place in the tree and whether it is archived. Names only — no roster, no usage.

### `OrgTeam.Path`

Path is the root-first chain of names, "Engineering / Research".

### `OrgTeam.Depth`

Depth is the number of ancestors; 0 is a root team.

### `TeamRef`

TeamRef is a person's place in one team, shown on a People row when the list is narrowed to one organization.

### `JoinTeamPath`

JoinTeamPath renders a root-first chain of team names.

## model.go

Package persondirectory is the read model behind the platform console's People directory and the per-person page it opens.

It answers operator questions about ONE account — when did they last sign in, how often, what keys do they hold, what have they been running, what broke — by joining facts core already records (users, login_events, token_usage, audit_logs, organization_members, client_sessions) and leaving everything auth owns (keys, credential leases, suspension) to the auth client that sits beside it.

It is READ-ONLY apart from RecordLogin, which appends the login history core previously had nowhere to keep.

Scope note: this package is platform-scope by construction. Every query takes a user id and no organization, so it must only ever be reached from a handler that has already established platform-admin authority. It is NOT a back door around the Platform -> Organization wall for org-scoped analytics: those surfaces keep their own gates and their own, narrower, filters.

### `DedupeWindow`

DedupeWindow is how close two session starts have to be before the second one stops counting as a separate login.

POST /v1/me/bootstrap fires on every app load — a reload, a second tab, a token refresh that re-bootstraps. Recording each one would make "logins in the last 30 days" a measure of how often someone pressed F5. Thirty minutes is long enough to fold a working session's reloads into one login and short enough that coming back after lunch counts again.

### `MethodSession`

Login methods. Free text in the column (a new path must not need a migration), named here so the writers agree.

Only MethodSession is written today, by POST /v1/me/bootstrap — the one point every interactive session passes through regardless of which identity provider minted the token. Impersonation is NOT recorded here: it already lands in audit_logs as `impersonate_user`, and the timeline reads it from there, so writing it twice would double-count it as a login. The other two values are the agreed spelling for a path that mints a session directly, so a future writer does not invent a third word for the same thing.

### `LoginEvent`

LoginEvent is one recorded session start.

### `RecordLoginInput`

RecordLoginInput is what a login path hands the service. The raw IP is hashed here and never stored.

### `Membership`

Membership is one organization a person belongs to, as core records it. Core's organization_members is the writer; auth's memberships table mirrors it for authorization. The directory reads core so the page agrees with the organization pages beside it.

### `KindLogin`

ActivityKind labels a timeline entry. The console filters on these.

### `SeverityInfo`

Severity grades a timeline entry for display. Only "error" is styled distinctly; the rest read as ordinary history.

### `ActivityEvent`

ActivityEvent is one entry on the person's timeline. The five sources are merged and sorted by At before they reach the console, so the shape has to be source-agnostic: Title is the sentence, Detail the sub-line, Ref the identifiers an operator would chase.

### `UsageStat`

UsageStat is the metered roll-up for one person over the selected window. Every figure here comes from token_usage, the billing authority — never from client-reported Insights telemetry, which measures a different thing and must not be blended with it.

### `ErrorStat`

ErrorStat is the recent-failure view. Window is 24h by default: the directory's job is "is this person broken right now", and a 30-day error rate hides an outage that started an hour ago.

### `ErrorStat.Rate`

Rate returns the failed share as a fraction, or 0 when nothing was tried.

### `DayPoint`

DayPoint is one day of the person's metered usage, for the sparkline and the detail chart.

### `NamedCount`

NamedCount is a breakdown row (by model, by client, by key).

### `Breakdown`

Breakdown is the per-person usage split the detail page shows.

### `Activity`

Activity is the derived "what were they last doing" fact the list shows. Kind is one of the Kind\* constants; Client is the tool when one is known.

### `Person`

Person is one row of the directory list. Core fills everything except the key columns, which the auth client merges in afterwards — that split is why the key fields are plain values rather than a nested struct: a missing auth answer must render as "unknown", not as a nil dereference.

### `Person.OrgTeams`

OrgTeams is the person's teams in the organization the list was narrowed to (ListQuery.OrgID); empty otherwise.

### `Person.OrgState`

OrgState is the person's membership state in the organization the list was narrowed to (ListQuery.OrgID); nil without an org filter.

### `Stats`

Stats is the directory's header strip.

### `FilterActiveToday`

Activity filters the list can apply. Each one is answerable from core's own tables alone — deliberately so: a filter that needed auth's key data would have to paginate across a service boundary, and would either be wrong or be unbounded.

### `SortLastActive`

Sort orders the list accepts.

### `ListQuery`

ListQuery is one page request from the console.

### `ListQuery.PersonalOnly`

PersonalOnly narrows to people whose only membership is their auto-provisioned personal organization — "individuals", as opposed to anyone who belongs to a real company.

### `ListQuery.Suspended`

Suspended narrows to suspended accounts (true) or to enabled ones (false). Nil leaves the query unfiltered.

Suspension is AUTH's fact, not core's, so the caller supplies the complete suspended set in SuspendedIDs and the predicate is applied in SQL — before LIMIT/OFFSET. Filtering an already-paginated page instead would report a total that describes only that page and would skip matching people who fell outside the SQL window, which is wrong in a way that looks plausible. The set is small by nature: a suspension is a deliberate operator action.

### `ListQuery.TeamID`

TeamID narrows to members of one team of OrgID (resolved and checked to belong to OrgID by the caller); IncludeDescendants widens it to the team's sub-teams through teams.ancestor_ids.

### `ListQuery.OrgRoles`

OrgRoles narrows to people holding one of these organization roles (see OrgRole\*), in OrgID when set, otherwise in any non-personal organization.

### `ListQuery.PlatformRole`

PlatformRole is auth's answer to the Platform role filter, applied in SQL like SuspendedIDs. Nil leaves the query unfiltered.

### `ListQuery.IncludeDisabled`

IncludeDisabled, with OrgID, also lists members whose membership in that organization is disabled (organization_members.disabled_at set). By default they are left out. Without OrgID it has no effect.

### `OrgMemberState`

OrgMemberState is a person's membership state in the filtered organization.

### `Window`

Window is the period every count on the page is measured over.

### `Window.Days`

Days returns the window length in whole days, at least 1.

### `ListResult`

ListResult is a page of people plus the unpaged total for the query.

### `Detail`

Detail is everything the person page needs from core.

### `Detail.LoginHistoryFrom`

LoginHistoryFrom is when login_events started recording. Before that instant the history is empty because nothing was kept, which is a different statement from "this person never signed in" — the console says so rather than showing a bare zero.

### `AuditEntry`

AuditEntry is one row of the admin audit log, for the platform-wide audit reader and for the person timeline.

### `AuditQuery`

AuditQuery filters the audit reader.

## service.go

### `Repository`

Repository is the storage port. Everything it returns is core-owned; the auth-side facts (keys, leases, suspension) arrive through a separate client that the handler merges in, so a failing auth degrades the page rather than emptying it.

### `Repository.RecordLogin`

RecordLogin appends a session start unless an equivalent one already landed within window. Reports whether a row was written.

### `Repository.EarliestLogin`

EarliestLogin is when the history starts — the oldest row in the table, not the oldest row for one user. Used to tell "no history kept yet" apart from "never signed in".

### `Repository.ResolveOrganization`

ResolveOrganization maps a numeric id or an org public id to the organization's id; 0 when there is no such organization.

### `Repository.ResolveTeam`

ResolveTeam maps a numeric id or a team public id to the team's id, only when the team belongs to orgID; 0 otherwise.

### `Repository.OrgTeams`

OrgTeams lists an organization's teams, archived included, names only.

### `Repository.TeamsForUsers`

TeamsForUsers maps each user to their non-archived teams in orgID.

### `Service`

Service holds the read model's small amount of behaviour: hashing an address before it is stored, merging timeline sources, and folding a burst of identical failures into one line.

### `HashIP`

HashIP renders an address as the value login_events stores.

Truncated to 16 hex characters: enough to tell "same origin as last time" from "somewhere new" across any realistic number of a single person's sessions, and short enough that the column is not mistaken for something reversible. An empty address hashes to empty rather than to the hash of the empty string, so "not recorded" stays distinguishable.

### `Service.RecordLogin`

RecordLogin appends a session start, de-duplicated within DedupeWindow.

Best-effort by contract: this sits on the login path, and a directory that cannot record history must never be the reason someone cannot sign in. The caller ignores the error; it is returned for tests.

- `window := DedupeWindow`: An impersonation is always recorded: it is an operator action on somebody else's account, and folding two of them into one would hide the second. Only ordinary sessions de-duplicate.

### `Service.List`

List returns one page of the directory, enriched with everything core knows. Auth-side columns are left zero for the caller to fill.

- `usage, _ := s.repo.UsageStats(ctx, ids, q.Window)`: Each enrichment is independently best-effort. A directory that renders with a blank usage column is far more useful than one that 500s because a rollup query timed out, and every one of these is a display fact.
- `if v, ok := spark[id]; ok {`: Assign only what the enrichment actually produced. A failed read returns a nil map, and writing that back would blank a value the row already carried — turning a partial outage into visibly wrong data rather than a visibly missing column.

### `Service.ResolveOrganization`

ResolveOrganization maps an organization reference (numeric id or public id) to its id; 0 when unknown.

### `Service.ResolveTeam`

ResolveTeam maps a team reference to its id when it belongs to orgID.

### `Service.OrgTeams`

OrgTeams lists an organization's teams for the console's Team picker.

### `Service.Detail`

Detail assembles the person page's core half.

### `Service.Timeline`

Timeline merges the five activity sources into one descending list.

kinds narrows the sources; empty means all of them. limit bounds the merged result, but each source is read at the full limit first — otherwise a chatty source (requests) would crowd a sparse one (logins) out of the window before the merge ever saw it.

### `Service.Stats`

Stats returns the header strip.

### `Service.ListAudit`

ListAudit reads the admin audit log.

### `Service.ListLoginEvents`

ListLoginEvents exposes one person's raw login history.

### `normalizeListQuery`

- `if q.Window.End.Sub(q.Window.Start) > 92*24*time.Hour {`: A 92-day ceiling, the same bound the analytics breakdowns carry: past that the daily rollup stops being the cheap read this page assumes.
