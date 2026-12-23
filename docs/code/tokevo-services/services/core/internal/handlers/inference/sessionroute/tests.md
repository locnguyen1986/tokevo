# tokevo-services/services/core/internal/handlers/inference/sessionroute: tests

## sessionroute_test.go

### `TestRawIsMemoizedAndDoesNotMoveUsageAttribution`

The derivation runs once; the body session it parsed is the one usage metadata reuses (ClientSessionKey), and a launch id never becomes a usage client_session_id.

- `c2 := newContext(t, claudeBody, map[string]string{"Session-Id": "header-session"}, 9)`: The body session it parsed is reused (BodySession), but the usage attribution order is untouched: reading the routing key early must not make a header-attributed request body-attributed.

### `TestObserveRepeatCountsResends`

- `withHint := map[string]string{"User-Agent": ua["User-Agent"], PromptIDHeader: "prompt-7"}`: The hint header, when present, is the prompt id: two different bodies under one prompt id are the same prompt (a resend with edits).

### `TestRepeatCounterCarriesNoSessionID`

The counter is fed only the hashed key: its only label is the client, and no raw session id reaches the exposition.
