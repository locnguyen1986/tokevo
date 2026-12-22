#!/usr/bin/env bash
# Enforce the repo's "one lockfile" convention.
# pnpm-lock.yaml at the repo root is canonical. Deliberate carve-outs:
#   tokevo-services/tests/e2e/playwright/package-lock.json — Playwright e2e
#     harness inside tokevo-services, which is deliberately excluded from the
#     pnpm workspace (Go multi-module project); it is a standalone npm project
#     and pins @playwright/test with its own lockfile.
# Any other stray package-lock.json or bun.lock is rejected.

set -euo pipefail

ALLOWLIST='^(tokevo-services/tests/e2e/playwright/package-lock\.json)$'

UNEXPECTED=$(git ls-files \
  | grep -E '(^|/)(package-lock\.json|bun\.lock)$' \
  | grep -Ev "$ALLOWLIST" \
  || true)

if [[ -n "$UNEXPECTED" ]]; then
  echo "::error::Unexpected lockfiles outside the carve-out allowlist:"
  echo "$UNEXPECTED" | sed 's/^/  - /'
  echo ""
  echo "pnpm is the default JS package manager (root pnpm-lock.yaml)."
  echo "If your workspace genuinely needs its own lockfile, document"
  echo "the reason and add the path to the ALLOWLIST in this script."
  exit 1
fi

echo "OK — all lockfiles accounted for."
