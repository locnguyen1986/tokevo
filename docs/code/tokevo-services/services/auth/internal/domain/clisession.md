# tokevo-services/services/auth/internal/domain/clisession

## session.go

Package clisession models the browser-approval login sessions behind `tokevo auth`. The CLI creates a pending session carrying a PKCE S256 challenge, the user approves it from an authenticated browser page, and the CLI claims the result by revealing the verifier. The session is the only artifact that ever transits a URL — no token or key does.

### `Approval`

Approval is what the approver chose for the key the session will mint.

### `Approval.DefaultTeamID`

DefaultTeamID is the team the approver chose for the key this session will mint, or 0 for no team attribution. It is recorded here because the mint happens in Claim, after the approval page is gone, and a key's default team is immutable once minted.

### `Session`

Session is one pending-or-settled CLI login attempt.

### `VerifierMatches`

VerifierMatches reports whether the PKCE S256 challenge commits to verifier: base64url-nopad(SHA-256(verifier)) == challenge, compared in constant time.

### `NormalizeUserCode`

NormalizeUserCode canonicalizes human input: uppercase with separators (dash, space) removed, so "abcd-2345" and "ABCD 2345" both match the stored "ABCD2345".

### `FormatUserCode`

FormatUserCode renders the stored code for humans as XXXX-XXXX.
