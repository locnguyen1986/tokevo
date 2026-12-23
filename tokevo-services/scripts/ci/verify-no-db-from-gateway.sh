#!/usr/bin/env bash
set -euo pipefail

name="verify-no-db-from-gateway"

if [ ! -d services/core/internal/gateway ]; then
  echo "✓ ${name} clean (no core/internal/gateway tree)"
  exit 0
fi

pattern='"gorm\.io/|"database/sql"|"github.com/jackc/pgx|"github.com/lib/pq|pgxpool\.|gorm\.DB'

matches=$(grep -rnE "$pattern" services/core/internal/gateway --include='*.go' 2>/dev/null \
  | grep -v '^services/core/internal/gateway/rbac/cache/' \
  || true)

if [ -n "$matches" ]; then
  echo "✗ ${name}: DB imports found inside services/core/internal/gateway/"
  echo "$matches"
  exit 1
fi

echo "✓ ${name} clean"
