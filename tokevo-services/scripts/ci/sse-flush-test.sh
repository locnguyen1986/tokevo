#!/usr/bin/env bash
set -euo pipefail

name="sse-flush-test"

gw="${GATEWAY_URL:-http://localhost:8080}"

headers_file="$(mktemp)"
trap 'rm -f "$headers_file"' EXIT

http_code=$(curl -s -o /dev/null -D "$headers_file" -w "%{http_code}" \
  -X POST "$gw/v1/responses" \
  -H 'Content-Type: application/json' \
  -H 'Accept: text/event-stream' \
  --data-raw '{"model":"none","input":"","stream":true}' \
  --max-time 10 \
  || true)

case "$http_code" in
  502|503)
    echo "✗ ${name}: SSE-capable endpoint returned ${http_code} (gateway → core unreachable)"
    cat "$headers_file"
    exit 1
    ;;
  000)
    echo "✗ ${name}: curl could not reach ${gw} (connection failed)"
    exit 1
    ;;
  *)
    echo "  /v1/responses (stream=true) -> ${http_code} (dispatcher alive)"
    ;;
esac

if [ "$http_code" = "200" ]; then
  if ! grep -iE 'content-type:\s*text/event-stream|transfer-encoding:\s*chunked' "$headers_file" >/dev/null; then
    echo "✗ ${name}: 200 response was not streamed (no chunked encoding / no text/event-stream)"
    cat "$headers_file"
    exit 1
  fi
fi

echo "✓ ${name} clean"
