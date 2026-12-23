# tokevo-admin — the platform-administrator console

A separate single-page application (`@tokevo/admin`) for platform operators, served from its own
origin.

## Running it

```bash
pnpm --filter @tokevo/admin dev      # :3003, against TOKEVO_API_BASE_URL
pnpm --filter @tokevo/admin test
pnpm --filter @tokevo/admin build  # build, which also checks types
pnpm --filter @tokevo/admin build
```

With the local stack:

```bash
cd ee/infra/docker
docker compose --env-file ../../../tokevo-services/.env -p tokevo \
  -f compose.yml -f compose.preview.yml --profile admin up -d admin
```

The `admin` service listens on `ADMIN_PORT` (default 3003).

## What is here

| Section | Pages |
|---|---|
| Tenants | Organizations (with ownership assignment, transfer and audited impersonate-owner), bring your own key, directory, invites, access control |
| Models | Discovery, providers, provider models, catalogs, pricing, auto router, virtual models |
| Usage | Analytics, usage limits |
| Billing | Wallets, deposits, payment events, refunds and disputes, fee schedules |
| Platform | Status, guardrails, feature flags, platform settings, sign-in methods, audio, traffic limits |

**What is not here:** anything scoped to a single organization. Members and
settings belong to that organization's own admins and live in the customer
app. A platform operator who needs to act inside an organization uses
*Impersonate owner*, which is audited.

## Why it is separate

Platform standing does not grant organization-scoped work (the
[Platform → Organization wall](../tokevo-services/docs/architecture/rbac.md)), so the two
audiences share no surface. A separate application gives three things:

**A smaller attack surface.** The console can list API keys but not create or
revoke them, and it ships no inference client: an administrative surface has
no reason to be able to run inference, and shipping the client would put that
capability into the most privileged bundle in the product.

**Response headers a customer app cannot have.** Its own origin means a strict
CSP (`script-src 'self'`, no `unsafe-eval`), `frame-ancestors 'none'`,
`Referrer-Policy: no-referrer` and `X-Robots-Tag: noindex` apply to the console
without constraining the product. The API is proxied same-origin, so
`connect-src` stays `'self'` and no CORS allowance is needed for this origin.

**A session that only administrators hold.** See below.

## Admin role required to sign in

The customer app signs everyone in and then decides which sections to show.
This console has no partially-admitted state:

1. Authenticate (OIDC, or preview-login on sandbox stacks).
2. Check platform-admin standing — forced, never from cache, so a revoked
   administrator does not keep the console for the life of a TTL. When the check
   itself fails (offline, or the server is restarting) the session is kept and
   the page offers a retry; the console stays closed until the check succeeds.
3. Not an administrator → **sign out** and show a refusal.

The refused caller holds no token against this origin at all. That is the point
of a separate origin: an ordinary user's browser never stores a session for the
console, and never receives its bundle beyond the sign-in screen.

The backend remains the boundary. Every `/v1/admin/*` call is authorized
server-side regardless of what the client decides — this gate is about not
handing an administrative surface, or a session for it, to someone who cannot
use it.

## One session for all tabs

One tab at a time refreshes the session and the others take over the new pair. A
refresh result applies only to the session it started from. Only a 400, 401 or 403
from the refresh endpoint ends the session. If that happens while impersonating an
owner, the operator returns to their own session.

## Shared code

Shared primitives and tokens come from `@tokevo/ui`, and shared usage-analytics UI from `@tokevo/analytics`. Some usage-limits widgets under `src/components/admin/usage-limits/` are still specific to this console; promote anything both apps need into `packages/`.
