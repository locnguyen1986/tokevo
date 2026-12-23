# Configuration files

Runtime configuration is environment variables named `TOKEVO_<SERVICE>_<SETTING>`; the contract, the generated catalog and the validation commands are in [docs/reference/configuration-contract.md](../docs/reference/configuration-contract.md) and [docs/reference/generated-environment.md](../docs/reference/generated-environment.md).

## Quick start

```bash
make setup        # from tokevo-services/: copies config/env.dev.example to .env
                  # and generates any missing local secrets
```

From the repository root, `make ee-setup` does the same and `make ee-up-dev` brings the stack up.

## What is in this directory

| Path | Purpose |
|---|---|
| `env.dev.example` | Local development template; `make setup` copies it to `.env` (gitignored). Uses throwaway fixtures such as `POSTGRES_PASSWORD=jan_password`, never for a shared deployment. |
| `env.prod.example` | Production template; replace every placeholder with a managed secret. |
| `secrets.env.example` | Every secret a deployment needs, documented. |
| `generated/*.env.example` | Per-service example environments, generated from the service config readers. |
| `schema/` | JSON schemas for the legacy structured configuration. |
| `defaults.yaml` | Legacy structured defaults; not the source of runtime values. |
| `policy.json` | Reviewed configuration exceptions for the catalog check. |
| `retired-keys.json` | Retired override keys that startup deletes from stored settings. |
| `claude-native-prices.json` | Verified Claude list prices used by native model discovery ([claude-native-models](../docs/reference/claude-native-models.md)). |

Per-service examples also live beside each service: `services/<service>/.env.example`, and `ee/services/billing/.env.example` for billing. The shared `.env.shared.example` holds only Compose interpolation inputs; do not inject it into a service wholesale.

## Rules

- Never commit `.env` or any real secret. Add new variables to the dev example with a documented way to obtain them.
- Add a new core setting through the service config reader, then regenerate the catalog: `python3 scripts/configuration/catalog.py` from the repository root (CI checks for drift, and boot refuses unknown `TOKEVO_CORE_*` names). Add a pass-through in `ee/infra/docker/services-core.yml` and update [docs/reference/env.md](../docs/reference/env.md).
- Shell environment variables override `.env`; clear stale `POSTGRES_*` / `DB_*` variables when a service cannot connect.
- Keep `MODEL_PROVIDER_SECRET` and `AUTHZ_DELEGATION_PRIVATE_KEY` stable across restarts. Replacing the first without the previous key makes stored provider credentials unreadable; replacing the second invalidates tokens the gateway has signed. See [docs/deployment.md](../docs/deployment.md).
