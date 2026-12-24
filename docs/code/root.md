# Repository root

## Makefile

Tokevo root Makefile.

```text
make start                Tokevo Lite: one container plus PostgreSQL (compose.yml)
make billing              the same, with prepaid credit
make ee-start             every service in its own container, for large installs
```

Per-area targets: make -C tokevo-services help, make -C ee/infra/docker help, make -C tokevo-cli help.

- `start: ## Set up, start and onboard Tokevo Lite in one step (ARGS="--preset openai ..."; default: demo)`: Progress goes to stderr, so `make -s start ARGS="--preset demo --json"` prints only onboarding's JSON document. Every step is safe to repeat.
- `EE_ALIASES := ee-start ee-onboard ee-doctor ee-down ee-down-clean ee-stop ee-reload ee-restart \`: Multi-container stack ee-\<target> runs \<target> in ee/infra/docker; the common ones are listed here.

## compose.yml

- `name: tokevo-lite`: Tokevo Lite: one application container plus PostgreSQL.

  ```text
  make setup ADMIN_EMAIL=you@example.com   writes .env with generated passwords
  make up                                  docker compose up -d --build
  make start                               both, then onboarding (scripts/onboard)
  ```

  TOKEVO_LITE_ADMIN_PASSWORD stays in the container's configuration until the container is recreated (a restart does not remove it). After the first start succeeds, delete it from .env and recreate Lite; volumes are kept:

  ```text
  docker compose up -d --force-recreate tokevo-lite
  ```

  LITE_POSTGRES_SUPERUSER_PASSWORD (the PostgreSQL bootstrap superuser, used only to provision the database), LITE_POSTGRES_AUTH_PASSWORD and LITE_POSTGRES_CORE_PASSWORD (the non-superuser roles auth and core connect as) are required by every compose command for this file; keep them in your secret manager or a mode-0600 .env file, not shell history.

  Customer app and API: http://localhost:8080   Platform console: http://localhost:8081

  The first administrator is created once; later boots never recreate it, even if accounts are deleted. Generated secrets and capture bodies live in the lite-data volume: back it up with the database. It shares nothing with the full version in ee/infra/docker and starts no Keycloak, Redis, S3 or monitoring.

  `make billing` switches on the billing service in the same container.
- `POSTGRES_USER: ${LITE_POSTGRES_SUPERUSER:-postgres}`: The image's bootstrap superuser. It only provisions the database: lite-db-init.sh creates one non-superuser login role per service, each owning only its own schema (auth: tokevo_auth, core: llm_api).
- `POSTGRES_INITDB_ARGS: --auth-host=scram-sha-256 --auth-local=scram-sha-256`: initdb otherwise writes `trust` for the local socket and for loopback TCP, so a connection from inside the container (the healthcheck, a docker exec) would not need a password. SCRAM everywhere. Applies when the volume is initialized; an existing volume keeps its rules.
- `POSTGRES_DB: postgres`: The image creates this database before the init script runs. Pinned to the maintenance database so it never depends on the superuser's name or collides with Lite's database, which the script creates.
- `LITE_BILLING_DB_USER: ${LITE_POSTGRES_BILLING_USER:-lite_billing}`: Used by lite-db-billing.sh, which `make billing` runs.
- `test: ["CMD-SHELL", "PGPASSWORD=\"$$LITE_AUTH_DB_PASSWORD\" psql -h 127.0.0.1 -U \"$$LITE_AUTH_DB_USER\" -d...`: Logs in over TCP as each service role and runs a query: it passes only once initialization (on a socket-only temporary server) has finished and both roles can actually authenticate to the database.
- `NEXT_PUBLIC_MAIN_SITE_URL: ${TOKEVO_LITE_PUBLIC_URL:-http://localhost:${TOKEVO_LITE_WEB_HOST_PORT:-8080}}`: The docs are a static export whose links back to the app are fixed at build time: resolve the same customer origin as at runtime.
- `TOKEVO_LITE_DB_HOST: lite-db`: Passed as components: the launcher escapes them into the database URL, so the password may contain any character.
- `TOKEVO_LITE_DB_AUTH_USER: ${LITE_POSTGRES_AUTH_USER:-lite_auth}`: Each service logs in as its own role.
- `TOKEVO_LITE_BILLING: ${TOKEVO_LITE_BILLING:-false}`: Billing is off unless `make billing` switched it on.
- `TOKEVO_LITE_TRUSTED_PROXIES: ${TOKEVO_LITE_TRUSTED_PROXIES:-}`: Peers (a TLS proxy in front of Lite) whose X-Forwarded-\* headers are honoured, as CIDRs or addresses. Empty: forwarding headers are rebuilt from the connection.
- `TOKEVO_LITE_SMTP_URL: ${TOKEVO_LITE_SMTP_URL:-}`: Email, payments and logs: see the comments in .env.
- `ports:`: Other service settings pass straight through, for example insights summaries pointed at a model you have registered: TOKEVO_CORE_INSIGHTS_SUMMARY_BASE_URL: http://127.0.0.1:18080/v1 TOKEVO_CORE_INSIGHTS_SUMMARY_API_KEY: sk_live_... TOKEVO_CORE_INSIGHTS_SUMMARY_MODEL: provider/model
- `stop_grace_period: 60s`: The launcher drains HTTP and stops its services within 40 seconds.
- `usagestub:`: A deterministic OpenAI-shaped stub, so `make start` can prove a routed and metered request with no provider account. Replies are synthetic, not a model. Off unless onboarding picks the `demo` preset; no published port.
