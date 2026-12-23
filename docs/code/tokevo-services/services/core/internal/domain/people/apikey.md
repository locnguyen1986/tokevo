# tokevo-services/services/core/internal/domain/people/apikey

## apikey.go

Package apikey is core's view of an API key. The auth service owns the keys; core asks about one only for telemetry exporters, whose key the gateway passes through.

### `Identity`

Identity is what auth vouches for about a valid key.

### `Validator`

Validator asks auth about one key. It reports false for a key auth refuses and an error when auth cannot answer.
