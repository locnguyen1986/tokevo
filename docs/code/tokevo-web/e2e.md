# tokevo-web/e2e

## lib.mjs

Shared plumbing for the browser e2e specs (decision D9).

Two browser modes:

```text
E2E_BROWSER=headless  launch the Chromium that ships with the `puppeteer`
                      devDependency (or E2E_CHROME_PATH when set);
E2E_BROWSER=cdp       attach to a Chrome already running with
                      --remote-debugging-port=9222 (E2E_CDP_URL), which is
                      a browser started with remote debugging.
```

Every spec gets a page that records console errors and failed network responses, a screenshot helper, and a session bootstrapped against the gateway's preview login. Nothing here knows about billing.

### `openPage`

openPage creates a page that records what went wrong on it: console errors, uncaught exceptions, failed requests and 4xx/5xx responses. Specs write the record next to their screenshots so a red run explains itself.

### `decodeJwt`

decodeJwt reads the claims (no verification — this is a test helper).

### `previewLogin`

previewLogin mints a session the way the SPA does in preview mode: POST /auth/preview-login on the gateway.

### `bootstrapSession`

bootstrapSession makes `page` an authenticated tab of the web app.

It first lets the SPA's own preview bootstrap run (src/routes/__root.tsx does a preview-login itself when /v1/auth-config says preview_local). If that has not produced a session within a few seconds it seeds the persisted zustand store (`auth-storage`, see src/stores/auth-store.ts) with tokens from the gateway and reloads. Either way the result is the same shape the app writes.

### `waitFor`

waitFor polls an async predicate until it is truthy or the time is up.

### `waitForText`

waitForText waits until the page's text contains `needle`.

### `typeTestId`

- `await page.focus(sel);`: Clear by SELECTING ALL FROM THE FOCUSED ELEMENT, not by triple-clicking: these amount inputs sit inside a wrapper that renders the currency symbol, so a click can land on the wrapper and the selection never covers the field. The old clear silently did nothing and the typed digits were APPENDED — "5" typed into a pre-filled field became "0.000000000005", which the amount validator then refused. The failure surfaced as "the gross is not shown", three steps away from its cause.

### `api`

api calls the gateway as the signed-in user.

### `resetWallet`

resetWallet puts the account back to "auto top-up off, no saved cards".

Every spec drives the SAME wallet — the preview identity's organization — so without this each run inherits the last one's cards. Two saved cards that differ in nothing a person can see ("Visa ending 4242" twice) make the assertions ambiguous, and the failure reads as "the card never appeared" rather than "there were already two of them". Cleaning through the API rather than the UI keeps the setup out of what is under test.

### `addDecimal`

addDecimal adds two decimal strings exactly (test helper, 12 places max).

### `fillStubCard`

fillStubCard types the fake provider's test card into the stub form.

## run.mjs

Runs the billing browser e2e specs (decision D9).

```text
pnpm e2e                      every spec, headless
pnpm e2e billing-nav topup    just those
E2E_BROWSER=cdp pnpm e2e      attach to Chrome on http://127.0.0.1:9222
```

Assumes the billing dev stack is up: web on :3001 built with

```text
TOKEVO_STRIPE_ADAPTER=stub TOKEVO_FAKESTRIPE_URL=http://localhost:12111
TOKEVO_CHECKOUT_ORIGINS=stripe=http://localhost:12111,airwallex=http://localhost:12112 TOKEVO_API_BASE_URL=http://localhost:8080/
```

gateway on :8080 and fakestripe on :12111 (see ee/infra/docker/compose.dev.yml). Override with E2E_WEB_URL / E2E_GATEWAY_URL / E2E_FAKESTRIPE_URL.

Each spec writes screenshots and a record of console/network errors under e2e/out/\<timestamp>/\<spec>/ (E2E_OUT overrides). Exit code is non-zero when any spec fails.

pathToFileURL, not the bare path: on Windows an absolute path starts "D:\…", and the ESM loader reads that leading drive letter as a URL scheme and refuses it. Every spec fails identically and the message names protocol 'd:', which looks nothing like "your import path is fine".

The page may be gone; the record still says why.
