# tokevo-services/services/auth/internal/domain/secondfactor

## secondfactor.go

Time-based one-time codes (RFC 6238): SHA-1, 6 digits, 30 seconds. These are the values every authenticator app assumes, and some ignore any other value in the URI.

### `MatchStep`

Accepts the current step and one on each side, for clocks that differ. It compares every candidate in constant time and does not stop at a match. It returns the step, and the caller must refuse a step that is not newer than the last one it accepted.

### `NormalizeCode`

People paste codes with spaces, and type recovery codes in lower case or without dashes.

### `Pending`

An error, so that every caller of `Login` that does not know about second factors treats the sign-in as not done.
