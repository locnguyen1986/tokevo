# infra/docker

## lite-cli-assets.Dockerfile

- `ARG BASE_IMAGE=tokevo-lite:local`: Layer a prepared CLI release over the existing Lite deployment image. Build context contains install.sh, install.ps1 and the cli release directory.

## lite-db-billing.sh

- `set -eu`: Gives Tokevo Lite's database the billing service's login role and schema:

  ```text
  billing  LITE_BILLING_DB_USER  owns tokevo_billing
  ```

  scripts/billing.sh runs it in the lite-db container, as the superuser. Safe to repeat: it creates what is missing and sets the password it is given. Values arrive through psql variables, as in lite-db-init.sh.

## lite-db-init.sh

- `set -eu`: Tokevo Lite database provisioning, run once by the postgres image on an empty data directory (/docker-entrypoint-initdb.d), as the bootstrap superuser. It creates one login role per service, each owning only its own schema:

  ```text
  auth  LITE_AUTH_DB_USER  owns tokevo_auth
  core  LITE_CORE_DB_USER  owns llm_api
  ```

  Neither role is a superuser, creates roles or databases, or has any right on the other's schema: core reaches auth's data only through auth's HTTP API. The database and its public schema stay with the superuser, whose password Lite never receives.

  Values arrive through psql variables, so quoting is psql's (:"ident" and :'literal'), whatever characters the passwords contain.
- `maintenance_db="${POSTGRES_DB:-$POSTGRES_USER}"`: Lite's database must be its own: not the maintenance database the image already created (POSTGRES_DB, or the superuser's name when unset), and not a template.

## lite.Dockerfile

Tokevo Lite: one image with the gateway, core, auth and billing services, the customer app, the platform console and the docs, run by the tokevo-lite launcher. It needs only a PostgreSQL database. Billing runs only when TOKEVO_LITE_BILLING is true.

```text
docker build -f infra/docker/lite.Dockerfile -t tokevo-lite .
```

Build context is the monorepo root. See docs/deployment.md#tokevo-lite.

- `FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS go`: Go: the services, the local-user command and the launcher Builder pinned like the per-service images; keep it equal to the toolchain line of the module go.mod files.
- `FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS deps`: Node: dependencies for the customer app, the console and the docs
- `RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \`: The docs postinstall needs the docs sources; like the web image, install its dependencies without scripts and let the build generate what it needs.
- `FROM deps AS web`: Both apps call the API on their own origin ("/"): the launcher forwards /v1, /auth and /api to the gateway on each port, so no CORS is involved and one image serves any domain.
- `ARG NEXT_PUBLIC_MAIN_SITE_URL=http://localhost:8080`: The docs site's canonical origin (page metadata and links back to the app). It must be absolute; pass --build-arg NEXT_PUBLIC_MAIN_SITE_URL=https://your.domain for a deployment that is not on localhost.
- `COPY --from=go /src/tokevo-services/services/core/migrations /app/migrations`: Core reads its migrations and API description relative to /app.

## usagestub.Dockerfile

- `FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS bui...`: Dev-only image for tests/cmd/usagestub — a deterministic OpenAI-shaped upstream (fixed token usage, one always-failing model) so a local stack can run PRICED inference through the credit gate without a real provider key. Built by the `demo` profile of compose.yml (Lite), and in the multi-container stack by ee/infra/docker; never published. Builder pinned by tag and multi-arch index digest to a supported, patched Go release. Keep it equal to the `toolchain` line of the module go.mod files and move both together.
