-include ../.env
export

.PHONY: setup generate migrate migrate-down migrate-status

setup:    ## Install Go tools (ogen, goose) defined in go.mod
	go get tool github.com/ogen-go/ogen/cmd/ogen
	go get tool github.com/pressly/goose/v3/cmd/goose

generate: ## Generate Go server code from OpenAPI spec via ogen
	go tool ogen --target internal/api --clean ../spec/openapi.yaml

migrate: ## Run database migrations (up)
	go tool goose -dir migrations postgres "$(DATABASE_URL)" up

migrate-down: ## Roll back the last migration
	go tool goose -dir migrations postgres "$(DATABASE_URL)" down

migrate-status: ## Show migration status
	go tool goose -dir migrations postgres "$(DATABASE_URL)" status
