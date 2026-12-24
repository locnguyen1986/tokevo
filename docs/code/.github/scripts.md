# .github/scripts

## lite-smoke.sh

- `set -euo pipefail`: The README quickstart, checked: `make start` must set up, start and onboard Lite with no input, then the app, the console and the administrator sign-in must answer.
- `make -s start ADMIN_EMAIL=owner@example.com ARGS="--preset demo --json" >"$RUNNER_TEMP/onboard.json" 2> >(g...`: stdout carries only the JSON document; the generated password goes to stderr.

## lockfile-guard.sh

Enforce the repo's "one lockfile" convention. pnpm-lock.yaml at the repo root is canonical; any package-lock.json or bun.lock is rejected.

## up-smoke.sh

- `set -euo pipefail`: `tokevo up`, checked against a release directory:

  ```text
  up-smoke.sh <tokevo binary> <directory with tokevo-lite-*.tar.gz>
  ```

  Serves the directory as a release, so the download, the checksum, the first start, onboarding, a restart and the stop all run as they do for a user. Uses a home of its own and stops what it started.
- `providers=$("$cli" admin provider list | jq length)`: Several things wrong at once: stopped, a refused key and an open password file.
- `settings=$(jq -r .settings_file "$work/first.json")`: settings.env: an edit is applied by the next `tokevo up`, and only once.
- `ask() {`: Billing is a switch on this same install. The organization that existed before it keeps working, now with a wallet, and is not charged.
