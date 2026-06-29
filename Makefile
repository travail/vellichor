.PHONY: setup generate lint migrate migrate-down migrate-status

setup:    ## Install all dependencies
	$(MAKE) -C frontend setup
	$(MAKE) -C backend setup

generate: ## Generate all code
	$(MAKE) -C backend generate
	$(MAKE) -C frontend generate

lint:     ## Run all linters
	$(MAKE) -C frontend lint

migrate: ## Run database migrations (up)
	$(MAKE) -C backend migrate

migrate-down: ## Roll back the last migration
	$(MAKE) -C backend migrate-down

migrate-status: ## Show migration status
	$(MAKE) -C backend migrate-status
