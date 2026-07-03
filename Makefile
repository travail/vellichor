.PHONY: setup generate sqlc lint migrate migrate-down migrate-status

setup:    ## Install all dependencies
	$(MAKE) -C frontend setup
	$(MAKE) -C backend setup

generate: ## Generate all code
	$(MAKE) -C backend generate
	$(MAKE) -C frontend generate

sqlc: ## Generate Go code from SQL queries
	$(MAKE) -C backend sqlc

lint:     ## Run all linters
	$(MAKE) -C frontend lint

migrate: ## Run database migrations (up)
	$(MAKE) -C backend migrate

migrate-down: ## Roll back the last migration
	$(MAKE) -C backend migrate-down

migrate-status: ## Show migration status
	$(MAKE) -C backend migrate-status
