# tokevo-services/services/auth/internal/domain/token

## token.go

### `NewIssuer`

NewIssuer builds the issuer of Tokevo's own sessions. audience becomes the aud claim of access tokens and must match what the identity store requires.

### `Issuer.IssuePair`

- `now := time.Now().UTC().Truncate(time.Second)`: JWT exp, database expiry and cookie expiry use the same second precision.
