#!/usr/bin/env bash
# The README quickstart, checked: `make start` must set up, start and onboard Lite
# with no input, then the app, the console and the administrator sign-in must answer.
set -euo pipefail
RUNNER_TEMP=${RUNNER_TEMP:-$(mktemp -d)}
trap 'docker compose ps; docker compose logs --tail 100' ERR

# stdout carries only the JSON document; the generated password goes to stderr.
make -s start ADMIN_EMAIL=owner@example.com ARGS="--preset demo --json" >"$RUNNER_TEMP/onboard.json" 2> >(grep -v 'with password:' >&2)
jq -e '.ok and .metering.requests == 2' "$RUNNER_TEMP/onboard.json" >/dev/null
make -s doctor

for _ in $(seq 1 60); do
  id=$(docker compose ps -q tokevo-lite)
  [ "$(docker inspect -f '{{.State.Health.Status}}' "$id")" = healthy ] && break
  sleep 5
done
[ "$(docker inspect -f '{{.State.Health.Status}}' "$id")" = healthy ]

curl -fsS http://localhost:8080/healthz >/dev/null
curl -fsS http://localhost:8080/ | grep -qi '<title>[^<]*tokevo'
curl -fsS http://localhost:8081/ | grep -qi '<title>[^<]*tokevo'

password=$(sed -n 's/^TOKEVO_LITE_ADMIN_PASSWORD=//p' .env)
token=$(jq -n --arg p "$password" '{email: "owner@example.com", password: $p}' |
  curl -fsS -H 'Content-Type: application/json' -H 'Origin: http://localhost:8080' \
    --data-binary @- http://localhost:8080/auth/password/login | jq -re '.access_token')
curl -fsS -H "Authorization: Bearer $token" http://localhost:8080/v1/me/identity >/dev/null
echo "Tokevo Lite is up and the administrator can sign in."
