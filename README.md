# vellichor

Monorepo with a Go backend (`backend/`), a frontend (`frontend/`) and the OpenAPI spec (`spec/`).
This README covers setting up the backend for local development.

## Prerequisites

- [mise](https://mise.jdx.dev/): run `mise install` to get the Go, Node and pnpm versions pinned in `mise.toml`
- Docker with Docker Compose v2 (`docker compose`)
- `openssl`
- `curl` (to try the API)

## Quick start

Run this from the repository root:

```sh
make dev
```

It runs these steps in order:

1. Creates `.env` from `.env.example` with a freshly generated `JWT_SECRET` and `EMAIL_CIPHER_KEY`
   (`openssl rand -base64 32`). An existing `.env` is never overwritten.
2. Starts the database and waits until it is healthy (`docker compose up -d --wait db`).
3. Applies the migrations (`make migrate`).
4. Starts the API server in the foreground (`make -C backend run`). It listens on `:8080` unless `SERVER_ADDR` is set.
   Stop it with Ctrl-C; the database container keeps running until you run `docker compose down`.

If you keep your own `.env`, set `JWT_SECRET` and `EMAIL_CIPHER_KEY` in it first. They are empty in `.env.example`,
and the server exits with `JWT_SECRET must be set` if they are left blank. `EMAIL_CIPHER_KEY` must be base64 that
decodes to exactly 32 bytes, which is what `openssl rand -base64 32` produces.

The backend tools (ogen, goose, sqlc) are declared in `backend/go.mod` and run through `go tool`,
so no separate install step is needed. Do not run `make setup` just to get started: it runs `go get tool`,
which upgrades the dependencies in `backend/go.mod` and `backend/go.sum`.

## Try the API

With the server running, call it from another terminal.

Sign in. This returns `{"token":"..."}` for a valid account and `401` otherwise:

```sh
curl -i -X POST localhost:8080/signin \
  -H 'Content-Type: application/json' \
  -d '{"email":"tester@example.com","password":"password123"}'
```

Call an authenticated endpoint with the token:

```sh
curl -i localhost:8080/users/me -H "Authorization: Bearer <token>"
```

Sign-up does not deliver the verification email yet, so there is no way to get a verification token through the API.
To get an account for local testing, insert one directly. The hash below is bcrypt of `password123`
and is for local development only:

```sh
docker compose exec -T db psql -U vellichor -d vellichor -c \
  "INSERT INTO users (id, name, email, password_hash) VALUES (gen_random_uuid(), 'tester', 'tester@example.com', '\$2a\$10\$ZksEHuj5uxEFMllctoVaY.P1C2wLQvEUPufRpM2WzCLisiHGSvT3W')"
```

## Development commands

Run these from the repository root.

| Command | What it does |
| --- | --- |
| `make dev` | Creates `.env` if missing, starts the database, applies the migrations and runs the API server |
| `make generate` | Generates Go code (ogen and sqlc) and the TypeScript API types. Needs frontend dependencies (run `make -C frontend setup` once) |
| `make sqlc` | Generates Go code from the SQL queries with sqlc (backend only) |
| `make migrate` | Applies the database migrations |
| `make migrate-down` | Rolls back the last migration |
| `make migrate-status` | Shows which migrations are applied |
| `make lint` | Lints the OpenAPI spec (needs frontend dependencies, as above). It does not check Go code; CI runs `gofmt`, `go vet` and `golangci-lint` for that |
