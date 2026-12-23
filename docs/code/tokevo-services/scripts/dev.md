# tokevo-services/scripts/dev

## seed-usage-analytics.sh

- `set -euo pipefail`: Seed a local stack with realistic multi-level usage so the Analytics page (tokevo-web /analytics, tokevo-admin /usage) has something to render at every scope: two organizations, teams, members, API keys, ~50k requests over 90 days with models, providers, latency, errors and cache traffic.

  The org, teams and the preview user's keys are created THROUGH THE API so the RBAC assignments (org owner, team owner) are real. Everything the API cannot mint for a stranger — other members, their keys, the usage rows themselves — is inserted directly; the rollups are then derived the way the schema derives them, under the same `tokevo.usage_rollup_write` declaration the batch writer uses.

  Refuses to run twice (looks for its own request ids). DEV ONLY: never point this at a shared database.

  ```text
  GATEWAY=http://localhost:28080 DB_CONTAINER=tokevo-an-api-db-1 \
    bash tokevo-services/scripts/dev/seed-usage-analytics.sh
  ```
- `DAILY="${DAILY:-520}"`: Requests per day for the main org (the second org gets a fifth of it).
- `ensure_org() {`: name -> id (the server suffixes slugs, so match on the name)
- `JWT=$(curl -sS -f -X POST "$GATEWAY/auth/preview-login" -H 'Content-Type: application/json' | json "['acces...`: The delegation JWT carries the active org; mint a fresh session token so the admin routes below act inside Acme.
- `ensure_team() {`: name slug description -> internal id

## seed-usagestub-provider.sh

- `set -euo pipefail`: Register tests/cmd/usagestub as a PRICED provider on a local stack, so paid inference can run through the credit gate with no real provider key.

  Idempotent: re-running finds the existing provider and re-applies the price. Prints `TEST_BILLING_PAID_MODEL=<model_public_id>` last, for the e2e suite.

  ```text
  GW=http://localhost:8080 USAGESTUB_URL=http://usagestub:9876/v1 bash scripts/dev/seed-usagestub-provider.sh
  ```

  USAGESTUB_URL is the address CORE reaches the stub on (the compose service name), not the host port. The price is $1.00 per 1K prompt tokens and $2.00 per 1K completion tokens — deliberately large, so the stub's fixed 13/7 tokens settle as a visible $0.027 rather than a rounding artefact.
- `curl -fsS -o /dev/null -X POST "$GW/v1/me/bootstrap" "${auth[@]}" -d '{}'`: On a fresh database core has no row for this user until bootstrap runs, and a price names its author.
- `PID=$(echo "$PROVIDERS" | NAME="$PROVIDER_NAME" py "import os,sys,json`: Operator-supplied names reach python through the environment, not the source text — a value spliced into `-c` is code.
- `ROWS=$(curl -sS "$GW/v1/admin/models/provider-models" "${auth[@]}" | PID="$PID" py "import os,sys,json`: Price EVERY model the provider serves, not just the one we chat with: core refuses to boot at TOKEVO_BILLING_MODE=AUTHORITY while any servable provider-model row has no catalog pricing (its cost would be invented at the $3/$6 per 1M fallback), and usagestub also exposes "usagestub-error".

  Prices and activation go through the catalog admin API: the price is an OVERRIDE on the offering itself, because only an edit that targets an offering writes its provider_models.pricing when that is still empty (a model default is not mirrored into such an offering, which then stays unbillable and bypasses the credit gate). The offering is activated after it is priced. An offering already on the fixture price with a populated billing price gets no new version, so a re-run writes nothing. The script fails unless the offering's billing price is populated afterwards.
