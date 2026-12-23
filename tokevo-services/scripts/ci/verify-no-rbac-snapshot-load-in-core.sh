#!/usr/bin/env bash
set -euo pipefail

name="verify-no-rbac-snapshot-load-in-core"

if [ ! -d services/core/internal/handlers ]; then
  echo "✓ ${name} clean (no core/internal/handlers tree)"
  exit 0
fi

matches=$(grep -rnE 'LoadUserAccess\s*\(' services/core/internal/handlers --include='*.go' 2>/dev/null \
  | grep -v '^services/core/internal/handlers/platform/internalapi/' \
  | grep -v '^services/core/internal/handlers/people/rbac/handler.go:' \
  | grep -vE ':[0-9]+:\s*//' \
  || true)

if [ -n "$matches" ]; then
  echo "✗ ${name}: LoadUserAccess called outside services/core/internal/handlers/platform/internalapi/"
  echo "$matches"
  exit 1
fi

echo "✓ ${name} clean"
