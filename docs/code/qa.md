# qa

## e2e.config.ts

Tokevo's end-to-end suite on tester-army/e2e.

The environment is supplied from outside: set APP_URL (and QA_BASE_URL). No app.command here, so nothing is booted twice. A replay never has a model key; every agent.act replays from a cache recorded first (record:e2e; none is committed) under --strict-cache, and a test that needs a live judgment is tagged `judgment` and excluded from replay.

Registered so the value is redacted from reports, traces and the model prompt even where a test reads it from the environment to sign API requests. Spread conditionally: a static secret must be at least six characters, so an empty value would fail config load in a replay.

### `llm`

Model phases only (recording, explore). Any OpenAI-compatible endpoint — a Tokevo router, Ollama, vLLM, a provider's compatible endpoint — named EXPLICITLY by LLM_BASE_URL: there is no default, and in particular not the production router, which the suite never targets. A replay sets neither variable; with --strict-cache every agent step comes from the recorded cache and the provider is never asked for anything, and a cache miss is a named REPLAY_STALE failure rather than a quiet model call.

## playwright.billing-ux.config.ts

All application/payment responses are synthetic and confined to loopback.

## playwright.config.ts

Tokevo's end-to-end suite.

Run by hand or in CI against the local compose stack or a deployment:

```text
pnpm --filter @tokevo/qa exec playwright install chromium   # once
E2E_API_URL=http://localhost:8080 pnpm --filter @tokevo/qa test
```

The replay sets QA_BASE_URL (and PLAYWRIGHT_BASE_URL) to the environment's base_url; with neither set this targets the local web container on :3001. See tests/fixtures.ts for every other knob (API origin, credentials).

One worker, no retries by default: the flows share one deployment and one login, and a flake here is a finding about the product or the suite, not noise to paper over. The replay counts a pass-on-retry separately ("flaked"), so retries stay visible when CI does turn them on.

Self-signed certificates are tolerated only for local targets; a remote deployment's certificate is verified, since real credentials cross it.

Signs every role in once and saves its storage state; the flows reuse it. Also where the suite refuses to run against a deployment it cannot authenticate to, with a message naming the missing credential.

## playwright.customer-ux.config.ts

Disposable customer-UX journeys (qa/customer-ux/customer-ux.spec.ts).

Deliberately NOT under ./tests, so the QA replay (flows.tests: qa/tests) never collects it: these journeys need the local `tokevo-customer-ux` Compose stack and its seeded fixtures (qa/CUSTOMER_UX.md), which a remote deployment or the QA sandbox does not have. Run it by hand against that stack:

```text
E2E_CUSTOMER_UX=1 QA_BASE_URL=http://localhost:33001 \
  pnpm --filter @tokevo/qa exec playwright test --config playwright.customer-ux.config.ts
```

The spec still self-skips unless E2E_CUSTOMER_UX=1, so a stray invocation is a skip, not a failure.

## playwright.insights.config.ts

Browser regressions with synthetic responses only. No deployed data or seed.

## route-sweep.mjs

Route sweep: open every static route of both front ends as a signed-in user, save a full-page screenshot per route, and record what HTTP status alone cannot show — console errors, failed requests, and permission banners in the page text.

```text
SESSION_TOKEN=<jwt> pnpm --filter @tokevo/qa sweep
```

Seed a SESSION token, not an inference API key. The SPA gates org-scoped pages (billing, org settings) on /v1/me/permissions, and for an API-key principal that map carries no organization scopes, so those pages render a "you cannot view" banner while the API itself would have answered 200. A sweep seeded with a key looks clean by status and is wrong by content; this script flags such pages as BANNER so the mistake is visible in the summary. A platform admin can mint a session for any user with POST /v1/admin/users/impersonate.

Whatever happens mid-run, what was collected is written: a crash on route 30 must not discard the 29 screenshots and records before it.

### `USER`

What the SPA stores under auth-storage. The user block is display-only; the token is what every request carries.

### `ROOT`

Pages are read from the apps' route files, so a new page is swept on the next run. Pages that need an id in the path are not opened, nor are the ones that start a sign-in instead of rendering.

### `sweep`

- `` const onR = r => { const s = r.status(); if (s >= 400) netFails.push(`${s} ${r.request().method()} ${r.url(... ``: Path only — a query string can carry a token or a key id, and this file is shared.
- `const body = await page.locator('body').innerText().catch(() => '');`: Scan the WHOLE body: a banner below the fold is still a banner.
- `authStreak = flag === 'AUTH' ? authStreak + 1 : 0;`: A session token is short-lived. Three routes in a row bouncing to /login means it expired mid-sweep; the rest would be forty identical AUTH rows.

### `flagged`

The sweep is a report, so it exits 0 by default; SWEEP_STRICT=1 makes a flagged route (ERR, BANNER, AUTH, SESSION_EXPIRED) a non-zero exit for CI.

## routes.ts

### `routePath`

A TanStack file route as a URL path: `.` and `/` separate segments, a trailing `_` only un-nests the layout, `index` is the parent path, and a leading `_` is a pathless layout. Returns null for a dynamic route.

### `staticRoutes`

Every page of an app that needs no id, read from its route files. None when the sources are absent.
