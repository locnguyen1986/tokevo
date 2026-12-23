#!/usr/bin/env bash
# `make start`: write .env, start Tokevo Lite with Docker, then run onboarding.
# Progress goes to stderr. A step that fails says what to do next, and with
# --json it also prints the same {"ok": false, "error", "hint"} as onboarding.
set -uo pipefail
cd "$(dirname "$0")/.."

fail() {
  echo "error: $1" >&2
  echo "  fix: $2" >&2
  for arg in "${args[@]}"; do
    [ "$arg" = --json ] && python3 -c 'import json, sys; print(json.dumps({"ok": False, "error": sys.argv[1], "hint": sys.argv[2]}))' "$1" "$2"
  done
  exit 1
}

args=("$@")
[ ${#args[@]} -gt 0 ] || args=(--preset demo --yes)

command -v docker >/dev/null || fail "Docker is not installed" "Install Docker, or run Tokevo without it: tokevo up"
docker compose version >/dev/null 2>&1 || fail "Docker Compose v2 is not installed" "Install the Docker Compose plugin, or run: tokevo up"
docker info >/dev/null 2>&1 || fail "Docker is not running, or you may not use it" "Start Docker and check that 'docker ps' works, or run: tokevo up"

if [ ! -e .env ]; then
  ADMIN_EMAIL="${ADMIN_EMAIL:-admin@tokevo.local}" bash scripts/setup.sh >&2 || fail "could not write .env" "Check that this folder is writable and openssl is installed"
fi

log=$(mktemp)
trap 'rm -f "$log"' EXIT
start=(docker compose up -d --build)
grep -q '^TOKEVO_LITE_BILLING=true' .env && start=(bash scripts/billing.sh)
if ! "${start[@]}" 2>&1 | tee "$log" >&2; then
  if grep -qE 'port is already allocated|address already in use' "$log"; then
    fail "port 8080 or 8081 is already in use" "Stop the other program, or set TOKEVO_LITE_WEB_HOST_PORT and TOKEVO_LITE_ADMIN_HOST_PORT in .env"
  elif grep -qi 'no space left on device' "$log"; then
    fail "the disk is full" "Free space with: docker system prune, then run make start again"
  fi
  fail "Docker could not build or start Tokevo: $(grep -iE 'error|failed' "$log" | tail -1 | cut -c1-300)" "Read the output above, then run make start again; it is safe to repeat"
fi

python3 scripts/onboard/onboard.py --lite "${args[@]}"
