<div align="center">

<picture>
  <source media="(prefers-reduced-motion: reduce)" srcset="./tokevo-services/assets/banner.png" />
  <img src="./tokevo-services/assets/banner.svg" alt="Tokevo: see what your AI work costs, and what it's for. Next to it, the receipt of a factory run: $4.20 of a $5.00 budget, pull request merged." width="100%" />
</picture>

# Tokevo

**See what your AI work costs, and what it's for.**

The open source AI router you host: one endpoint for every model, with spending by person, team and tag, and limits that stop it.

[Website](https://tokevo.dev) · [Quickstart](#quickstart) · [Ways to run it](#ways-to-run-it) · [Documentation](#documentation) · [Contributing](CONTRIBUTING.md)

[![ci](https://github.com/locnguyen1986/tokevo/actions/workflows/ci.yml/badge.svg)](https://github.com/locnguyen1986/tokevo/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

</div>

Point an OpenAI or Anthropic SDK, or a coding agent, at Tokevo and use any model you have configured.
Tokevo picks the provider, forwards the request, records what it cost and who spent it, and stops
requests at the limits you set.

- **See the cost** of each person, team, key, agent, model and tag. Tag requests with a project, and you see what the
  project cost.
- **See what it was for.** Optional [insights](tokevo-docs/content/docs/getting-started/insights.mdx) sum up what each
  team worked on from its coding sessions, and you can report merged pull requests or closed tickets to
  [see what each one cost](tokevo-services/docs/reference/value-outcomes.md).
- **See what it was worth.** The Tokenomics page shows what a result costs with failed work included, what was spent on
  requests that failed or repeated, what prompt caching saved, and what the month will end at. Export it all as a FOCUS 1.5
  file, the open billing format of the FinOps Foundation.
- **Run a software factory with one budget.** `tokevo run --budget 5 -- ./factory.sh` puts every agent it starts into one
  run, with one cost and a stop at the budget ([guide](tokevo-docs/content/docs/getting-started/software-factories.mdx)).
- **Stay in control.** Limits stop requests before the money is gone. Prompts are stored only if you turn that on.

## Quickstart

On Linux or macOS, with nothing else installed:

```bash
curl -fsSL https://raw.githubusercontent.com/locnguyen1986/tokevo/main/tokevo-web/public/install.sh | TOKEVO_SKIP_AUTH=1 bash
tokevo up
```

`tokevo up` downloads Tokevo Lite with its own PostgreSQL from the
[latest release](https://github.com/locnguyen1986/tokevo/releases) (about 90 MB, once), starts it on localhost and
prints a working API key. After the download that takes about a second.

Then open `http://localhost:8080` and sign in with `admin_email` and `admin_password` from
`~/.tokevo/lite/state.json`. The **setup page** takes you from there to a working team:

1. **Name your team**, or skip it if you are alone.
2. **Add your models.** Paste an OpenRouter, OpenAI or Anthropic key, or the address of your own server. Tokevo checks
   every model it offers and fills in the prices it can find. You confirm once. It then tests each model, sets up
   fallback between them and picks the cheapest one that can write Insights. **Advanced** takes any other provider, a
   custom address, extra headers and model IDs typed by hand.
3. **Connect a tool.** Copy one command for Claude Code, Codex or OpenCode. Your first request appears on the page with
   its cost.
4. **Invite people**, with a monthly limit for each.

![The setup page: choosing models, checking their prices and waiting for the first request](tokevo-docs/public/images/guides/set-up-team.jpg)

The page is at `/setup` and stays under **Help > Set up your team**. The same from a terminal, with your key in the
environment:

```bash
export OPENAI_API_KEY=...
tokevo admin provider add --preset openai --auto
```

`--auto` does the same as the page: it adds the current models that answer, at list prices, with fallback and Insights,
and prints everything it did. Add `--dry-run` to see the prices first. `tokevo admin auto` looks for new models later.
Give your own with `--models`, `--price-in` and `--price-out` (USD per 1M tokens).

The customer app is at `http://localhost:8080` and the platform console at `http://localhost:8081`.
`tokevo doctor --fix` finds and repairs what is wrong. `tokevo down` stops everything and keeps the data.

### With Docker

For a server, or to run a checkout. You need Docker with the Compose plugin, `make`, `openssl` and Python 3.10+.

```bash
git clone https://github.com/locnguyen1986/tokevo.git && cd tokevo
make start ADMIN_EMAIL=you@example.com   # the first build takes several minutes
```

`make start` writes `.env` and prints your password, starts Tokevo, registers a demo provider, creates an API
key and proves one metered request. Sign in at `http://localhost:8080` and continue on the setup page as above, or add a
real provider from the terminal:

```bash
export OPENAI_API_KEY=...
make onboard ARGS="--preset openai --models MODEL_ID --price-in USD_PER_1M --price-out USD_PER_1M"
```

The API key is in `.tokevo-onboard/credentials.env`:

```bash
. .tokevo-onboard/credentials.env
curl http://localhost:8080/v1/chat/completions \
  -H "Authorization: Bearer $TOKEVO_API_KEY" -H "Content-Type: application/json" \
  -d '{"model":"YOUR_MODEL_ID","messages":[{"role":"user","content":"Hello!"}]}'
```

If something fails, run `make doctor`. Public addresses, email, Google sign-in and payments are set in `.env`, which explains each ([settings](docs/deployment.md#settings)). Once you have signed in, remove `TOKEVO_LITE_ADMIN_PASSWORD` from `.env` and run `make up` again.
Read the [deployment guide](docs/deployment.md#tokevo-lite) before exposing Tokevo beyond your machine.

### For AI agents

Setup needs no input and no provider account, and is safe to repeat:

```bash
tokevo up --json                            # no Docker; the JSON holds the API key and every URL
make -s start ARGS="--preset demo --json"   # from a checkout, with Docker
```

Both print one JSON document on stdout and progress on stderr. `ok` is `true` when Tokevo is ready; on failure,
`error` says what went wrong and `hint` says what to do. `make` never puts the API key in the
JSON: read `credentials_file`. `tokevo admin` manages providers, models and keys and calls any endpoint. A running
install describes itself at `/llms.txt` and `/openapi.json`. The [setup skill](.agents/skills/tokevo-setup/SKILL.md)
has the whole procedure.

## What it does

| | |
|---|---|
| **Route** | One catalog over many providers. `tokevo/auto` picks a model for each request, and virtual models fall back down a chain you define. |
| **Forward** | OpenAI Chat Completions, OpenAI Responses and Anthropic Messages, streaming included. Bodies pass through unchanged except for the model id and the stream-usage option, unless you turn on masking. |
| **Authorize** | API keys and sign-in, with roles at platform, organization and team level. |
| **Meter** | Tokens and cost for each call, by team, member, key, agent, tag and model. |
| **Limit** | Budgets for organizations, teams, members and agents that stop requests when they run out. |
| **Run** | One budget and one cost for everything a software factory starts, in the terminal or with the [GitHub Action](action/README.md), next to the pull request that came of it. |
| **Protect** | Optional guardrails for secrets, personal data and the tools agents call, and optional request capture into your own storage. |

## Ways to run it

Everyone starts with `tokevo up`, or `make start` for a server with Docker: one program and PostgreSQL. It has routing,
metering, budgets, analytics and guardrails.

| You need | Do this |
|---|---|
| Prepaid credit, wallets and a ledger | `tokevo up --billing`, or `make billing` with Docker. Works on an install you already have, and charges nobody until you [turn it on for an organization](docs/deployment.md#billing) |
| Several copies of a service, Keycloak or the observability stack | The [multi-container stack](ee): `make ee-start` |

Everything is MIT licensed. A hosted version is planned at [tokevo.dev](https://tokevo.dev).

## Repository layout

| Path | What it is |
|---|---|
| [`compose.yml`](compose.yml), [`infra/docker/`](infra/docker) | Tokevo Lite: Compose file and image |
| [`tokevo-services/`](tokevo-services) | Go services: `gateway`, `core`, `auth`, the `lite` launcher and the shared `contract` |
| [`tokevo-web/`](tokevo-web) | Customer app (React) |
| [`tokevo-admin/`](tokevo-admin) | Platform console (React) |
| [`tokevo-docs/`](tokevo-docs) | Documentation site (Next.js) |
| [`site/`](site) | The [tokevo.dev](https://tokevo.dev) front page, and the build that adds the docs at `/docs` |
| [`tokevo-cli/`](tokevo-cli) | The `tokevo` command (Rust) |
| [`action/`](action) | GitHub Action: run a factory with a budget, and put its cost on the pull request |
| [`packages/`](packages) | Shared design system and analytics UI |
| [`ee/`](ee) | The billing service and the multi-container stack |
| [`qa/`](qa) | Browser end-to-end suites |
| [`docs/`](docs) | Architecture, decisions and deployment |
| [`scripts/`](scripts) | Setup, release and security scripts |

## How it fits together

```
client ──▶ gateway ──▶ core ──▶ model providers
              │          │
              ├──▶ auth ◀┘
              └──▶ billing  (when switched on)
```

The gateway is the only public API. It resolves the caller through auth, replaces the caller's credential
with a short-lived signed token and forwards the request. Core routes and meters it. One launcher runs
them all; large installs run each in its own container. The
[architecture document](docs/architecture.md) has the detail.

## Documentation

- [Architecture](docs/architecture.md) and [decision records](docs/adr/README.md)
- [Deployment](docs/deployment.md)
- [Coding agents and the CLI](tokevo-cli/README.md)
- [Backend reference](tokevo-services/docs/README.md)
- [Multi-container stack](ee/README.md)

## Community

Questions and ideas go to [Discussions](https://github.com/locnguyen1986/tokevo/discussions), bugs to
[Issues](https://github.com/locnguyen1986/tokevo/issues) and vulnerabilities to the private process in
[SECURITY.md](SECURITY.md). To contribute, start with [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). Third-party notices are in [NOTICE](NOTICE).
