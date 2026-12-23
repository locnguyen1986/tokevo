# tokevo-services/tests/e2e/byok

## walk.sh

- `set -euo pipefail`: Bring your own key, end to end against a running stack with compose.dev.yml (byokstub fakes Anthropic and OpenAI):

  ```text
  add a key → it serves → metered at the internal price, charged nothing →
  the key is revoked upstream → auto-disabled → fallback to Tokevo →
  Your key only → 503 → an inference API key cannot touch provider keys.
  ```

  Usage: tokevo-services/tests/e2e/byok/walk.sh

  ```text
  GW=http://localhost:8080  STUB=http://localhost:9877
  ORG_ID=<an existing org to walk in; omitted = a fresh org, archived at the end>
  FALLBACK_PROVIDER=<platform provider public id to point at byokstub for the
  fallback leg; omitted = fallback assertions are skipped>
  DB_CONTAINER=tokevo-api-db-1  DB_SCHEMA=llm_api
  ```
- `if [ -z "$ORG_ID" ]; then`: Without ORG_ID the walk makes its own organization and archives it at the end, so it never switches features on, adds keys or writes usage in a real one.
- `for id in $(curl -fsS "$GW/v1/admin/active-org/provider-credentials" "${H[@]}" | json "' '.join(c['id'] for...`: Remove keys a previous run left, so the walk starts from zero.
- `[ "$row" = "org_key|byok_internal|0.004448|0.005560|0.000000|true" ] || die "usage row: $row"`: 1200 in + 300 out + 800 cache-read at $1.6/$8/$0.16 per M = 0.00192+0.0024+0.000128
- `st=$(curl -fsS "$GW/v1/responses" "${H[@]}" -d '{"model":"openai/gpt-6-sol","input":"remember this"}')`: A stored response lives in the org's OpenAI account: its follow-ups go there.
- `fable; fable`: the third 403 within 10 minutes denies it
- `fb=$(curl -fsS "$GW/v1/me/org-provider-models" "${H[@]}" | json "[m['falls_back'] for m in d['data']['model...`: What a member is told must match what just happened: Tokevo serves it.
- `n=$(curl -sS -w '\n%{http_code}' "$GW/v1/messages" "${H[@]}" -H 'anthropic-version: 2023-06-01' \`: The key is now disabled; the next request must still refuse, not reach Tokevo.
