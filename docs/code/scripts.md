# scripts

## billing.sh

- `set -euo pipefail`: Switches billing on for Tokevo Lite with Docker, and starts it:

  ```text
  bash scripts/billing.sh     (make billing)
  ```

  Adds TOKEVO_LITE_BILLING and a database password to .env, gives the running database a role for the billing service, then builds and starts Lite. Safe to repeat. Nobody is charged until billing is enforced for an organization.

## client-upstream-watch.py

### `reviewed_clients`

{CONST_NAME: {label, reviewed, floor}} from the Rust constants.

### `latest_claude_desktop`

- `request = urllib.request.Request(url, method="GET", headers={"User-Agent": USER_AGENT})`: GET without following: the endpoint answers HEAD with 405, and the redirect target (the MSIX itself) is ~300 MB.

## setup.sh

- `set -euo pipefail`: Writes the root .env that compose.yml (Tokevo Lite) reads, with generated passwords. Never overwrites an existing file.

  ```text
  ADMIN_EMAIL=you@example.com bash scripts/setup.sh
  ```

## start.sh

- `set -uo pipefail`: `make start`: write .env, start Tokevo Lite with Docker, then run onboarding. Progress goes to stderr. A step that fails says what to do next, and with --json it also prints the same {"ok": false, "error", "hint"} as onboarding.

## test-gitleaks-contract.py

### `literal`

- `if not pattern.startswith("^") or not pattern.endswith("$"):`: Enforce exact literals, not arbitrary regex families. Bracketed single characters merely break scanner-shaped prefixes in the config itself.

### `main`

- `with tempfile.TemporaryDirectory(prefix="gitleaks-contract-") as temp:`: Respect the caller's temp directory (CI uses RUNNER_TEMP). All reports, synthetic credentials and repositories disappear after the test.
- `if rule["id"] == "aws-amazon-bedrock-api-key-short-lived":`: Change a body character, preserving the detecting prefix. For PEM/JWT shapes change the body, not the closing armor.
- `changed = value + '\napi_key = "' + value.split("'''")[1] + 'Q7m4Z9x2"'`: The upstream rule detects a fixed prefix. Allow only its literal definition line, never that prefix in a credential assignment, even beside an allowed line.
- `detecting_rule = rule["id"]`: The default scanner deduplicates overlapping detections: a changed PAT or AWS key is caught by its own rule first.
- `token = "".join(("gh", "p_", "Q7m2V9a4R8c1E6z3T5y0U2i9O4p7A1s8D6f3"))`: Runtime joins (not compiler-folded concatenation) keep both this script and its .pyc cache from becoming their own canary findings.
- `public_account_rules = [`: One historical public account identifier is not a family exemption. Derive its value from the reviewed exact rule instead of copying the scanner-shaped historical fixture into this script or its bytecode.
- `generic = {`: Reviewed history: each reviewed UUID in its exact source context is allowed, while a one-character change in that same context is still detected. The values come from the policy, so this file only holds allowed ones.
- `middle = 20`: a hex digit of the fourth group, not a hyphen
- `write(paths, ".gitleaks.toml", CONFIG.read_text() + '\n# api_key = "' + token + '"')`: The root policy file must remain scannable too; use a separate config outside the scanned directory so the appended synthetic assignment is scanner input, not executable TOML.
- `relative_config = base / "relative-policy.toml"`: Reproduce the exact relative-path mode that hid service Go sources. Extension paths resolve from cwd, so the fixture runner uses a copy differing only in the absolute location of the same pinned defaults.
- `env = dict(os.environ, GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull,`: Isolate Git config/hooks/signing from the developer's account.
