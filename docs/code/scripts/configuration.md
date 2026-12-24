# scripts/configuration

## catalog.py

Build the service contract from live Go readers plus reviewed policy.

No environment files or secret values are read by this generator.

### `is_sensitive`

- `if key == "PASSWORD_LOGIN_ENABLED":`: PASSWORD below detects credentials; this key is an on/off switch for the email-and-password sign-in form.
- `if key == "PASSWORD_DIRECTORY":`: Likewise a mode name: "keycloak" or "local" (Tokevo Lite).

### `scan`

- `if "/cmd/" in rel and f"/cmd/{service}/" not in rel:`: Commands with distinct migration contracts are kept out of normal service startup. They retain their documented legacy variables.

### `build`

- `if e["sensitive"]:`: Never publish a credential fallback as a recommended default.

## check_compose.py

Render local Compose with synthetic inputs and validate service key sets.

No real environment files are loaded. Output contains only service/key names.

### `main`

- `keys = set()`: Remove inherited application settings, including local credential inputs.
- `raise SystemExit(service + ": " + checked.stderr.strip())`: Validator contract guarantees name-only diagnostics.
- `for name, definition in rendered["services"].items():`: Only the gateway and the web apps may publish on every interface by default.
