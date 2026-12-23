# tokevo-services/services/auth/internal/domain/localpassword

## localpassword.go

Package localpassword holds the rules for passwords Tokevo verifies itself (TOKEVO_AUTH_PASSWORD_DIRECTORY=local, config key PASSWORD_DIRECTORY: the Tokevo Lite sign-in): how a password is hashed and checked, and when an account is locked after failed attempts.

Keycloak deployments never use it: there the realm holds the hash. This package imports no HTTP or database package (R1); the repository stores the PHC string it produces and the application service applies the lockout.

### `Issuer`

Issuer and Provider key the users row of an account created for a local password. They never collide with a Keycloak issuer URL.

### `MaxFailedAttempts`

Lockout policy: after MaxFailedAttempts consecutive wrong passwords the account refuses every attempt, right or wrong, for LockDuration. The refusal looks exactly like a wrong password so it reveals nothing.

### `argonMemoryKiB`

argon2id parameters: OWASP's minimum recommendation (19 MiB, 2 passes, 1 lane). Stored in each hash, so they can be raised later and old hashes still verify.

### `maxMemoryKiB`

Bounds on parameters read back from a stored hash, so a corrupted or hostile row cannot make one verification allocate gigabytes.

### `maxEncodedHash`

maxEncodedHash bounds the whole PHC string before it is parsed.

### `ErrMalformedHash`

ErrMalformedHash reports a stored value that is not an argon2id PHC string this package can verify.

### `ErrAmbiguousEmail`

ErrAmbiguousEmail reports that more than one live person carries an address. Such an address identifies no one: it gets no password and signs no one in.

### `Credential`

Credential is one account's stored password state.

### `Credential.Locked`

Locked reports whether the account refuses attempts at now.

### `Hash`

Hash returns the argon2id PHC string for password, with a fresh salt.

### `PHC`

PHC is a parsed argon2id PHC string.

### `ParseHash`

ParseHash parses and validates an argon2id PHC string exactly as Verify reads it: the version, bounded parameters, salt and key lengths, and the canonical encoding (the string must re-encode to itself, so no trailing or non-canonical text is accepted). Anything else is ErrMalformedHash. Call it before storing a hash: a string that only starts with "$argon2id$" would be stored and then refuse every sign-in.

- `if len(stored) > maxEncodedHash {`: Bound the work before splitting or decoding anything: a canonical hash with the largest salt and key below is well under this.
- `if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {`: "", "argon2id", "v=19", "m=..,t=..,p=..", salt, key

### `Verify`

Verify reports whether password matches the stored PHC string. The comparison is constant-time; a malformed hash returns ErrMalformedHash.

### `dummyOnce`

dummyHash is verified against when an address has no credential, so an unknown account costs the same time as a wrong password. It is computed on first use, not at package initialisation, so a process that imports this package but never verifies a local password does no argon2 work for it.

### `BurnTime`

BurnTime spends one verification's worth of work. Call it on the paths that would otherwise answer faster than a real check.
