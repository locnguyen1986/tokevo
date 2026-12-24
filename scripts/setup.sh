#!/usr/bin/env bash
# Writes the root .env that compose.yml (Tokevo Lite) reads, with generated
# passwords. Never overwrites an existing file.
#
#   ADMIN_EMAIL=you@example.com bash scripts/setup.sh
set -euo pipefail
cd "$(dirname "$0")/.."

if [ -e .env ]; then
  echo ".env already exists; leaving it unchanged."
  exit 0
fi

email=${ADMIN_EMAIL:-}
if [ -z "$email" ] && [ -t 0 ]; then
  read -r -p "Administrator email: " email
fi
if [[ ! "$email" =~ ^[^[:space:]@]+@[^[:space:]@]+$ ]]; then
  echo "Set ADMIN_EMAIL to the first administrator's address, for example: make setup ADMIN_EMAIL=you@example.com" >&2
  exit 1
fi

secret() { openssl rand -hex 24; }
admin_password=$(secret)
umask 077
{
  echo "LITE_POSTGRES_SUPERUSER_PASSWORD=$(secret)"
  echo "LITE_POSTGRES_AUTH_PASSWORD=$(secret)"
  echo "LITE_POSTGRES_CORE_PASSWORD=$(secret)"
  echo "TOKEVO_LITE_ADMIN_EMAIL=$email"
  echo "# Used once, on the first start. Remove this line and run 'make up' again afterwards."
  echo "TOKEVO_LITE_ADMIN_PASSWORD=$admin_password"
  echo
  cat tokevo-services/services/lite/internal/launcher/settings.env.example
} > .env

echo "Wrote .env. Sign in as $email with password: $admin_password"
