# vellichor

Monorepo with a Go backend (`backend/`), a frontend (`frontend/`) and the OpenAPI spec (`spec/`).
This README covers setting up the backend and the frontend for local development.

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
2. Starts the database, waits until it is healthy and creates the three databases if they are missing (`make db-up`).
3. Applies the migrations to the development database (`make migrate`).
4. Installs the frontend dependencies (`make setup-frontend`).
5. Starts both the API server (`:8080` unless `SERVER_ADDR` is set) and the frontend Vite dev server (<http://localhost:5173>)
   in the foreground (`./scripts/dev.sh`). Open <http://localhost:5173> in a browser. Stop both with Ctrl-C (if either
   exits, the other is stopped as well); the database container keeps running until you run `make db-down`.

If you keep your own `.env`, set `JWT_SECRET` and `EMAIL_CIPHER_KEY` in it first. They are empty in `.env.example`,
and the server exits with an error if they are left blank. `EMAIL_CIPHER_KEY` must be base64 that
decodes to exactly 32 bytes, and `JWT_SECRET` must be base64 that decodes to at least 32 bytes, which is what
`openssl rand -base64 32` produces. For local HTTP development, set `COOKIE_SECURE=false` in `.env` (it defaults to
`true` when unset).

The backend tools (ogen, goose, sqlc) are declared in `backend/go.mod` and run through `go tool`,
so no separate install step is needed. Do not run `make setup` just to get started: it runs `go get tool`,
which upgrades the dependencies in `backend/go.mod` and `backend/go.sum`.

### Google sign-in

Google sign-in (and sign-up, which automatically creates a user on first sign-in) is optional. Leave `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` and `GOOGLE_REDIRECT_URL` empty in `.env` to disable it (`GET /api/auth/google` and `POST /api/auth/google/callback` then respond `501`); setting only some of them causes the server to fail on startup.

To enable it in local development:

1. In the [Google Cloud console](https://console.cloud.google.com/), configure the OAuth consent screen under **APIs & Services** (or **Google Auth Platform**). If the app is in testing mode, add your Google account under **Test users**.
2. Create an **OAuth client ID** under **Credentials** with application type **Web application**, and add `http://localhost:5173/auth/google/callback` to **Authorized redirect URIs**.
3. Set the issued credentials and redirect URL in `.env`:

```sh
GOOGLE_CLIENT_ID=<your-client-id>
GOOGLE_CLIENT_SECRET=<your-client-secret>
GOOGLE_REDIRECT_URL=http://localhost:5173/auth/google/callback
OAUTH_STATE_SECRET=<base64-encoded-32-byte-secret>
```

Open the app in your browser using the exact same host and port as `GOOGLE_REDIRECT_URL` (`http://localhost:5173` by default, not `http://127.0.0.1:5173`): `GoogleCallbackPage` validates the `state` saved in `sessionStorage`, which is scoped by origin. If you run Vite on another port (e.g., `pnpm vite --port 5174`), or test the production container on `:8080`, update both `GOOGLE_REDIRECT_URL` and the authorized redirect URI in Google Cloud console to match.

## Frontend

A React single-page app built with Vite, in `frontend/`. `make dev` starts the frontend dev server alongside the API
server, so open <http://localhost:5173> once `make dev` is running.

The dev server listens on port 5173 only. If it is taken, for instance by another worktree, run
`pnpm vite --port 5174` in `frontend/`. The API port (8080) is shared by all worktrees too.

The app calls the API under `/api` (`/api/bookmarks` for `/bookmarks`) so that API paths do not collide with page URLs. The backend mounts the API under `/api/` in both development and production; in production, setting `STATIC_DIR` makes the Go server also serve the built `frontend/dist` assets and SPA fallback from `/` on the same origin.

To build and run the production container locally (using `vellichor_production`; `.env` and `PROD_DATABASE_URL` are required, and the `migrate` service runs automatically before `app` starts):

```sh
make db-up
PROD_DATABASE_URL=postgres://vellichor:vellichor@db:5432/vellichor_production?sslmode=disable \
  docker compose --profile prod up --build
```

To build a feature's page:

- Pages are in `src/routes/` and registered in `src/router.tsx`.
- Put API calls in `src/api/<feature>.ts`, built on `apiFetch` (or `apiRequest` for non-JSON bodies) from
  `src/api/client.ts`. They send same-origin session cookies, refresh automatically on 401 once, and throw `ApiError`.
  Load data with `useApiResource`.
- `useAuth()` gives the signed-in user, `signIn(user)` and `signOut()`.
- Show errors with `ErrorNotice`. Never display `ApiError.detail`.
- Tests sit next to the code; `src/components/ErrorNotice.test.tsx` is an example.

## Databases

One PostgreSQL container (`docker-compose.yml`, project name `vellichor`, listening on `127.0.0.1:5432` only) holds
one database per environment:

| Database | Used by |
| --- | --- |
| `vellichor_development` | `make dev`, through `DATABASE_URL` in `.env` |
| `vellichor_test` | the Go tests (`make test`, `make backend-test`, CI), through `TEST_DATABASE_URL` |
| `vellichor_production` | the production container (`docker compose --profile prod up --build`). Requires `.env` and `PROD_DATABASE_URL`; the `migrate` service runs automatically before `app` starts |

The project name is fixed, so every git worktree of this repository shares the same container and data volume.
Port 5432 must be free, so stop any other PostgreSQL that publishes it before `make db-up`.

The integration tests connect to `TEST_DATABASE_URL` only, never to `DATABASE_URL`, and fail unless the database name
ends in `_test`. When `TEST_DATABASE_URL` is unset they are skipped, except when the `CI` environment variable is set
(as GitHub Actions does), where they fail instead. If your shell sets `CI`, run `make test` rather than a bare
`go test ./...`.

### Upgrading from the single-database setup

1. In `.env`, set `DATABASE_URL` to `.../vellichor_development?sslmode=disable` and delete the `POSTGRES_*` lines
   (the compose file no longer reads `.env`). If you leave the old `DATABASE_URL`, `make dev` still works, because the
   old `vellichor` database is still there, and silently keeps using it.
2. Run `make db-up`. On an existing volume the old `vellichor` database is kept and an empty `vellichor_development`
   is created next to it. If you do not need the old data, leave `vellichor` alone.
3. To keep the old data, rename the database before `make db-up` (with no connections open to it), from the
   `postgres` database:
   `docker compose exec -T db psql -U vellichor -d postgres -c 'ALTER DATABASE vellichor RENAME TO vellichor_development'`

## Try the API

With the server running, call it from another terminal.

Sign in. This sets the `vellichor_access` and `vellichor_refresh` HttpOnly cookies and returns the user JSON for a valid account, or `401` otherwise:

```sh
curl -i -c cookies.txt -X POST localhost:8080/api/signin \
  -H 'Content-Type: application/json' \
  -d '{"email":"tester@example.com","password":"password123"}'
```

Call an authenticated endpoint with the cookie jar:

```sh
curl -i -b cookies.txt localhost:8080/api/users/me
```

Sign-up does not deliver the verification email yet, so there is no way to get a verification token through the API.
To get an account for local testing, insert one directly. The hash below is bcrypt of `password123`
and is for local development only:

```sh
docker compose exec -T db psql -U vellichor -d vellichor_development -c \
  "INSERT INTO users (id, name, email, password_hash) VALUES (gen_random_uuid(), 'tester', 'tester@example.com', '\$2a\$10\$ZksEHuj5uxEFMllctoVaY.P1C2wLQvEUPufRpM2WzCLisiHGSvT3W')"
```

## Development commands

Run these from the repository root.

| Command | What it does |
| --- | --- |
| `make dev` | Creates `.env` if missing, starts and migrates the database, installs frontend dependencies, and runs the API and frontend dev servers |
| `make setup-frontend` | Installs frontend dependencies (`pnpm install`) |
| `make generate` | Generates Go code (ogen and sqlc) and the TypeScript API types. Needs frontend dependencies (`make dev` installs them, or run `make setup-frontend` once) |
| `make sqlc` | Generates Go code from the SQL queries with sqlc (backend only) |
| `make db-up` | Starts PostgreSQL, waits until it is healthy and creates the three databases if missing |
| `make db-down` | Stops PostgreSQL. The data volume is kept |
| `make db-create` | Creates the development, test and production databases if missing (`make db-up` runs it) |
| `make test` | Starts and migrates the test database, runs the Go tests against it, then runs the frontend tests |
| `make backend-test` | Starts and migrates the test database, then runs the backend Go tests |
| `make typecheck` | Type checks the frontend |
| `make build` | Builds the frontend into `frontend/dist` and compiles the backend |
| `make docker-build` | Builds the production container image (`vellichor:local`) |
| `make db-reset-test` | Drops and recreates the test database, then migrates it |
| `make migrate` | Applies the database migrations to the development database (`DATABASE_URL` in `.env`) |
| `make migrate-test` | Applies the database migrations to the test database |
| `make migrate-production` | Applies the database migrations to the local production database |
| `make migrate-down` | Rolls back the last migration of the development database |
| `make migrate-status` | Shows which migrations are applied to the development database |
| `make vet` | Runs `go vet` on the backend |
| `make lint` | Lints the backend (`gofmt`, `go vet`, and `golangci-lint` when available) and the frontend (ESLint and the OpenAPI spec; needs frontend dependencies) |

Individual targets in `backend/Makefile` and `frontend/Makefile` can also be invoked from the root without `-C` using `make backend-<target>` (e.g., `make backend-run`, `make backend-build`, `make backend-generate`, `make backend-vet`, `make backend-lint`) or `make frontend-<target>` (e.g., `make frontend-dev`, `make frontend-lint`, `make frontend-typecheck`, `make frontend-test`, `make frontend-build`, `make frontend-generate`, `make frontend-setup`). Note that `make backend-test` is not a plain passthrough: like `make test`, it starts and migrates the test database first. Root-only targets such as `make migrate-test` and `make migrate-production` do not have `backend-*` equivalents.
