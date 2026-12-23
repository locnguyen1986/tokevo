# tokevo-services/services/core/internal/infra/redis: tests

## client_test.go

### `TestBuildOptionsAcceptsARedisURL`

REDIS_URL in the redis:// form (.env.shared.example) must be parsed as a URL, not dialled as the literal address "redis://redis:6379/0".

- `opts, err = buildOptions(&config.Config{RedisMode: "single"}, "a:6379, b:6379")`: The host:port list form is unchanged.

### `TestBuildOptionsHonoursTheMode`

The mode decides the topology in both address forms. One address is enough for a cluster: a managed cluster has one configuration endpoint.
