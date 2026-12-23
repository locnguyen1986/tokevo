# tokevo-admin/src/routes

## __root.tsx

### `RootLayout`

The console renders nothing until SignInGate has an authenticated principal who holds platform-admin standing. There is no anonymous shell and no partially-rendered admin UI: a caller who is not a platform administrator never sees an administrative surface at all.

- `if (isOAuthCallback) {`: The one exception to the rule above, and it is not a weakening of it: the OAuth callback is by definition pre-authentication — it is the request that establishes the session. Rendering it inside the gate would deadlock, because the gate would show a Sign in button on the very page whose job is to finish signing in, and the code would expire unredeemed. The callback renders no admin surface and grants no standing; it only stores tokens, after which the gate below runs its admin check as normal.
- `return (`: The theme provider wraps the gate too: the sign-in screen is the first thing an operator sees and must follow their OS theme like the rest.

## auth.callback.tsx

The console's OAuth landing page.

This route exists because the console is served from its own origin and therefore needs its own callback: the customer app's callback completes the exchange against ITS origin, so a code delivered there can never establish a session here. It renders OUTSIDE SignInGate (see __root.tsx) — gating the page whose job is to finish signing in would deadlock.

Once tokens are stored, SignInGate takes over and decides admin standing; this component deliberately does not, so there is exactly one place in the console that answers "is this caller an administrator".

### `OAuthCallbackPage`

- `const startedRef = useRef(false);`: An authorization code is single-use: a second exchange fails with invalid_grant and would turn a good login into a failure screen. The ref guards the double effect invocation StrictMode performs in development.
- `setError("Authentication failed. Please try signing in again.");`: Raw provider/fetch errors may echo a code, verifier or token.

## guardrails.tsx

### `Route`

Platform → Guardrails: the platform-wide enforcement switch, the detection ruleset and every organization's guardrail counts (never rules or content).

## index.tsx

### `Route`

Organizations is the console's home: under the Platform -> Organization wall it is where a platform operator does most of their work, and where "Impersonate owner" lives.

## organizations.tsx

### `OrganizationsSearch`

?org=\<id>&tab=\<tab> opens that organization's side panel on that tab — the BYOK overview links rows here. Anything else is dropped.

## people.tsx

### `PeopleRoute`

Every People filter lives in the URL: ?org=org_…&team=team_…& subteams=true&org_role=owner,admin&platform_role=admin plus the search box, quick filters, sort, window and page. A filtered view is therefore a link an operator can share, and it survives a reload. validatePeopleSearch drops anything it does not recognise.

## people_.$userId.tsx

The person page is a SIBLING of /people, not a child: the directory route renders a full page rather than an outlet, so nesting would draw the list above the detail. The trailing underscore is TanStack Router's opt-out from that nesting while keeping the /people/:userId path.

## usage.tsx

Platform usage analytics: the shared @tokevo/analytics workspace at the platform level. Every control lives in the URL so a drilled-in view (one organization, one model, a member) is a link an operator can hand over.

Replaces the AdminUsage overview (preset buttons, two summary cards, the by-organization table, three trend charts and the statistics strip): the same figures are here as the KPI tiles, the split-by-organization series and the Organizations breakdown, plus the reliability figures the old page never had. It stops at cross-organization aggregates — no member list, no raw requests — because that is where the Platform -> Organization wall stops platform standing; the legacy internal-email /v1/usage/\* surface stays registered for the CLI while this page reads the RBAC-gated /v1/admin/analytics family.

### `AnalyticsSearch`

Numbers stay numbers so the router writes `org=1` rather than the JSON-quoted `org=%221%22` it uses to preserve a string's type; the view state parser accepts both.

### `PlatformAnalyticsPage`

- `useLayoutEffect(() => {`: A different principal on the same SPA (sign-out, sign-in) must not see the previous operator's cached answers.
