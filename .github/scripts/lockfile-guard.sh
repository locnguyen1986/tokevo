#!/usr/bin/env bash
# Enforce the repo's "one lockfile" convention.
# pnpm-lock.yaml at the repo root is canonical; any package-lock.json or
# bun.lock is rejected.

set -euo pipefail

UNEXPECTED=$(git ls-files \
  | grep -E '(^|/)(package-lock\.json|bun\.lock)$' \
  || true)

if [[ -n "$UNEXPECTED" ]]; then
  echo "::error::Unexpected lockfiles:"
  echo "$UNEXPECTED" | sed 's/^/  - /'
  echo ""
  echo "pnpm is the default JS package manager (root pnpm-lock.yaml)."
  echo "If your workspace genuinely needs its own lockfile, document"
  echo "the reason and exempt its path in this script."
  exit 1
fi

echo "OK — all lockfiles accounted for."
