# tokevo-services/services/core/internal/infra/redis

## client.go

Package redis builds a shared redis.UniversalClient from the REDIS_\* environment variables.

REDIS_MODE selects the topology:

- "single"   (default): connects to the first address in REDIS_URL.
- "sentinel": REDIS_SENTINEL_MASTER_NAME identifies the master; all addresses in REDIS_URL are treated as sentinels.
- "cluster":  every address in REDIS_URL is a cluster node, and one address (a managed cluster's configuration endpoint) is enough; DB is forced to 0 because Redis Cluster does not support multiple DBs.

REDIS_URL is a comma-separated list of host:port pairs, or one redis:// or rediss:// URL. The URL form works in single and cluster mode.

### `Instrument`

Instrument attaches OpenTelemetry tracing hooks to a redis client so each command becomes a CLIENT span (db.system=redis). Gated on OTEL_ENABLED to keep the hot path untouched when tracing is off. Best-effort: a hook failure never breaks the client. Safe on nil.

Exported so the per-cache backends that build their own client from a legacy \*_REDIS_URL (trustplanecache) can instrument it too.

### `NewUniversalClient`

NewUniversalClient builds the client from cfg. It returns (nil, nil) when REDIS_URL is unset, and an error when a configured Redis does not answer, so the caller can choose another backend.

### `buildOptions`

- `if lower := strings.ToLower(strings.TrimSpace(url)); strings.HasPrefix(lower, "redis://") || strings.HasPre...`: A single redis:// or rediss:// URL (the form .env.shared.example and the per-cache \*_REDIS_URL variables use) is parsed as a URL rather than dialled as a literal "host:port": its address, password, DB and TLS come from the URL, and the REDIS_\* pool settings still apply.
- `db, cluster = 0, true`: Redis Cluster requires DB 0; silently coerce so a stale env var doesn't sink the boot.
