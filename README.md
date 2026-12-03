# vellichor

Monorepo with a Go backend (`backend/`), a frontend (`frontend/`) and the OpenAPI spec (`spec/`).
This README covers setting up the backend for local development.

## Prerequisites

- [mise](https://mise.jdx.dev/): run `mise install` to get the Go, Node and pnpm versions pinned in `mise.toml`
- Docker with Docker Compose v2 (`docker compose`)
- `openssl`
- bash or zsh (the commands below use `source`)

## Setup

Run these from the repository root.

1. Create your `.env` from the template:

   ```sh
   cp .env.example .env
   ```

2. Generate the two secrets and write them into `.env`. **Do this before starting the server**:
   `JWT_SECRET` and `EMAIL_CIPHER_KEY` are empty in `.env.example`, and the server exits with
   `JWT_SECRET must be set` if they are left blank.

   ```sh
   openssl rand -base64 32   # use the output as JWT_SECRET
   openssl rand -base64 32   # use another output as EMAIL_CIPHER_KEY
   ```

   `EMAIL_CIPHER_KEY` must be base64 that decodes to exactly 32 bytes, which is what the command above produces.

The backend tools (ogen, goose, sqlc) are declared in `backend/go.mod` and run through `go tool`,
so no separate install step is needed. Do not run `make setup` just to get started: it runs `go get tool`,
which upgrades the dependencies in `backend/go.mod` and `backend/go.sum`.

## Run the server

1. Start the database and wait until it is healthy:

   ```sh
   docker compose up -d --wait db
   ```

2. Apply the migrations:

   ```sh
   make migrate
   ```

3. Start the API server. The server reads its configuration from environment variables only and does not
   load `.env` itself, so load the file first. The subshell keeps the variables out of your current shell:

   ```sh
   (cd backend && set -a && source ../.env && set +a && go run ./cmd/server)
   ```

   It listens on `:8080` unless `SERVER_ADDR` is set.

## Development commands

Run these from the repository root.

| Command | What it does |
| --- | --- |
| `make generate` | Generates Go code (ogen and sqlc) and the TypeScript API types. Needs frontend dependencies (run `make -C frontend setup` once) |
| `make sqlc` | Generates Go code from the SQL queries with sqlc (backend only) |
| `make migrate` | Applies the database migrations |
| `make migrate-down` | Rolls back the last migration |
| `make migrate-status` | Shows which migrations are applied |
| `make lint` | Lints the OpenAPI spec (needs frontend dependencies, as above). It does not check Go code; CI runs `gofmt`, `go vet` and `golangci-lint` for that |
