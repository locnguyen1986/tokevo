# tokevo-services/services/core/internal/domain/routing/sessionrouting: tests

## sessionrouting_test.go

### `TestFieldsAreLengthPrefixed`

Length-prefixed fields: moving a byte between fields changes the key.

### `FuzzPromptDigest`

Malformed input never panics.

### `TestRepeatDetector`

- `c := RepeatKey(k.Endpoint(1, "s"), []byte("p3"))`: Capacity: a fourth key evicts the least recently seen.
