# tokevo-web/src/routes/auth

## callback.tsx

### `OAuthCallbackPage`

- `const { code, state, hasProviderError } = snapshotAndCleanOAuthCallback(`: Snapshot only what the exchange needs, then scrub the entire query and fragment before validation, asynchronous work or error rendering. Keep TanStack's history metadata; the one-shot ref protects StrictMode.
- `const oauthData = retrieveOAuthState(state);`: Retrieve and validate stored OAuth state (PKCE code verifier + redirect URL)
- `setError(err instanceof SSOLoginRefused ? err.message : "Authentication failed. Please try signing in again...`: Provider, fetch and bootstrap errors can contain credentials. Never render or log their raw messages, even after the URL has been cleaned. A single sign-on refusal carries fixed text of its own.

## cli-callback.tsx

### `PREVIEW_TOKEN_WAIT_MS`

Preview bootstrap provisions the account before storing the session, which can take up to ~90 seconds; give up with an error after this bound.

### `CliCallbackPage`

- `let cancelled = false;`: Preview bootstrap can populate the store after this component mounts. Keep the one-time query snapshot and retry when the auth store changes, but only preview deployments can still supply a token: elsewhere the absence is final, and preview gets a bounded wait.

## email-login.tsx

### `EmailLoginPage`

Opened from the "Your Tokevo sign-in code" email. Signing in waits for a click: mail security scanners fetch (and sometimes render) every link in a message, and a page that redeemed the link on load would let them spend it before the person ever saw it.

## reset-password.tsx

### `ResetPasswordPage`

Opened from the "Reset your password" message.

## verify-email.tsx

### `VerifyEmailPage`

Opened from the "Confirm your email" message. Confirming needs the account's password as well as the link: the link proves the inbox, the password proves this person created the account, so nobody can register someone else's address and have the owner confirm it for them.
