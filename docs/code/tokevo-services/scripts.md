# tokevo-services/scripts

## catalog-inventory.sql

- `\set ON_ERROR_STOP on`: Read-only model catalog inventory for the catalog admin cutover. Run in psql:

  ```text
  psql -v usage_schema=llm_api -f scripts/catalog-inventory.sql
  ```

  usage_schema is optional (default llm_api) and names the core schema. Nothing persistent is written: one session-local temp table is built, then the transaction is made READ ONLY and rolled back at the end. Do not commit the output.

  It runs on any schema version. The pricing_source report is skipped when provider_models has no pricing_source column (it arrives with a later migration).

  Price lines are provider_models.pricing -> 'lines', each {unit, amount_micro_usd, currency}. "Input" is per_1k_prompt_tokens, "output" per_1k_completion_tokens, "cache read" per_1k_cache_read_tokens and "cache write" per_1k_cache_creation_tokens. Soft-deleted rows are ignored.
- `CREATE TEMP TABLE inv_rows ON COMMIT DROP AS`: One row per live provider row with its price lines pulled out. Every report below reads this view-like temp table, so a price line is parsed once.
- `CROSS JOIN LATERAL (`: A row can carry {"lines": null}, a scalar pricing or no lines key: all of them mean "no price line", and none may reach jsonb_array_elements.
- `SET TRANSACTION READ ONLY;`: The temp table above is the only thing created, and it dies with the transaction. From here the transaction refuses every write.
- `SELECT r.id, r.model_public_id, r.provider_name, r.active,`: model_requests_30d counts every request for the model id, whichever row served it. routed_requests_30d counts only requests whose routing_decision chose this row (chosen_provider_model_id), so it is per row but misses unrouted traffic.
- `WITH med AS (`: Quote = median input, output, cache-read and cache-write tokens per request over the last 30 days of token_usage, priced at each row's lines. A missing line prices as zero here, so a row with no cache lines can look cheap: read section 5 beside this one. Models with no usage in the window are absent. "Lowest single price line" is the lowest input line (per_1k_prompt_tokens).
- `SELECT r.id AS provider_model_id, r.model_public_id, r.provider_name,`: routing_decision.chosen_provider_model_id is the row the cost-aware route picked. Unpriced means the row has no price line at all.
- `SELECT EXISTS (`: Legacy routing (LegacySelect) picks, per model id, among the routable offerings (active, not paused, provider active, model listed or none) the one with the lowest single price line, a Jan offering first on a tie, then the first in lookup order. Before offerings the lookup had no ORDER BY, so that order was the table's storage order, which an UPDATE of a row can change; with offerings it is the offering id. Tied offerings with the same tariff are charged alike whichever wins. Each model id listed here has tied offerings with DIFFERENT tariffs: which one wins decides what a request is charged. Before switching to the offering price source, make the intended offering win (reprice, pause or deactivate the other); until then the lowest id below wins.

## seed-dev-service-token.sh

- `set -euo pipefail`: Seed the two fresh-database prerequisites for core's provider bootstrap:

  1. the system organization (id 1), and
  2. the dev service token core uses to talk to tokevo-auth.

  Why this is needed: core's provider bootstrap (DataInitializer.bootstrapProvider) stores the provider's API key in the auth service, not locally:

  ```text
  PUT {TOKEVO_AUTH_URL}/api/auth/internal/providers/{id}/api-key
      Authorization: Bearer {TOKEVO_AUTH_SERVICE_TOKEN}
  ```

  auth requires a \*service token\* with audience "tokevo-auth" and scope "provider:write" (GET needs "provider:read"). Without it, bootstrapping any provider that has an API key — e.g. the relay-backed "Remote LLM Provider" — fails and core exits with:

  ```text
  FTL install data ... 403 {"error":"service token scope denied",
                            "required_scope":"provider:write"}
  ```

  Production mints real tokens through the admin endpoint, which needs a platform-admin access token. That is a chicken-and-egg problem on a brand-new local database: you cannot log in as an admin until the stack is up, and the stack will not come up until the token exists. So for LOCAL DEV ONLY this seeds the row directly, hashing the same default token core falls back to (config.go: TOKEVO_AUTH_SERVICE_TOKEN envDefault).

  Second gap, same bootstrap: the key is stored against organization model.SystemOrgID (= 1, a fixed constant in provider_service.go), and tokevo_auth.provider_api_keys.organization_id has an FK to organizations(id). A brand-new database has zero organizations, so the PUT fails with a 500 ("failed to store provider API key") even once the token scopes are right. The first real signup would create org 1, but the stack cannot come up for anyone to sign up. So this also seeds that organization, then re-aligns the id sequence so a later real signup does not collide with it. It is the same row core already expects to exist.

  Idempotent: re-running updates the scopes/expiry and leaves an existing organization 1 untouched.

  Usage (stack already up, api-db healthy):

  ```text
  bash tokevo-services/scripts/seed-dev-service-token.sh
  ```

  Env vars:

  ```text
  TOKEN        (default svc_tokevo_auth_service_token_dev) the plaintext
               token. MUST match TOKEVO_AUTH_SERVICE_TOKEN in the core env
               (empty env falls back to this same default).
  SCOPES       (default provider:read,provider:write,api_keys:system:issue)
  DB_CONTAINER (default ${COMPOSE_PROJECT_NAME:-tokevo}-api-db-1)
  POSTGRES_USER / POSTGRES_DB (default tokevo / tokevo)
  TTL_DAYS     (default 365)
  SYSTEM_ORG_NAME / SYSTEM_ORG_SLUG / SYSTEM_ORG_PUBLIC_ID  (org 1 identity)
  DEV_USER_EMAIL (default dev@tokevo.local) if this user already exists, give it
                 an owner membership in org 1 so its API keys resolve an org.
                 The user is created by the first POST /api/auth/preview-login,
                 so re-run this script once after logging in. The same run
                 mirrors that account into core's llm_api.users.
  ```
- `if command -v sha256sum >/dev/null; then`: sha256 of the plaintext token; auth stores only the hash (servicetoken.go).
- `SCOPES_JSON=$(printf '%s' "$SCOPES" | awk -F, '{`: Build a JSON array from the comma-separated scope list.
- `docker exec -i "$DB_CONTAINER" psql -v ON_ERROR_STOP=1 -U "$PGUSER_" -d "$PGDB_" \`: Values are passed as psql variables and dereferenced with :'name', which quotes them as SQL literals server-side. Interpolating them into the heredoc directly (the previous shape) meant a value containing a single quote would break out of the literal and inject SQL. Dev-only script, but the pattern should not be copied anywhere the input is less trusted. The heredoc is quoted ('SQL') so the shell no longer expands anything inside it.

## wait-for-migrations.sh

- `set -euo pipefail`: Block until the schema that seed-dev-service-token.sh writes into exists.

  Why this exists: `make up-dev` advertises itself as a "fresh-DB-safe" bring-up, but it used to seed the dev service token \*before\* any service had started, so on a genuinely empty database the seed failed with

  ```text
  ERROR:  relation "tokevo_auth.organizations" does not exist
  ```

  The probe below targets the tokevo_auth schema, which is owned by tokevo-auth and created by its boot migrations (always on — see services/auth/internal/http/server.go). tokevo-core owns a \*different\* schema (llm_api) and only reads tokevo_auth, so waiting on core alone would never satisfy this probe. up-dev therefore starts tokevo-auth (alongside core), waits here, and only then seeds.

  Usage: wait-for-migrations.sh [attempts] [sleep_seconds]
- `PROBE_SQL="select to_regclass('tokevo_auth.organizations') is not null"`: The seed script's first write target. If this is present, migrations have run far enough for seeding to succeed.
