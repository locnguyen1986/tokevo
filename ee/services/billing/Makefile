.PHONY: build test test-db run migrate

build:
	@go build ./...

test:
	@go test -count=1 -short ./...

test-db:
	@test -n "$(TOKEVO_BILLING_TEST_DB_DSN)" || { \
		echo "set TOKEVO_BILLING_TEST_DB_DSN to a throwaway Postgres (tests create and drop their own schemas)"; \
		exit 1; }
	@TOKEVO_BILLING_TEST_DB_DSN="$(TOKEVO_BILLING_TEST_DB_DSN)" go test -count=1 -timeout 600s ./...

run:
	@go run ./cmd/billing

migrate:
	@go run ./cmd/billing-migrate
