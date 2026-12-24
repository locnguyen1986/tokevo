# Tokevo root Makefile.
#
#   make start                Tokevo Lite: one container plus PostgreSQL (compose.yml)
#   make billing              the same, with prepaid credit
#   make ee-start             every service in its own container, for large installs
#
# Per-area targets: make -C tokevo-services help, make -C ee/infra/docker help,
# make -C tokevo-cli help.

SERVICES_DIR := tokevo-services
EE_DIR       := ee/infra/docker
CLI_DIR      := tokevo-cli

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-22s %s\n", $$1, $$2}'

# ── Tokevo Lite ─────────────────────────────────────────────────────────────
.PHONY: start setup up billing onboard doctor down logs

ONBOARD_LITE := python3 scripts/onboard/onboard.py --lite

# Progress goes to stderr, so `make -s start ARGS="--preset demo --json"` prints
# only onboarding's JSON document. Every step is safe to repeat.
start: ## Set up, start and onboard Tokevo Lite in one step (ARGS="--preset openai ..."; default: demo)
	@ADMIN_EMAIL="$(ADMIN_EMAIL)" bash scripts/start.sh $(ARGS)

onboard: ## Register a provider, price its models, create an API key and prove one request
	@$(ONBOARD_LITE) $(ARGS)

doctor: ## Diagnose Tokevo Lite (read-only)
	@$(ONBOARD_LITE) --doctor $(ARGS)

setup: ## Write .env with generated passwords (ADMIN_EMAIL=you@example.com)
	@ADMIN_EMAIL="$(ADMIN_EMAIL)" bash scripts/setup.sh

up: ## Build and start Tokevo Lite (app :8080, console :8081)
	docker compose up -d --build

billing: ## Switch on the billing service in Tokevo Lite and start it
	@bash scripts/billing.sh

down: ## Stop Tokevo Lite (volumes are kept)
	docker compose --profile demo down

logs: ## Follow Tokevo Lite logs
	docker compose --profile demo logs -f

# ── Multi-container stack ─────────────────────────────────────────────────────
# ee-<target> runs <target> in ee/infra/docker; the common ones are listed here.
EE_ALIASES := ee-start ee-onboard ee-doctor ee-down ee-down-clean ee-stop ee-reload ee-restart \
	ee-logs ee-dev-service-token ee-up-dev ee-build-all

.PHONY: $(EE_ALIASES) ee-setup ee-up ee-health ee-monitoring

ee-start: ## Multi-container stack, first run: setup, build, migrate, seed, start everything
ee-onboard: ## Multi-container stack: provider, pricing, API key and a smoke test (ARGS="--preset demo --yes")
ee-doctor: ## Multi-container stack: diagnose the stack
ee-reload: ## Multi-container stack: rebuild and recreate containers (S="web" for one service)
ee-logs: ## Multi-container stack: follow logs (S="tokevo-core" for one service)
ee-down: ## Multi-container stack: stop and remove containers (volumes are kept)
$(EE_ALIASES):
	@$(MAKE) --no-print-directory -C $(EE_DIR) $(patsubst ee-%,%,$@)

ee-setup: ## Multi-container stack: generate tokevo-services/.env
	$(MAKE) -C $(SERVICES_DIR) setup

ee-up: ## Multi-container stack: start the services in COMPOSE_PROFILES
	$(MAKE) -C $(EE_DIR) up-full

ee-health: ## Multi-container stack: check that the containers and the gateway answer
	$(MAKE) -C $(EE_DIR) health-check

ee-monitoring: ## Multi-container stack: Grafana, Prometheus, Pyroscope, Jaeger and the OTel collector
	$(MAKE) -C $(EE_DIR) up-monitoring

# ── Development ─────────────────────────────────────────────────────────────
.PHONY: web-dev build test lint swagger cli-build

web-dev: ## Run the customer app in dev mode
	pnpm --filter @tokevo/web dev

build: ## Build the Go services
	$(MAKE) -C $(SERVICES_DIR) build

test: ## Run the Go unit tests
	$(MAKE) -C $(SERVICES_DIR) test

lint: ## Run the Go lint gate
	$(MAKE) -C $(SERVICES_DIR) lint

swagger: ## Regenerate the OpenAPI documents
	$(MAKE) -C $(SERVICES_DIR) swagger

cli-build: ## Build the CLI for this machine
	$(MAKE) -C $(CLI_DIR) build
