# tokevo-services/services/auth/internal/domain/emaillogin

## emaillogin.go

Package emaillogin holds the rules for signing in with a one-time code or link sent by email: how a challenge is made, how its secrets are hashed, and how a guess is checked. It imports no HTTP or database package (R1).

One request produces one email carrying BOTH:

- a 6-digit code, typed where the request started. It works across devices (ask on a laptop, read the mail on a phone), and a mail scanner that fetches links cannot use it up;
- a link, opened from the inbox. Its page asks for a click before it signs in, so a scanner's prefetch does not consume it either.

Neither secret is stored. The challenge keeps HMACs keyed from the service's encryption secret, so a database read cannot be turned into a sign-in, and an offline guess of the 6-digit space is impossible without the key.

### `CodeDigits`

CodeDigits is the length of the typed code.

### `DefaultTTL`

DefaultTTL bounds how long an emailed code or link works.

### `DefaultMaxAttempts`

DefaultMaxAttempts is how many wrong guesses spend a challenge. With six digits that is a 1-in-200,000 chance per challenge, and each new challenge needs a fresh email to the owner's inbox.

### `keyLabel`

keyLabel domain-separates this key from every other use of the secret.

### `idBytes`

idBytes and secretBytes size the challenge id and the link secret.

### `ErrInvalidCode`

ErrInvalidCode covers every refusal of a guess: wrong code, unknown or spent challenge, expired, too many attempts. One error, so the answer says nothing about which.

### `ErrDisabled`

ErrDisabled reports that email sign-in is off on this deployment.

### `Challenge`

Challenge is one stored sign-in request.

### `Issued`

Issued is a new challenge plus the two secrets that go into the email and nowhere else.

### `Hasher`

Hasher derives and checks the keyed hashes.

### `NewHasher`

NewHasher derives the key from the service's encryption secret.

### `Hasher.Issue`

Issue creates a challenge for an already-normalized address.

### `DecoyID`

DecoyID returns an id shaped like a real one. Requests for addresses that may not sign in get a decoy, so the answer is the same for every address.

### `Guess`

Guess is what the caller presents: the typed code or the link secret.

### `Guess.Normalize`

Normalize strips the spaces and dashes people type into codes.

### `Guess.WellFormed`

WellFormed reports whether the guess could possibly match, so obviously malformed input is refused without touching storage.

### `Hasher.Usable`

Usable reports whether a stored challenge can still be redeemed at all.

### `Hasher.Matches`

Matches checks a guess against a challenge in constant time.

### `randomCode`

randomCode draws a uniform 6-digit code, leading zeros included.
