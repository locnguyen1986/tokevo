# scripts/configuration: tests

## test_catalog.py

### `test_compose_passes_every_billing_setting_through`

- `read -= {"TOKEVO_BILLING_STRIPE_BASE_URL", "TOKEVO_BILLING_AIRWALLEX_BASE_URL"}`: Only compose.dev.yml points a provider at a stand-in.
