# tokevo-services/services/auth/internal/domain/apikey: tests

## key_test.go

### `TestNormalizeKind`

- `{"", KindInference, nil},`: Omitted class defaults to inference — the class every key minted before the schema carries. A blank must NEVER become management, or an accidental omission would mint a control-plane key.

### `TestStatusReportsDisabledAndPrefersTerminalStates`

- `{"disabled then revoked", Key{ExpiresAt: future, DisabledAt: &ts, RevokedAt: &ts}, StatusRevoked},`: Terminal states win: an operator must see the state they cannot undo, not the reversible one.
