<div align="center">

<img src="./tokevo-services/assets/banner.png" alt="Tokevo" width="100%" />

# Tokevo

**The AI router with the token economics built in.**

One endpoint in front of every model provider, with every token metered, priced, attributed and capped.

[Website](https://tokevo.dev) · [Quickstart](#quickstart) · [Editions](#editions) · [Documentation](#documentation) · [Contributing](CONTRIBUTING.md)

[![ci](https://github.com/locnguyen1986/tokevo/actions/workflows/ci.yml/badge.svg)](https://github.com/locnguyen1986/tokevo/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

</div>

Point an OpenAI or Anthropic SDK, or a coding agent, at Tokevo and use any model you have configured.
Tokevo picks the provider, forwards the request, records what it cost and who spent it, and stops
requests at the limits you set. You host it yourself.

## Quickstart

You need Docker with the Compose plugin, `make` and `openssl`.

```bash
git clone https://github.com/locnguyen1986/tokevo.git && cd tokevo
make setup ADMIN_EMAIL=you@example.com   # writes .env and prints your password
make up                                  # the first build takes several minutes
```

1. Open the platform console at `http://localhost:8081`, sign in, add a model provider and activate a model.
2. Open the customer app at `http://localhost:8080` and create an API key.
3. Send a request:

```bash
curl http://localhost:8080/v1/chat/completions \
  -H "Authorization: Bearer $TOKEVO_API_KEY" -H "Content-Type: application/json" \
  -d '{"model":"YOUR_MODEL_ID","messages":[{"role":"user","content":"Hello!"}]}'
```

Once you have signed in, remove `TOKEVO_LITE_ADMIN_PASSWORD` from `.env` and run `make up` again.
Read the [deployment guide](docs/deployment.md#tokevo-lite) before exposing Tokevo beyond your machine.

## What it does

| | |
|---|---|
| **Route** | One catalog over many providers. `tokevo/auto` picks a model for each request, and virtual models fall back down a chain you define. |
| **Forward** | OpenAI Chat Completions, OpenAI Responses and Anthropic Messages, streaming included. Bodies pass through unchanged except for the model id and the stream-usage option, unless you turn on masking. |
| **Authorize** | API keys and sign-in, with roles at platform, organization and team level. |
| **Meter** | Tokens and cost for each call, by team, member, key, agent, tag and model. |
| **Limit** | Budgets for organizations, teams, members and agents that stop requests when they run out. |
| **Protect** | Optional guardrails for secrets and personal data, and optional request capture into your own storage. |

## Editions

| | Tokevo Lite (default) | Tokevo full version ([`/ee`](ee)) |
|---|---|---|
| Runs as | One container plus PostgreSQL | Separate services, scaled independently |
| Start it | `make up` | `make ee-start` |
| Routing, metering, budgets, analytics, guardrails | Yes | Yes |
| Prepaid credit, payments and ledger | No | Yes |
| Sign-in | Password, Google Workspace | Also Keycloak and enterprise single sign-on |
| Redis, S3 and observability stack | Not needed | Included or supported |

Both are MIT licensed. A hosted version is planned at [tokevo.dev](https://tokevo.dev).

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
| [`packages/`](packages) | Shared design system and analytics UI |
| [`ee/`](ee) | The full version: billing and the multi-service stack |
| [`qa/`](qa) | Browser end-to-end suites |

## How it fits together

```
client ──▶ gateway ──▶ core ──▶ model providers
              │          │
              ├──▶ auth ◀┘
              └──▶ billing  (full version only)
```

The gateway is the only public API. It resolves the caller through auth, replaces the caller's credential
with a short-lived signed token and forwards the request. Core routes and meters it. In Lite, one
launcher runs gateway, core and auth in a single container. The
[architecture overview](tokevo-services/docs/architecture/overview.md) has the detail.

## Documentation

- [Deployment](docs/deployment.md)
- [Coding agents and the CLI](tokevo-cli/README.md), including [Claude Code against a local stack](docs/launch-claude-local.md)
- [Backend reference](tokevo-services/docs/README.md)
- [Full version](ee/README.md)

## Community

Questions and ideas go to [Discussions](https://github.com/locnguyen1986/tokevo/discussions), bugs to
[Issues](https://github.com/locnguyen1986/tokevo/issues) and vulnerabilities to the private process in
[SECURITY.md](SECURITY.md). To contribute, start with [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE). Third-party notices are in [NOTICE](NOTICE).
