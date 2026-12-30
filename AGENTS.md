# Agent guide

Rules for the whole `locnguyen1986/tokevo` repository. This is the only agent guide at the root; do not add copies for one tool (`CLAUDE.md`, `.cursorrules` and similar). More specific guides apply inside [tokevo-services](tokevo-services/AGENTS.md) and [ee/services/billing](ee/services/billing/AGENTS.md).

## Overview

Tokevo is a self-hosted AI model router: one API in front of many providers, with accounts, prices, usage, limits and optional prepaid billing. One launcher, Tokevo Lite, runs it all; billing is a switch on it, and its code and the multi-container stack are in `ee/`.

| Path | What it is |
|---|---|
| `tokevo-services/` | Go backend: gateway, core, auth, the Lite launcher and shared types |
| `tokevo-web/`, `tokevo-admin/` | React apps: customer app and platform console |
| `packages/ui/`, `packages/analytics/`, `packages/session/` | Shared components and tokens; shared analytics views; sign-in, session and API client |
| `tokevo-cli/` | The `tokevo` command, in Rust |
| `tokevo-docs/`, `site/` | Customer documentation; the front page |
| `action/` | GitHub Action: a run with a budget, its cost on the pull request |
| `ee/` | Billing service, multi-container stack, payment stand-ins |
| `qa/`, `scripts/`, `infra/` | Browser tests; setup, release and security scripts; the Lite image |

Read [the architecture document](docs/architecture.md) and the [decision records](docs/adr/README.md) before changing a boundary.

## Setup

```bash
make -s start ARGS="--preset demo --json"   # build, start and prove this checkout; asks nothing
make doctor                                 # find out what is wrong
tokevo up --json                            # run the released Tokevo Lite without Docker
tokevo doctor --fix --json                  # check and repair that install
pnpm install                                # web workspaces
```

The [setup skill](.agents/skills/tokevo-setup/SKILL.md) has the whole procedure.

## Boundaries

- Nothing outside `ee/` imports from `ee/`.
- Customer and organization work belongs in `tokevo-web`; platform work belongs in `tokevo-admin`. The one exception is the setup page (`/setup`), where a platform administrator adds a model provider (`admin.models.manage`) and names the command (`admin.settings.manage`). Both are needed at platform scope, never as an organization role.
- Permissions, usage limits and prepaid credit are three different systems. Do not use one to stand in for another.
- A platform role gives no access inside an organization. The active organization and the organization an API key is bound to are different things.
- Personal and shared organizations use the same billing. `is_personal` changes presentation and provisioning only.
- Request bodies are forwarded unchanged except for the model id, stream usage and an organization's own masking policy; the judge of a fusion model also gets the answers to compare ([ADR-0022](docs/adr/0022-fusion-models.md)). Never run a model's tool calls on the server. `/v1/web_search` and `/v1/web_fetch` are separate calls that clients make.
- Provider secrets, pooled or an organization's own, are never returned to a client. An organization's own key goes only to its template's official address, and its use is metered but never charged.
- Tags, telemetry, captured content and guardrail events never grant access and never decide a price. The only exception is a tag budget on an agent's own key, which can only reduce what that agent may spend.

## Conventions

- Follow a change from the page through the service client, permission check, handler, domain and database. Update the document that describes it.
- Interface checks use permissions for the active organization and never replace the backend check. Keep both apps' permission stores in step with auth.
- When the organization or the person changes, drop scoped state. Never show a late answer under another account.
- Money is a decimal string or the backend money type. Move credit only through typed billing operations. A credit refusal is not an outage.
- Use the components and colour tokens in `packages/ui`; CI refuses raw palette classes in new lines.
- Use specific TypeScript types and immutable Zustand updates, and keep the route, service and store layers apart.
- No comments in code, except those a tool reads. What the code cannot say goes in [docs/code](docs/code/README.md), in the page of that directory; read it before changing the code, and change both together.
- The code, route tables and migrations outrank prose. Take the next free migration number from the current tree.
- Never put `.env` files, tokens, customer records or real payment data in the repository.
- Keep changes you did not make. Commit or push only when asked.

## Describing the product

- Deposits, saved cards, receipts, auto top-up, disputes and refunds exist but depend on configuration. Do not call them planned, and do not call them always on.
- Model and provider access policies affect only `tokevo/auto`, not direct requests.
- The FOCUS export follows FOCUS 1.5 and passed the specification's rules in its validator. It was not tested with a FinOps product. Cost in Analytics is not the same as a wallet debit.
- Say what you tested and what you did not. Reading the code is not a live test.

## Documentation

| Kind | Home |
|---|---|
| Architecture and decisions | [docs/architecture.md](docs/architecture.md), [docs/adr/](docs/adr/README.md) |
| Running and deploying | [docs/](docs/README.md) |
| Backend reference | [tokevo-services/docs/](tokevo-services/docs/README.md) |
| Billing and the multi-container stack | [ee/docs/](ee/README.md) |
| One project's setup | that project's `README.md` |
| Notes on the code, by directory | [docs/code/](docs/code/README.md), [ee/docs/code/](ee/docs/code/README.md) |
| Customer guides | `tokevo-docs/content/docs/` |

Documents describe the current state. Plans, reviews and progress notes belong in issues and pull requests.

## Testing

Run what matches your change, from the repository root.

| Area | Commands |
|---|---|
| Go services | `make -C tokevo-services fmt lint test` |
| Customer app | `pnpm --filter @tokevo/web build`; `pnpm --filter @tokevo/web test` |
| Platform console | `pnpm --filter @tokevo/admin build`; `pnpm --filter @tokevo/admin test` |
| CLI | `cargo fmt --manifest-path tokevo-cli/Cargo.toml --check`; `cargo clippy --manifest-path tokevo-cli/Cargo.toml --locked --all-targets -- -D warnings`; `cargo test --manifest-path tokevo-cli/Cargo.toml` |
| Every feature on a real install | `bash qa/install/run.sh <tokevo binary> dist` ([guide](qa/README.md#every-feature-on-a-real-install)); a new part of the API needs a test there |
| Browser | [qa/README.md](qa/README.md). Some suites create and revoke keys, so use a test stack |
| GitHub Action | `python3 -m unittest discover -s action/tests -p 'test_*.py'` |
| Setup scripts | `python3 -m unittest discover -s scripts/onboard/tests -p 'test_*.py'`; `bash .github/scripts/lite-smoke.sh` on a fresh checkout |
| Release bundle | `python3 -m unittest discover -s scripts/release/tests -p 'test_*.py'`; `bash .github/scripts/up-smoke.sh <tokevo binary> dist` |
| Documentation | Links and commands checked against the code; `git diff --check` |

## Pull requests

- Use [Conventional Commits](https://www.conventionalcommits.org/) and the pull request template. One concern per pull request.
- Report what changed, how it was checked and what was not checked.

## Skills

| Task | Skill |
|---|---|
| Install, run or reset Tokevo | [tokevo-setup](.agents/skills/tokevo-setup/SKILL.md) |
| Add or upgrade a coding tool the CLI starts | [tokevo-tool-integration](.agents/skills/tokevo-tool-integration/SKILL.md) |
| Attribution, adoption metrics or client activity | [tokevo-tool-telemetry](.agents/skills/tokevo-tool-telemetry/SKILL.md) |
