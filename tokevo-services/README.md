# Tokevo backend

The Go services behind Tokevo: a gateway, an identity service, the model router and the launcher that runs them together as Tokevo Lite.

## Quick start

Run Tokevo Lite from the repository root, as the [main README](../README.md#quickstart) describes. For the services as separate containers, with billing:

```bash
make ee-start     # set up, build and start
make ee-health    # check every service
```

## What is here

| Path | What it is |
|---|---|
| [`services/gateway`](services/gateway) | `tokevo-gateway`: the only public API. Checks credentials and permissions, then forwards |
| [`services/core`](services/core) | `tokevo-core`: models, prices, forwarding, usage, limits and background jobs |
| [`services/auth`](services/auth) | `tokevo-auth`: people, sessions, API keys and roles |
| [`services/lite`](services/lite) | `tokevo-lite`: starts the three above and serves the web apps |
| [`services/contract`](services/contract) | Types and rules the services share |
| [`services/tools`](services/tools) | Build-time checks for routes, imports and headers |
| [`config`](config/README.md) | Setting policy and example files |
| [`tests`](tests) | End-to-end suites and the stand-in model provider |
| [`docs`](docs/README.md) | Architecture and reference |

Billing, which runs only when switched on, is in [`ee/services/billing`](../ee/services/billing).

## Commands

Run these in `tokevo-services/`.

```bash
make fmt lint test       # format, repository checks, unit tests
make build               # gateway, core, auth and billing
make swagger-all         # regenerate the API documents
make gormgen             # regenerate database query code
make -C services wire    # regenerate dependency injection
make test-e2e-all        # end-to-end suites against a running stack
```

## Configuration

Settings are named `TOKEVO_<SERVICE>_<SETTING>`, for example `TOKEVO_GATEWAY_HTTP_PORT`. See the [configuration contract](docs/reference/configuration-contract.md) and the [generated list of settings](docs/reference/generated-environment.md).

## How it fits

Read the [architecture document](../docs/architecture.md) first, and [AGENTS.md](AGENTS.md) before you change code.
