# Repository agent guide

This file governs the whole `locnguyen1986/tokevo` repository and is the only agent entry point at the root. The additional rules in [tokevo-services/AGENTS.md](tokevo-services/AGENTS.md) govern backend work; read applicable nested instructions before editing their subtree. Do not add tool-specific duplicates of this guide (`CLAUDE.md`, `.cursorrules` and similar) at the root.

## Start here

1. [README.md](README.md): what Tokevo is, the two editions and the repository layout.
2. [Architecture overview](tokevo-services/docs/architecture/overview.md): services, request path and boundaries.
3. [ee/README.md](ee/README.md): what belongs to the full version. The root is Tokevo Lite; nothing outside `ee/` may import from `ee/`.
4. To run it: `make -s start ARGS="--preset demo --json"` builds, starts and proves this checkout with no input; `make doctor` diagnoses it. `tokevo up --json` runs the released Tokevo Lite without Docker. The [setup skill](.agents/skills/tokevo-setup/SKILL.md) covers both.
5. For backend work, [the service contract](tokevo-services/AGENTS.md) and [backend documentation](tokevo-services/docs/README.md).

## Product scope

Tokevo is an AI model API router with account/organization management, API keys, provider/model/pricing administration, usage limits/analytics and prepaid billing. Customer/org administration belongs in `tokevo-web`; cross-tenant operations belong in `tokevo-admin`. The one exception is the setup page (`/setup` in `tokevo-web`), where a platform administrator adds the first model provider; it needs `admin.models.manage` in the platform scope, never an organization role. `tokevo-cli` is Rust: it handles authentication, agent launch, usage, configuration, updates and local orchestration.

Keep these distinctions explicit:

- RBAC (`platform` / `org` / `team`), usage limits (`platform` / `organization` / `team` / `user` / `agent`) and money/credit admission are different systems.
- Platform standing does not grant tenant-internal authority. An organization's active context and an API key's bound organization are not interchangeable.
- Personal and shared organizations use the same billing machinery. `is_personal` changes account presentation/provisioning, not the ledger model.
- Claude Pool is a server-side credential source on the normal inference path; clients must not receive pooled secrets.
- Bring your own key (an organization's own provider keys) is metered at the organization's internal price and never charged; its secrets are write-only and are sent only to the template's official endpoint.
- Data capture records are never billing evidence and never grant scope; cost stays on `token_usage`. Request tags (`X-Tokevo-Tag`) are caller-declared labels, never authorization, routing or pricing inputs. Their one admission role is an agent's own tag budgets: only a request on that agent's key, only narrowing what the agent may already spend, never raising it.
- Guardrail events are never billing evidence and never authorization. A policy is chosen by the API key and its bound organization only; no header or tag selects, skips or weakens it. Mask/cloak is the one organization-configured body edit beyond the model id and stream usage.
- Billing deposits, saved cards, receipts, auto top-up, disputes and operator refunds are implemented but configuration-dependent. Do not describe them all as roadmap items or assume they are enabled in every deployment.
- Model/provider access-policy evaluation is not wired into direct inference; only the `tokevo/auto` router filters its candidates through it. Legacy redirects are not separate working features.
- FOCUS export is deferred from the verified product scope; do not describe it as a verified shipped capability. Analytics shows usage costs and settlement status, which must not be equated with wallet debits.

## Working rules

- Trace a change from route/navigation to service client, backend policy, handler/domain and persistence. Update the relevant documentation when user-visible behavior or a boundary changes.
- Preserve caller scope, owner-floor checks, typed permissions, the platform/org wall, key-class restrictions and financial idempotency. UI gates supplement backend authorization.
- Use permission-based UI gates against the active organization, including delegated billing/limit access and member-readable directories. Preserve the fixed role model and custom-role denial. Keep both apps' RBAC stores aligned with auth.
- On organization or identity changes, invalidate scoped state. Billing responses must match the server-asserted acting organization; never display a late response under a different account.
- Keep exact money as decimal strings and backend money types. Use typed billing operations, never ad-hoc writes to financial tables. Distinguish a customer credit refusal from a service outage.
- Preserve frozen API compatibility and raw-body forwarding, including its explicit model-substitution and stream-usage exceptions. Do not add server-side tool execution: model requests are never intercepted to run tools. The standalone `POST /v1/web_search` and `/v1/web_fetch` APIs, which a client calls itself, are the documented exception to raw-body forwarding ([reference](tokevo-services/docs/reference/web-search.md)).
- Use root `packages/ui` for shared primitives/tokens and `packages/analytics` for shared analytics UI. Do not recreate nested `packages/ui` copies.
- Use immutable Zustand updates and specific TypeScript types. Follow the existing route/service/store separation.
- Treat route manifests, migrations and executable configuration as stronger implementation evidence than prose. Check the current tree for the next free number before adding a migration.
- Never include `.env`, `.secrets`, tokens, customer records or real payment data in documentation or examples.
- A documentation walkthrough is read-only against deployed data unless the maintainer authorizes test mutations. Record blocked or unobserved pages and the reviewed revision; do not report a live test based only on source code.
- Preserve unrelated working-tree changes. Do not create commits or push merely because documentation was updated.

## Documentation layout

| Kind of document | Where it goes |
|---|---|
| Running and deploying Tokevo | [docs/](docs/README.md) |
| Billing and the full version | [ee/docs/](ee/README.md) |
| Backend reference and decision records | `tokevo-services/docs/` |
| Per-project setup | that project's `README.md` and `docs/` |
| Customer-facing guide | `tokevo-docs/content/docs/` |

Documents describe the current state. Keep plans, reviews and progress notes in issues and pull requests, not in the tree.

## Validation

Run commands from the repository root unless a command explicitly changes the directory. Choose checks for the area changed; documentation-only changes require link/path, example and diff checks, not a full application rebuild.

| Area | Checks |
|---|---|
| Customer web | `pnpm --filter @tokevo/web exec tsc -b`; `pnpm --filter @tokevo/web test`; lint/build as relevant |
| Platform console | `pnpm --filter @tokevo/admin exec tsc -b`; `pnpm --filter @tokevo/admin test` |
| Go backend | `make -C tokevo-services fmt lint test`; targeted module tests and required migration/DB checks from nested AGENTS |
| Rust CLI | `cargo fmt --manifest-path tokevo-cli/Cargo.toml --check`; `cargo test --manifest-path tokevo-cli/Cargo.toml` |
| Browser QA | Follow [qa/README.md](qa/README.md); tests can create/revoke keys or alter fixtures, so use the intended test environment |
| Onboarding script | `python3 -m unittest discover -s scripts/onboard/tests -p 'test_*.py'`; `bash -n` and `shellcheck -S warning scripts/onboard/e2e.sh`; the real checks are `bash .github/scripts/lite-smoke.sh` (Lite, fresh checkout with no `.env`) and `bash scripts/onboard/e2e.sh` (full version) on a fresh isolated stack |
| Lite bundle and `tokevo up` | `python3 -m unittest discover -s scripts/release/tests -p 'test_*.py'`; `python3 scripts/release/lite-bundle.py <target> --version 0.0.0-dev --out dist` after the web and docs builds in `.github/workflows/lite-bundle.yml`; `bash .github/scripts/up-smoke.sh <tokevo binary> dist` |
| Markdown | Verify relative links/anchors and commands against source; run `git diff --check`; distinguish code-verified from deployment-verified claims |

For every handoff, report what changed, how it was checked and any remaining verification limitation.

## Client integration maintenance

For adding or upgrading launched tools, use the repository
[tool integration skill](.agents/skills/tokevo-tool-integration/SKILL.md).
For attribution, adoption metrics or client activity, use the
[telemetry skill](.agents/skills/tokevo-tool-telemetry/SKILL.md).
These supplement this guide; client labels never establish authorization,
financial usage or proof of local tool execution.
