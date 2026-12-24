# Billing and the multi-container stack

Tokevo normally runs as one program, [Tokevo Lite](../docs/deployment.md#tokevo-lite). This directory holds two things
beside it: the billing service, which Lite starts when you switch it on (`tokevo up --billing` or `make billing`), and
a Compose stack that runs every service in its own container, for installs that outgrow one machine.

| Path | What it is |
|---|---|
| [`services/billing/`](services/billing) | The billing service: prepaid wallets, deposits, cards, auto top-up, refunds and disputes, credit authorizations and an append-only ledger |
| [`infra/docker/`](infra/docker) | The Compose stack that runs gateway, core, auth, billing, web, admin and docs as separate containers, with Redis, Keycloak and observability options |
| [`devtools/`](devtools) | Local stand-ins for the payment providers, and a script that walks the payment flows |
| [`docs/`](docs/README.md) | Onboarding, billing reference, runbooks and decision records |

The stack runs the same gateway, core, auth and frontends as Lite; they live outside `ee/`.
The apps ask the deployment whether billing exists and hide it when it does not. Nothing outside
`ee/` imports the billing service: core and the gateway reach it over HTTP, through types in
`tokevo-services/services/contract`.

Everything here is MIT licensed, like the rest of the repository.

## Run the multi-container stack

Needs Docker Engine 24+ with Compose, `make`, Python 3.10+ and about 8 GB of memory.

```bash
make ee-start      # set up, build, migrate, seed and start everything
make ee-onboard    # register a provider, set prices, create an API key, send one metered request
make ee-doctor     # when something is off
```

The customer app is on `http://localhost:3001`, the console on `http://localhost:3003` and the API on
`http://localhost:8080`. Details are in [docs/onboarding.md](docs/onboarding.md).

## Documentation

- [Documentation index](docs/README.md): onboarding, billing reference, runbooks, contracts and decisions
- [Code notes](docs/code/README.md): why the code here is the way it is
- [Billing agent guide](services/billing/AGENTS.md): the rules for changing the billing service
- [Architecture](../docs/architecture.md) and [deployment](../docs/deployment.md) for the whole system
