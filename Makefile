# Tokevo root Makefile.
#
#   make start                Tokevo Lite: one container plus PostgreSQL (compose.yml)
#   make ee-start             Tokevo full version: every service (ee/infra/docker)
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
.PHONY: start setup up onboard doctor down logs

ONBOARD_LITE := python3 scripts/onboard/onboard.py --lite

# Progress goes to stderr, so `make -s start ARGS="--preset demo --json"` prints
# only onboarding's JSON document. Every step is safe to repeat.
start: ## Set up, start and onboard Tokevo Lite in one step (ARGS="--preset openai ..."; default: demo)
	@[ -e .env ] || ADMIN_EMAIL="$(or $(ADMIN_EMAIL),admin@tokevo.local)" bash scripts/setup.sh >&2
	@docker compose up -d --build >&2
	@$(ONBOARD_LITE) $(or $(ARGS),--preset demo --yes)

onboard: ## Register a provider, price its models, create an API key and prove one request
	@$(ONBOARD_LITE) $(ARGS)

doctor: ## Diagnose Tokevo Lite (read-only)
	@$(ONBOARD_LITE) --doctor $(ARGS)

setup: ## Write .env with generated passwords (ADMIN_EMAIL=you@example.com)
	@ADMIN_EMAIL="$(ADMIN_EMAIL)" bash scripts/setup.sh

up: ## Build and start Tokevo Lite (app :8080, console :8081)
	docker compose up -d --build

down: ## Stop Tokevo Lite (volumes are kept)
	docker compose --profile demo down

logs: ## Follow Tokevo Lite logs
	docker compose --profile demo logs -f

# ── Tokevo full version ─────────────────────────────────────────────────────
# ee-<target> runs <target> in ee/infra/docker; the common ones are listed here.
EE_ALIASES := ee-start ee-onboard ee-doctor ee-down ee-down-clean ee-stop ee-reload ee-reload-api \
	ee-reload-web ee-logs ee-dev-service-token ee-up-dev ee-start-preview ee-logs-preview \
	ee-stop-preview ee-down-preview ee-build-all

.PHONY: $(EE_ALIASES) ee-setup ee-up ee-up-full ee-health ee-monitoring ee-quickstart

ee-start: ## Full version, first run: setup, build, migrate, seed, start everything
ee-onboard: ## Full version: provider, pricing, API key and a smoke test (ARGS="--preset demo --yes")
ee-doctor: ## Full version: diagnose the stack
ee-down: ## Full version: stop and remove containers (volumes are kept)
$(EE_ALIASES):
	@$(MAKE) --no-print-directory -C $(EE_DIR) $(patsubst ee-%,%,$@)

ee-setup: ## Full version: generate tokevo-services/.env
	$(MAKE) -C $(SERVICES_DIR) setup

ee-up ee-up-full: ## Full version: start the services in COMPOSE_PROFILES
	$(MAKE) -C $(EE_DIR) up-full

ee-health:
	$(MAKE) -C $(EE_DIR) health-check

ee-monitoring: ## Full version: Grafana, Prometheus, Pyroscope, Jaeger and the OTel collector
	$(MAKE) -C $(EE_DIR) up-monitoring

ee-quickstart: ee-setup ee-up

# ── Development ─────────────────────────────────────────────────────────────
.PHONY: install web-dev web-build docs-dev docs-build build test lint swagger cli-build cli-build-all

install: ## Install the JavaScript workspace
	pnpm install

web-dev: ## Run the customer app in dev mode
	pnpm --filter @tokevo/web dev

web-build:
	pnpm --filter @tokevo/web build

docs-dev: ## Run the docs site in dev mode
	pnpm --filter @tokevo/docs dev

docs-build:
	BUILD_MODE=export pnpm --filter @tokevo/docs build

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

cli-build-all:
	$(MAKE) -C $(CLI_DIR) build-all
