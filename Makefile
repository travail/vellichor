.PHONY: setup dev generate sqlc lint migrate migrate-down migrate-status

# Create .env from .env.example with freshly generated secrets.
# It has no prerequisites on purpose, so an existing .env is never overwritten.
.env:
	@jwt=$$(openssl rand -base64 32) && key=$$(openssl rand -base64 32) && \
	sed -e "s|^JWT_SECRET=.*|JWT_SECRET=$$jwt|" -e "s|^EMAIL_CIPHER_KEY=.*|EMAIL_CIPHER_KEY=$$key|" .env.example > .env.tmp && \
	mv .env.tmp .env
	@echo "Created .env with generated JWT_SECRET and EMAIL_CIPHER_KEY"

setup:    ## Install all dependencies
	$(MAKE) -C frontend setup
	$(MAKE) -C backend setup

dev: .env ## Start the database, apply migrations and run the API server
	docker compose up -d --wait db
	$(MAKE) migrate
	$(MAKE) -C backend run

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
