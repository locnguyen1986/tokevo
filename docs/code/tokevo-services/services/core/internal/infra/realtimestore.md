# tokevo-services/services/core/internal/infra/realtimestore

## store.go

Package realtimestore holds the shared state the realtime handlers keep across replicas: single-use ephemeral tokens, the open WebRTC calls and the lease naming which replica settles each call (handlers/inference/realtime). Redis when REDIS_URL is set; a per-process map otherwise, which is correct for one replica only.

### `New`

New builds the store for cfg: Redis when REDIS_URL is set and reachable, the in-process map otherwise (logged, because a multi-replica deployment needs Redis for tokens minted on one replica to open a session on another).

### `Store`

Store is the small shared state realtime needs across replicas: the single-use ephemeral tokens (client_secrets), the open WebRTC calls and the lease that says which replica settles each call. Redis when REDIS_URL is set; otherwise a per-process map, which is correct for one replica only.

### `Store.SetNX`

SetNX writes value under key only when nothing is there.

### `Store.GetDel`

GetDel reads and removes in one step, which is what makes a token single use.

### `Store.Renew`

Renew extends key's TTL only while it still holds owner.

### `Store.Swap`

Swap sets key to value, with ttl, only while it holds old — in one step, so two callers swapping the same old value cannot both win.

### `Store.Release`

Release deletes key only while it still holds owner.

### `Store.Keys`

Keys lists the keys under prefix.

### `redisStore.Keys`

Keys scans for prefix. On a cluster, SCAN walks one node only, so every master is scanned: the sweeper must see calls stored on any shard.

### `memoryStore`

memoryStore is the single-replica fallback.

### `NewMemory`

NewMemory is the single-replica store: correct only while one core replica serves realtime.
