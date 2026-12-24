# tokevo-services/tests/e2e/cli

## run-tests.sh

- `set -euo pipefail`: run-tests.sh — Master test runner for Tokevo CLI E2E (macOS/Linux)

  Usage:

  ```text
  ./run-tests.sh                  # Run all suites
  ./run-tests.sh --suite install  # Run only install suite
  ./run-tests.sh --suite commands # Run only command tests
  ./run-tests.sh --suite setup    # Run only setup flow
  ./run-tests.sh --list           # List available suites
  ```
- `if [[ ! -f "$script" ]]; then`: Record a missing suite as a failure and keep going. Returning non-zero here would abort the whole runner under `set -e` at the unguarded call sites below, silently skipping every remaining suite \*and\* the results summary — so a renamed or deleted script would look like a clean short run.
- `run_suite "Install" "${SUITES[install]}"`: Run all suites in order
