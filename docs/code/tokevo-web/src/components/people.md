# tokevo-web/src/components/people

## archived-teams.tsx

### `blockingNames`

The sub-teams that block a delete, with archived ones marked.

### `ArchivedTeams`

The organization's archived teams, for administrators. The directory lists live teams only, so this is where an archived team is brought back, or deleted because it still blocks deleting its parent.

`teams` is the loaded live directory: the archived list is read again whenever that changes, so archiving a team moves it here.

## insights-panels.tsx

Compact Insights panels for the People pages. They read the same Insights source the /insights page would build for the entity, over a fixed recent window, and link out to the full page for filters, the session list and timelines.

### `TeamInsightsPanel`

Team detail: who is live, and the member × hour grid for the last 30 days.

### `MemberInsightsCalendar`

Member detail: the 90-day contribution calendar with a link to their sessions.

## member-detail.tsx

### `MemberDetailPage`

One member. With ?team=\<id> the figures are the usage attributed to that TEAM for this person (what the roster row showed); without it, their usage across the organization. Current membership never redistributes past spend: a person in two teams appears under each with that team's own rows.

### `ScopedMemberDetail`

- `const isSelf = member?.is_self === true;`: Core marks the caller's own row; the signed-in id may be an identity provider's subject and never match a member id.
- `const orgFeatures = useOrgFeatures(org?.id);`: Their sessions: an administrator view through the org surface pinned to the member, only where the organization switched Insights on.

### `MemberRoleSlot`

The member's role: an editable control when the shared People rule (people-model.ts memberLock, enforced again by core) lets the caller act on this member — only the owner changes an admin or promotes to admin, and nobody changes their own role here — and a read-only badge otherwise.

- `const actor: PeopleActor = peopleActor(roster);`: The caller is the roster row core marks is_self — never the auth-store id, which is the identity provider's subject.

### `MemberRoleControl`

The roles the caller may confer on an existing member (assignableRoles): only the owner offers admin. Owner moves only through ownership transfer. There is no agent role: a team's owners and admins manage that team's agents, org owners and admins every agent.

## members-table.tsx

The Members table of People: the complete directory, joined to one bulk usage breakdown. Top 10 is an OPTIONAL ranked consumption view inside it — it never replaces the directory, it shows the overall scope total, the ranking metric and an explicit Other row, and cost is descriptive: nobody is ranked by inferred productivity.

### `MembersTableProps.directory`

Everyone in the organization, disabled members too: their usage is still a member's.

### `MembersTableProps.usageComplete`

Every usage row was read, so a member without one has no usage.

### `MembersTableProps.teamPathsByUser`

Team paths per member, from rosters the page has ALREADY loaded (core the schema). Absent for members whose teams were not loaded — the directory never issues one roster read per member to fill this in.

### `MembersTableProps.agents`

The organization's agents by backing principal. An agent is not a member, but its usage is the organization's: it is listed as its own row, marked as an agent and linked to its page, never folded into "not in the directory".

### `Entry`

One row of the table: a directory member, or an agent with usage.

### `MembersTable`

- `if (!top10 || !canViewUsage) return [...byName, ...agentRows];`: The full directory lists people by name, then the agents that ran.
- `const agentKeys = useMemo(() => new Set(agentRows.map((a) => a.key)), [agentRows]);`: Usage recorded for principals who are no longer members of the directory (removed members) is not attributable to any row. Agents have rows.

## people-access-dialogs.tsx

The confirm dialogs of People › Members.

### `TakeOutDialog`

One dialog for taking someone out of the organization: Disable (reversible, the default) or Remove. Their personal organization and other memberships are untouched either way.

### `initialMode`

Disable is the default; the menu's Remove… (and a disabled member) opens on Remove.

### `EnableDialog`

Re-enable a disabled member: their role and team places come back.

### `RoleDialog`

Change role from the row menu; the same choices as the inline select.

## people-access.tsx

The access view of People › Members, for an organization's owner and admins: change a member's role, disable or re-enable them here, or remove them. Who may act on whom is the shared rule in people-model.ts (memberLock), which core enforces again in authorizeMemberMutation.

### `PENDING_POLL_MS`

How often the roster is re-read while a row's change is pending in auth.

### `PeopleAccess`

- `const actor: PeopleActor = peopleActor(roster.data);`: The caller is the roster row core marks is_self (never the auth-store id).
- `const anyPending = (roster.data ?? []).some((m) => m.sync_state === "pending");`: A change auth has not applied yet: re-read the roster until it has.

### `stillActive`

A mutation must land in the organization this page was loaded for.

## people-cells.tsx

Cells shared by the People tables. Every state is spelled out: a usage cell is loading, restricted, failed, empty or a figure — never a blank that reads as zero — and work progress is an explicit Not reported because no reporting source exists.

### `unknown`

Not every row was read, so missing figures do not mean no usage.

### `AdvancedUsageCells`

The Advanced-only columns: cost per request, tokens, share and last activity.

### `SortableHeader`

A column header that sorts the table.

`aria-sort` goes on the \<th> and the control inside it is a real button, which is what lets a screen reader announce both the current order and that the header can change it. The arrow is decorative — the state is already in aria-sort, so repeating it in the accessible name would say it twice.

- `<span aria-hidden className={active ? "" : "opacity-40"}>`: The inactive hint stays faintly visible rather than appearing on

  ```text
  hover: a sortable column a pointer has not found yet is
  indistinguishable from one that cannot sort at all.
  ```

## people-data.ts

Directory loading for People. Membership is loaded INDEPENDENTLY of usage so inactive members stay visible, and every list is fetched once per scope — one request per directory, one per expanded team — never one per member. Each hook returns the loaded/failed/pending triple so the tables can render distinct states rather than an empty list that looks like "no members".

### `useTeamsDirectory`

Every team of the active organization (org.members.view).

### `useTeamKinds`

The team kinds the organization may label a team with (system + its own).

### `useOrgMembers`

Every member of the active organization (org.members.view).

### `useOrgAgentDirectory`

The active organization's agents keyed by backing principal (the user id an agent's usage rows carry), so member lists can name an agent and link to it. Every member may list agents (org.members.view). Empty while loading, on failure, and for a listing that belongs to another organization.

### `useMyTeams`

The teams the caller is on in the active organization (member usage scope).

### `useTeamRoster`

One team's complete roster; with includeDescendants, the rosters of its whole subtree.

### `TeamRosters.byTeam`

One entry per currently expanded team. Rebuilt each render; do not use as a dependency.

### `TeamRosters.invalidate`

Drop what is known about a team's roster, refetching now if it is on screen.

STABLE ACROSS RENDERS, and that is the point: it is the dependency the mutation layer builds its callbacks from. `byTeam` is a fresh object every render, so anything memoised against it never actually memoises.

Invalidating a COLLAPSED team matters as much as a visible one. Rosters are cached by team id and never refetched once requested, so a team that was expanded earlier in the session and then received a moved member would show its old roster — without that person — the next time it is opened.

### `useTeamRosters`

Rosters for every EXPANDED team, fetched once each and kept while the page lives, so collapsing and re-expanding a team (or changing the period) does not refetch its membership.

- `const [generation, setGeneration] = useState(0);`: Bumped by invalidate() to re-run the fetch effect without changing which teams are wanted.
- `const invalidate = useCallback((teamId: number) => {`: Forgetting the team is the whole mechanism: the effect below re-requests anything wanted that is not in `requested`, so an EXPANDED team refetches immediately, and a COLLAPSED one is simply fetched fresh the next time it is opened instead of replaying a cache that predates the change.
- `useEffect(() => {`: Organization changes drop everything: a roster belongs to one org.

### `compareMembersByName`

Directory order: by display name (name, else e-mail), case-insensitively; rows with neither — the client's "User \<id>" fallback — sort last, by id, instead of floating to the top as empty strings do under a plain compare.

### `noUsageAttributedToAnyTeam`

True when the organization has traffic in the period and none of it is attributed to any team.

That state is not "every team did no work": a request is attributed from the API key that made it, and a key's team is chosen when the key is created and fixed afterwards. An organization whose keys were all created without a team therefore shows every team at zero forever, which reads as a broken page rather than as a configuration nobody set.

Deliberately false while usage is loading or failed, and false when even one team has a request: a partially attributed organization is working, and the footnote under the table carries the unattributed remainder.

It is also false when the breakdown that answers "which teams have usage" was TRUNCATED. That page is fetched sorted by cost with a limit, and a team missing from it reads as zero here — so in an organization with more teams than the page holds, a team ranked outside it by cost could carry requests while this function claimed nothing was attributed at all. The claim is absolute ("no usage is attributed to a team"), so it may only be made from a complete answer; a truncated page falls back to the footnote, which states a number rather than a universal.

### `teamRequestCounts`

Requests per team, read from the breakdown page.

### `breakdownRows`

Rows the breakdown returned, and how many the dimension has in total.

### `USER_ROWS_LIMIT`

Rows read from a user breakdown before it is cut off.

### `allUserRows`

The user breakdown, complete. The server answers at most 200 rows a page, so read on until every person and agent is covered. `total` stays the server's count: more than `rows` means a very large organization was cut off.

### `indexBreakdown`

Index a breakdown page by row key.

### `shareOf`

Share of a whole, 0..1, or null when the whole is zero.

### `usageInsight`

A short, evidence-based insight for a row. Descriptive only: it reports observed usage facts and never rates a person or a team.

### `AgentEntry`

An agent with usage in the period, listed beside the directory's members.

### `AgentEntry.agentId`

The agent's id (sa_…) when the agent directory still lists it.

### `agentEntries`

The agents with usage in the period: rows the server marks as agents, named from the agent directory when it lists them (the current name) and from the server label otherwise (a deleted agent keeps its usage).

## people-invitations.tsx

Closed by core's organization_members CHECK and auth's invite CHECK. manager was retired in both; offering it here would give an admin a picker entry whose only outcome is a constraint error. owner is absent because it moves through transfer, not assignment.

### `inviteLink`

The API returns { message } on failure; surface that rather than a generic string so "already a member" and "already invited" reach the admin verbatim. The API returns a site-relative accept path; admins need something they can paste into a message, so render it against this deployment's origin.

### `PeopleInvitations`

The invitations part of People › Members: the form when `open`, and the invitations still waiting for an answer (all of them while the form is open). It needs org.admin in the active organization; a platform grant does not satisfy it, so a platform administrator sees no buttons the backend refuses.

- `const [freshInvite, setFreshInvite] = useState<OrgInvite | null>(null);`: Manual sharing fallback is displayed only after creation.

## people-workspace.tsx

People: Members (with invitations and access for administrators) and Teams.

Every control lives in the URL (period, expanded teams, Top 10, the Advanced selection), so back navigation from a detail page restores the exact table, and a Simple/Advanced switch changes depth without losing it. Directory reads need org.members.view (the route guard); usage columns need organization usage authority, checked here against the active organization and never inferred from directory visibility.

### `TEAM_SERIES_TOP`

The series groups the top teams and folds the rest into one "Other" band, so this is a legend budget, not a row limit.

### `TEAM_DONUT_TOP`

One more slice than the series has groups, so "No team" still has a place of its own on an organization with eight busy teams.

### `TEAM_DONUT_SIZE`

Both the donut's height and the width of the box it is measured in.

### `PeopleWorkspace`

- `` return <ScopedPeople key={`${userId}:${orgId}:${tab}`} tab={tab} />; ``: Remount on identity/organization change so no scoped state survives.

### `ScopedPeople`

- `const canManage = authority.rbacReady && authority.canAdminister;`: Editing authority is org.admin at the ACTIVE organization, the same check the gateway makes on the write routes. Read separately from usage authority: seeing figures and changing a roster are different grants.
- `const top10 = search.view === "top10" && canViewUsage;`: The ranked view needs usage figures; without usage authority the URL flag is inert, so the caption, the Other row and the row set stay consistent.
- `const teamView: "structure" | "flat" = search.view === "flat" ? "flat" : "structure";`: Structure is the default: teams nested under their parents. Flat is the previous one-level table with Type and Path columns.
- `const under = search.under ? Number(search.under) : null;`: Flat view only: narrow to one node and everything beneath it.
- `const accessView = tab === "members" && canManage && search.view !== "usage" && search.view !== "top10";`: Administrators land on who has which access; usage is one click away.
- `const [newTeamParent, setNewTeamParent] = useState<number | null | undefined>(undefined);`: Structure dialogs: New team (optionally under a parent), Move.
- `const newTeamOpen = newTeamParent !== undefined || (Boolean(search.new) && canManage && tab === "teams");`: ?new=1 — the palette's "Create team" lands here with the dialog open; closing it clears the flag so a reload does not reopen it.
- `const members = useOrgMembers(org?.id, tab === "members" || (tab === "teams" && canManage));`: The org roster is the pool "Add member" draws from, so an administrator on the Teams tab needs it too — team membership is a SUBSET of organization membership and the backend refuses anyone outside it.
- `const orgMembers = useMemo(() => activeMembersOnly(members.data ?? []), [members.data]);`: Both of these are dependencies of every mutation callback, so both have to hold their identity: `rosters.invalidate` is stable by construction, and `?? []` would otherwise mint a new array on every render while the roster is still loading. The pool new team places draw from: a member disabled in this organization is not offered.
- `const granularity = useMemo(() => defaultGranularity(window), [window]);`: Buckets follow the window rather than a fixed day: "Today" and "24h" at day granularity are one or two points, which is neither a sparkline nor a chart. The same value goes to the request and to the chart that reads it.
- `const sortParam = search.sort;`: Ordering lives in the URL like every other control here, so a sorted view survives a period change and can be shared. effectiveSort downgrades a sort the caller cannot actually see — a usage column without usage authority, or an Advanced-only column in Simple — rather than ordering rows by a value that is not on screen. Memoised on the URL strings rather than recomputed each render, so `sort` is one stable object the sorted list and the click handler can both depend on.
- `const totals = useMemo<Map<number, UsageRoll>>(() => rollUpUsage(tree, (id) => figuresFrom(usageByTeam.get(...`: The fold: each team's own row plus every descendant's. Read-time only — attribution stays on the leaf a key named.
- `const totalsAsRows = useMemo(() => {`: Structure sorts SIBLINGS by the rolled-up total (so a department ranks by everything beneath it); flat sorts every team by its own row.
- `const teamLabelFor = useCallback((_dimension: BreakdownDimension, key: string) => {`: Names for the chart legends. The breakdown and the series both key teams by internal id and both carry a "none" bucket for usage from keys with no team; that bucket is a real part of the organization total, so it is labelled rather than dropped.
- `const orgWhole = useMemo(() => (summary.data ? {`: The denominator the donut puts in the middle: the organization's own total for the period, not the sum of the slices. They agree here — the breakdown includes "none" — and a disagreement would be a real one worth seeing.
- `const rosterSourceFor = useCallback((team: OrgTeam): AnalyticsSource | null => {`: "Usage attributed to this team": the organization surface pinned to the team for usage authority; the member team surface when the caller is on the team; nothing otherwise.
- `` requestAnimationFrame(() => document.getElementById(`people-toggle-${teamId}`)?.focus({ preventScroll: true... ``: Keep the keyboard where it was: on the disclosure that was pressed.
- `const teamPathsByUser = useMemo(() => {`: Team paths for the Members tab from rosters already in memory (expanded teams). No extra requests: a member whose teams are not loaded shows none.
- `const noTeamAttributed = noUsageAttributedToAnyTeam({`: Every team at zero while the organization has traffic is not eight teams that did no work — it is an organization where no key attributes to a team. The footnote below the table already carries the number, but a reader meets eight $0.00 rows first and concludes the page is broken. So the state gets said before the table, with the one fact that changes it: attribution is stamped from the API key at admission and fixed when the key is created.
- `<div className="grid gap-4 rounded-md border p-4 lg:grid-cols-[auto_minmax(0,1fr)]">`: The same period, twice: the split on the left, its shape over time on the right. Both read queries the table already makes, so this row costs no extra requests. The donut is fed the breakdown WHOLE — including its "none" row — so the slices add up to the organization total in the header line rather than renormalising the teams to 100% and disagreeing with the Share column.
- `<div style={{ width: TEAM_DONUT_SIZE }}>`: `size` sets the donut's height; its WIDTH comes from this

  ```text
  box, because the chart measures its parent. A flex column
  shrink-wraps to its content, which for a chart that has no
  intrinsic width is nothing — the ring would collapse and
  only the centre total would paint.
  ```

### `SelectionPanel`

The Advanced detail panel: adjacent on a wide display, stacked below the table on a laptop (the grid collapses to one column under xl). It adds the investigation figures for the selected row and states plainly what is not reported rather than inventing it.

### `usageComplete`

Every row was read, so a missing one means no usage.

## period-bar.tsx

PeriodBar is the shared date control of People and Agents: Today, This week, the rolling presets, and a validated custom window. Every value is a whole UTC day and the bar says so; future, reversed, empty and over-long ranges are refused before they reach the URL. Current snapshots (roster membership, linked keys) do not change with the period — only usage does.

## role-select.tsx

### `RoleSelect`

Picks an organization role: Member and Admin first, the rest under Advanced.

### `roles`

Roles the caller may give; the current role is shown but not offered.

## team-budgets-panel.tsx

### `Row`

A team's budgets, read-only here: budget managers edit them under Organization › Budgets, and delegated team management waits for Team Authority. Managers read the organization workspace (every budget of the team and, with sub-teams, beneath it); anyone else sees the team budgets that apply to them.

## team-detail.tsx

### `TeamDetailPage`

One team: where it sits, its sub-teams, its roster and the usage attributed to it. The analytics view state lives in this URL, and the People keys (expanded teams, period) are carried back so "Back to teams" restores the table.

Scope: "Include sub-teams" widens every figure to the team and everything beneath it (include_descendants on the pinned surface); "Direct only" is the team's own attribution. The default follows the shape of the team — a node with sub-teams opens on the subtree, a leaf on itself — and the URL (?scope=) remembers a choice.

- `` return <ScopedTeamDetail key={`${userId}:${orgId}:${teamId}`} />; ``: Remount per team too: no roster, budget or open dialog of one team may show under another.

### `ScopedTeamDetail`

- `const period = readPeriod(search);`: Sub-team shares: one org breakdown by team for the current period, folded up the tree client-side — the same fold the Teams table uses.
- `const members = useMemo(() => {`: Transitive roster rows arrive once per team a person is on; collapse by user and keep the teams they came through.
- `const orgFeatures = useOrgFeatures(org?.id);`: Insights is an administrator view the organization has to switch on: the org surface pinned to the team, for usage administrators, when the organization's insights feature resolves on.

## team-member-controls.tsx

The editing controls that sit inside the People > Teams roster.

Drag-and-drop is an ENHANCEMENT, never the only way through: HTML5 drag events are invisible to the keyboard and to touch, so every drop this file makes possible also exists as a "Move to" menu item next to it. The drag handle is decorative for assistive technology (aria-hidden) and the menu is the labelled control, rather than the other way round.

### `DragHandle`

The grip a pointer user drags. Hidden from assistive tech — the menu is the real control.

### `MemberActions`

Role select, "Move to" menu and Remove for one roster row.

- `if (owner) {`: The owner's row is read-only here by design: the backend refuses a role change or a removal through the member endpoint so core's teams.owner_id and auth's owner grant cannot drift apart. Saying so beats a 400.

### `AddMemberControl`

The "add someone from the organization" row under an open roster.

## team-membership.ts

Membership editing for the People > Teams table.

The table itself stays presentational: everything that WRITES lives here, so the roster rendering and the mutations can be read — and tested — apart.

Roles are admin and member only. Owner is deliberately absent: the backend refuses it through the member endpoint so core's teams.owner_id and auth's owner assignment cannot drift, and ownership moves through the transfer endpoint instead. The same rule makes the owner un-removable, which is why every mutation below asks canEdit() first rather than letting the server answer with a 400 the reader has to interpret.

### `MEMBER_DRAG_TYPE`

MIME type carrying {teamId,userId} from a roster row to a team row.

### `readMemberDrag`

Reads a drag payload, returning null for anything not dragged from this table.

- `}`: A drag from outside the table: not ours, so not a move.

### `isTeamOwner`

The owner holds their team's roster row and the backend refuses to change or remove it.

### `addableMembers`

Org members who are not already on the team — the pool "Add member" draws from.

### `MoveApi`

The calls a move needs, so the sequence below can be tested without React.

### `MoveOutcome`

What a move turned out to be, so the announcement can say the true thing.

### `performMove`

Move a member between teams.

READ THE DESTINATION FIRST. Team membership is many-to-many, so the person being dragged may already belong to the destination — with a DIFFERENT role. Upserting them there with the source's role would silently overwrite it in either direction (an admin quietly demoted, or a member quietly promoted) while the announcement claimed only that they had moved. When they are already there, the move is just a departure from the source and the destination's role is left exactly as it was.

Otherwise: ADD FIRST, then remove. There is no transaction across the two calls, so one can land alone. Adding first means a failure leaves the member on BOTH teams — visible, and an administrator can remove the extra. The other order leaves them on NEITHER on the same failure, silently dropping a membership and losing the only record of where they were.

### `TeamMembershipDeps.reloadRoster`

Refetch one team's roster after it changed.

### `TeamMembershipDeps.reloadTeams`

Refetch the directory so member_count and owner_id stay honest.

### `TeamMembership.isBusy`

True while a write touching this team/user pair is in flight.

### `TeamMembership.isTeamBusy`

True while any write touching this team is in flight.

### `TeamMembership.moveMember`

Move a member between teams: added to the destination, then removed from the source.

### `TeamMembership.dragging`

The row currently being dragged, or null. Drives the row's dimmed state.

### `TeamMembership.getDragging`

The same value read synchronously.

dragover fires immediately after dragstart, before React has committed the state above, and it is the handler that must call preventDefault to mark a row droppable. Reading state there loses the first events — the row does not light up until the pointer moves again. dataTransfer.getData() is unreadable during dragover (only on drop), so the source team has to come from here.

### `TeamMembership.announcement`

Text for the table's live region, so a pointer-free reader hears the result.

### `useTeamMembership`

- `const mounted = useRef(true);`: Guards the post-await writes in `run`. Without the cleanup below it is always true and every `if (!mounted.current)` is dead code, so navigating away mid-request still fires setState and a toast for a page that is gone.
- `const run = useCallback(`: Every mutation funnels through here so the busy key, the error toast, the refetch and the announcement are identical whichever control started it — a drop and a menu item must not behave differently.
- `const said = (await op()) || announce;`: An op may return its own wording when the outcome was not the one the caller assumed — a move onto a team the member already belonged to.
- `const role: AssignableRole = member.role === "admin" ? "admin" : "member";`: The role travels with the person; owner never reaches here.
- `return outcome === "left-source"`: Say what actually happened: they were already on the destination, so this removed them from the source and left their role there untouched. Reporting it as a move would hide that.

## team-settings.tsx

### `TeamSettingsPage`

Team settings: rename, retype, move, ownership, archive, delete — and the organization's own team kinds, since a kind is a row an administrator can add, not a constant.

Every write here needs org.admin (the route guard); the copy says what each action changes so the reader is not left to infer it: renaming changes the path, retyping changes a badge, moving changes what totals a team counts toward, archiving hides, deleting removes roles and refuses attributed keys.

### `GeneralForm`

Name, description and kind. Keyed by the team's current values from the page, so a save that lands re-mounts it with the fresh row instead of an effect copying props into state.

### `TeamKindsSection`

The organization's team kinds: the system three plus its own labels.

## team-structure.tsx

The structure controls of People: the kind badge, the path line, the parent picker, and the two dialogs that change where a team sits.

Both dialogs say what a change does and does not do before the button: a move changes which totals a team counts toward from the next request on and nothing about its keys, members or history; a kind is a label. That is the whole reason the dialogs exist rather than an inline select.

### `TeamKindBadge`

Colour a kind by its system key; custom kinds get the outline.

### `TeamPath`

"Acme / Engineering / Platform" with the last segment emphasised.

### `teamCountsLine`

One line under a team name: direct, total and sub-team counts.

### `ParentPickerProps.allowed`

Ids that may be chosen; anything else is shown disabled. The top level is always allowed.

### `ParentPicker`

A searchable, indented list of the organization's teams with the root on top.

### `KindCards`

Radio cards for the kinds.

### `NewTeamDialogProps.initialParentId`

Pre-selected parent (Add sub-team), or null for the top level.

### `NewTeamDialog`

Create a team anywhere in the structure.

- `const ownerId = chosenOwner ?? (currentUserId ? String(currentUserId) : "");`: The caller until someone else is chosen; the roster may arrive after opening.

Callers mount this dialog when it opens and unmount it when it closes, so every opening starts from the props above; there is no reset to do.

### `MoveTeamDialog`

Re-parent a team and its whole subtree.

## teams-sort.ts

Ordering for the People > Teams table.

Pure on purpose: the comparison, the URL round-trip and the fallback all decide what an administrator sees, and each is far easier to pin down here than through a rendered table.

DEFAULT IS USAGE, HIGHEST FIRST. The question this table answers first is "where is the spend going", so the costliest team leads. Alphabetical order buries it — and the API returns teams in its own order, which answers nothing.

### `USAGE_KEYS`

Usage-derived keys mean nothing without usage authority.

### `ADVANCED_KEYS`

Only shown in Advanced, so only selectable there.

### `NO_USAGE_SORT`

What "default" means when usage figures are unavailable.

### `initialDirection`

The direction a column starts in when first clicked: money and counts high-first, names A→Z.

### `effectiveSort`

Which sort is actually in force.

A URL can name a column the caller cannot see — a shared link from an administrator with usage authority, or one written while Advanced was on. Rather than rendering rows in an order the headers cannot explain, those fall back to the sort that IS available.

### `readSort`

Read the sort out of the URL, falling back to the default for anything unrecognised.

### `sortSearch`

The URL patch for a sort, omitting the default so a plain link stays clean — the same reason `range=7d` is left out.

### `nextSort`

Clicking the active column flips it; clicking another starts it in its natural direction.

### `unitCostOf`

Cost per request, or null when the team made none — never a divide by zero.

### `sortTeams`

Order the teams.

A team with no usage row sorts LAST in both directions rather than being treated as zero. "We have no figure for this team" and "this team spent nothing" are different statements, and ascending order would otherwise open with a block of unknowns pretending to be the cheapest.

Name is the tie-break throughout, so equal values — very common before any usage lands, when every team is null — do not shuffle between renders.

## teams-table.tsx

The Teams table of People: one row per team, and a keyboard-operable + / − disclosure that opens the team's COMPLETE roster under it using the same columns. Several teams stay open at once; the open set is in the URL, so it survives period changes and detail/back navigation.

Two views of the same rows:

```text
Structure — teams nested under their parents with indentation, a kind
  badge, and a TOTAL column that folds every descendant's usage into its
  ancestors. Opening a node with sub-teams shows the sub-teams first, then
  the node's own roster.
Flat list — every team on one level with Type and Path columns; the
  previous sortable table.
```

Membership and usage are loaded independently: a member with no requests stays on the roster with a zero, and a caller without usage authority sees the full roster with "Usage restricted". Usage under a team is the usage ATTRIBUTED to that team, not the person's organization-wide total; a total INCLUDING sub-teams is a read-time sum and never moves a row.

### `ROSTER_DONUT_SIZE`

Both the roster donut's height and the width of the box it is measured in.

### `TeamsTableProps.rows`

Structure: the visible rows in reading order. Flat: every team in sort order (depth 0).

### `TeamsTableProps.totals`

Own usage plus every descendant's, per team id (structure view).

### `TeamsTableProps.rosterSourceFor`

The analytics source that answers "usage attributed to this team", or null when restricted.

### `TeamsTableProps.membership`

Present only for an organization administrator; absent makes the table read-only.

### `TeamsTableProps.sort`

The order the rows are already in — the table does not sort, it reports.

### `TeamsTableProps.onSortChange`

Absent leaves the headers inert, which is what a caller without a URL to write wants.

### `TeamsTableProps.onAction`

The ⋯ menu on a team row; present only for an administrator.

### `totalFigures`

Total column figures: the fold for structure, the team's own row for flat.

### `TeamsTable`

- `const [dropTarget, setDropTarget] = useState<number | null>(null);`: A team row accepts a member dropped from another team's roster. Tracked by id rather than a boolean because dragover fires on the row being entered while dragleave fires on the one being left, often in that order.
- `const items = useMemo(() => {`: Rosters open AFTER a node's visible sub-teams: walk the rows and flush a node's roster when the next row is no deeper than the node.
- `<p className="text-xs text-muted-foreground">`: Drag is a pointer shortcut for what "Move to…" already does, so it

  ```text
  is described rather than required.
  ```
- `{canViewUsage ? (`: Usage columns only sort when the caller may see figures; without

  ```text
  authority every value is "Restricted" and an order over them would
  be an order over nothing.
  ```
- `if (!e.dataTransfer.types.includes(MEMBER_DRAG_TYPE)) return;`: preventDefault is what marks a row as a valid drop target; without it the browser refuses the drop silently.
- `const from = manage.getDragging();`: Read through the ref: state is not committed yet on the first dragover after dragstart.
- `if (e.relatedTarget instanceof Node && e.currentTarget.contains(e.relatedTarget)) return;`: dragleave bubbles from the row's own cells, so crossing a \<td> boundary inside the row fires it. Clearing there makes the highlight flicker as the pointer moves along the row; only a leave that truly exits the row counts.
- `<span aria-hidden className="pointer-events-none absolute inset-y-0 border-l border-dashed border-border" s...`: The indent guide: one dashed line per level, so a reader can follow a sub-team back to its parent by eye.

### `TeamRoster`

- `const memberLabelFor = useCallback((_dimension: BreakdownDimension, key: string) => {`: The breakdown keys members by user id. A key whose owner has left the team still carries its usage here, so an unknown id gets a placeholder rather than being hidden.
- `<div className="flex flex-wrap items-center gap-4">`: The donut leads, before the caption: this cell spans every column,

  ```text
  and the roster is widest in Advanced mode, so anything pushed to
  the far end of the row sits outside the horizontal scroll and is
  never seen.
  ```
- `<div className="shrink-0" style={{ width: ROSTER_DONUT_SIZE }}>`: The whole breakdown, not just the rows below: a team keeps the usage of keys whose owners have left, and dropping those slices would stop the ring adding up to the team's own cost. The centre is that cost, so each slice reads as the same share the member's row shows. The fixed width is load-bearing: `size` is the donut's height only, and the ring measures this box, which a flex row would otherwise shrink to nothing.
- `const owner = isTeamOwner(team, member.user_id);`: The owner cannot be moved out of their own team — the backend refuses the removal half — so their row is not a drag source.
