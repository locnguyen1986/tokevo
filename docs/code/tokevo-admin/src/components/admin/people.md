# tokevo-admin/src/components/admin/people

## people-advanced-filters.tsx

people-advanced-filters.tsx — the People directory's "Advanced" filter row: Organization, Team, Org role, Platform role, Clear all.

Every picker writes through `onChange` into the route's search params; this file holds only transient UI state (an open popover, a draft selection, the org search box). The backend applies every filter in SQL before paginating, so nothing here filters rows itself.

Multi-select (org role, platform role)

### `OrganizationFilter`

- `useEffect(() => {`: The URL carries the org's public id; resolve its name for the button.
- `useEffect(() => {`: Debounced so typing a name does not fire a request per keystroke.

### `TeamFilter`

- `const [loaded, setLoaded] = useState<{ org: string; teams: OrgTeamOption[] | null; failed: boolean } | null...`: Keyed by the organization they belong to, so a stale list is never shown for a newly chosen organization while its own list loads.

### `MultiSelectFilter`

- `onApply(options.map((o) => o.value).filter((v) => draft.includes(v)));`: Keep the options' order so the URL is stable for one choice.

### `PeopleAdvancedFilters`

- `useEffect(() => {`: The Platform role choices come from auth's catalog, not a list compiled into the console, so a role added there shows up here.
- `const extra = splitList(search.platform_role).filter(`: Keep a role that is in the URL selectable even if the catalog read failed, so the operator can still see and clear it.

## people-directory.tsx

people-directory.tsx — the platform People list.

Replaces the five-column table that could only say who existed and when they were created. Every column here answers an operator question: where does this person belong, are they working right now, how often do they come back, what are they running, and is any of it failing.

The row actions (activate / suspend / make platform admin / impersonate) are carried over unchanged; opening a row is the new part.

### `QUICK_FILTERS`

The quick filters.

Every one of these is answerable by core alone, from its own tables, BEFORE pagination. A filter that needed auth's key data could only narrow a page already chosen, which would report wrong totals and skip rows — so "never used a key" is deliberately absent and "never made a request" is here instead. It is also the more useful operational question.

### `search`

The filter state, from the /people route's search params.

### `onSearchChange`

Writes a new filter state back to the URL.

### `PeopleDirectory`

- `const update = useCallback(`: Every filter change goes through here: raise the spinner where the change originates, then write the URL; `load` lowers it. A change that leaves the search as it is (the same org, team or role re-applied) starts no load, so it must not raise the spinner either.
- `const lastQ = useRef(search.q ?? "");`: Keep the box in step when the URL changes underneath it (back button, Clear all), without clobbering what is being typed.
- `useEffect(() => {`: Debounced so typing an email does not fire a query per keystroke.
- `const requestSeq = useRef(0);`: Responses can arrive out of order when filters change quickly; only the latest request may write the table.
- `setError(null);`: Cleared on success rather than at the top of the call: clearing it up front is a synchronous state change inside the effect, which costs an extra render of the whole table for every load.
- `const authFilters = [`: Suspension and platform roles are the authorization service's facts. When it cannot answer, the backend refuses rather than returning an unfiltered page under a filtered heading — so say which filter failed instead of blaming the directory.
- `useEffect(() => {`: The header strip is independent of the page: it always describes the whole platform, so a filtered view still shows what it is a subset of.
- `label: "Accounts",`: A filtered view says what it is a subset of: the platform total stays visible as "of N".

### `RowActions`

The row's ⋮ menu. Radix DropdownMenu, portalled to \<body>: the table sits in an `overflow-x-auto` scroller (which also clips vertically) inside an `overflow-hidden` card, and an absolutely positioned menu inside it was cut off — with a single result the whole menu was hidden. The portal escapes both, `collisionPadding` keeps it inside the viewport and flips it above the trigger near the bottom edge, and Radix supplies Esc, outside click and keyboard navigation.

### `SelectedOrgCell`

The organization cell when the list is narrowed to one organization.

- `const disabled = person.org_disabled ? (`: Listed only with Show disabled; the backend says so per row.

### `PlatformRoleCell`

Direct platform roles from auth. Everyone holds the platform member baseline, so it is shown only when it is all the person has; null means auth did not answer, which is "unknown", not "none".

## person-page.tsx

person-page.tsx — everything the platform knows about one person.

Five tabs over one identity header. The activity timeline is the centre of it: five independent sources (logins, requests, Insights sessions, admin actions, memberships) merged server-side into one descending list, because an investigation is a question about time, not about tables.

Two honesty rules the UI enforces:

- Usage is labelled metered. It is core's own token_usage, the billing authority, and is never blended with client-reported Insights figures.
- A fact auth could not answer renders as a dash, never as zero.

### `PersonPage`

- `const load = useCallback(async () => {`: As in the directory: the effect only lowers `loading`. The window selector raises it, which is where the change originates.
- `if (alive) {`: The keys tab has no core-owned half to fall back on, so an unreachable auth is stated rather than shown as "no keys".

## shared.tsx

shared.tsx — the small presentational pieces the directory list and the person page both use, so a status reads identically in a table row and in a page header.

### `OrgPill`

The organization cell. "Individual" is rendered as a muted pill rather than a named one, because it is the absence of a company rather than the name of an organization — showing the auto-provisioned personal org's generated name here would read as a tenant that does not exist.

### `Sparkline`

A seven-day request sparkline.

Rendered as fixed-width bars with a floor of one pixel so a day with a handful of requests is visibly different from a day with none — the whole point of the column is spotting the day someone stopped.

### `Tile`

A labelled figure for the person page's tile row.

### `Unknown`

The value a column shows when auth could not be reached.

A dash, never a zero: "we could not ask" and "the answer is none" are different facts, and a directory that renders the first as the second is quietly wrong at exactly the moment an operator is investigating.
