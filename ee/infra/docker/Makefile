# Tokevo Docker / Compose Makefile.
#
# Owns the docker-compose lifecycle for the tokevo stack: image builds, up
# /down/restart/logs per profile, reload variants, health
# checks, and the compose-based database operations.
#
# Invoke from anywhere via `make -C ee/infra/docker <target>` or from
# the repo root via the namespaced `tokevo-*` targets in the root Makefile.
#
# Common targets:
#   make start             - First run: setup, build, infra, migrate, seed, then every service
#   make onboard / doctor  - Provider, pricing, key and smoke test / diagnose (scripts/onboard)
#   make build-all         - Build all images (full + web profiles)
#   make up-full           - Start services (COMPOSE_PROFILES, from .env or the command line)
#   make reload            - Rebuild and recreate containers
#   make restart / logs    - Restart containers / follow their logs
#   make down / down-clean - Stop containers (optionally remove volumes)
#   make health-check
#   make up-billing-dev    - Start with local stand-ins for payments, providers and mail
#   make db-{reset,console,backup,restore}
#
# reload, restart and logs act on every service, or on the ones named in S:
#   make reload S=web
#   make logs S="tokevo-gateway tokevo-core tokevo-auth"
#
# The docs site is built from tokevo-docs (see apps-docs.Dockerfile).

# ============================================================================
# VARIABLES
# ============================================================================

COMPOSE_PROJECT_NAME ?= tokevo
COMPOSE_ENV_FILE     ?= ../../../tokevo-services/.env
export COMPOSE_PROJECT_NAME

COMPOSE          = docker compose --env-file $(COMPOSE_ENV_FILE) -p $(COMPOSE_PROJECT_NAME) -f compose.yml
# Plus the local stand-ins for payments, providers and mail.
COMPOSE_BILLING_DEV = $(COMPOSE) -f compose.dev.yml
TOKEVO_API_SERVICES = tokevo-gateway tokevo-core tokevo-auth tokevo-billing

# BuildKit is required for additional_contexts in compose builds.
DOCKER_BUILDKIT          ?= 1
COMPOSE_DOCKER_CLI_BUILD ?= 1
export DOCKER_BUILDKIT COMPOSE_DOCKER_CLI_BUILD

# ============================================================================
# FIRST RUN — start, onboard, doctor (ee/docs/onboarding.md)
# ============================================================================
#
# `start` is the whole bring-up in one target: setup, port/.env preflight, image
# build, infra + migrations + dev seed (up-dev), then every service in the
# profiles. COMPOSE_PROFILES defaults to api,web,admin,demo (the demo upstream is
# a small stub); export it to choose your own.
# `onboard` and `doctor` run scripts/onboard/onboard.py against this project.

START_PROFILES = $${COMPOSE_PROFILES:-api,web,admin,demo}
ONBOARD = python3 ../../../scripts/onboard/onboard.py --env-file "$(abspath $(COMPOSE_ENV_FILE))" --project "$(COMPOSE_PROJECT_NAME)"

.PHONY: start onboard doctor

start: ## One command bring-up: setup, preflight, build, migrate, seed, start everything
	@$(MAKE) --no-print-directory -C ../../../tokevo-services setup ENV_FILE=$(abspath $(COMPOSE_ENV_FILE))
	@$(ONBOARD) --doctor --only env,ports || { echo "  Fix the above, then run: make ee-start"; exit 1; }
	@echo ""
	@echo "Building images (the first build takes about 10 minutes; later runs reuse the cache)..."
	COMPOSE_PROFILES=$(START_PROFILES) $(COMPOSE) build
	@$(MAKE) --no-print-directory up-dev
	@echo ""
	@echo "Starting every service ($(START_PROFILES))..."
	COMPOSE_PROFILES=$(START_PROFILES) $(COMPOSE) up -d --wait --wait-timeout 300 --remove-orphans
	@echo ""
	@$(ONBOARD) --doctor --only containers,gateway || { echo "  Some services are not healthy: make ee-doctor"; exit 1; }
	@echo ""
	@echo "Stack ready. Next: make ee-onboard   (interactive; or ARGS=\"--preset demo --yes\")"

onboard: ## Register a provider, price its models, mint an API key and prove one metered request
	@$(ONBOARD) $(ARGS)

doctor: ## Diagnose the stack: containers, .env, ports, login, status, catalog, key (non-zero on failure)
	@$(ONBOARD) --doctor $(ARGS)

# ============================================================================
# BUILD
# ============================================================================

.PHONY: dev-service-token up-dev wait-migrations

.PHONY: build-all

build-all:
	@echo "Building all Docker images..."
	$(COMPOSE) --profile full --profile web build
	@echo "  All images built"

# ============================================================================
# LIFECYCLE — MONITORING
# ============================================================================

.PHONY: up-monitoring

up-monitoring:
	@echo "Starting observability stack..."
	$(COMPOSE) --profile monitoring up -d
	@echo "  Grafana:    http://localhost:3002"
	@echo "  Prometheus: http://localhost:9090"
	@echo "  Pyroscope:  http://localhost:4040"
	@echo "  Jaeger:     http://localhost:16686"

# ============================================================================
# LIFECYCLE — FULL STACK
# ============================================================================

.PHONY: up-full restart reload stop down down-clean logs

dev-service-token: ## Seed the local dev service token (needs api-db up) so provider bootstrap can store keys
	@bash ../../../tokevo-services/scripts/seed-dev-service-token.sh

wait-migrations: ## Block until core's AUTO_MIGRATE has created the schema the seed writes into
	@bash ../../../tokevo-services/scripts/wait-for-migrations.sh

# Ordering matters here. seed-dev-service-token.sh INSERTs into
# tokevo_auth.organizations, which does not exist until a service has run its
# migrations — so seeding before anything boots fails on a genuinely fresh
# database with:
#
#   ERROR:  relation "tokevo_auth.organizations" does not exist
#
# That table lives in the tokevo_auth schema, which is owned by tokevo-auth
# and created by its own boot migrations (always on, not gated by
# AUTO_MIGRATE). tokevo-core owns a different schema (llm_api) and only reads
# tokevo_auth, and its compose depends_on is api-db alone — so starting core
# by itself would never produce the table and the wait below would just time
# out. Start auth too.
#
# Hence: infra -> auth+core (migrate) -> wait -> seed -> recreate auth+core so
# they pick up the seeded organization and service token. The rest of a profile
# (gateway, billing, web) comes from up-full afterwards.
up-dev: ## Fresh-DB-safe bring-up: infra -> migrate -> seed -> restart auth + core
	@echo "Starting infrastructure (api-db, redis)..."
	$(COMPOSE) up -d --wait api-db redis
	@echo ""
	@echo "Starting tokevo-auth + tokevo-core so their boot migrations create the schemas..."
	$(COMPOSE) --profile api up -d tokevo-auth tokevo-core
	@$(MAKE) --no-print-directory wait-migrations
	@echo ""
	@echo "Seeding the dev service token (core's provider bootstrap needs provider:write)..."
	@$(MAKE) --no-print-directory dev-service-token
	@echo ""
	@echo "Recreating auth + core so they pick up the seeded org and token..."
	$(COMPOSE) --profile api up -d --force-recreate tokevo-auth tokevo-core
	@echo ""
	@$(COMPOSE) ps --status running --format "table {{.Name}}\t{{.State}}\t{{.Ports}}"

# ── Billing dev stack ───────────────────────────────────────────────────────
# byokstub is Anthropic and OpenAI for an organization's own keys on the stand-in stack.
.PHONY: byok-dev-revoke byok-dev-reset

byok-dev-revoke:
	@test -n "$(KEY)" || (echo "usage: make byok-dev-revoke KEY=<key>"; exit 1)
	curl -fsS -X POST http://localhost:$${BYOKSTUB_PORT:-9877}/_stub/revoke -d '{"key":"$(KEY)"}'

byok-dev-reset:
	curl -fsS -X POST http://localhost:$${BYOKSTUB_PORT:-9877}/_stub/reset

# The whole money path on one machine with no outside account (compose.dev.yml).
# Requires the generated secrets in .env (`make -C ../../../tokevo-services setup`).
.PHONY: up-billing-dev down-billing-dev billing-dev-ps billing-dev-logs billing-dev-provision billing-dev-enroll billing-dev-reset billing-dev-default

up-billing-dev:
	@echo "Building the API tier and the stand-ins..."
	$(COMPOSE_BILLING_DEV) --profile api build $(TOKEVO_API_SERVICES) fakestripe fakeairwallex byokstub
	@echo "Starting infra, the stand-ins, billing, core, auth, gateway..."
	$(COMPOSE_BILLING_DEV) --profile infra --profile api up -d --wait --remove-orphans
	@echo ""
	@$(COMPOSE_BILLING_DEV) ps --status running --format "table {{.Name}}\t{{.State}}\t{{.Ports}}"
	@echo ""
	@echo "  gateway     http://localhost:$${GATEWAY_HTTP_PORT:-8080}"
	@echo "  billing     http://localhost:$${BILLING_HTTP_PORT:-8093}   (published by the override only)"
	@echo "  fakestripe  http://localhost:$${FAKESTRIPE_PORT:-12111}   (/_control/state, /pay/<session>)"
	@echo "  fakeairwallex http://localhost:$${FAKEAIRWALLEX_PORT:-12112} (/_control/state, /pay/<intent>)"
	@echo "  byokstub    http://localhost:$${BYOKSTUB_PORT:-9877}    (keys sk-ant-test-good… / sk-proj-test-good…)"
	@echo "  mailpit     http://localhost:$${MAILPIT_UI_PORT:-8025}    (invitation mail)"
	@echo ""
	@echo "Core runs at TOKEVO_BILLING_MODE=$${TOKEVO_BILLING_MODE_DEV:-AUTHORITY}: an org with NO wallet gets 503 on paid"
	@echo "models until its balance is read once. Run 'make billing-dev-provision' (and 'billing-dev-enroll') next."

# Reads the caller's balance once through the gateway, which provisions the
# wallet (DISABLED) for the preview identity's active org. Needed under
# AUTHORITY before that org can use a paid model.
billing-dev-provision:
	@J=$$(curl -sS -X POST http://localhost:$${GATEWAY_HTTP_PORT:-8080}/auth/preview-login -H 'Content-Type: application/json' | sed -E 's/.*"access_token":"([^"]+)".*/\1/'); \
	curl -sS -i http://localhost:$${GATEWAY_HTTP_PORT:-8080}/v1/billing/credits -H "Authorization: Bearer $$J" | grep -E '^HTTP|X-Tokevo-Organization-Id|^\{'

# Moves one wallet's activation state by hand. There is no ops verb for this
# yet (E1 adds one); the runbook's staged enrolment is SQL today too.
#   make billing-dev-enroll ORG=org_8c21bec057b64e65 STATE=ENFORCED
# STATE ∈ DISABLED | SHADOW | ENFORCED. Bumps the epoch so cached activation
# entries in core are invalidated within TOKEVO_BILLING_ACTIVATION_LEASE_TTL.
# ORG and STATE are read as SHELL variables ($$ORG), never pasted into the
# recipe as Make text ($(ORG)). Make exports command-line variables to the
# recipe's environment, so the values arrive as data: a crafted ORG containing
# `$(...)` or backticks used to be substituted into the very echo/grep line that
# validated it and ran before the check could refuse it. They then reach psql as
# -v variables and the SQL quotes them with :'org' / :'state', so no part of
# either value is ever interpreted by a shell or by SQL.
billing-dev-enroll:
	@printf '%s' "$${ORG:-}" | grep -Eq '^org_[0-9a-f]{16}$$' || { echo "ORG must be org_<16 hex chars>"; exit 1; }
	@case "$${STATE:-}" in DISABLED|SHADOW|ENFORCED) ;; *) echo "STATE must be DISABLED, SHADOW or ENFORCED"; exit 1;; esac
	MSYS_NO_PATHCONV=1 docker exec "$${COMPOSE_PROJECT_NAME:-tokevo}-api-db-1" psql -U "$${POSTGRES_USER:-tokevo}" -d "$${POSTGRES_DB:-tokevo}" -v ON_ERROR_STOP=1 \
	  -v org="$$ORG" -v state="$$STATE" \
	  -c "UPDATE $${TOKEVO_BILLING_DB_SCHEMA:-tokevo_billing}.wallets SET activation_state=:'state', activation_epoch=activation_epoch+1, activation_effective_at=now(), updated_at=now() WHERE org_public_id=:'org' RETURNING org_public_id, activation_state, activation_epoch;"

# Registers the usagestub container as a priced provider (idempotent) so a
# paid model exists for the 402 -> top-up -> 200 e2e. Prints the model's public
# id as TEST_BILLING_PAID_MODEL=... on its last line.
billing-dev-seed-provider:
	@GW=http://localhost:$${GATEWAY_HTTP_PORT:-8080} USAGESTUB_URL=http://usagestub:9876/v1 \
	  bash ../../../tokevo-services/scripts/dev/seed-usagestub-provider.sh

# Drops the billing schema so absolute-figure walks (payment-flows.sh) start
# from zero. Billing re-migrates on boot. Touches ONLY tokevo_billing.
billing-dev-reset:
	MSYS_NO_PATHCONV=1 docker exec $(COMPOSE_PROJECT_NAME)-api-db-1 psql -U $${POSTGRES_USER:-tokevo} -d $${POSTGRES_DB:-tokevo} -v ON_ERROR_STOP=1 \
	  -c "DROP SCHEMA IF EXISTS $${TOKEVO_BILLING_DB_SCHEMA:-tokevo_billing} CASCADE;"
	$(COMPOSE_BILLING_DEV) --profile api up -d --force-recreate --wait tokevo-billing fakestripe fakeairwallex
	@echo "  billing schema reset; fakestripe and fakeairwallex state cleared"

# Recreates billing with another DEFAULT payment provider (MP-5: the default is
# configuration, never inferred). The e2e provider matrix uses it to run the
# Airwallex half:  make billing-dev-default PROVIDER=airwallex   (then =stripe).
# Existing rows keep routing to the provider that created them (MP-4).
billing-dev-default:
	@case "$${PROVIDER:-}" in stripe|airwallex) ;; *) echo "PROVIDER must be stripe or airwallex"; exit 1;; esac
	TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER="$$PROVIDER" $(COMPOSE_BILLING_DEV) --profile api up -d --force-recreate --wait tokevo-billing
	@echo "  billing default payment provider is now $$PROVIDER"

billing-dev-ps:
	@$(COMPOSE_BILLING_DEV) ps --format "table {{.Name}}\t{{.State}}\t{{.Ports}}"

billing-dev-logs:
	$(COMPOSE_BILLING_DEV) logs -f tokevo-billing fakestripe fakeairwallex

down-billing-dev:
	$(COMPOSE_BILLING_DEV) down --remove-orphans

up-full:
	@echo "Starting services (profiles from $(COMPOSE_ENV_FILE))..."
	$(COMPOSE) up -d --remove-orphans
	@echo "  Services started"
	@echo ""
	@$(COMPOSE) ps --status running --format "table {{.Name}}\t{{.State}}\t{{.Ports}}"
	@echo ""
	@echo "Endpoints (when profile is enabled):"
	@echo "  Tokevo API: http://localhost:8080"
	@echo "  Web App:   http://localhost:3001"

# Every profile is on for a named service, so S works whatever COMPOSE_PROFILES says.
ONLY = $(if $(S),COMPOSE_PROFILES='*')

restart: ## Restart containers (S="service ...")
	$(ONLY) $(COMPOSE) restart $(S)

reload: ## Rebuild and recreate containers (S="service ...")
	@echo "Rebuilding and restarting $(or $(S),all services)..."
	$(ONLY) $(COMPOSE) up -d --build $(if $(S),,--remove-orphans) $(S)
	@echo "  Services rebuilt and restarted"
	@$(COMPOSE) ps --status running --format "table {{.Name}}\t{{.State}}\t{{.Ports}}"

stop:
	@echo "Stopping services (containers preserved)..."
	COMPOSE_PROFILES='*' $(COMPOSE) stop
	@echo "  Stopped. To restart: make up-full"

down:
	@echo "Stopping and removing containers (volumes preserved)..."
	COMPOSE_PROFILES='*' $(COMPOSE) down
	@echo "  Down. To wipe volumes too: make down-clean"

down-clean:
	@echo "Stopping and removing containers AND volumes..."
	COMPOSE_PROFILES='*' $(COMPOSE) down -v --remove-orphans
	@echo "  Full cleanup done"

logs: ## Follow logs (S="service ...")
	COMPOSE_PROFILES='*' $(COMPOSE) logs -f $(S)

# ============================================================================
# DATABASE (via compose exec)
# ============================================================================

.PHONY: db-reset db-console db-backup db-restore

db-reset:
	@echo "WARNING: This deletes all database data!"
	$(COMPOSE) stop api-db
	$(COMPOSE) rm -f api-db
ifeq ($(OS),Windows_NT)
	@docker volume rm $(COMPOSE_PROJECT_NAME)_api-db-data 2>nul || echo Volume removed or didn't exist
else
	@docker volume rm $(COMPOSE_PROJECT_NAME)_api-db-data 2>/dev/null || echo "Volume removed or didn't exist"
endif
	@echo "  DB reset complete. Run 'make up-full' to restart."

db-console:
	@echo "Opening database console..."
	$(COMPOSE) exec api-db sh -lc 'psql -U "$$POSTGRES_USER" -d "$$POSTGRES_DB"'

db-backup:
	@echo "Backing up database..."
	@mkdir -p ../../../tokevo-services/backups
	@$(COMPOSE) exec -T api-db sh -lc 'pg_dump -U "$$POSTGRES_USER" "$$POSTGRES_DB"' > ../../../tokevo-services/backups/db_backup_$$(date +%Y%m%d_%H%M%S).sql
	@echo "  Backup saved to tokevo-services/backups/"

db-restore:
	@if [ -z "$(FILE)" ]; then \
		echo "FILE variable required. Usage: make db-restore FILE=path/to/backup.sql"; \
		exit 1; \
	fi
	@echo "Restoring database from $(FILE)..."
	@cat $(FILE) | $(COMPOSE) exec -T api-db sh -lc 'psql -U "$$POSTGRES_USER" -d "$$POSTGRES_DB"'
	@echo "  Restored"

# ============================================================================
# HEALTH CHECKS
# ============================================================================

.PHONY: health-check wait-api

wait-api:
ifeq ($(OS),Windows_NT)
	@powershell -Command '$$max=30; $$ok=$$false; for ($$i=1; $$i -le $$max; $$i++) { try { Invoke-WebRequest -Uri http://localhost:8080/healthz -UseBasicParsing -TimeoutSec 2 -ErrorAction Stop | Out-Null; Write-Host "Gateway ready"; $$ok=$$true; break } catch {}; Write-Host ("Waiting... {0}/{1}" -f $$i, $$max); Start-Sleep -Seconds 2 } ; if (-not $$ok) { Write-Host "ERROR Gateway not ready"; exit 1 }'
else
	@bash -c 'set -e; max=30; for i in $$(seq 1 $$max); do if curl -sf http://localhost:$${GATEWAY_HTTP_PORT:-8080}/healthz >/dev/null; then echo "Gateway ready"; exit 0; fi; echo "Waiting... $$i/$$max"; sleep 2; done; echo "ERROR Gateway not ready"; exit 1'
endif

health-check:
ifeq ($(OS),Windows_NT)
	@echo ============================================
	@echo Checking All Services Health Status
	@echo ============================================
	@echo [Infrastructure Services]
	@powershell -Command "try { $$null = docker compose -p $(COMPOSE_PROJECT_NAME) -f compose.yml exec -T api-db pg_isready -U tokevo -d tokevo 2>&1 | Out-Null; if ($$LASTEXITCODE -eq 0) { Write-Host '  PostgreSQL: healthy' } else { Write-Host '  PostgreSQL: unhealthy' } } catch { Write-Host '  PostgreSQL: unhealthy' }"
	@echo.
	@echo [Core Services]
	@powershell -Command "try { $$null = Invoke-WebRequest -Uri http://localhost:8080/healthz -UseBasicParsing -TimeoutSec 2 -ErrorAction Stop; Write-Host '  Gateway:    healthy' } catch { Write-Host '  Gateway:    unhealthy' }"
	@echo.
	@echo ============================================
else
	@echo "Checking services (containers and gateway; make doctor for the full diagnosis)..."
	@$(ONBOARD) --doctor --only containers,gateway
endif

# ============================================================================
# Help
# ============================================================================
.PHONY: help
help: ## List the targets in this Makefile
	@sed -n '/^#/p;/^[^#]/q' $(firstword $(MAKEFILE_LIST)) | sed 's/^# \{0,1\}//'
	@echo "Targets:"
	@grep -hE '^[a-zA-Z0-9][a-zA-Z0-9_.-]*:' $(firstword $(MAKEFILE_LIST)) | grep -v -E '^[A-Za-z_]+ ?[:+?]?=' | cut -d: -f1 | sort -u | column -c 100 | sed 's/^/  /'
