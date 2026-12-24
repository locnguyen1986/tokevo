# tokevo-services/services/core/internal/infra/claudepool

## affinity_redis.go

### `RedisAffinityStore`

RedisAffinityStore shares the Claude Pool's credential affinity across core replicas, so every turn of a session reaches the same pooled account whichever replica serves it.

It never fails a request. Reads and writes carry a short deadline; a read Redis cannot answer falls back to this process's own copy, and every write lands in that copy too, so a Redis outage degrades to the per-process affinity core had before, not to an error. Keys are the hex HMAC the pool already derived (domain/routing/sessionrouting); no raw session id or user id is stored.

### `RedisAffinityStore.writes`

writes caps the background Redis writes in flight. When Redis is slow every write holds its slot for the full timeout; past the cap a write is dropped (the local copy already holds it), not queued behind the rest.

### `maxAffinityWritesInFlight`

maxAffinityWritesInFlight bounds the fire-and-forget writes per replica.

### `RedisAffinityPrefix`

RedisAffinityPrefix namespaces the keys. The version lets a future key change start clean instead of reading the old space.

### `redisAffinityTimeout`

redisAffinityTimeout bounds one Redis call on the request path. Affinity is an optimisation: past this, the local copy answers.

### `NewRedisAffinityStore`

NewRedisAffinityStore wraps client. A nil client yields nil, which the pool treats as "use the per-process store".

### `RedisAffinityStore.Get`

Get implements claudepool.AffinityStore.

- `return s.local.Get(ctx, key)`: Redis has nothing, but this replica may: its own write can still be in flight, or have been dropped by a Redis blip. The local copy only ever holds this replica's writes under the same TTL, so it is never older than an entry Redis already expired.

### `RedisAffinityStore.Set`

Set implements claudepool.AffinityStore. The Redis write runs off the request path; the local copy is written first, synchronously.

## cipher.go

Package claudepool holds the infrastructure behind domain/routing/claudepool: the at-rest cipher for pooled secrets and the upstream token validator.

### `KeyConfig`

KeyConfig is the rotation-aware key set from env.

### `KeyConfig.Current`

Current is the key new ciphertexts are written under, named by CurrentID.

### `KeyConfig.Previous`

Previous is optional: the key that CurrentID replaced, still needed to decrypt rows the rekey job has not visited yet.

### `KeyConfig.LegacySecret`

LegacySecret is MODEL_PROVIDER_SECRET, which the earlier pool scheme used with contract/utils/crypto (pad/truncate key handling, no AAD). Rows copied from the earlier pool_contributions table carry key id domain.LegacyKeyID and are decrypted with it — decrypt only, never encrypt.

### `Cipher`

Cipher implements domain/routing/claudepool.Cipher: AES-256-GCM with a key derived per key id by HKDF-SHA256 from the configured secret, AAD binding the ciphertext to its organization. Wire format: base64(nonce || ciphertext).

### `NewCipher`

NewCipher validates the configuration. An empty current key is refused here rather than at first use, so a misconfigured pool fails at boot.

### `Cipher.CurrentKeyID`

CurrentKeyID implements domain.Cipher.

### `Cipher.Encrypt`

Encrypt implements domain.Cipher.

### `Cipher.Decrypt`

Decrypt implements domain.Cipher.

### `Cipher.aead`

aead derives a 32-byte key with HKDF-SHA256 (salt: fixed label, info: the key id) so a short or long secret is handled by a KDF rather than by padding or truncation, and so two key ids never share an AES key even if an operator reuses a secret.

### `Cipher.DecryptableKeyIDs`

DecryptableKeyIDs implements domain.Cipher: the key ids this process can open — current, previous (if configured) and the legacy id when the legacy secret is present. The rekey job only touches rows under these ids, so a rolling deployment where an older pod meets a newer key id leaves those rows alone instead of marking them invalid.

## discovery.go

### `Validator.ListModels`

ListModels handles Anthropic cursor pagination atomically. No partial result is returned on a failed page, redirect, malformed response or repeated cursor.

- `if page == 0 && (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound) {`: Subscription credentials may support messages/count_tokens but not the Models API. Verify configured, priced IDs without generating.

### `Validator.resolveAliases`

Anthropic's list can contain snapshots while Claude sends an undated alias. Verify each configured alias through the upstream's own model lookup. Keep the caller-facing alias as its upstream ID; never guess a snapshot mapping.

## validator.go

### `Validator`

Validator implements domain/routing/claudepool.TokenValidator with one cheap count_tokens call against Anthropic, using the Claude Code identity block so the call is shaped exactly like the traffic the pool will serve.

### `NewValidator`

NewValidator builds a validator against baseURL ("./v1"). The target must be an HTTPS URL on the pool's host allowlist: every plaintext token an admin registers is sent here once, so a misconfigured URL would leak all of them.

- `CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },`: A redirect would carry the bearer token to whatever host the upstream names; the validation target is fixed, so refuse to follow.

### `Validator.Validate`

Validate implements domain.TokenValidator.
