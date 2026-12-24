# qa/tests

## _api.ts

Shared, deterministic helpers for the API side of the flows. No model, no browser: plain fetch against the gateway the SPA calls. Self-contained on purpose: the e2e-runner specs import it, and must not pull in the Playwright fixtures module (and its import-time URL derivation) with it.

### `credentialVar`

The variable a credential is read from: the bare name, or under E2E_CREDENTIAL_SCOPE=STAG `E2E_STAG_<rest>` and nothing else. Mirrors fixtures.ts credentialVar.

### `apiUrl`

The gateway origin: E2E_API_URL, or derived from the web origin the same way the Playwright fixtures do (fixtures.ts deriveApiOrigin): the local compose stack publishes the gateway on 8080 and `<env>.example.com` is fronted by `api-<env>.example.com`; anything else needs E2E_API_URL.

### `ownerBearer`

A bearer for the owner. E2E_API_KEY when the environment provides one (the dev sandbox); otherwise the deployment's preview login, which only a local preview stack answers. Fails loudly, naming what to provision, instead of letting every flow fail with a login timeout that reads like the product being down.

## api-key-lifecycle.e2e.ts

Flow: API key lifecycle (qa/flows/03-api-key-lifecycle.md)

An API flow: no browser beyond the gateway origin, no model. The plan's five scenarios, with the revoke in `finally` — opened before the first check on the minted key — so nothing usable is left behind even when an assertion fails.

### `API key lifecycle: mint, listed, authenticates, revoke, refused`

- `const body = (await created.json().catch(() => ({}))) as { id?: string };`: Capture the id BEFORE any check: a 201 whose body fails a check below is still a live sk_live_ key, and the finally must be able to revoke it. A non-JSON body (a proxy's HTML 502, a plain-text 4xx) parses to {} so the status assertion below reports the failure instead of a SyntaxError.
- `const minted = expect(body).toMatchSchema(Key);`: 1 mint: 201, active, sk_live_
- `expect(asKey.status, 'identity via the key').toBe(200);`: 3 authenticates as its owner
- `expect(viaHeader.status, 'GET /v1/models via x-api-key').toBe(200);`: …and through the x-api-key header

## auth.setup.e2e.ts

### `owner session from a bearer`

Signs in the way seed.spec.ts does today: a bearer (API key on dev, the preview login on a local stack) is seeded as the SPA's own persisted session, so no password is typed and screenshots stay available to every flow that restores this session.

- `const me = await whoami(bearer);`: refuse to run blind, as the DoD requires
- `await browser.addInitScript(`: The shape the SPA's zustand `persist` middleware writes under `auth-storage`. A drift there shows up here as the app landing on /login.

## fixtures.ts

Shared plumbing for the Tokevo QA flows.

Everything a flow needs to know about WHERE it runs is here, read from the environment a developer or CI sets:

```text
QA_BASE_URL / PLAYWRIGHT_BASE_URL  the web app's origin
E2E_API_URL                        the gateway origin the SPA calls; derived
                                   from the web origin when unset
                                   (dev.example.com → api-dev.example.com,
                                   localhost:3001 → localhost:8080)
E2E_API_KEY                        an inference key minted by an organization
                                   OWNER: a credential for environments where
                                   the identity provider is not reachable
E2E_USER_EMAIL / E2E_USER_PASSWORD an owner login for the real SSO ceremony,
                                   usable where Keycloak is reachable
E2E_MEMBER_API_KEY, or
E2E_MEMBER_EMAIL / E2E_MEMBER_PASSWORD
                                   the same, for a plain member of the SAME
                                   organization; unlocks the member row of the
                                   RBAC flow
E2E_AGENT_API_KEY                  a key of an existing agent (service account)
                                   in that organization; the inference flow
                                   calls models as it
E2E_INFERENCE_MODEL                the catalog model the inference flow calls;
                                   a cheap one the deployment actually serves
E2E_CREDENTIAL_SCOPE               names the environment's credential set:
                                   with `STAG`, every credential above is read
                                   ONLY as E2E_STAG_<rest> (E2E_STAG_API_KEY,
                                   E2E_STAG_MEMBER_API_KEY, …), so one set of
                                   secrets cannot leak into another environment.
```

Three ways to be signed in, decided once in seed.spec.ts:

```text
preview   the deployment's auth runs in preview mode (a local compose stack
          with PREVIEW_AUTH_MODE=local). POST /auth/preview-login mints a session
          for dev@tokevo.local, an owner; no credentials.
password  a real deployment whose identity provider this machine can reach.
          The session comes from the SSO login form, and API calls carry the
          session's bearer.
api_key   a real deployment whose identity provider this machine cannot
          reach (a sandbox against dev). The key is seeded as the SPA's
          session — the gateway accepts it as a bearer on every route the
          SPA calls — and API calls carry it too.
```

Roles without a way to sign in are reported as skipped, never as passed.

### `deriveApiOrigin`

The gateway origin for a web origin, when E2E_API_URL does not say. Local stacks publish the gateway on :8080; deployments follow the `<env>.example.com` → `api-<env>.example.com` convention. Anything else must be named explicitly — a guess here would send every API call to the wrong backend and every flow would read as the product being down.

### `isLocalTarget`

Whether a URL points at a local development target (loopback, \*.localhost), where a self-signed certificate is normal. Everywhere else TLS is verified: real credentials cross the wire, and skipping validation would hand a login to any interposed endpoint.

### `Role`

The two standings the flows distinguish. Other fixture journeys also cover billing_admin and personal accounts.

### `forcedAuthMode`

E2E_AUTH_MODE forces the sign-in method instead of detecting it, so a developer can run the suite the way a sandbox will — `api_key` against a local preview stack, with a locally minted key — before provisioning the real secret. Anything else is rejected by the seed.

### `RUN_ID`

Unique per process, so anything the suite leaves behind names the run that made it.

### `Persona`

A signed-in role as the deployment sees it: GET /v1/me/identity plus its org role.

### `Persona.authMethod`

`jwt` or `api_key` — what the gateway reports for this session's credential.

### `Persona.orgRole`

The role GET /v1/me/organizations reports in the organization the flows act in.

### `SuiteState`

Written by seed.spec.ts; read by everything else.

### `SuiteState.mode`

How the suite signed in.

### `SuiteState.deploymentAuth`

How the DEPLOYMENT authenticates (GET /v1/auth-config). Distinct from `mode`: with E2E_AUTH_MODE=api_key against a preview stack the suite holds a key while the app still signs every visitor in by itself, and the unauthenticated-visitor scenarios must key off the deployment, not the suite.

### `SuiteState.roles`

Roles a session exists for.

### `SuiteState.org`

The organization the flows act in: its public id (org_…), numeric id and name.

### `credentialVar`

The variable a credential is read from. Unscoped, the name itself; under E2E_CREDENTIAL_SCOPE=STAG, `E2E_API_KEY` is read as `E2E_STAG_API_KEY` and nothing else — no fallback to the bare name, because a fallback is exactly how one environment's key would end up driving another environment.

### `credential`

A credential's value, trimmed; null when unset or blank.

### `SpaSession`

What the SPA's zustand `persist` middleware writes under `auth-storage` (stores/auth-store.ts).

### `seedSpaSession`

Seed a session the way the SPA itself stores one, so the next navigation finds the store hydrated and authenticated. Shape mirrors auth-store.ts; a drift there shows up here as the login flow landing on /login.

### `decodeJwt`

Read the claims of a JWT (no verification — a test helper).

### `idpReachable`

Whether the identity provider a deployment names is reachable from HERE. a deployment's Keycloak may resolve to a private address, so a sandbox outside that network must not attempt the SSO ceremony there: it would time out in the browser and read as the product being down.

### `loginWithPassword`

Sign in through the real SSO ceremony. The SPA sends the browser straight to Keycloak with `kc_idp_hint=google` and `prompt=select_account`, so a human goes login → Google → back without seeing Keycloak. A password login needs Keycloak's own form, which that hint skips, so the authorization request is rewritten in flight to drop both parameters. Nothing else changes — PKCE state and redirect_uri are the SPA's — and Keycloak renders the page a user without the hint would get: the username/password form beside the provider buttons.

- `const origin = new URL(BASE_URL).origin;`: Back on the app, signed in: the callback route exchanges the code and navigates away from /auth/callback and /login once the store says so.

### `waitForSpaToken`

Wait for the SPA to hold an access token. The post-login redirect lands before the store has finished writing it; a storage snapshot taken on arrival would capture a session with no token, and every later API call would fail as unauthorized.

### `bearerFor`

The bearer the SPA itself would send for this role's session.

### `apiFor`

An API client speaking as the role, at the gateway the SPA uses.

### `anonymousApi`

An API client with no credential at all.

### `apiWithBearer`

An API client presenting an arbitrary bearer (an API key under test, say).

### `watchServerErrors`

Record every server error the gateway answers while a page is driven. A page that renders is not a pass: the SPA falls back to a second endpoint when the first 500s, so the screen looks healthy while the network is full of errors. The recorded list is the finding.

One answer is not a failure: a 503 whose body says an optional capability is switched off by configuration (see CONFIGURED_OFF). The page is built to show that state, so it is recorded as a test annotation, never dropped silently. Read the result through `settle()`, which waits for those bodies.

- `}`: Outside a running test there is nowhere to record it.

### `CONFIGURED_OFF`

503 answers that name a configuration choice rather than a fault: the deployment or the organization has not set an optional capability up. Each entry is a `code` plus the exact error prefixes that mean "not configured"; the same code with any other message (a real outage) still fails the page.

- `summaries_unavailable: ['prompt summaries are not configured', 'no summary model is selected for this organ...`: Insights prompt summaries (core usage handler): no generator on this deployment, or no summary model picked for the organization.

### `Identity`

The shapes the flows read. Kept minimal on purpose: a flow asserts the fields it needs, not the whole contract.

## identity.ts

### `effectiveOrganizationID`

A key's nonzero binding wins; sessions can resolve only an active default.

## judgment.e2e.ts

### `the Home page reads as a signed-in workspace`

A judgment needs a live model every run and cannot replay. Tagged so the deterministic replay excludes it (--exclude-tag judgment); a trusted repository's nightly judgment run picks it up with a model key.

## organization-console.e2e.ts

Flow: organization console (qa/flows/02-organization-console.md)

### `PAGES`

The retired admin paths and where they land today, with the heading that proves the page rendered. Locator-only: no model, ever.

### `Organization console`

- `test('an owner reaches People from the navigation', async ({ app, browser, screen }) => {`: This journey used to be a plain-language goal replayed from a recorded agent cache. The cache was removed from the repository (a recording needs a live model, which a fresh checkout does not have), so a strict replay could only fail with REPLAY_STALE. The journey is the same click, driven by the navigation rail's own locator, so it needs no model and no cache. The model-judged check of the Home page stays in judgment.e2e.ts.
