-include ../.env
export

.PHONY: setup run test build generate sqlc migrate migrate-down migrate-status

build:    ## Compile all packages
	go build ./...

test:     ## Run the tests (the integration tests read TEST_DATABASE_URL)
	go test ./...

run:      ## Run the API server (configuration is read from ../.env)
	go run ./cmd/server

setup:    ## Install Go tools (ogen, goose, sqlc) defined in go.mod
	go get tool github.com/ogen-go/ogen/cmd/ogen
	go get tool github.com/pressly/goose/v3/cmd/goose
	go get tool github.com/sqlc-dev/sqlc/cmd/sqlc

generate: ## Generate all Go code (ogen + sqlc)
	go tool ogen --target internal/api --clean ../spec/openapi.yaml
	go tool sqlc generate

sqlc: ## Generate Go code from SQL queries via sqlc
	go tool sqlc generate

migrate: ## Run database migrations (up)
	go tool goose -dir migrations postgres "$(DATABASE_URL)" up

migrate-down: ## Roll back the last migration
	go tool goose -dir migrations postgres "$(DATABASE_URL)" down

migrate-status: ## Show migration status
	go tool goose -dir migrations postgres "$(DATABASE_URL)" status
