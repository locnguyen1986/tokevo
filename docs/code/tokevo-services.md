# tokevo-services

## Makefile

Tokevo service Makefile.

Scope: anything that lives inside tokevo-services: service setup (.env, dirs), Go build and tooling, code quality, Swagger generation, and the in-tree test suites. Compose lifecycle, image builds, and DB ops live in ee/infra/docker/Makefile. CLI build lives in tokevo-cli/.

Common targets:

```text
make setup             - Create .env from config/env.dev.example, scaffold dirs
make build             - Build and compile gateway/core/auth/billing services
make test              - Run the short Go tests of every module
make swagger           - Regenerate OpenAPI/Swagger docs from core/cmd/gateway
make wire              - Regenerate Wire DI in core/internal/bootstrap/runtime
make lint              - Run vet, route manifest, header, depguard, split lints
```

- `SWAG_GOTOOLCHAIN ?= $(shell awk '/^toolchain/ {print $$2}' services/core/go.mod)`: swag type-checks the services with the Go it runs on, and `go run pkg@version` runs outside any module, so pin it to the toolchain the services build with.
- `ENV_FILE        ?= .env`: Where `setup` writes the environment file (POSIX shells). The isolated onboarding e2e points it at a throwaway file instead of tokevo-services/.env.
- `@powershell -NoProfile -Command "if (Test-Path .env) { Write-Host '  .env exists' } else { Copy-Item 'confi...`: $(OS) is Windows_NT whenever make runs on Windows, but make's SHELL is whatever is on PATH — usually sh.exe from Git Bash, not cmd.exe. cmd-only syntax (`if not exist ... (...)`) is a sh parse error there:

  ```text
  /usr/bin/sh: -c: syntax error near unexpected token `('
  ```

  Shell out to PowerShell explicitly instead, matching the `wait-api` target in ee/infra/docker/Makefile. This works under sh.exe and cmd.exe alike.
- `swagger-auth:`: Per-service swagger generation. Each service produces its own swagger.json + swagger.yaml + docs.go alongside the service binary. Aggregation into a single document for the gateway happens via the `swagger-combine` target.
- `swagger-all: swagger swagger-auth swagger-combine`: swagger-all generates per-service specs and then merges them into $(CORE_DIR)/swagger/swagger-combined.json so the gateway can serve the unified document.
- `swagger-combine-check:`: The combined document is what ServeCombinedSwagger actually serves, and it is derived from the per-service swagger.json files by a tool nobody runs on its own. Two PRs in a row shipped swagger.json changes without it, so the check rides on the target CI enforces. Structural comparison: whitespace and key order do not count as drift.
- `GORMGEN_PG_IMAGE ?= pgvector/pgvector:pg18`: gormgen introspects a live schema. With GORMGEN_DSN set it uses that database as-is (a libpq keyword DSN whose search_path resolves the core schema, e.g. "host=... user=... password=... dbname=... sslmode=disable search_path=llm_api,public"). Otherwise it starts a throwaway pgvector Postgres 18 on a random loopback port, applies every core \*.up.sql with {{SCHEMA}} substituted, runs gormgen, and removes the container on exit. Needs docker for the throwaway path.
- `lint: vet routemanifest-check forbiddenheader-check depguard-check billingclass-check swagger-combine-check...`: CI runs the same target so local and CI signals stay aligned.
- `billingclass-check:`: The billing route/funnel classification gates. These live as Go tests rather than as tools/ lints because they need the registry's own types. They run here too, so `make lint` alone catches a new billable route nobody classified.

  Keep this list to the conformance suites. It is not a substitute for `make test`; it is the subset whose redness must block a merge, because what they catch is a new billable route that nobody classified — a request that is served and paid for and then cannot be attributed to a charge.
- `test-e2e-auth:`: Microservice boundary suites Each suite hits the gateway by default (TEST_GATEWAY_URL) and uses the shared testclient package. Suites skip gracefully when the env knobs they need (TEST_ACCESS_TOKEN, etc.) are unset, so they're safe to run in lightweight environments.
- `test-e2e-usage:`: Usage/analytics pipeline e2e: needs TEST_API_KEY and a stack whose provider serves TEST_USAGE_MODEL (see tests/e2e/usage/usage_test.go).
- `test-e2e-boundary:`: Platform -> Organization boundary: the wall, the impersonate-owner door, and org ownership. The denial cases need a SECOND identity and skip loudly without it — set E2E_PLATFORM_ONLY_TOKEN (a platform admin who is a member of no organization) to exercise them, plus E2E_OWNED_ORG_ID / E2E_ORPHAN_ORG_ID for the door round-trip and the orphaned-org refusal. On a preview-auth stack `cd tests && go run ./cmd/boundaryfixtures` creates them and prints the exports.
- `test-e2e-billing:`: The customer-facing money path: gateway -> delegation JWT -> billing -> fakestripe -> signed webhook -> inbox drain -> ledger. Needs a stack brought up with compose.dev.yml (make -C ../ee/infra/docker up-billing-dev) and a session: TEST_ACCESS_TOKEN, or TEST_PREVIEW_LOGIN=1 against a preview-auth stack. Skips loudly when the deposit surface is not mounted (plain stack, no Stripe key) or fakestripe is unreachable.

  The enforced-wallet case (402 -> top-up -> 200) additionally needs the ops token (to move the wallet to ENFORCED) and a priced model routed to the usagestub container (`make -C ../ee/infra/docker billing-dev-seed-provider`). The token defaults to the first entry of TOKEVO_BILLING_OPS_TOKENS in .env, then to the compose dev default; it skips loudly when neither is present.

  THREE PHASES, and each split is a precondition rather than tidiness.

  Phase 1 runs the funded paths against the stack's DEFAULT provider (Stripe). Phase 1b is the AIRWALLEX half of the provider matrix (ADR 0006): a purchase cannot name its provider, so the billing service is recreated with TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER=airwallex, the Airwallex suite runs, and the default is put back. The Stripe rows phase 1 left behind stay routed to Stripe throughout. Phase 2 is the enforced-wallet case, which is about what an EMPTY wallet does — it asserts the 402 a customer with no credit gets. Every purchase the earlier phases make leaves credit behind, so it resets the billing schema and re-provisions first; without that it skipped forever on a funded wallet, which is the shape in which it silently stopped testing anything.

  Set BILLING_E2E_NO_RESET=1 to run phase 1 only (no docker access needed).
- `test-e2e-byok:`: test-e2e-all is the umbrella target over the service-boundary suites. test-e2e-billing is deliberately not in it: it needs the billing dev override. Bring your own key: add a key → serve → internal price → auto-disable → fallback → org_only 503, against a stack brought up with compose.dev.yml (make -C ../ee/infra/docker up-billing-dev). Set FALLBACK_PROVIDER to a platform provider pointed at byokstub to run the fallback legs; see tests/e2e/byok/README.md.
- `GOLANGCI_VERSION ?= v2.15.0`: golangci-lint, race detector and the one-command check `make verify` runs what CI runs, offline: the repository guards (`lint`), the pinned golangci-lint v2 set on NEW code, and the unit tests. A missing tool or failure is a failure, never a skip. Conventions: docs/coding-standards.md.

  golangci-lint is gated on new and changed code (--new-from-rev) so the existing backlog does not block unrelated work while it is burned down:

  ```text
  make golangci                         # new code vs LINT_BASE
  make golangci LINT_BASE=origin/main   # new code vs a branch
  make golangci-all                     # the whole backlog, report only
  ```
- `LINT_BASE        ?= $(shell if git cat-file -e origin/main:tokevo-services/Makefile 2>/dev/null; then git m...`: Default base: the merge-base with origin/main when that branch already has the services (so a PR is judged on its own diff); otherwise HEAD, i.e. only uncommitted changes.
