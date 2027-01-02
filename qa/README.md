# Tokevo QA

End-to-end flows for Tokevo — login, the organization console, the API-key
lifecycle, the organization RBAC matrix, the account surface and the gateway's
public contract — written as Playwright specs that run against the local compose stack or a
deployment you point them at.

- `flows/` — one plan per flow, in Playwright's planner markdown.
- `tests/` — the specs, and the agent form of two flows (`*.e2e.ts`). `seed.spec.ts` is the setup project: it decides how the
  deployment is signed in to and saves one session per role; `fixtures.ts`
  holds every knob.

## Flows

| # | Plan | Spec | Agent form | Exercises |
| --- | --- | --- | --- | --- |
| 01 | [01-login.md](flows/01-login.md) | `login.spec.ts` |  | the sign-in hand-off, the preview bootstrap, an owner landing in the console |
| 02 | [02-organization-console.md](flows/02-organization-console.md) | `organization-console.spec.ts` | `organization-console.e2e.ts` | every Organization page renders with no 5xx behind it; the retired `general` path redirects |
| 03 | [03-api-key-lifecycle.md](flows/03-api-key-lifecycle.md) | `api-key-lifecycle.spec.ts` | `api-key-lifecycle.e2e.ts` | mint → listed → authenticates as its owner (bearer and `x-api-key`) → revoke → refused |
| 04 | [04-rbac-organization.md](flows/04-rbac-organization.md) | `rbac-organization.spec.ts` |  | owner / member / nobody against `/v1/me/*` and `/v1/admin/active-org/*` |
| 05 | [05-account-surface.md](flows/05-account-surface.md) | `account-surface.spec.ts` |  | every Account page renders with no 5xx behind it |
| 06 | [06-api-smoke.md](flows/06-api-smoke.md) | `api-smoke.spec.ts` |  | `/healthz`, `/v1/version`, `/v1/auth-config` coherence, the model catalog |
| 07 | [07-agents-lifecycle.md](flows/07-agents-lifecycle.md) | `agents-lifecycle.spec.ts` |  | Agents on service accounts: create with a first key, the key works as the agent and is refused on account routes, the member is read-only, disable/enable, delete (mutating; cleans up) |
| 08 | [08-inference.md](flows/08-inference.md) | `inference.spec.ts` |  | the core path: chat completions (plain and streamed), Anthropic Messages (plain and streamed), Responses, `x-api-key`, an agent key calling models, and typed refusals — contract and token accounting, never model wording |
| 09 | [09-model-catalog.md](flows/09-model-catalog.md) | `model-catalog.spec.ts` |  | every text model `GET /v1/models` advertises answers a real completion; the finding lists each one that does not, with the gateway's error |
| 10 | [10-page-sweep.md](flows/10-page-sweep.md) | `page-sweep.spec.ts` |  | every static route of `tokevo-web` renders as the owner with no 5xx, uncaught exception, error screen or bounce to sign-in |
| 11 | [11-edge-security.md](flows/11-edge-security.md) | `edge-security.spec.ts` |  | browser hardening headers on the web app and gateway; CORS never grants a foreign origin credentials |

Flows 03, 04, 06, 08, 09 and 11 are API flows: they drive the same gateway
the SPA uses, with the session the seed establishes (or none, for 11).

## Run locally

Bring the multi-container stack up with preview auth,
with the web image built against the local gateway:

```sh
cd ee/infra/docker
C="docker compose --env-file ../../../tokevo-services/.env -p tokevo -f compose.yml"
API_PUBLIC_URL=http://localhost:8080/ $C --profile web build web
$C --profile api --profile web up -d
```

Then, from the repository root:

```sh
pnpm install --filter @tokevo/qa
pnpm --filter @tokevo/qa exec playwright install chromium   # once
E2E_API_URL=http://localhost:8080 pnpm --filter @tokevo/qa test
```

Auth runs in preview mode there, so the suite signs in through
`/auth/preview-login` as `dev@tokevo.local` (an owner) and needs no credentials. On
a fresh database that login has no organization yet; give it one first, or the seed fails naming
the problem. The member row of the RBAC flow needs a second login: mint an
inference key for a plain member and pass it as `E2E_MEMBER_API_KEY`.

To exercise the sandbox's authentication path locally, provide a locally minted
management key (`E2E_MANAGEMENT_KEY`) and inference key for the owner, an inference key for the
member, and set `E2E_AUTH_MODE=api_key`. Each persona gets its own
browser context, and setup checks that its saved browser credential belongs to
that persona and that both credentials resolve to the same organization.
The Agents lifecycle runs with the owner alone; its separate member-denial test
is explicitly skipped when no plain-member credential is provided. For complete
RBAC coverage, provide the member credential too. Browser artifacts go under
ignored `todos/screenshots/`.

`pnpm --filter @tokevo/qa test:contracts` checks the identity response
shapes used by setup and RBAC through the pinned `tsx` loader, including on
Node 20 without native TypeScript support. A nonzero key-bound `organization_id` wins over
browser selection; a zero or absent ID falls back to the server-resolved
`active_organization_id` for sessions with an implicit default organization.

## Every feature on a real install

`install/run.sh` starts a new Tokevo Lite from a release bundle on its own data, with a scripted provider (`install/provider.ts`) that needs no account and costs nothing. It adds an owner and an invited member, runs the suites in `install/`, then the eleven flows above, then the same install with billing on, and removes everything. CI runs it for every change to the product.

| Suite | Covers |
| --- | --- |
| `inference.spec.ts` | the three APIs, plain and streamed, fallback, fusion, errors, and what a provider may learn about the caller |
| `guardrails.spec.ts` | blocked and allowed tool calls on every API, masking, events, history |
| `capture-rules.spec.ts` | which calls are recorded: rules by model, tag and key, the preview, export filters, and a full storage |
| `langfuse-sync.spec.ts` | copying captured calls to Langfuse: text, person, tokens and cost, figures only, codes, tags, pause, disconnect, and who may connect |
| `langfuse.spec.ts` | importing calls from Langfuse: preview, a rate limit, a repeat, search, session, export of the source, purge, and refused addresses and keys |
| `routing.spec.ts` | `tokevo admin apply`, tiers, rules, escalation, suggestions and evals |
| `spending.spec.ts` | prices, tags, limits that stop a person, keys limited by address, metrics, prompts, what the spending bought, the FOCUS export |
| `projects.spec.ts` | cost by project, requests in two projects, the member view, the weekly summary, the repository tag of `tokevo launch` |
| `insights.spec.ts` | the weekly tabs of Insights with live figures, with and without the Insights feature |
| `runs.spec.ts` | `tokevo run`: every agent of a command in one run, the budget that stops it, its result, and who may list runs |
| `people.spec.ts` | invitations, roles, teams, disabled people, sessions |
| `second-factor.spec.ts` | authenticator codes, recovery codes, their reset, the requirement for platform administrators |
| `cli.spec.ts` | every command's help, `up`, `doctor`, `admin`, `launch`, `connect`, `usage`, outcomes |
| `billing/billing.spec.ts` | the same install with billing on: the wallet, who may see it, and an empty wallet that stops requests |
| `pages.spec.ts` | every page of the app and of the console |
| `contract.spec.ts` | every operation in the OpenAPI documents: refused without a credential, refused to a member where it is administration, and no server error on a read |

```sh
bash qa/install/run.sh <tokevo binary> dist            # everything
bash qa/install/run.sh <tokevo binary> dist routing    # one suite
```

`dist` holds `tokevo-lite-linux-x64.tar.gz` from `scripts/release/lite-bundle.py`. Set `QA_CHROMIUM` to use a browser that is already installed. Stop another Tokevo Lite on this machine first: both use the same internal ports.

`contract.spec.ts` fails when the API gets a part no suite covers: write the test, then name its suite there.

## Suites with synthetic responses

These start their own Vite server on loopback and intercept every API call, so they need no stack, login or
database. Run each with `pnpm --filter @tokevo/qa exec playwright test --config <file>`.

| Config | Covers |
| --- | --- |
| `playwright.login.config.ts` | Login form and onboarding |
| `playwright.insights.config.ts` | Analytics, agents, setup page, budgets, MCP connections |
| `playwright.billing-ux.config.ts` | Billing pages and dialogs |
| `playwright.console-teams.config.ts` | Teams in the platform console |
| `playwright.operations.config.ts` | Incident controls in the platform console |

### Login and onboarding

The login suite checks the homepage and login page across enabled methods, password/code
submissions and mobile layouts. It also checks that the homepage stays light with saved/system dark preferences without changing the preference on other routes. Screenshots stay under ignored `todos/screenshots/login/`.
These checks do not prove real Keycloak credentials, SMTP delivery or OAuth completion.

`login/onboarding.spec.ts` also checks bounded personal-account readiness before
password, email-code and mocked OIDC authentication, restored-session repair,
the personal welcome and shared organization chooser (first sign-in only; a returning user lands in the remembered organization), failed switching,
restricted access, invitation returns and platform-path exclusions. Run it with
`pnpm --filter @tokevo/qa exec playwright test --config playwright.login.config.ts onboarding.spec.ts`.
Synthetic screenshots stay under ignored `todos/screenshots/onboarding/`.
These checks do not verify deployed domain enrollment or membership propagation.

The bootstrap contract behind these cases is in the
[billing subject contract](../ee/docs/billing-subject-contract.md).

### Analytics, agents and setup

The insights suite covers Home and Analytics: role scopes, spending drill-down, request/result evidence, exact amounts,
unavailable states, organization changes, keyboard controls and narrow layouts.
`insights/managed-agents.spec.ts` additionally covers exact-team agent management,
member read-only UI, observed Codex CLI attribution and foreign-organization list
refusal, with screenshots. These use synthetic responses; real auth/store
lifecycle coverage is `TestAgentsOverHTTP` with `TOKEVO_AUTH_TEST_DB_DSN` pointing
only to a disposable Postgres database.
Creation checks cover the customer journey heading, accessible validation and service
errors, and retrying a failed switch without creating a duplicate organization.
`insights/setup.spec.ts` covers the setup page: priced and unpriced models, advanced
providers, invitations with a monthly limit, the member view and the first sign-in.
`insights/budgets-acceptance.spec.ts` checks rolling team-budget remaining/exhausted
states and refuses mismatched-organization or failed-refresh data.

### Billing pages

The [billing suite](billing/billing-ux.spec.ts) starts the customer app on loopback port 3137 with the dev payment adapter and intercepts all API/provider requests with synthetic data. External requests are blocked. No deployed financial records or payment settings are changed. It checks the compact overview, quote review and dialog recovery, card-to-auto-top-up setup, explicit enable/disable, permissions, unavailable history, and narrow layouts in both themes. Real provider redirects, webhooks and financial reconciliation still require the intended disposable billing environment.

## Route sweep (screenshots)

`route-sweep.mjs` is the visual companion to the flows: it opens every static route of
the customer app and the admin console as a signed-in user, saves a full-page
PNG per route, and writes `results.json` with the final URL, console errors,
failed requests and any permission banner found in the page text.

```bash
SESSION_TOKEN=<jwt> OUT_DIR=./sweep-out pnpm --filter @tokevo/qa sweep
```

Seed a **session token**, not an inference API key. Org-gated pages (billing,
organization settings) are gated client-side on `/v1/me/permissions`, and for an
API-key principal that map carries no organization scopes, so those pages render
a "you cannot view" banner while the API would have answered 200. A key-seeded
sweep is clean by HTTP status and wrong by content; the summary marks such
routes `BANNER` so it cannot pass unnoticed. A platform admin can mint a session
for any user with `POST /v1/admin/users/impersonate`. `WEB_URL` and `ADMIN_URL`
default to placeholder dev hosts, so set both. The sweep exits 0 even when it flags pages; `SWEEP_STRICT=1` makes
flagged pages fail it.

## Knobs (`tests/fixtures.ts`)

| Variable | Purpose |
| --- | --- |
| `QA_BASE_URL` / `PLAYWRIGHT_BASE_URL` | the web app's origin; set by the replay from `base_url` |
| `E2E_API_URL` | the gateway origin the SPA calls; derived when unset (`dev.example.com` → `api-dev.example.com`, `localhost:3001` → `localhost:8080`) |
| `E2E_API_KEY` | an inference key minted by an organization **owner**; the sandbox credential for `dev` |
| `E2E_MANAGEMENT_KEY` | a management key of the same owner. The browser signs in with it when set; without it, pages and flows that administer are refused, because an inference key cannot |
| `E2E_USER_EMAIL`, `E2E_USER_PASSWORD` | an owner login for the SSO ceremony, where the identity provider is reachable |
| `E2E_MEMBER_API_KEY`, or `E2E_MEMBER_EMAIL` / `E2E_MEMBER_PASSWORD` | a plain member of the **same** organization; unlocks the denied row of the RBAC matrix |
| `E2E_AUTH_MODE` | `preview`, `password` or `api_key`: force the sign-in method instead of detecting it |
| `E2E_AGENT_API_KEY` | a key of an existing agent in the owner's organization; flow 08 calls models as it (skipped without it) |
| `E2E_INFERENCE_MODEL` | the cheap catalog model flow 08 calls; skipped without it |
| `E2E_CREDENTIAL_SCOPE` | `STAG`: every credential above is read only as `E2E_STAG_<rest>` (`E2E_STAG_API_KEY`, `E2E_STAG_MEMBER_API_KEY`, …), with no fallback to the bare name |

## Complete disposable customer journeys

Use the isolated stack and fixture instructions in
[the local fixture guide](CUSTOMER_UX.md). The opt-in
`customer-ux/customer-ux.spec.ts` (run with `--config playwright.customer-ux.config.ts`, so a default run never collects it) requires the named `tokevo-customer-ux` Compose project,
Atlas/Borealis/personal organizations and seeded teams, plus local credited
fake-provider purchases. It refuses remote origins. It creates disposable
identities/invitations, temporarily stops and restarts only that project's
Mailpit service to test delivery failure, and changes selected fixture organizations.
There are no real email recipients or payment credentials.

```powershell
./qa/scripts/seed-customer-ux.ps1 -OrganizationId 1
$env:QA_BASE_URL = 'http://localhost:33001'
$env:E2E_API_URL = 'http://localhost:38080'
$env:E2E_CUSTOMER_UX = '1'
$uxSessions = Get-Content todos/ux/sessions.json -Raw | ConvertFrom-Json
$env:E2E_MEMBER_SESSION_TOKEN = $uxSessions.member.access_token
pnpm --filter @tokevo/qa typecheck
pnpm --filter @tokevo/qa test
```

`E2E_SESSION_TOKEN` and `E2E_MEMBER_SESSION_TOKEN` can seed actual session
credentials instead of inference keys; this is necessary to verify the scoped
permission maps used by the shell. Keep tokens and Playwright storage/traces
under ignored local paths. The customer fixture suite disables traces because
invitation links and temporary credentials occur in its requests.

The suite distinguishes owner/member/billing administrator/personal navigation,
fixed-role denial fixtures, roster read/write boundaries, checklist persistence,
analytics errors/bookmarks, receipt downloads, invitation recovery, delayed
organization responses, keyboard commands and 320/390px reflow. OAuth ceremony
checks do not apply to preview auth and must be tested separately in an OAuth
test deployment. Human completion-time and comprehension targets require participants.

## The e2e form (`*.e2e.ts`)

Some flows also exist as plain-language agent tests replayed through
[tester-army/e2e](https://github.com/tester-army/e2e): each test states a goal
(`agent.act('open the Organization settings')`) and asserts with locators. The
first recording lands in `qa/.e2e/cache`; later runs replay it with **no model**,
`--strict-cache` (a stale recording is a named failure, never a quiet model call),
`--retries 0` and the `judgment`-tagged tests excluded.

Flows 02 and 03 exist in this form; `judgment.e2e.ts` holds the `judgment`-tagged tests, which neither script runs. No recording is committed: record one
against your own stack first. A strict replay requires every end anchor it
recorded to be on screen, by value (for example the organization's name), so a
recording replayed against an organization with another name is `REPLAY_STALE`,
not a pass.

    pnpm --filter @tokevo/qa record:e2e   # record: a read-write run (misses and stale steps are written to .e2e/cache); needs QA_MODEL and LLM_BASE_URL (an OpenAI-compatible endpoint)
    pnpm --filter @tokevo/qa test:e2e     # replay from the cache: strict, no judgment tests, no model key

`qa/tests/auth.setup.e2e.ts` signs in once and saves the `owner` session under
`qa/.e2e/sessions/`, which holds a live bearer and is gitignored along with
everything else under `.e2e/`, the recording included. `--no-cache` turns the cache off for
reads and writes alike: use it for a live reproduction, not for recording.

## Other guides

- [Isolated customer UX stack](CUSTOMER_UX.md)
- [Insights MCP local acceptance](mcp/README.md)
