#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

TEST_DATABASE_URL="${TEST_DATABASE_URL:-postgres://vellichor:vellichor@127.0.0.1:5432/vellichor_test?sslmode=disable}"
E2E_PORT="${E2E_PORT:-18080}"
E2E_USER_EMAIL="${E2E_USER_EMAIL:-e2e-user@example.com}"
E2E_USER_NAME="${E2E_USER_NAME:-e2e-user}"
E2E_USER_PASSWORD="${E2E_USER_PASSWORD:-e2e-password-1234}"

export TEST_DATABASE_URL E2E_PORT E2E_USER_EMAIL E2E_USER_NAME E2E_USER_PASSWORD

SERVER_BIN="$(mktemp "${TMPDIR:-/tmp}/vellichor-e2e-server.XXXXXX")"
SERVER_LOG="$(mktemp "${TMPDIR:-/tmp}/vellichor-e2e-log.XXXXXX")"
SERVER_PID=""

cleanup() {
  if [ -n "$SERVER_PID" ]; then
    kill -TERM "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -f "$SERVER_BIN" "$SERVER_LOG"
}
trap cleanup EXIT INT TERM

go -C backend run ./cmd/e2eseed
go -C backend build -o "$SERVER_BIN" ./cmd/server

if [ "${SKIP_FRONTEND_BUILD:-0}" != "1" ]; then
  (cd frontend && pnpm vite build)
elif [ ! -f frontend/dist/index.html ]; then
  echo "e2e: SKIP_FRONTEND_BUILD=1 is set but frontend/dist/index.html is missing" >&2
  exit 1
fi

SERVER_ADDR="127.0.0.1:${E2E_PORT}" \
DATABASE_URL="$TEST_DATABASE_URL" \
JWT_SECRET="${JWT_SECRET:-MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=}" \
OAUTH_STATE_SECRET="${OAUTH_STATE_SECRET:-ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NzY1NDMyMTA=}" \
EMAIL_CIPHER_KEY="${EMAIL_CIPHER_KEY:-MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=}" \
COOKIE_SECURE="false" \
ALLOWED_ORIGINS="http://127.0.0.1:${E2E_PORT}" \
PAGEMETA_DISABLED="true" \
STATIC_DIR="frontend/dist" \
"$SERVER_BIN" >"$SERVER_LOG" 2>&1 &
SERVER_PID=$!

ready=0
for _ in $(seq 1 50); do
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then
    echo "e2e: server exited unexpectedly" >&2
    cat "$SERVER_LOG" >&2
    exit 1
  fi
  if curl -fsS "http://127.0.0.1:${E2E_PORT}/readyz" >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 0.2
done

if [ "$ready" -ne 1 ]; then
  echo "e2e: server did not become ready on port ${E2E_PORT}" >&2
  cat "$SERVER_LOG" >&2
  exit 1
fi

(cd frontend && pnpm exec playwright test)

if grep -q 'pagemeta: fetch page metadata failed' "$SERVER_LOG"; then
  echo "e2e: unexpected pagemeta fetch failure logged" >&2
  grep 'pagemeta: fetch page metadata failed' "$SERVER_LOG" >&2
  exit 1
fi
