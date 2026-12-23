#!/usr/bin/env bash
set -euo pipefail

ATTEMPTS="${1:-60}"
SLEEP="${2:-2}"

PROJECT="${COMPOSE_PROJECT_NAME:-tokevo}"
DB_CONTAINER="${DB_CONTAINER:-${PROJECT}-api-db-1}"
PGUSER_="${POSTGRES_USER:-tokevo}"
PGDB_="${POSTGRES_DB:-tokevo}"

PROBE_SQL="select to_regclass('tokevo_auth.organizations') is not null"

for i in $(seq 1 "$ATTEMPTS"); do
  if out=$(docker exec "$DB_CONTAINER" psql -U "$PGUSER_" -d "$PGDB_" -tAc "$PROBE_SQL" 2>/dev/null); then
    if [ "$(echo "$out" | tr -d '[:space:]')" = "t" ]; then
      echo "  migrations applied (tokevo_auth.organizations present)"
      exit 0
    fi
  fi
  echo "  waiting for migrations... $i/$ATTEMPTS"
  sleep "$SLEEP"
done

echo "ERROR: migrations did not complete after $((ATTEMPTS * SLEEP))s." >&2
echo "  The tokevo_auth schema is created by tokevo-auth, so check that first:" >&2
echo "    docker logs ${PROJECT}-tokevo-auth-1" >&2
echo "    docker logs ${PROJECT}-tokevo-core-1" >&2
echo "  A repeated 'password authentication failed for user \"$PGUSER_\"' usually means" >&2
echo "  another container shares the 'api-db' network alias — verify with:" >&2
echo "    docker network inspect ${PROJECT}_default" >&2
exit 1
