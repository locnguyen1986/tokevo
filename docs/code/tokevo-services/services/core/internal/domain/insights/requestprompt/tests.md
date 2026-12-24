# tokevo-services/services/core/internal/domain/insights/requestprompt: tests

## service_test.go

### `fakeStore.mu`

fail is read by the staging goroutine and set by the test, so it is guarded: the goroutine is still running after the test receives from got.

### `TestEnabledCachesTheSwitchAndFailsClosed`

The switch is read once per TTL on the request path, and a failed read is OFF and not remembered, so the next request asks again.

### `TestEventID`

The replay key is stable for one turn and distinct per session, position and text, and fits client_prompt_captures.event_id.

### `TestStageSkipsTurnsAlreadyStaged`

A turn already handed to a write is not written again: every request of a conversation carries its opening turn, and only new turns need a slot. A failed write is forgotten so the next request carrying the turn stages it.
