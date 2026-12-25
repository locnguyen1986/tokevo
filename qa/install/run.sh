#!/usr/bin/env bash
set -euo pipefail
if [ $# -lt 2 ]; then echo "usage: run.sh <tokevo binary> <directory with the Lite bundle> [playwright arguments]" >&2; exit 2; fi
cli=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
releases=$(cd "$2" && pwd)
shift 2
root=$(cd "$(dirname "$0")/../.." && pwd)

work=$(mktemp -d)
chmod 755 "$work"
person_home=$HOME
export TOKEVO_SKIP_AUTO_UPDATE=1 TOKEVO_LITE_HOME="$work/lite"
export TOKEVO_LITE_WEB_PORT=${TOKEVO_LITE_WEB_PORT:-28080} TOKEVO_LITE_ADMIN_PORT=${TOKEVO_LITE_ADMIN_PORT:-28081}
provider_port=${SCRIPTED_PROVIDER_PORT:-28099}
release_port=${RELEASE_PORT:-28098}
export TOKEVO_CORE_CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS=true
unset TOKEVO_ADMIN_TOKEN TOKEVO_LITE_ADMIN_EMAIL TOKEVO_LITE_ADMIN_PASSWORD TOKEVO_API_KEY
mkdir "$work/home" "$work/releases"
cp "$releases"/tokevo-* "$work/releases/"
python3 "$root/scripts/release/make-manifest.py" "$work/releases" --version "${VERSION:-0.0.0-ci}" --allow-partial
python3 -m http.server "$release_port" --bind 127.0.0.1 --directory "$work/releases" >"$work/http.log" 2>&1 &
servers=$!
cd "$root/qa"
SCRIPTED_PROVIDER_PORT=$provider_port ./node_modules/.bin/tsx install/provider.ts &
servers="$servers $!"
finish() {
  code=$?
  if [ "$code" -ne 0 ]; then
    mkdir -p "$root/todos/screenshots/install"
    cp "$work/lite/lite.log" "$root/todos/screenshots/install/lite.log" 2>/dev/null || true
  fi
  HOME="$work/home" "$cli" down >/dev/null 2>&1 || true
  # shellcheck disable=SC2086
  kill $servers 2>/dev/null || true
  rm -rf "$work"
  exit "$code"
}
trap finish EXIT
for port in "$release_port" "$provider_port"; do
  for _ in $(seq 1 100); do
    curl -fsS "http://127.0.0.1:$port/" >/dev/null 2>&1 && break
    sleep 0.1
  done
done

HOME="$work/home" TOKEVO_RELEASES_URL="http://127.0.0.1:$release_port" "$cli" up --json >"$work/up.json" || { cat "$work/up.json" >&2; exit 1; }
export QA_CLI=$cli QA_CLI_HOME=$work/home QA_INSTALL_UP=$work/up.json QA_INSTALL_STATE=$work/state.json
export QA_PROVIDER_URL="http://127.0.0.1:$provider_port"
QA_BASE_URL=$(jq -r .base_url "$work/up.json")
QA_CONSOLE_URL=$(jq -r .console_url "$work/up.json")
export QA_BASE_URL QA_CONSOLE_URL E2E_API_URL=$QA_BASE_URL HOME=$person_home

billing() {
  HOME="$work/home" "$cli" up --billing --json >"$work/billing.json" || { cat "$work/billing.json" >&2; exit 1; }
  ./node_modules/.bin/playwright test --config playwright.install-billing.config.ts --trace off
}

./node_modules/.bin/playwright test --config playwright.install.config.ts --trace off --pass-with-no-tests "$@"
case "${1:-}" in billing) billing ;; esac
if [ $# -gt 0 ]; then exit 0; fi

value() { jq -r ".$1" "$QA_INSTALL_STATE"; }
E2E_SESSION_TOKEN=$(value owner.token) E2E_MEMBER_SESSION_TOKEN=$(value member.token) E2E_API_KEY=$(value key) \
  E2E_INFERENCE_MODEL=$(value model) ./node_modules/.bin/playwright test --trace off
billing
