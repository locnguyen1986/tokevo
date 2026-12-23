# tokevo-web/src/components/analytics

## analytics-page.tsx

The ONE usage-analytics page of the customer app. It renders the shared @tokevo/analytics workspace at three scope levels — the caller, a team, the active organization — and keeps every control in the URL, so a drilled-in view is a link.

Scope and entity ride the search params next to the workspace's own state:

```text
/analytics?scope=me
/analytics?scope=team&team=3
/analytics?scope=org&member=7&model=gpt-4o
```

`team` doubles as the org view's team filter and the team view's entity, on purpose: switching an org view drilled into a team over to the Team scope keeps looking at that team.

Numbers stay numbers so the router writes `team=1` rather than the JSON-quoted `team=%221%22` it uses to preserve a string's type; every reader below stringifies.

### `tidySearch`

The router serialises a numeric-looking STRING with JSON quotes (`team=%221%22`) to keep its type; ids are read back as strings either way, so hand them over as numbers and the URL stays `team=1`.

### `asStrings`

The search record as strings, for everything that reads it.

### `AnalyticsPage`

- `const isOrgAdmin = useOrgPermission(`: The org-admin surface is gated by org.usage_limits.manage AT the active org (R9: permissions, never role names — a billing administrator holds it too). useOrgPermission fails closed until the snapshot is in, so wait for it before choosing a surface. The sidebar's access loader fetches the snapshot; this page renders that sidebar.
- `const rbacChecked = usePlatformRbacStore((s) => s.lastCheckedAt !== null);`: The store stamps lastCheckedAt on BOTH outcomes (its TTL needs that), so a USABLE snapshot is one that both ran and did not error. A failed one is not "member" — it is unknown, and choosing a surface on it would silently demote an admin to the member view. So the org and team scopes wait for a usable snapshot, and a failed one shows a banner with a retry instead.
- `const identity = useMemo(`: One principal's cached answers must never surface for another: sign-in, org switch and impersonation all change this pair, and each drops the cache (in a layout effect, before the panels below subscribe and fetch).
- `const [probeError, setProbeError] = useState(false);`: Members may read the organization aggregate unless the organization has opted OUT of member usage transparency (a per-organization feature, on by default, that a platform operator clears); where it is cleared the server answers 403. Probe once so the Organization scope is offered only where it answers. Admins skip the probe: their surface is gated by permission, not by the switch.
- `if (!rosterReady || isOrgAdmin) return;`: Wait for the roster: before it loads every caller looks like a member, and admins would pay for a probe whose answer they never use.
- `const [teamState, setTeamState] = useState<{`: Teams for the picker: admins see the org's teams, members their own. The roster is stored WITH the identity it was loaded for and read only while that identity is current, so an org switch or an impersonation never shows the previous principal's team names or builds a source from a stale team.
- `const members =`: The server labels a member by display name, else the local part of whatever address it holds, so an account provisioned without a name reads as "do" rather than "Member 193934". This used to patch that up for the CALLER's row alone by substituting their full email — which would now make the signed-in user the one full address in an otherwise consistent list.
- `const memberLabels = useMemo(`: Minimal spending-target identities are available to usage administrators, including delegated billing admins, without reading the member directory. Unlike usage breakdown labels, these also cover members with no activity.
- `const agentDirectory = useOrgAgentDirectory(activeOrg?.id, isOrgAdmin && contextMatches);`: The organization's agents by backing principal: an agent is not a member (no spending target names it), so its leaderboard row is named here and opens the agent rather than a member page.
- `const mergeFor = (apply: (labels: Map<string, KeyLabelEntry>) => void, allowFresh: boolean) =>`: A write for THIS identity only: a response that lands after the user switched identity must not resurrect the previous principal's slot.
- `for (let start = 0; start < unknown.length; start += 200) {`: The endpoint takes at most 200 ids per request; a wider breakdown is resolved in as many requests as it needs rather than left half-named.
- `mergeFor((labels) => {`: Forget the in-flight marks so the next view can retry.
- `useEffect(() => {`: A legacy redirect or an old bookmark may ask for the organization scope a member does not have (the organization has opted out of member usage transparency). Land them on their own usage instead of a notice; the decision itself lives in shouldFallBackToOwnUsage, where it is tested.
- `const baseSource: AnalyticsSource | null = useMemo(() => {`: Org and team sources depend on the caller's role, so neither is built before the roster answers: a first render that assumed "member" would fire four requests at the member surface and then throw them away.
- `breakdown: async (query, by, options, signal) => {`: On the personal view every API-key breakdown that lands names the keys it shows, so their labels are fetched for exactly those ids (see resolveKeyLabels). The lookup answers only the caller's own keys, so the org and team views — whose rows are mostly other members' keys — never ask, exactly as before this labeler existed.
- `if (effectiveScope === "team" && selectedTeam && !next.team)`: In the team scope the team is the entity, not a filter; keep it.
- `for (const k of ["range", "start", "end", "granularity", "metric", "tab"]) {`: Range and metric travel across scopes; filters do not (each level has its own vocabulary and the workspace would drop the rest anyway).
- `const byok = useByokAccess();`: Credential source (BYOK): who served the organization's requests and what reached its credit. Offered on the organization scope only, where the organization switched `byok` on and the caller may read the split (org.admin or org.billing.view at the active organization).
- `const agent = agentDirectory.get(id);`: An agent opens its own page; one the directory no longer lists (deleted) falls back to the member view of its usage.

### `KeyLabelEntry`

The caller's own keys label the API-key dimension. Names are resolved LAZILY, for the ids a breakdown actually shows, in one small request per unseen batch — never by downloading the caller's whole inventory, which on a production account runs to thousands of expired CLI keys. Labels are stored WITH the identity they were fetched for and used only while that identity is current, so one principal's key names never label another's rows — without a synchronous reset inside an effect.

Each id is "pending" while its request is in flight (so two breakdowns that land together — the Top API keys panel and the breakdown tab — do not fetch it twice), "unknown" when the server did not return it (not the caller's key, or gone), or carries its name — an empty name included.

## member-filter.tsx

### `MemberFilterProps.agents`

The organization's agents, by backing principal: filterable like a member, listed apart.

## scope-redirect.ts

The Analytics page's answer to a URL that asks for the organization scope a member does not have — a legacy redirect (`/usage/*`, `/leaderboard`, `/organization-usage`) or an old bookmark, in an organization that has opted OUT of member usage transparency. The page lands them on their own usage instead of a notice. Pure, so the wiring is testable without the route.

### `ScopeRedirectInput.contextMatches`

The URL names the active organization (or none), so the page's answer applies to it.

### `ScopeRedirectInput.requestedScope`

The scope the URL asked for, if it named one.

### `ScopeRedirectInput.memberOrgAvailable`

The member probe's answer: null while unknown, false when the server said 403.

### `ScopeRedirectInput.memberId`

A member drill-down page pins the org scope itself and is not redirected.

### `shouldFallBackToOwnUsage`

True when the page must replace `scope=org` with `scope=me`.
