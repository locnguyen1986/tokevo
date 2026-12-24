# qa/tests: tests

## account-surface.spec.ts

Flow: account surface (qa/flows/05-account-surface.md)

### `PAGES`

The Account area holds the person's own pages. Budgets & limits is the member's view of the organization's limits (rail: Organization); it stays here because every signed-in person has it.

### `LEGACY`

Old personal addresses land on their Account page; the API keys query and hash ride along so #create-key and #agent-\<id> still open their dialog.

## agents-lifecycle.spec.ts

Flow: Agents on service accounts (qa/flows/07-agents-lifecycle.md)

### `deleteAgent`

- `try {`: Soft assertions mark cleanup failures without replacing an earlier failure.

### `Agents on service accounts`

- `const created = await owner.post('/auth/service-accounts', {`: 1. The owner creates an organization-owned agent with its first key.
- `const asAgent = await apiWithBearer(body.secret);`: 2. The key authenticates as the agent, not as the person who made it.
- `for (const path of ['/auth/api-keys', '/auth/service-accounts']) {`: 3. ...and reaches no account route.
- `` expect((await owner.post(`/auth/service-accounts/${agentId}/disable`)).status()).toBe(200); ``: 5. Disabling refuses the key at once; enabling restores it.
- `` expect((await owner.delete(`/auth/service-accounts/${agentId}`)).status()).toBe(204); ``: 6. Delete revokes the key.

## api-key-lifecycle.spec.ts

Flow: API key lifecycle (qa/flows/03-api-key-lifecycle.md)

### `API key lifecycle`

- `const list = await owner.get('/auth/api-keys');`: 2. Listed, without the secret.
- `const asKey = await apiWithBearer(secret);`: 3. The key authenticates as its owner.
- `` await owner.delete(`/auth/api-keys/${id}`).catch(() => {}); ``: Leave nothing usable behind, even when an assertion above failed.

## api-smoke.spec.ts

Flow: API smoke (qa/flows/06-api-smoke.md)

### `API smoke`

- `const api = await apiFor('owner');`: /v1/version sits behind the internal-access gate ("Access restricted to internal and invited users only" for anonymous callers), so it is read with the owner session.

## edge-security.spec.ts

Flow: Edge security headers and CORS (qa/flows/11-edge-security.md)

What a browser is told about the web app and the gateway before any page logic runs. Reads only: a handful of GETs and OPTIONS preflights.

### `Edge security`

- `` expect(allowOrigin, `${path}: a foreign origin is not echoed back`).not.toBe(FOREIGN_ORIGIN); ``: A bearer API may answer `*` (the browser then sends no cookies); what must never happen is echoing a foreign origin with credentials, which lets any site read responses made with the visitor's cookies.

## inference.spec.ts

Flow: Inference through the gateway (qa/flows/08-inference.md)

The product's core path: a key calls a model and is billed for it. Every assertion is about the CONTRACT — status, shape, token accounting, stream framing — never about what the model wrote, so a run stays deterministic while still calling a real model. Requests are capped at a handful of output tokens on the cheap model E2E_INFERENCE_MODEL names.

### `ownerKey`

- `` test.skip(!key, `no ${credentialVar('E2E_API_KEY')}; the inference flow calls models with the owner's key`); ``: Inference needs a real key: a session JWT from a password login is not an inference credential, and preview tokens are refused by the model routes.

### `expectCompletion`

The assertions every successful chat completion must satisfy, whichever credential asked.

- `` expect(c.model, `${label}: the served model is named`).toBeTruthy(); ``: An upstream stub (a retired model answering "no longer available" as a

  200. arrives with model "model" and zero usage; it is not a completion.

### `sse`

Split a text/event-stream body into its events: `event:` name (if any) and the parsed `data:` payload.

### `Inference through the gateway`

- `expect(r.headers()['x-request-id'], 'the gateway names the request').toBeTruthy();`: The two ids an operator correlates a customer report with.

## login.spec.ts

Flow: login (qa/flows/01-login.md)

### `Login`

- `await page.goto('/admin/organization/settings');`: An organization page behind a permission guard. The old Overview bookmark is not one: it now forwards to Home, which is public and shows a visitor the landing page.
- `await expect(page).toHaveURL(/\/login\?redirect=%2Fadmin%2Forganization%2Fsettings$/);`: The guard carries the requested page as `?redirect=`, so signing in returns the visitor to it rather than to Home.
- `await expect(page.getByRole('link', { name: 'Members' })).toHaveCount(0);`: Nothing from the console leaks to a visitor.
- `const handoff = page.waitForRequest((req) => new URL(req.url()).host === idp, { timeout: 30_000 });`: Only the request matters: from a sandbox the provider is unreachable and the navigation itself would time out, so the hand-off is observed as the browser asking for the provider, not as the provider answering.
- `const apiPath = (suffix: string) => (res: { url(): string }) => new URL(res.url()).pathname.endsWith(suffix);`: The page first draws the Google button alone and adds the password form once both auth reads answer, so the check waits for them: before that, "no password field" would hold whatever the app goes on to render.
- `` const methods = await fetch(`${API_URL}/auth/signin-methods`).then((r) => (r.ok ? r.json() : {})).catch(() ... ``: The app shows a credential form of its own only when the auth service advertises the password method. Judged here, on the app: once the hand-off lands, the page is the provider's, and where the provider is reachable its own sign-in page has password fields.
- `await page.getByRole('button', { name: /^(Continue with current organization|Get started)$/ }).click();`: A fresh browser completes the post-login organization chooser before the modal releases the workspace navigation to accessibility queries.
- `await expect(page.getByRole('link', { name: 'Home', exact: true }).first()).toBeVisible();`: Signed in: the workspace shell is up with its nav groups, and the browser is anywhere but /login. Where it lands is the dispatcher's business (an owner's "/" goes to the console), so only the sign-in is asserted and the landing URL is recorded.
- `await expect(page.locator('#password, input[name="password"]').first()).toBeVisible();`: Still on the credential form, with an error; never back on the app.

### `passwordAdvertised`

The auth service owns the Tokevo-served methods; the sign-in page reads them from it, and so does this check.

## model-catalog.spec.ts

Flow: Every advertised model serves (qa/flows/09-model-catalog.md)

GET /v1/models is a promise to the customer: each id in it is a model they can call. This flow calls each text model once with a few output tokens and holds the answer to the same bar as the inference flow, so an upstream credential that expired, a provider stuck in cooldown or a retired model answering with a canned 200 shows up here — by name — instead of in a customer's first request. Models that do not answer chat completions are listed but not called: image generation (one image costs more than the rest of the sweep together), and embedding, speech, transcription, rerank and moderation models, which would read as false "not served" findings.

### `NOT_CHAT`

Ids of models that do not answer /v1/chat/completions.

### `SWEEP_BUDGET_MS`

The sweep stops calling a minute before the test timeout, so the assertion that lists the broken models always runs.

### `PER_CALL_MS`

A served 16-token reply takes a few seconds; 30 s is generous and bounds a hang.

### `MAX_TOKENS`

Room for a reasoning model's hidden reasoning before its one-word reply; a fraction of a cent per model at the catalog's prices.

### `notServed`

Why a chat completion answer is not a served completion, or null when it is one.

- `` return `200 without reply text (finish_reason ${JSON.stringify(choice?.finish_reason ?? null)}, completion_... ``: finish_reason and the completion tokens tell a reasoning model that spent the whole budget thinking ("length", tokens used) from one that answers nothing at all.

### `Model catalog`

- `const deadline = Date.now() + SWEEP_BUDGET_MS;`: One deadline for the whole sweep, well inside the test timeout, so a few hanging upstreams cannot kill the test before it reports: each call gets at most PER_CALL_MS or what is left, and a model the deadline did not reach is reported as such instead of being lost to a bare timeout.
- `expect(`: The gateway is up as an inference surface when at least one advertised model actually answers a real completion. Individual models go up and down with their upstream credentials and cooldowns, which is an operational concern, not a gateway defect — so the broken ones are reported (the annotations above, and the message here) rather than failing the flow. The failure is reserved for "nothing serves at all".

## organization-console.spec.ts

Flow: organization console (qa/flows/02-organization-console.md)

### `Organization console`

- `const items: Record<string, string> = {`: Workspace: Home → Analytics → People → Agents. Organization: Budgets & limits (the organization's limits for an owner), Billing & credits and Settings. API keys are the owner's own and live in the Account area, not in the rail.
- `await page.waitForLoadState('networkidle').catch(() => {});`: Let the page's data calls settle before judging the network.

## page-sweep.spec.ts

Flow: Every customer page renders (qa/flows/10-page-sweep.md)

Flows 02 and 05 pin the pages a journey depends on, with their headings. This one is the net under them: every static route the web app ships is opened as the owner and must render without a 5xx behind it, an uncaught exception in the page, the router's error screen, or a bounce to /login.

The route list is read from tokevo-web/src/routes at collection time, so a page added to the app is swept on the next run without anyone editing this file. Dynamic routes ($id segments) need an object to point at and are left to the flows that create one; the sign-in, OAuth callback and invitation routes belong to the login flow.

### `EXCLUDED`

Routes another flow owns, or that start a ceremony instead of rendering a page.

### `accountLoginOnly`

Of these gateway paths, the ones that refuse the owner's credential because it is not a person's account login.

### `managementOnly`

Of these gateway paths, the ones a 403 refused because the suite's inference key cannot invoke a management/billing route (`inference_key_on_management_route`). These pages render — they are not bounced — but their data is a management concern, so an inference-key run never exercises it: the page shows a "could not load" banner that is the CORRECT answer for this credential. The sweep records the route as not covered rather than passing it as if the feature worked. A human-session run (E2E_STAG_SESSION_TOKEN) covers these for real.

### `Page sweep`

- `const unauthorized = new Set<string>();`: Some routes (MCP consent and connections) accept only a person's account login and answer an API-key principal 401 "account login required"; the SPA reads that as an expired session and signs out. That is the suite's credential, not the product, so it is recorded. The 401s are noted here and re-asked with the same credential after a bounce: once the SPA has left the page, its responses' bodies are gone.
- `if (loadState().mode === 'api_key') {`: A page whose data is a management/billing concern cannot be exercised by an inference-key session: the gateway answers 403 `inference_key_on_management_route` and the page shows "could not load". That 403 is the correct answer for this credential, so the page is not failed — but it is recorded as NOT COVERED, so a green run is not read as "this console page works". Run the suite with E2E_STAG_SESSION_TOKEN (a human session) to cover it for real.
- `` await expect(page.getByText(/^Something went wrong!?$/), `${route}: the router's error screen`).toHaveCount... ``: TanStack's default error component ("Something went wrong!") is what an uncaught render error leaves on screen.

## rbac-organization.spec.ts

Flow: RBAC on organization routes (qa/flows/04-rbac-organization.md)

## seed.spec.ts

Setup project: decide how this deployment is signed in to, sign each role in once, and save the sessions the flows reuse.

This is also where the suite refuses to run blind. A deployment the suite cannot authenticate to fails HERE, naming the credential to provision, instead of failing every flow with a login timeout that reads like the product being down.

### `whoami`

Who a bearer is, as the gateway sees it.

### `sessionFromTokens`

- `}`: An API key is not a JWT; the identity endpoint says who it is instead.

### `the deployment answers and a sign-in method exists`

- `const shell = await page.goto('/login');`: The web app serves its shell.
- `` const cfg = await getJson<AuthConfig>(`${API_URL}/v1/auth-config`); ``: The gateway says how this deployment authenticates.
- `let mode: AuthMode;`: Pick the mode. Preview needs nothing. Otherwise a password login is preferred where the identity provider is reachable from here, and an API key is the fallback — the only option from a sandbox against dev.
- `const context = await browser.newContext();`: Init scripts and local storage belong to one persona only.
- `if (!tokens?.access_token) continue;`: reported as skipped by the flows that need the role
- `await seedSpaSession(page, sessionFromTokens(tokens, identity));`: Seed the store and load the app once so the saved storage state is exactly what a signed-in browser holds.
- `const owned = await memberships(bearers.owner as string);`: Use the credential's effective organization. An API key stays bound to its organization even when its owner's browser selects another one.
- `for (const role of roles) {`: Every other role must act in the same organization, or cross-tenant answers would read as denials.
