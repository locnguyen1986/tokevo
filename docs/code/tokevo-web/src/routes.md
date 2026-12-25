# tokevo-web/src/routes

## __root.tsx

### `AccessDenied`

Access denied component for unauthorized users

### `RootLayout`

- `const [previewBootstrap, setPreviewBootstrap] = useState<`: Preview bootstrap is a three-state machine, not a boolean, because the login redirect below has to distinguish "still trying" from "gave up". A ref alone could not: it is written synchronously, so the redirect effect in the same pass saw "attempted" and bounced to /login before the session it was waiting for ever arrived.
- `const needsAuthConfig = !isAuthenticated`: The deployment's sign-in configuration only matters to a signed-out visitor (preview self-login, the login redirect) and to the login modal. A signed-in cold load skips both requests; signing out flips the flag and loads it then. getAuthConfig caches, so re-running is free.
- `const isProtectedPath = (path: string) => {`: Check if path requires authentication
- `const publicPrefixes = ["/auth", "/docs"];`: Public paths that don't require any authentication
- `if (path === "/") {`: The homepage renders its own LandingPage for unauthenticated visitors (and the app home for signed-in users), so "/" is public — it must not bounce visitors to /login.
- `"/mcp",`: The MCP consent page (/mcp/authorize): a signed-out visitor signs in and returns with the OAuth query intact.
- `const requiresActiveOrganization = (path: string) => {`: Which paths render an org-scoped surface that assumes an active organization exists. This deliberately diverges from isProtectedPath at "/": the homepage is PUBLIC for the login guard (unauthenticated visitors get the marketing landing page and must not be bounced to /login), but for an authenticated user it renders the org-scoped customer home. A brand-new account with zero organizations (e.g. straight after "Continue with Google", which defaults its post-auth redirect to "/") must therefore still be routed to onboarding rather than stranded on an infinite "Loading your workspace…".
- `useEffect(() => {`: A successful server identity read admits the customer shell. Employer email domains and the retired invited_users role are not tenant authority; every org/team action remains authorized at its own backend boundary.
- `useEffect(() => {`: Redirect unauthenticated users to login for protected pages
- `if (authMode === "preview_local" && previewBootstrap !== "failed") {`: Preview deployments mint the session themselves. Falling through to /login while that is still in flight would race it — and win, since the bootstrap needs a round trip. Only give up once it has actually failed.
- `if (accessRetry === 0 && !hasCompletedBootstrap(accessToken) && organizationState.organizationsLoaded) {`: A bootstrap this identity finished within the memory window (another tab, the previous load, the token this one refreshed) stands in for running it again, as long as the memberships it left are still there or its answer was "not eligible". Zero organizations otherwise, a failed read or an explicit retry still run the full sequence, so a brand-new account is provisioned exactly as before.
- `rememberBootstrap(accessIdentity, accessToken);`: When the sign-in flow ran it for this token, keep that for later loads.
- `...(organizationState.organizationsLoaded && organizationState.lastError === null`: The list fetched just above is the "before" state; re-reading it first would only repeat the same request.
- `const searchParams = new URLSearchParams(location.searchStr);`: Check if modals should be shown via search params
- `if (isInternalPath(redirectUrl)) {`: Return to the page the sign-in started from.
- `if (location.pathname === "/login") {`: Modal login (/?modal=login) - close modal and go to homepage Or /login route without redirect - go to homepage
- `const url = new URL(window.location.href);`: Modal was opened on another page - just close modal, stay on current page
- `const showAccessDenied = isAuthenticated && hasAccess === false;`: Show access denied if user is authenticated but doesn't have access
- `{showAccessDenied ? (`: Show access denied screen if user doesn't have access
- `<div data-testid="root-main-content">`: Main content - always rendered

## account.tsx

### `AccountRoot`

The Account area: the signed-in person's own pages — profile, API keys, preferences — opened from the account menu at the foot of the rail. None of them belongs to the active organization, which is why they are not under the rail's Organization group and their breadcrumb starts at Account.

## activities.tsx

### `Route`

Activities: the Insights sessions list on its own page — every coding session in range, newest activity first, each opening in the side panel. Same gate (org.usage_limits.manage + the organization's `insights` feature), same scopes and URL shape as /insights; see components/insights/insights-page.tsx.

## admin.tsx

### `AdminRoot`

Parent layout route for /admin/\*, which is exactly one area: the Organization surface, scoped to the caller's active organization.

Platform administration is not here. It lives in its own console (tokevo-admin) since the Platform -> Organization wall made platform standing insufficient for org-scoped work.

The frame is the shared AppShell — the same rail, navbar and palette every signed-in route renders — so crossing between /admin and /settings keeps the sidebar state and the page chrome.

## agents.tsx

### `AgentsRoot`

Agents — the organization's own agents (service accounts) and, on a second tab, usage grouped by the agent each person assigned to a personal key. Every signed-in member may open it; creating and changing agents needs org.agents.manage and figures need usage authority, both decided inside the page against the active organization.

## analytics.tsx

The page lives in components/analytics/analytics-page.tsx so this route file exports only `Route` and its component can be code-split; the members route (analytics_.members.$memberId.tsx) renders the same page.

## cli.tsx

### `CliPage`

- `const cli = cliCommandName();`: `tokevo-stag` on staging, `tokevo-dev` on dev, `tokevo` elsewhere: each band binary keeps its own config dir, so the command must match this deployment.

## cli_.authorize.tsx

### `CLI`

The band binary this deployment's users run (`tokevo-stag` on staging, …).

### `CliAuthorizePage`

- `const [teamChoice, setTeamChoice] = useState<number | null>(null);`: null until the approver answers; see TeamChoice in team-attribution.ts.
- `const wakeUrl = (() => {`: The CLI's local wake listener, if one is running. Carries no secrets — it only tells the CLI "stop waiting, poll now".

Not signed in: the root layout's auth guard owns the redirect — /cli\* paths are protected, so it sends the browser to /login?redirect=\<this page with its query string> and brings the user back after Keycloak (or preview) login. We only render the waiting state here.

- `useEffect(() => {`: Signed in with a code: resolve what the user is approving.
- `useEffect(() => {`: The key is minted after this page is gone and its team can never be changed afterwards, so the choice has to be made here. Teams belong to the organization paying for the key — the one chosen above, not the browser's active organization — so the list reloads whenever that changes.

  A team the CLI pre-declared with `--team` arrives on the session and is preselected and locked; the server refuses a disagreement rather than letting this page silently override the command line.
- `if (!cancelled) setTeamsFailed(true);`: A key with no team attribution is still a working key, so a failed team lookup must not block the login it was only decorating — but the approver is told, and can retry, before minting unattributed.
- `const decision = decideTeam(organizationId ? teams : [], teamChoice, teamsFailed);`: One team is not a choice worth asking about; several is — and with several the approver has to answer (a team, or explicitly none) before the key is minted, because the answer can never be changed afterwards. A team the CLI pre-declared is the answer. Teams are only loaded once a payer is chosen.
- `const predeclaredTeam =`: A team the CLI pre-declared with `--team` is an answer in itself: the approver cannot change it here, so it must never hold Approve hostage, and it is sent back verbatim — even when the roster would answer differently — so the server sees agreement, or refuses the CLI's choice by name, rather than a silent substitution made here.
- `const predeclaredMembership: "member" | "not-member" | "unknown" =`: Whether the approver is on the pre-declared team is only known once their teams have loaded; until then (or after a failed lookup) the page must not claim they are not a member.
- `fetch(wakeUrl, { mode: "no-cors" }).catch(() => {});`: Best-effort ping so a CLI on this machine completes instantly instead of on its next poll tick. Never navigate there: the approval may happen on another device (a phone), where the CLI's loopback address is dead — the poll covers those.
- `const teamRefused =`: A team the approver does not belong to is refused with its own code. Reporting that as "the request may have expired" sends the user to re-run a command that will fail again in exactly the same way.
- `{state.session.default_team_id && predeclaredMembership !== "member"`: A pre-declared team the approver is NOT on has no entry of

  ```text
  its own, and a select with no matching option renders
  blank. Naming it is the point: this is the case the
  approval is about to fail on.
  ```

## index.tsx

### `HomePage`

- `if (!isHydrated) {`: Wait for the persisted auth state to rehydrate before deciding what to render, otherwise a signed-in user briefly flashes the landing page.
- `if (isAuthenticated) {`: Signed-in users get the app home; everyone else sees the marketing landing.

## insights.tsx

Insights: the page, its gate and its URL shape are documented in components/insights/insights-page.tsx. It lives there so this route file exports only `Route` and its component can be code-split; /activities (activities.tsx) renders the same page.

## insights_.captures.tsx

### `Route`

/insights/captures — Insights → Captured data: every recorded request of the active organization (org.admin, `data_capture` on). Filters and the open record live in the URL; see components/capture/captures-page.tsx.

### `CapturesRoute`

- `void navigate({ to: "/insights/captures", search: tidySearch(merged), replace: true });`: Record ids and tag lists stay strings; tidySearch only numbers digit-only values.

## insights_.captures_.exports.tsx

### `Route`

/insights/captures/exports — the organization's training-dataset export jobs and their files (org.admin, `data_capture` on).

## insights_.captures_.sessions.tsx

### `Route`

/insights/captures/sessions — captured requests grouped into sessions, with their labels (org.admin, `data_capture` on). A sibling file of insights_.captures.tsx because that route is a page, not a layout.

## insights_.captures_.sessions_.$sessionKey.tsx

### `Route`

/insights/captures/sessions/\<session key>[?record=\<execution id>] — one captured session: tiles, trajectory, labels; a step opens the record drawer.

## insights_.members.$userId.tsx

### `Route`

/insights/members/$userId — one member's Insights: their sessions, what they worked on (summaries, when the organization opted in), their rhythm. Administrator view, through the org-admin surface pinned to the member.

## invites.$token.tsx

### `Guest`

A signed-out person with an invitation. When the link can create the account (ADR-0026) the page is one form; the root route sends everyone else to sign in. `justRegisteredFor` carries the agreement given in that form to the page that follows, so nobody is asked to accept twice.

### `openOrganization`

Runs by itself after an acceptance, unless a selected team is gone: then the person reads that first.

- `else await switchOrganization(preview.organization_id, { retryOnPendingMembership: true, returnTo: "/setup"...`: A membership accepted a moment ago takes a few seconds to arrive everywhere.

## login.tsx

### `LoginRoute`

- `const hasInitiatedOAuthRef = useRef(false);`: Prevents double OAuth redirect in React Strict Mode (effect fires twice in dev)
- `const [authMode, setAuthMode] = useState<string | null>(null);`: null = not resolved yet. The IdP redirect below must not fire until this is known: getAuthConfig() is async, so an "is it preview?" boolean alone still reads false on the first render and loses the race it was meant to prevent.
- `const soleProvider = soleIdentityProvider(methods);`: CLI login: auto-redirect to PKCE OAuth when not authenticated — but only when one identity provider is the deployment's sole sign-in option. With a choice to make (several providers, or the password form) the login dialog renders instead and returns to the CLI callback. Skipped under preview_local: the root layout bootstraps a sandbox session itself, and firing the IdP redirect here would win the race and strand the user at an identity provider the local stack does not use.
- `if (loginType === URL_PARAM_VALUE.CLI) {`: CLI login: redirect to cli-callback page to show the token
- `navigate({ to: isInternalPath(redirectUrl) ? redirectUrl : "/" });`: Only a path of this application: the session never leaves this origin.

## mcp.authorize.tsx

### `Route`

/mcp/authorize — the consent page a standard MCP client (Claude Code, Claude Desktop, Cursor, the Tokevo CLI bridge) opens through auth's OAuth authorize redirect. Outside /admin with minimal chrome, like /cli/authorize. The root layout's guard treats /mcp as protected: a signed-out visitor goes to login and comes back here with the query intact.

### `McpAuthorizeRoute`

- `` return <McpAuthorizeFlow key={`${user.id}:${user.email}:${search}`} userId={user.id} email={user.email} />; ``: A different account (or email) or a different authorization request is a different consent: start over. The old flow's in-flight decision is dropped when it unmounts. The router's search string only keys the flow; the flow parses the browser's raw query, which the router's re-serialized search could alter (a numeric-looking state).

### `McpAuthorizeFlow`

- `const [loaded, setLoaded] = useState<{ organizationId: number; attempt: number; configuration: McpConfigura...`: The last configuration answer, keyed by the organization it is for: a switch shows "checking" until that organization's own answer arrives.
- `const generation = useRef(0);`: Bumped on every organization change: a late configuration or decision for an earlier choice is dropped, never shown under the new one.
- `const mounted = useRef(true);`: False once this flow is replaced (another request or account): a decision still in flight for it must not navigate.
- `const permissionsChecked = usePlatformRbacStore((store) => store.lastCheckedAt !== null);`: This page is entered cold from an MCP client, so it loads the permission snapshot itself; until it has, whether the member may switch MCP on is unknown (never "no"). A failed load fails closed: no inline switch.
- `if (!request || (approve && !organizationId) || pending) return;`: Approval needs the organization the member chose; a denial never does, so Deny works even for a pinned organization they cannot access.
- `const current = useAuth.getState().user;`: The account must not have changed while the request was in flight.
- `if (loadError) return <McpAuthorizeView state={{ kind: "invalid", message: loadError, deny: { pending, erro...`: Approval needs the memberships; a denial does not, so it stays offered while they cannot load.

## organizations.create.tsx

### `submit`

- `await switchOrganization(id, { retryOnPendingMembership: true, returnTo: "/setup" });`: The server asserts the new context before a full reload invalidates every scoped cache. Retrying this step never creates another org.

## people.tsx

### `PeopleRoot`

People: members (with invitations and access for administrators) and teams. The directory is member-readable (org.members.view); usage columns and administration are gated inside the page against the active organization.

## settings.tsx

### `SettingsRoot`

/settings now holds only organization pages that could not move: Billing & credits (its URL is the payment providers' return address), the caller's Budgets & limits and Workload efficiency with its run reports (linked from GitHub check runs). Each is a rail destination of its own under Organization.

The auth gate is a beforeLoad redirect rather than the old in-component effect: an effect renders the page once before bouncing, which flashed account settings at signed-out visitors.
