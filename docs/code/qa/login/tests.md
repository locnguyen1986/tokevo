# qa/login: tests

## onboarding.spec.ts

### `OAUTH_STATE`

The callback only accepts a state the app itself stored in sessionStorage (`storeOAuthState`): 32 URL-safe characters, a 43+ character PKCE verifier and a recent timestamp. Seed the same record before landing on the callback.

### `a returning user lands in the remembered organization without the chooser`

- `await page.evaluate(() => localStorage.removeItem("auth-storage"));`: Signing out clears the session only; the answered chooser is remembered.
