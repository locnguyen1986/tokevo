# scripts/onboard/tests: tests

## test_onboard.py

Unit tests for scripts/onboard/onboard.py. No network, no Docker.

Run: python3 -m unittest discover -s scripts/onboard/tests -p 'test_\*.py'

### `Quiet`

Silence the one place the freshly minted key is printed.

### `test_presets_load`

- `self.assertEqual(p["demo"]["vendor"], "custom")`: `openai` would block a later real OpenAI provider
- `self.assertNotIn("models", p["openai"])`: no hardcoded model ids or prices for real providers

### `test_price_conversion`

- `self.assertEqual(f("3.3"), 3300)`: Decimal: no float drift

### `test_flag_over_env_and_defaults`

- `self.assertEqual(c.gateway, "http://localhost:49080")`: derived from the .env

### `test_provider_key_never_leaks`

- `self.assertEqual(sent[0]["api_key"], PROVIDER_KEY)`: sent to core in the body only

### `test_platform_admin_missing_with_token_is_an_error`

- `ob.sign_in()`: the fake accepts any token for /v1/me/organizations

### `FailureTest`

Every failure names its reason and the next step, on stderr and as JSON.

### `StartTest`

scripts/start.sh with a stand-in docker.

### `test_compose_directories_exist`

- `for directory in (onboard.COMPOSE_DIR, onboard.LITE_COMPOSE_DIR):`: A missing cwd makes every docker call fail as "docker: not found".
