# tokevo-services/services/core/internal/infra/realtimestore: tests

## store_test.go

### `stores`

stores are the implementations under test: the in-process map always, and Redis when REALTIMESTORE_TEST_REDIS names one (host:port), so the Lua scripts run against a real server.

### `TestKeys_ListsEveryKeyOfAPrefix`

Keys sees every key of a prefix, wherever its slot lives: on a cluster that means every master, not the one node a plain SCAN visits.

- `for i := 0; i < 40; i++ {`: spread across hash slots
