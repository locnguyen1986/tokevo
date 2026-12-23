#!/usr/bin/env bash
# Switches billing on for Tokevo Lite with Docker, and starts it:
#
#   bash scripts/billing.sh     (make billing)
#
# Adds TOKEVO_LITE_BILLING and a database password to .env, gives the running
# database a role for the billing service, then builds and starts Lite. Safe to
# repeat. Nobody is charged until billing is enforced for an organization.
set -euo pipefail
cd "$(dirname "$0")/.."

[ -e .env ] || { echo "There is no .env yet: run 'make setup ADMIN_EMAIL=you@example.com' first." >&2; exit 1; }
umask 077
[ -z "$(tail -c1 .env)" ] || echo >> .env
grep -q '^LITE_POSTGRES_BILLING_PASSWORD=.' .env || echo "LITE_POSTGRES_BILLING_PASSWORD=$(openssl rand -hex 24)" >> .env
if grep -q '^TOKEVO_LITE_BILLING=' .env; then
  sed -i.bak 's/^TOKEVO_LITE_BILLING=.*/TOKEVO_LITE_BILLING=true/' .env && rm -f .env.bak
else
  echo "TOKEVO_LITE_BILLING=true" >> .env
fi

docker compose up -d --wait lite-db
docker compose exec -T lite-db sh -s < infra/docker/lite-db-billing.sh
docker compose up -d --build
