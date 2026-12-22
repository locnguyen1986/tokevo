#!/usr/bin/env bash
# The README quickstart, checked: `make setup && make up`, then the app, the
# console and the administrator sign-in must answer.
set -euo pipefail
trap 'docker compose ps; docker compose logs --tail 100' ERR

make setup ADMIN_EMAIL=owner@example.com >/dev/null
make up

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
