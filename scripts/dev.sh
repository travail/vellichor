#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

# Local dev config; Makefile's .env target creates .env from .env.example on
# first run. Sourced here (rather than via Makefile) so it reads as plain
# shell/dotenv syntax and only affects this script's environment.
if [ -f .env ]; then
  set -a
  . ./.env
  set +a
fi

SERVER_PID=
FRONTEND_PID=
FAILED_NAME=
FAILED_LOG=

# Each job's combined stdout/stderr is teed to one of these so that, if it's
# the one that dies, cleanup can replay its output below the other job's own
# teardown noise ([ELIFECYCLE], "Terminated: 15") instead of leaving the real
# cause buried above it.
SERVER_LOG=$(mktemp)
FRONTEND_LOG=$(mktemp)

# Prints $1 and the pid of every process descended from it, one per line.
# `go run` and `pnpm dev` don't exec over themselves, so $1 alone is only
# the tree's root -- the actual `server`/`vite` binary is a child (or
# grandchild) that has to be found and signalled on its own, rather than
# trusting bash job control to have put the whole job into one killable
# process group.
collect_tree() {
  local pid="$1" child
  printf '%s\n' "$pid"
  for child in $(pgrep -P "$pid" 2>/dev/null); do
    collect_tree "$child"
  done
}

cleanup() {
  trap - TERM INT EXIT
  # Walk both jobs' process trees now, before sending any signal, so
  # every pid below gets terminated even if a parent dies partway through.
  pids=
  for pid in "$SERVER_PID" "$FRONTEND_PID"; do
    if [ -n "$pid" ]; then
      pids="$pids $(collect_tree "$pid")"
    fi
  done
  # Guard every kill/[ so a missing pid (ESRCH) does not abort cleanup under set -e.
  for pid in $pids; do
    kill -TERM "$pid" 2>/dev/null || true
  done
  # vite's dev server (chokidar's file watcher, in particular) can take
  # several seconds to exit after SIGTERM. Give the tree a grace period,
  # then escalate to SIGKILL so a leftover vite doesn't hold port 5173
  # (strictPort: true) on the next `make dev`.
  for _ in $(seq 1 10); do
    alive=
    for pid in $pids; do
      kill -0 "$pid" 2>/dev/null && alive=1
    done
    [ -z "$alive" ] && break
    sleep 1
  done
  for pid in $pids; do
    kill -KILL "$pid" 2>/dev/null || true
  done
  # Printed last, after the other job's own teardown noise above, so it's
  # the last thing dev.sh itself outputs. Only set on an actual crash, never
  # on a plain Ctrl-C.
  if [ -n "$FAILED_NAME" ]; then
    echo
    echo "----- make dev: $FAILED_NAME failed; last 40 lines of its output -----"
    tail -n 40 "$FAILED_LOG" || true
    echo "----- end of $FAILED_NAME's output -----"
  fi
  rm -f "$SERVER_LOG" "$FRONTEND_LOG" 2>/dev/null || true
  true
}
trap cleanup TERM INT EXIT

# </dev/null detaches stdin so a backgrounded job (vite's interactive
# keybindings, e.g.) cannot be stopped by SIGTTIN.
# Process substitution (> >(tee ...)) keeps $! pointing at the command
# itself rather than tee, so collect_tree walks the real job tree.
go -C backend run ./cmd/server </dev/null > >(tee "$SERVER_LOG") 2>&1 &
SERVER_PID=$!

(cd frontend && pnpm dev </dev/null) > >(tee "$FRONTEND_LOG") 2>&1 &
FRONTEND_PID=$!

# wait -n (bash >= 4.3) is unavailable on macOS's shipped /bin/bash
# (3.2.57), so poll until either job has exited instead.
while kill -0 "$SERVER_PID" 2>/dev/null && kill -0 "$FRONTEND_PID" 2>/dev/null; do
  sleep 1
done

if kill -0 "$SERVER_PID" 2>/dev/null; then
  DEAD_PID=$FRONTEND_PID
  FAILED_NAME=frontend
  FAILED_LOG=$FRONTEND_LOG
else
  DEAD_PID=$SERVER_PID
  FAILED_NAME=server
  FAILED_LOG=$SERVER_LOG
fi

STATUS=0
wait "$DEAD_PID" || STATUS=$?
exit "$STATUS"
