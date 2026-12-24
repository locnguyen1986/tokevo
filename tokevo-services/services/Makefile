.PHONY: workspace
workspace:
	@rm -f go.work go.work.sum
	@go work init ./contract ./tools ./gateway ./auth ./core ./lite ../../ee/services/billing
	@echo " services/go.work generated (contract/tools/gateway/auth/core/lite/billing)"

SWAG_VERSION ?= v1.8.12
SWAG_GOTOOLCHAIN ?= $(shell awk '/^toolchain/ {print $$2}' core/go.mod)

.PHONY: doc
doc:
	@cd core && GOTOOLCHAIN=$(SWAG_GOTOOLCHAIN) go run github.com/swaggo/swag/cmd/swag@$(SWAG_VERSION) init \
		--dir ../gateway/cmd/gateway,./internal/bootstrap/httpserver,./internal/handlers,./internal/requests,./internal/responses \
		--generalInfo main.go \
		--output ./swagger \
		--parseDependency \
		--parseInternal

.PHONY: wire
wire:
	@cd core && GOTOOLCHAIN=$(SWAG_GOTOOLCHAIN) go run github.com/google/wire/cmd/wire@v0.7.0 ./internal/bootstrap/runtime

.PHONY: gormgen
gormgen:
	@echo "Generating GORM gen code..."
	@cd core && go run cmd/gormgen/gormgen.go

.PHONY: setup
setup:
	@$(MAKE) doc
	@$(MAKE) wire

.PHONY: build
build:
	@cd contract && go build ./...
	@cd tools && go build ./...
	@cd gateway && go build ./...
	@cd auth && go build ./...
	@cd lite && go build ./...
	@cd ../../ee/services/billing && go build ./...
	@cd core && go build ./...
	@cd core && go build ./cmd/core

.PHONY: test
test:
	@cd contract && go test -count=1 -short ./...
	@cd tools && go test -count=1 -short ./...
	@cd gateway && go test -count=1 -short ./...
	@cd auth && go test -count=1 -short ./...
	@cd ../../ee/services/billing && go test -count=1 -short ./...
	@cd core && go test -count=1 -short ./...
	@cd lite && go test -count=1 -short ./...
	@cd ../tests && go test -count=1 -short ./...

.PHONY: migrate-auth migrate-billing backfill-auth migrate-services
migrate-auth:
	@cd auth && $(MAKE) migrate

migrate-billing:
	@cd ../../ee/services/billing && $(MAKE) migrate

backfill-auth:
	@cd auth && $(MAKE) backfill

migrate-services: migrate-auth migrate-billing
