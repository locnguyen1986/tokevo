# tokevo-web

## eslint.config.js

ESLint configuration for apps/web This is a React + TypeScript web application

### `typescriptConfig`

- `"@typescript-eslint/no-unused-vars": "off",`: Disabled in favor of `unused-imports/no-unused-vars` which understands the same `_`-prefix convention but coordinates with the import sweep.

### `unusedImportsConfig`

- `"unused-imports/no-unused-imports": "error",`: Auto-removes imports that no symbol references. Safe + auto-fixable by `eslint --fix`. Keeps imports tidy without manual policing.
- `"unused-imports/no-unused-vars": [`: Same intent as @typescript-eslint/no-unused-vars but cooperates with the import sweep. `_`-prefixed args are ignored (function-arg slots that exist for signature compatibility).

## vite.config.ts

https://vite.dev/config/

Dev proxy user ID for local development without auth gateway

Route components load lazily. A route file must export only `Route` and import types with `import type`: any other export, or an import left holding only an inline `type` specifier once the component is split out, pins that code in the entry chunk. Dev deployments still inline every chunk (build options below).

Proxy API calls through Vite to avoid CORS in local dev

Auth-header injecting proxy for local dev (no auth gateway)

Transparent proxies so JWT-auth dev sessions avoid CORS

Some /auth/ paths are pages of this app, not backend endpoints.

Stable asset paths avoid mixed-version 404s during rolling dev deploys.

The payment provider origins the billing screen may navigate to. Comma-separated; empty falls back to the deployment's provider default in billing-service.ts. It is configuration rather than a constant so a provider or region change is an operator edit, not a code change that tempts somebody to remove the check.

Which card-entry adapter this build carries. "real" is Stripe.js; "stub" is the dev/CI adapter that talks to the fake Stripe server and is selected ONLY when the variable is literally "stub" — any other value, including unset, is the real one. The comparison is a constant after replacement, so a production bundle carries no stub code.

Where the stub adapter's fake provider lives. Meaningless to the real adapter; empty by default.

The second fake provider the stub adapter talks to for Airwallex rows.

The currency and the purchase limits are not here: they come from `GET /v1/billing/credits`. A build-time copy would go stale silently.

TOKEVO_CHECKOUT_ORIGINS is here because it is not a display setting. It is the allow-list that stops a checkout redirect from becoming an open redirect out of an authenticated origin, and a value the backend could change at will is exactly what it must not be.

## vitest.config.ts

Standalone Vitest config (kept separate from vite.config.ts so the build pipeline is untouched). Tests run in `node`; a test that needs a browser says so in its first line with `// @vitest-environment jsdom`.

Build-time globals injected by vite's `define` in vite.config.ts. Mirror the ones modules read at import time so importing them under Vitest doesn't throw ReferenceError (e.g. admin-service reads TOKEVO_API_BASE_URL).

The card-entry adapter selection, mirrored as the PRODUCTION default so a test that imports the selector sees what a real build sees. The stub is tested by importing it directly with an injected fetch.

src/routes/\*\*/\*.test.tsx are TanStack route files (paths ending in /test), not Vitest specs — exclude them from test discovery.
