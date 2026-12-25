# tokevo-services/services/auth/internal/domain/token

## token.go

### `NewIssuer`

NewIssuer builds the issuer of Tokevo's own sessions. audience becomes the aud claim of access tokens and must match what the identity store requires.

### `Issuer.IssuePair`

sessionID becomes the `sid` claim of the access token. The caller stores the refresh token under the same id; an access token whose session is not stored is refused.

- `now := time.Now().UTC().Truncate(time.Second)`: JWT exp, database expiry and cookie expiry use the same second precision.
