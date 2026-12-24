#!/usr/bin/env bash
set -euo pipefail

name="verify-no-keycloak-import-in-core"

if [ ! -d services/core/internal/handlers ]; then
  echo "✓ ${name} clean (no core/internal/handlers tree)"
  exit 0
fi

matches=$(grep -rnE 'keycloak|Keycloak' services/core/internal/handlers --include='*.go' 2>/dev/null \
  | grep -vE ':[0-9]+:\s*//' \
  | grep -vE ':[0-9]+:\s*\*' \
  || true)

if [ -n "$matches" ]; then
  echo "✗ ${name}: Keycloak reference in non-comment code inside services/core/internal/handlers/"
  echo "$matches"
  exit 1
fi

echo "✓ ${name} clean"
