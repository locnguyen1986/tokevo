# tokevo-services/services/core/internal/infra/claudepool: tests

## affinity_redis_test.go

### `TestRedisAffinityStoreSharesAcrossReplicas`

Against a real Redis (TOKEVO_CORE_TEST_REDIS_ADDR=host:port): two replicas' stores share one affinity, keys carry only the hashed session, and entries expire with the TTL.

### `TestRedisAffinityStoreFallsBackWhenRedisIsDown`

Redis unreachable: reads fall back to this replica's copy, writes still land locally, nothing errors.

### `TestRedisAffinityStoreMissFallsBackToLocalWrite`

Redis answers "no such key" while this replica holds a fresh write (its async Redis write is still in flight or was lost): the local copy answers.

- `s.local.Set(ctx, key, 9, time.Minute)`: as if the Redis write never landed

## cipher_test.go

### `TestCipher_RoundTripAndAAD`

- `if _, err := c.Decrypt("v1", ct, domain.AAD(8)); err == nil {`: Moving a row to another org must fail, not serve the wrong tenant.
- `if _, err := c.Decrypt("v9", ct, domain.AAD(7)); err == nil {`: Unknown key id is refused rather than guessed.
- `ct2, _, _ := c.Encrypt("sk-ant-oat01-secret", domain.AAD(7))`: Each encryption uses a fresh nonce.

### `TestCipher_PreviousKeyDecryptsAndRekeyPathUsesCurrent`

- `a, _ := NewCipher(KeyConfig{Current: "same", CurrentID: "a"})`: Same secret, different id → different AES key (HKDF info).

### `TestCipher_LegacyRowsFromEarlierPoolScheme`

- `legacy, err := legacycrypto.EncryptString("dev-only-model-provider-secret", "sk-ant-oat01-legacy")`: The earlier pool scheme encrypted with contract/utils/crypto under MODEL_PROVIDER_SECRET and no AAD. Copied rows carry key id legacy-mps; they must decrypt until the rekey job rewrites them.
- `none, _ := NewCipher(KeyConfig{Current: "new", CurrentID: "v1"})`: Without the legacy secret the row is an explicit error, not a silent skip.

### `TestNewCipher_RefusesAmbiguousRotation`

- `if _, err := NewCipher(KeyConfig{Current: "new", CurrentID: "v1", Previous: "old", PreviousID: "v1"}); err ...`: Same id for old and new key: every row written under the old key would be opened with the new secret, fail, and never be selected for rekey.
