#!/usr/bin/env bash
# `tokevo up`, checked against a release directory:
#
#   up-smoke.sh <tokevo binary> <directory with tokevo-lite-*.tar.gz>
#
# Serves the directory as a release, so the download, the checksum, the first
# start, onboarding, a restart and the stop all run as they do for a user.
# Uses a home of its own and stops what it started.
set -euo pipefail
cli=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
releases=$(cd "$2" && pwd)
root=$(cd "$(dirname "$0")/../.." && pwd)

work=$(mktemp -d)
chmod 755 "$work"
export HOME="$work/home" TOKEVO_LITE_HOME="$work/lite" TOKEVO_SKIP_AUTO_UPDATE=1
export TOKEVO_LITE_WEB_PORT=${TOKEVO_LITE_WEB_PORT:-8080}
mkdir "$HOME"
python3 "$root/scripts/release/make-manifest.py" "$releases" --version "${VERSION:-0.0.0-ci}" --allow-partial
port=${RELEASE_PORT:-18099}
python3 -m http.server "$port" --bind 127.0.0.1 --directory "$releases" >"$work/http.log" 2>&1 &
server=$!
export TOKEVO_RELEASES_URL="http://127.0.0.1:$port"
finish() {
  code=$?
  if [ "$code" -ne 0 ]; then tail -n 40 "$work/lite/lite.log" 2>/dev/null || true; fi
  "$cli" down >/dev/null 2>&1 || true
  kill "$server" 2>/dev/null || true
  rm -rf "$work"
  exit "$code"
}
trap finish EXIT
for _ in $(seq 1 50); do curl -fsS "$TOKEVO_RELEASES_URL/manifest.json" >/dev/null 2>&1 && break; sleep 0.1; done

"$cli" up --json >"$work/first.json"
jq -e '.ok and .started and .verified and (.api_key | length > 20)' "$work/first.json" >/dev/null
echo "first start:  $(jq -r '"ready after \(.ready_ms) ms (download included), key after \(.total_ms) ms"' "$work/first.json")"

base=$(jq -r .base_url "$work/first.json")
key=$(jq -r .api_key "$work/first.json")
curl -fsS -H "Authorization: Bearer $key" "$base/v1/models" | jq -e '.data | length > 0' >/dev/null
curl -fsS "$base/openapi.json" | jq -e '.paths | length > 100' >/dev/null
curl -fsS "$base/llms.txt" | grep -q '^# Tokevo'
curl -fsS "$base/" | grep -qi '<title>[^<]*tokevo'
curl -fsS "$(jq -r .console_url "$work/first.json")/" | grep -qi '<title>[^<]*tokevo'
"$cli" admin provider list | jq -e 'length > 0' >/dev/null
grep -q '^TOKEVO_LITE_VERSIONED_PRICES=true$' "$TOKEVO_LITE_HOME/data/secrets/lite.env"
"$cli" admin api GET /v1/admin/models/manage/models |
  jq -e '.data | length > 0 and all(.lifecycle == "live" and .default_sell_price != null)' >/dev/null

"$cli" up --json >"$work/again.json"
jq -e --arg key "$key" '.ok and (.started | not) and .api_key == $key' "$work/again.json" >/dev/null
echo "already up:   $(jq -r .total_ms "$work/again.json") ms"

"$cli" down --json | jq -e .stopped >/dev/null
if curl -fsS "$base/healthz" >/dev/null 2>&1; then echo "still answering after down" >&2; exit 1; fi

"$cli" up --json >"$work/restart.json"
jq -e --arg key "$key" '.ok and .started and .api_key == $key' "$work/restart.json" >/dev/null
echo "warm restart: $(jq -r .total_ms "$work/restart.json") ms"

"$cli" doctor --json | jq -e '.ok and (.fixed | length == 0) and all(.checks[]; .status == "ok")' >/dev/null
# Several things wrong at once: stopped, a refused key and an open password file.
providers=$("$cli" admin provider list | jq length)
"$cli" down --json >/dev/null
sed -i.bak 's/^TOKEVO_API_KEY=.*/TOKEVO_API_KEY=sk_refused/' "$TOKEVO_LITE_HOME/credentials.env"
chmod 644 "$TOKEVO_LITE_HOME/state.json"
if "$cli" doctor --json >"$work/broken.json"; then echo "doctor missed a broken install" >&2; exit 1; fi
jq -e '(.ok | not) and any(.checks[]; .status == "fail" and .fixable)' "$work/broken.json" >/dev/null
"$cli" doctor --fix --json >"$work/fixed.json" || { cat "$work/fixed.json" >&2; exit 1; }
jq -e '.ok and (.fixed | length >= 2) and all(.checks[]; .status == "ok")' "$work/fixed.json" >/dev/null
[ "$("$cli" admin provider list | jq length)" = "$providers" ] || { echo "doctor added a provider" >&2; exit 1; }
echo "repaired:     $(jq -r '.fixed | join("; ")' "$work/fixed.json")"

cat >"$work/tokevo.yaml" <<'YAML'
providers:
  - preset: demo
limits:
  each_person: 50
YAML
"$cli" admin apply "$work/tokevo.yaml" | jq -e '.ok and .changed and .limits[0].change == "added"' >/dev/null
"$cli" admin apply "$work/tokevo.yaml" | jq -e '.ok and (.changed | not)' >/dev/null
echo "setup file:   applied twice, changed once"

# settings.env: an edit is applied by the next `tokevo up`, and only once.
settings=$(jq -r .settings_file "$work/first.json")
grep -q '^#TOKEVO_LITE_PUBLIC_URL=' "$settings"
sleep 1
printf '%s\n' 'TOKEVO_LITE_SMTP_URL=smtp://127.0.0.1:2525' 'TOKEVO_LITE_SMTP_FROM=t@example.com' \
  'TOKEVO_CORE_LOG_LEVEL=warn' >>"$settings"
"$cli" up --json | jq -e '.ok and .started' >/dev/null
"$cli" up --json | jq -e '.ok and (.started | not)' >/dev/null
if grep -q '"level":"info".*"tokevo runtime starting"' "$TOKEVO_LITE_HOME/lite.log"; then
  echo "settings.env did not reach core" >&2; exit 1
fi
echo "settings:     an edit restarts once"

# Billing is a switch on this same install. The organization that existed
# before it keeps working, now with a wallet, and is not charged.
ask() {
  curl -fsS -H "Authorization: Bearer $key" -H 'Content-Type: application/json' "$base/v1/chat/completions" \
    -d "{\"model\": \"$model\", \"messages\": [{\"role\": \"user\", \"content\": \"hello\"}]}" | jq -e '.choices | length > 0' >/dev/null
}
key=$(sed -n 's/^TOKEVO_API_KEY=//p' "$TOKEVO_LITE_HOME/credentials.env")
model=$(jq -r .model "$work/first.json")
billing_shown() { curl -fsS "$base/v1/auth-config" | jq -r .billing_enabled; }
[ "$(billing_shown)" = false ]
"$cli" up --billing --json >"$work/billing.json"
jq -e '.ok and .billing and .started' "$work/billing.json" >/dev/null
[ "$(billing_shown)" = true ]
ask
"$cli" up --json | jq -e '.billing and (.started | not)' >/dev/null
"$cli" up --billing=off --json | jq -e '(.billing | not) and .started' >/dev/null
[ "$(billing_shown)" = false ]
ask
echo "billing:      on after $(jq -r .total_ms "$work/billing.json") ms, and off again"
echo "tokevo up works."
