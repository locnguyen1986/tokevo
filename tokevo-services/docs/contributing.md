# Contributing to the backend

The detail behind the root [contributing guide](../../CONTRIBUTING.md) for changes in `tokevo-services/`. Read the [agent guide](../AGENTS.md) first: rules R1 to R12 apply to every change.

## Set up

```bash
make start            # from the repository root: Tokevo Lite
make ee-start         # or the multi-container stack, when you work on billing or the multi-service stack
```

Go 1.26 is required; the exact toolchain is in each `go.mod`.

## What to test

Run the smallest set that covers the change, from `tokevo-services/` unless noted.

| Change | Minimum commands |
|---|---|
| One module | `go -C services/<module> test ./...` |
| Shared code | `make test` |
| A new or changed route | `make test` and `make lint` |
| Auth, RBAC or delegation | `make test`, `make test-e2e-auth`, `make test-e2e-delegation` |
| Several services, or infrastructure | `make test`, `make test-e2e-all`, then `make ee-health` from the root |
| Customer app | `pnpm --filter @tokevo/web exec tsc -b` and `pnpm --filter @tokevo/web test`, from the root |
| Documentation | Check links and commands; `git diff --check` |

Before pushing, run `make fmt lint test` and check `git status`. The other commands are in [coding-standards.md](./coding-standards.md#checks).

## What to update with the code

| Change | Also update |
|---|---|
| An HTTP route | [reference/api.md](./reference/api.md), and the API documents with `make swagger` or `make swagger-all` |
| Who may call something | [architecture/rbac.md](./architecture/rbac.md) and [architecture/url-pattern.md](./architecture/url-pattern.md) |
| A setting | The service's config reader, the catalog (`python3 scripts/configuration/catalog.py` from the root), the templates in `config/`, and [reference/env.md](./reference/env.md) |
| A secret | A description in `config/secrets.env.example`. Never commit a real value |
| A new document | [README.md](./README.md) |
| Behaviour customers see | `tokevo-docs/content/docs/`, including the folder's `meta.json` |

## Pull requests

Branch from `main`, keep one concern per pull request, use Conventional Commits, and fill in the template with the commands you ran and what you did not check. The rest is in the root [contributing guide](../../CONTRIBUTING.md).
