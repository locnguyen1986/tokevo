#!/usr/bin/env bash
# Verifies that snapshot loads (rbac.Service.LoadUserAccess) only happen
# in the internalapi surface inside core. Gateway is the
# single owner of the snapshot cache; core only exposes the loader via
# /v1/internal/principals/:id/access-snapshot for the gateway to call.
#
# Any other reader inside internal/core/* would be a re-introduction of
# the dual-cache anti-pattern.
#
# Exception: services/core/internal/handlers/people/rbac/handler.go
# hosts MyPermissions, the user-facing endpoint the frontend hits to gate
# UI affordances. It legitimately needs the full snapshot.
set -euo pipefail

name="verify-no-rbac-snapshot-load-in-core"

if [ ! -d services/core/internal/handlers ]; then
  echo "✓ ${name} clean (no core/internal/handlers tree)"
  exit 0
fi

# Match: rbac.Service.LoadUserAccess(...) / .LoadUserAccess(...) /
# rbacService.LoadUserAccess(...). Filter out the legitimate caller and
# obvious comment lines.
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
