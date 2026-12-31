-include ../.env
export

OGEN ?= go tool ogen
SQLC ?= go tool sqlc

.PHONY: setup run test test-coverage build vet lint generate sqlc migrate migrate-down migrate-status

build:    ## Compile all packages
	go build ./...

vet:      ## Run go vet
	go vet ./...

lint:     ## Check formatting, run go vet, and run golangci-lint when available
	@fmt_out=$$(gofmt -l .); if [ -n "$$fmt_out" ]; then echo "$$fmt_out"; exit 1; fi
	$(MAKE) vet
	@if golangci-lint --version >/dev/null 2>&1; then \
		golangci-lint run; \
	else \
		echo "golangci-lint is not available in the active Go toolchain, skipping"; \
	fi

test:     ## Run the tests (the integration tests read TEST_DATABASE_URL)
	go test -race ./...

test-coverage: ## Run tests with race detector and write coverage.out
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

run:      ## Run the API server (configuration is read from ../.env)
	go run ./cmd/server

setup:    ## Install Go tools (ogen, goose, sqlc) defined in go.mod
	go get tool github.com/ogen-go/ogen/cmd/ogen
	go get tool github.com/pressly/goose/v3/cmd/goose
	go get tool github.com/sqlc-dev/sqlc/cmd/sqlc

generate: ## Generate all Go code (ogen + sqlc)
	$(OGEN) --target internal/api --clean ../spec/openapi.yaml
	$(SQLC) generate

sqlc: ## Generate Go code from SQL queries via sqlc
	$(SQLC) generate

migrate: ## Run database migrations (up)
	go tool goose -dir migrations postgres "$(DATABASE_URL)" up

migrate-down: ## Roll back the last migration
	go tool goose -dir migrations postgres "$(DATABASE_URL)" down

migrate-status: ## Show migration status
	go tool goose -dir migrations postgres "$(DATABASE_URL)" status
