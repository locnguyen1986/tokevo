#!/usr/bin/env bash
set -euo pipefail

name="frozen-api-pin"

gw="${GATEWAY_URL:-http://localhost:8080}"

check() {
  local method="$1"
  local path="$2"
  local body="${3:-}"
  local code
  if [ -n "$body" ]; then
    code=$(curl -s -o /dev/null -w "%{http_code}" -X "$method" "$gw$path" \
      -H 'Content-Type: application/json' \
      --data-raw "$body" || true)
  else
    code=$(curl -s -o /dev/null -w "%{http_code}" -X "$method" "$gw$path" || true)
  fi
  case "$code" in
    200|400|401|403|405|415|422)
      echo "  ${method} ${path} -> ${code} (route present)"
      return 0
      ;;
    404)
      echo "✗ ${name}: ${method} ${path} -> 404 (frozen path missing)"
      return 1
      ;;
    000|5??)
      echo "✗ ${name}: ${method} ${path} -> ${code} (gateway or core unreachable or failing)"
      return 1
      ;;
    *)
      echo "  ${method} ${path} -> ${code} (treated as present)"
      return 0
      ;;
  esac
}

failures=0
check POST /v1/chat/completions '{"model":"none","messages":[]}' || failures=$((failures + 1))
check POST /v1/messages           '{"model":"none","messages":[]}' || failures=$((failures + 1))
check POST /v1/responses          '{"model":"none","input":""}'     || failures=$((failures + 1))

if [ "$failures" -gt 0 ]; then
  echo "✗ ${name}: ${failures} frozen path(s) failed"
  exit 1
fi
echo "✓ ${name} clean"
