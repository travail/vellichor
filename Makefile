.PHONY: setup setup-frontend dev generate sqlc vet lint typecheck test backend-test e2e build docker-build db-up db-down db-create db-reset-test migrate migrate-test migrate-production migrate-down migrate-status

# One database per environment, all in the one PostgreSQL that
# docker-compose.yml starts. The URLs are overridable, for instance to point
# at a database on another port.
DB_USER := vellichor
DEVELOPMENT_DB := vellichor_development
TEST_DB := vellichor_test
PRODUCTION_DB := vellichor_production
DB_ADDR := vellichor:vellichor@127.0.0.1:5432
TEST_DATABASE_URL ?= postgres://$(DB_ADDR)/$(TEST_DB)?sslmode=disable
PRODUCTION_DATABASE_URL ?= postgres://$(DB_ADDR)/$(PRODUCTION_DB)?sslmode=disable

# Create .env from .env.example with freshly generated secrets.
# It has no prerequisites on purpose, so an existing .env is never overwritten.
.env:
	@jwt=$$(openssl rand -base64 32) && key=$$(openssl rand -base64 32) && \
	sed -e "s|^JWT_SECRET=.*|JWT_SECRET=$$jwt|" -e "s|^EMAIL_CIPHER_KEY=.*|EMAIL_CIPHER_KEY=$$key|" .env.example > .env.tmp && \
	mv .env.tmp .env
	@echo "Created .env with generated JWT_SECRET and EMAIL_CIPHER_KEY"

setup:    ## Install all dependencies
	$(MAKE) frontend-setup
	$(MAKE) backend-setup

setup-frontend: ## Install frontend dependencies
	$(MAKE) frontend-setup

# Run the API server and the frontend's Vite dev server side by side.
# db-up, migrate and setup-frontend are called from the recipe, not as
# prerequisites, so make -j can't run them out of order ahead of the database
# coming up.
dev: .env ## Create .env if missing, prepare frontend dependencies, start/migrate DB, and run backend & frontend servers
	$(MAKE) db-up
	$(MAKE) migrate
	$(MAKE) setup-frontend
	./scripts/dev.sh

generate: ## Generate all code
	$(MAKE) backend-generate
	$(MAKE) frontend-generate

sqlc: ## Generate Go code from SQL queries
	$(MAKE) backend-sqlc

vet: ## Run Go vet on the backend
	$(MAKE) backend-vet

lint:     ## Run all linters (backend and frontend)
	$(MAKE) backend-lint
	$(MAKE) frontend-lint

typecheck: ## Type check the frontend
	$(MAKE) frontend-typecheck

build: ## Build the frontend (into frontend/dist) and the backend
	$(MAKE) frontend-build
	$(MAKE) backend-build

docker-build: ## Build the production container image
	docker build -t vellichor:local .

test: ## Run the Go tests against the test database (starts and migrates it first), then the frontend tests
	$(MAKE) backend-test
	$(MAKE) frontend-test

backend-test: ## Start and migrate the test database, then run the backend Go tests
	$(MAKE) db-up
	$(MAKE) migrate-test
	$(MAKE) -C backend test TEST_DATABASE_URL="$(TEST_DATABASE_URL)"

e2e: ## Run Playwright E2E smoke tests against the built server and test database
	$(MAKE) db-up
	$(MAKE) migrate-test
	$(MAKE) frontend-build
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" SKIP_FRONTEND_BUILD=1 bash ./scripts/e2e.sh

db-up: ## Start PostgreSQL and make sure all three databases exist
	docker compose up -d --wait db
	$(MAKE) db-create

db-down: ## Stop PostgreSQL (the data volume is kept)
	docker compose down

# CREATE DATABASE cannot run inside a transaction or a DO block, so each
# missing database is created with psql's \gexec. Databases that already exist
# are left alone, which also makes this work on a volume that predates this
# setup.
db-create: ## Create the development, test and production databases if missing
	@for db in $(DEVELOPMENT_DB) $(TEST_DB) $(PRODUCTION_DB); do \
	  printf '%s\n' "SELECT 'CREATE DATABASE $$db' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = '$$db')\gexec"; \
	done | docker compose exec -T db psql -U $(DB_USER) -d postgres -v ON_ERROR_STOP=1

db-reset-test: ## Drop and recreate the test database, then migrate it
	docker compose exec -T db psql -U $(DB_USER) -d postgres -v ON_ERROR_STOP=1 \
	  -c "DROP DATABASE IF EXISTS $(TEST_DB) WITH (FORCE)"
	$(MAKE) db-create
	$(MAKE) migrate-test

migrate: ## Run database migrations (up) on the development database, as DATABASE_URL in .env says
	$(MAKE) -C backend migrate

# The URL is passed as a make variable, not through the environment, because
# backend/Makefile includes ../.env, whose DATABASE_URL (the development
# database) would otherwise win.
migrate-test: ## Run database migrations (up) on the test database
	$(MAKE) -C backend migrate DATABASE_URL="$(TEST_DATABASE_URL)"

migrate-production: ## Run database migrations (up) on the local production database
	$(MAKE) -C backend migrate DATABASE_URL="$(PRODUCTION_DATABASE_URL)"

migrate-down: ## Roll back the last migration
	$(MAKE) -C backend migrate-down

migrate-status: ## Show migration status
	$(MAKE) -C backend migrate-status

# Forward any other backend-* / frontend-* target to the corresponding
# subdirectory Makefile so individual targets can be invoked from the root
# without -C. Explicit rules above (such as backend-test) take precedence.
backend-%:
	$(MAKE) -C backend $*

frontend-%:
	$(MAKE) -C frontend $*
