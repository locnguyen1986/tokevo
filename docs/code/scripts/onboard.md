# scripts/onboard

## e2e.sh

- `set -euo pipefail`: Fresh-stack acceptance test for the onboarding flow (ee/docs/onboarding.md).

  ```text
  bash scripts/onboard/e2e.sh [--keep] [--project NAME]
  ```

  Brings up a COMPLETELY ISOLATED stack: its own compose project, its own network, fresh volumes, a throwaway env file, and host ports from 49000-49999 only. It never touches tokevo-services/.env or any other project. Then it runs the real user path (make start, onboard, rerun, doctor, a deliberate failure) and asserts the outcome from the outside with curl and the usage API.

  Not part of the default CI: the first run builds every image (about 15 minutes on 4 cores). Needs Docker with the Compose plugin, make, python3 and curl.

  Environment:

  ```text
  E2E_DIR           working directory for the env file and credentials (default: mktemp)
  E2E_REAL_BASE_URL, E2E_REAL_KEY_ENV, E2E_REAL_MODEL, E2E_REAL_PRICE_IN, E2E_REAL_PRICE_OUT
                    optional: also onboard ONE real OpenAI-compatible endpoint (spends real
                    money, keep it tiny). E2E_REAL_KEY_ENV names the variable holding the key.
  ```
- `for v in GATEWAY_HTTP_PORT TOKEVO_GATEWAY_HTTP_PORT GATEWAY_METRICS_PORT WEB_PORT ADMIN_PORT DOCS_PORT POST...`: A port or URL exported in the calling shell would override the throwaway env file (Compose gives the process environment priority), so start from a clean slate.
- `timed(){ local name=$1 t0 t1 rc=0; shift; t0=$(date +%s); "$@" || rc=$?; t1=$(date +%s); printf '%s %ss\n' ...`: Timings go to the timings file and stderr, never stdout: some steps capture stdout as JSON.
- `if docker compose ls -a --format json 2>/dev/null | py 'import sys,json`: guards: this script may only ever touch its own project
- `say "environment ($E2E_DIR)"`: isolated env: ports 49000-49999, own network, generated secrets
- `say "probe: organization creation without /v1/me/bootstrap"`: uncertainty probe: is POST /v1/me/bootstrap needed before org creation?
- `count() {`: count \<path> \<jq-ish python expr over d>
- `say "independent assertions with the saved key"`: independent assertions, from the outside
- `check "metered 5 requests at \$0.135" py 'import json,sys`: 2 smoke requests per run x 2 runs + the chat above = 5 requests at $0.027 each
- `say "doctor with tokevo-core stopped"`: doctor must catch a broken stack
- `say "unreachable provider is refused before anything is saved"`: negative: unreachable provider saves nothing
- `if [ -n "${E2E_REAL_BASE_URL:-}" ]; then`: optional: one real OpenAI-compatible endpoint

## onboard.py

Tokevo first-run onboarding and doctor (stdlib only, Python 3.10+).

A fresh stack is up but empty: no organization, no provider, no priced model, no API key. This script closes that gap over the public HTTP API, idempotently, and proves one metered request:

```text
sign in -> organization -> provider (tested before saving) -> models and
prices -> API key -> chat + stream smoke test -> usage assertion -> summary
```

```text
make onboard                            # Tokevo Lite (--lite)
make onboard ARGS="--preset demo --json"
make doctor                             # read-only diagnosis
make ee-onboard, make ee-doctor         # the same for the multi-container stack
```

Lite signs in as the administrator in the root .env. The multi-container stack uses the preview sign-in and the dev service token, which are for a development machine only. Secrets never reach argv or logs: provider keys come from an environment variable, stdin or a no-echo prompt, and every printed line passes through a redactor. Docs: ee/docs/onboarding.md.

- `class OnboardError(Exception):`: Errors, output and redaction
- `def parse_env_file(path: Path | str) -> dict[str, str]:`: Pure helpers (unit tested)
- `ENV_OVERLAY_KEYS = (`: Variables Compose also reads from the process environment, where they win over the --env-file. The preflight and the URLs must see the same effective values.
- `ERROR_HINTS: dict[int, tuple[str, str]] = {`: Status -> (message, fix) for the failure modes the onboarding hits.
- `@dataclass`: HTTP and process plumbing (injectable for tests)

### `OnboardError`

A failure with the next action for the operator.

### `Out`

All human output. Registered secrets are masked in every line.

### `redact`

- `if self.lite:`: the hints name the multi-container stack's targets; Lite's drop the prefix
- `text = re.sub(r"(Bearer\s+)[A-Za-z0-9._~+/=-]{8,}", r"\1[redacted]", text)`: Bearer values and Tokevo keys that were never registered.

### `parse_env_file`

Parse KEY=VALUE lines. Never sourced, so a value cannot execute.

### `compose_rows`

`docker compose ps --format json`: one object per line, or one array from Compose before 2.21.

### `usd_per_million_to_micro_per_1k`

USD per million tokens -> micro-USD per 1K tokens (x1000), exactly.

### `published_ports`

(host port, what, variable that moves it) for every port the stack publishes.

### `check_env_consistency`

The port/origin rules that fail silently: the stack boots, a browser or a peer service then talks to the wrong place.

### `explain_http`

- `message = f"the request was refused ({status})"`: A key-authenticated call that fails with one of these usually carries the upstream's answer: the admin hints above would mislead.

### `ensure_platform_admin`

A fresh database grants platform standing only to users that already exist when auth boots (its SYSTEM_ADMIN_EMAIL seed). The preview user is created by the first sign-in, so restart auth once after it.

### `ensure_org`

- `for _ in range(120):`: The auth-side directory is filled asynchronously from core.

### `publish_discovered`

An install that syncs into the Discovery inbox serves nothing new until it is published: put each chosen model with no offering yet into the catalog, unpublished. price_and_activate then prices it and makes it live.

### `price_and_activate`

- `if current and price_units(current.get("price")) == price_units(target) and price_units(billing_price()) ==...`: An override ON THE OFFERING (not a model default): only an edit that targets the offering fills provider_models.pricing while it is empty. Same flow as tokevo-services/scripts/dev/seed-usagestub-provider.sh, which the billing e2e exercises; keep the two in step.
- `fresh = (self.manage("GET", f"/models/{mdl['id']}").json) or {}`: What the provider charges: the given price, unless the provider reported its own or an administrator set one. Read after pricing: on an install without versioned prices the cost follows the price.

### `ensure_key`

- `same_org = saved.get("TOKEVO_ORG", "") in {str(org["id"]), str(org.get("public_id") or org["id"])}`: A key belongs to one organization, so another organization's key would book this one's requests and spending to that other organization.

### `Onboarder`

- `def usage_total(self) -> dict:`: smoke test and metering

### `summary`

- `print(line, flush=True)`: the one place the new key is printed

### `logs`

The command that shows a service's logs; Lite runs them all in one container.

### `check_containers`

- `continue`: the demo upstream runs only after `--preset demo`

### `check_provider`

- `except OnboardError as e:`: one slow provider must not hide the others

### `run_checks`

- `except OnboardError as e:`: a check that cannot run is a finding, not the end of the diagnosis

### `report_failure`

Say what failed and what to do next: for people on stderr, and as one JSON document with --json.

### `main`

- `except Exception as e:`: an unforeseen failure still ends with a reason and a next step
