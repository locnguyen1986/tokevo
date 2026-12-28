# packages/session/src

## api-client.ts

### `UseAuth`

The auth store cannot be imported statically (it imports this module), so it REGISTERS itself here when it loads, and the lazy import is only a fallback. Resolving it through `import()` on every cold load cost one extra network round trip in front of the first API call: Vite emits that lazy edge as its own tiny chunk, fetched only once a request needed it.

### `ImpersonationEndedError`

An impersonation session cannot be renewed. When it runs out the store puts the operator back in their own session and throws this, so the request made as the impersonated person fails instead of being repeated as the operator.

### `refreshAccessToken`

A new access token for the person `userId`, or an error when their session is over or cannot be renewed now.

- `if (!accessToken || user?.id !== userId) throw sessionExpired();`: Another tab may have signed out, or someone else in: their token must not answer this request.

### `fetchWithAuth`

- `if (isImpersonating && !useAuth.getState().isImpersonating) throw new ImpersonationEndedError();`: The answer belongs to an identity this application no longer holds.
- `refreshPromise ??= refreshAccessToken(user?.id).finally(() => {`: Refresh once for every request that is waiting, then ask again.

### `fetchJsonWithAuthShared`

fetchJsonWithAuth for a GET that several components ask for at once (the signed-in profile at boot): concurrent callers for the same URL under the same session share one request. Nothing is kept once it settles, so a later caller always reads fresh, and the key carries the bearer token, so a sign-in, token refresh or impersonation never receives another session's answer.

### `fetchJsonWithAuth`

- `const text = await response.text().catch(() => "");`: The body is JSON from Tokevo, or plain text or a page from a proxy.

## auth-config.ts

### `LoginMethod`

A sign-in option the login form can render.

### `IdentityProvider`

The Keycloak-brokered identity providers; each alias matches its name.

### `AuthConfig.login_methods`

Sign-in options in display order. Absent on older backends.

### `AuthConfig.self_signup`

Whether new accounts may sign themselves up (password form or emailed code).

### `AuthConfig.billing_enabled`

Whether this deployment ships the billing service. False on Tokevo Lite, where the gateway mounts no `/v1/billing/*`. Absent on older backends, which always shipped it, so absent reads as true (billingEnabledOf).

### `billingEnabledOf`

Whether the deployment serves billing. Only an explicit `false` turns it off: a backend that predates the field always had billing, and an unread config is not evidence that billing is gone. This is a deployment fact, not a permission: org.billing.\* still decides who may see it.

### `loginMethodsOf`

The sign-in options to render, in order. A backend that predates `login_methods` gets the historical Google-only page; unknown names from a newer backend are ignored rather than rendered as broken buttons. An empty list is a real answer ("show no provider buttons"), not a missing one.

### `SignInMethodsState`

What tokevo-auth says is on right now (GET /auth/signin-methods).

### `mergeLoginMethods`

Combines the two sources into the list the page draws. Core owns the identity-provider buttons (Google, Microsoft); tokevo-auth owns the methods it serves itself and whether new people may sign up, and it is the one that enforces them, so its answer decides. When it cannot be reached the provider buttons alone are drawn, which is also what a backend without the endpoint gets.

### `identityProvidersOf`

The identity-provider buttons among the configured methods.

### `AUTH_CONFIG_TIMEOUT_MS`

Cap on the config probe. `fetch` has no default timeout, so without this a wedged gateway leaves the promise pending forever and every caller awaiting it hangs with no error to act on — observed on dev, where this endpoint has taken 8-15s and occasionally stopped responding altogether while the backend served it in ~0.3s. Ten seconds is far above the healthy latency and still fails fast enough for the caller to show something.

### `fetchSignInMethods`

Reads which Tokevo-served methods are on. Null on any failure: the sign-in page then draws the provider buttons alone instead of failing to render.

### `passwordEmailCached`

Whether the password flow can send email (reset links, sign-up verification), from GET /auth/password/capabilities:

- true / false: the server answered (false on a deployment without SMTP);
- true also for a backend without the endpoint (404/405), which predates the capability and always had email;
- null: the read failed (network, timeout, other status, malformed body). That is not an answer: it is not cached, so a later read (the sign-in form's Retry, or its next mount) asks again, and until then the caller hides email-dependent affordances.

It is read independently of the cached auth config, so a transient failure here never sticks for the page session.

### `resetPasswordEmailCache`

For tests: forget a confirmed password-email answer.

### `fetchPasswordEmail`

- `void res.body?.cancel();`: An unread body keeps the connection open.

### `getAuthConfig`

- `const controller = new AbortController();`: AbortSignal.timeout is not available in every target browser, so drive the controller manually and always clear the timer.
- `const localRedirectUri = import.meta.env.VITE_OAUTH_REDIRECT_URI;`: Allow local dev to override the redirect URI from the env var

### `cliCommandOf`

The name ends up in a command that people paste into a terminal, so anything but a plain name is dropped here too, whatever the server sent.

## auth-store.ts

The API client reads the session through this store; see registerAuthStore.

Another tab refreshed, signed in or signed out.

### `REFRESH_RETRY_MS`

How long to wait before asking again when the server could not answer a refresh.

### `LOGOUT_WAIT_MS`

How long signing out waits for a running refresh, so that the new token is the one revoked.

### `scheduleProactiveRefresh`

Schedule a proactive token refresh 2 minutes before the access token expires.

- `}`: Ignore decode errors — reactive refresh still works as fallback

### `storedSession`

The session every tab shares, or null when storage has none or cannot be read.

### `adoptStoredSession`

Takes over what another tab stored: newer tokens, another person, or a sign-out.

### `refreshSession`

- `adoptStoredSession();`: The lock is shared by all tabs: the one before may have refreshed already.
- `const isCurrent = () => useAuth.getState().refreshToken === startedWith;`: The answer belongs to the session that asked. Signing out or in meanwhile makes it void.
- `const selfIssued = isSelfIssuedSession(accessToken) ?? (await getAuthConfig()).auth_mode === "preview_local";`: The session's own token decides where it refreshes: one deployment can hold Keycloak sessions and Tokevo-issued ones (emailed-code sign-in) at the same time.
- `refreshIn(REFRESH_RETRY_MS);`: Offline, a restart or a rate limit says nothing about the session.

### `AuthState.refreshAccessToken`

Renews the session, once for all tabs. Resolves when there is nothing left to renew, which can also mean that another person signed in meanwhile. Rejects when the server refused the token (the session has ended), when it could not be asked (the session is kept, and it is tried again), or when an impersonation ran out (the operator is back in their own session).

### `useAuth`

- `skipAuthRefresh: true,`: Refreshing here would replace the token being revoked.
- `}`: Always clear local state, even if the API call failed
- `if (get().isImpersonating && get().originalAdmin) {`: An impersonation session has no refresh token to renew it with.
- `sessionConfig().onIdentityChange();`: Identity changed without a page load: drop every cache keyed to the previous one. Otherwise the org switcher lists the impersonator's organizations and the Members page derives "can I edit this" from their role rather than the owner's — the impersonated owner lands on a read-only view of the org they own.
- `sessionConfig().onIdentityChange();`: Same reason as startImpersonation, in the other direction: the operator must not come back holding the impersonated org's caches.
- `name: SESSION_KEY,`: Deliberate trade-off: this persists accessToken/refreshToken — and, mid-impersonation, the operator's originalAdmin pair — to localStorage, where any script on this origin can read them. What makes that acceptable is the applications' CSP (script-src 'self', no unsafe-inline/unsafe-eval, no third-party hosts): treat that policy as load-bearing for these tokens, not as hardening garnish. Relaxing it, or a compromised same-origin dependency, exposes the most privileged credentials in the product. The durable fix is an httpOnly-cookie session; until then, any CSP change here must revisit this persistence.

## chunk-reload.ts

Route components are code-split, so a tab opened before a deploy asks for chunk files the new release no longer serves (nginx answers a missing hashed asset with an uncached 404). Vite reports that as `vite:preloadError`; the fix is to load the current index.html once. The timestamp guard stops a chunk that is missing from the CURRENT release from reloading in a loop: a second failure inside the window is left to surface as the route's error.

### `shouldReloadForChunkError`

shouldReloadForChunkError records and allows one reload per window.

## config.ts

### `SessionConfig`

What an application adds to the shared session.

### `SessionConfig.onIdentityChange`

Drops every cache that belongs to the signed-in person; runs when the person changes.

### `SessionConfig.onSignIn`

Runs after someone signed in on this device.

### `SessionConfig.callbackUri`

This application's own callback address. Without it the deployment's `oauth_redirect_uri` applies, which is the customer app's.

### `configureSession`

Called once, by the module through which the application imports `useAuth`.

## deployment-store.ts

Deployment capabilities the server advertises on GET /v1/auth-config. They say what this deployment ships (Tokevo Lite has no billing service), never what the caller may do: permission gates (org.billing.\*) still apply on top.

### `DeploymentState.billingEnabled`

Whether the deployment serves `/v1/billing/*`. Null until the auth config has been read; an older backend without the field resolves to true.

### `DeploymentState.billingProbeFailed`

True when the last config read failed (network, timeout, non-2xx). That is not an answer: billingEnabled stays null, billing pages stay gated and the read is retried. Distinct from a successful read without the field, which is an older backend and resolves billing on.

### `DeploymentState.billingProbeFailures`

Failed reads so far; each one schedules the next retry.

### `DeploymentState.loadCapabilities`

Reads the auth config until it answers; safe to call from many places.

### `useDeploymentStore`

- `inflight = getAuthConfig()`: getAuthConfig caches only a successful read, so a retry re-requests.
- `.catch(() =>`: A failed read says nothing about billing: stay unknown, so no billing page mounts, and let the caller retry.

### `BILLING_PROBE_RETRY_MS`

Delay before re-reading the config after a failed read.

### `billingKnownDisabled`

True only once the server has said this deployment has no billing.

### `useBillingAvailability`

Whether billing exists here: null while unknown, then true or false. Use it where a billing read would fire, so nothing is requested before the answer.

- `if (!failed) {`: First read on mount; after a failed read, retry after a short delay (each failure re-arms the timer, so it keeps trying while mounted).

### `useBillingProbeFailed`

Whether the last capability read failed, for a gate's retry state.

### `useBillingEnabled`

Whether to show billing navigation: true while unknown, false only when the server said so.

## oauth-callback.ts

### `snapshotAndCleanOAuthCallback`

Capture only the values needed by the callback, then remove query and fragment data before any validation, network work, or UI error rendering. The caller supplies browser objects so this boundary stays easy to test.

## oauth.ts

OAuth 2.0 PKCE (Proof Key for Code Exchange) utilities for Keycloak integration

Response bodies of a failed grant are never carried into an error: they can echo authorization codes, verifiers or other credential material.

### `generateRandomString`

Generate a cryptographically secure random string for OAuth state/verifier

### `sha256`

Generate SHA-256 hash of the code verifier for PKCE challenge

### `base64URLEncode`

Base64-URL encode the hash

### `generatePKCE`

Generate PKCE code verifier and challenge

### `generateState`

Generate OAuth state parameter

### `OAUTH_STATE_KEY`

Prefix of the sessionStorage key of a sign-in under way; the state follows it.

### `RETIRED_KEYS`

Where releases before per-state storage kept a sign-in.

### `buildIdpAuthUrl`

Build the Keycloak authorization URL for a brokered identity provider.

`provider` becomes `kc_idp_hint`, which sends the browser straight to that provider instead of Keycloak's own page. Passing `null` omits the hint and lands on the realm's hosted sign-in, which is the fallback when an account has a step only Keycloak can complete (for example an administrator- required one-time-password setup).

- `params.set("prompt", "select_account");`: Both providers honour select_account, so a person signed in to several Google or Microsoft accounts is asked which one to use.
- `params.set("login_hint", loginHint);`: An organization's own provider (single sign-on) receives the address the person typed, so they are not asked for it twice.

### `OIDCTokenGrant`

The token grants the browser is allowed to ask the backend to perform. The backend fills in `client_id` and, for the customer app, `redirect_uri` from its own config. An application with its own callback names it, and the backend checks it against an allowlist; it must equal the authorize request's.

### `TokenRefreshError`

A refresh request that got an answer other than a new token pair.

- `get refused(): boolean {`: The server refused this token, as opposed to being unable to answer.

### `postOIDCTokenGrant`

POST a grant to the backend's token proxy.

This goes to Tokevo's own origin, NOT straight to Keycloak, and that is load-bearing rather than incidental. A deployment can serve the app from a public origin while Keycloak resolves to a private network address, and Chrome refuses a public-origin `fetch()` aimed at a local-address subresource unless the user has granted a per-origin, per-Chrome-profile permission — killing the request with `net::ERR_FAILED` and "Permission was denied for this request to access the `local` address space". The login-page redirect is a top-level navigation and so is never blocked, which is why the symptom used to be a perfectly good authorization code that could never be redeemed.

Talking only to our own origin also keeps the code exchange off the `getAuthConfig()` path, so a slow config probe can no longer eat into Keycloak's 60-second authorization-code lifetime.

### `exchangeCodeForTokens`

Exchange a brokered authorization code for tokens.

### `refreshKeycloakToken`

Refresh Keycloak access token using refresh_token grant

### `refreshLocalToken`

Refresh locally issued Tokevo tokens via the backend refresh endpoint.

### `previewLogin`

Bootstrap a local preview session inside sandbox previews.

### `isSelfIssuedSession`

Whether a session token was issued by Tokevo itself (HS256: preview login and emailed-code sign-in) rather than by Keycloak (RS256: Google, Microsoft, password). The two refresh through different endpoints, and one deployment can hold both kinds, so the token decides, not the deployment mode. Returns null when the header cannot be read.

### `decodeJWT`

Decode JWT token to extract user info (without verification) Note: This is for reading claims only. Token validation happens server-side.

- `throw new Error("Failed to decode JWT token");`: The parse error can echo token bytes.

### `extractUserFromTokens`

Extract user information from OAuth tokens

## password-auth.ts

Client for Tokevo's own email-and-password sign-in, served by tokevo-auth under /auth/password/\* (reached through the gateway).

Keycloak stays the credential store: a successful sign-in returns the same OIDC token pair the redirect flow produces, so the auth store saves and refreshes it exactly the same way.

Sign-in by emailed code

### `PasswordAuthErrorCode`

Stable refusal codes the backend returns.

### `PasswordSession`

A session, plus the outcome for the link routes.

### `PasswordSession.sessions_ended`

From a password reset: whether the account's other sessions were really ended. False means at least one kind could not be.

### `post`

- `credentials: "omit",`: The gateway's auth mount answers cross-origin with credentials; no cookie is needed or set by these routes.

### `verifyEmail`

Confirms the address and signs in. The account's password is required.

### `ResetOutcome.session`

A session when the account could be signed in straight away, or null when it has a pending step the hosted sign-in must complete.

### `ResetOutcome.sessionsEnded`

Whether the other sessions were really ended. A backend that does not say is taken to have ended them, as it always did.

### `resetPassword`

Sets a new password from a reset link.

### `readLinkToken`

Reads the signed token from the URL fragment (`#token=...`). Emailed links put it there so it never reaches a server log or Referer header.

### `MIN_PASSWORD_LENGTH`

Minimum length the backend enforces; shown as a hint before submitting.

### `EmailCodeChallenge`

What a code request returns: send the id back with the code.

### `startEmailCode`

Asks tokevo-auth to email a one-time code and link. The answer is the same whether or not the address has an account.

### `verifyEmailCode`

Redeems the typed code for a session.

### `verifyEmailLink`

Redeems the emailed link for a session.

### `readEmailLoginLink`

Reads `#c=<challenge>&s=<secret>` from an emailed sign-in link.

### `isSecondFactorStep`

A correct password can answer with a challenge in place of a session, with status 200. Callers must ask before they store the answer.

### `confirmRequiredSecondFactor`

`session` is null when the authenticator is on but no session could be issued. The recovery codes must still be shown; the person then signs in again.

### `SSODiscovery`

Where a work email signs in when its organization uses single sign-on.

### `SSODiscovery.provider`

The Keycloak alias to pass as kc_idp_hint.

### `discoverSSO`

Asks whether the email's domain belongs to an organization with SSO.

## password-email-probe.ts

Whether the password flow can send email, as the sign-in form tracks it. "pending" while the read is in flight, "failed" when it could not be read (getPasswordEmail does not cache a failure, so a retry asks the server again), "ready" once the server answered. Email-dependent actions (reset, self sign-up) are offered only for a ready answer of true.

### `probeStateOf`

Maps getPasswordEmail's result (null = the read failed) to a probe state.

### `probePasswordEmail`

Reads the capability once; a thrown error counts as a failed read.

### `emailActionsAllowed`

True only once the server confirmed that password email works.

### `emailKnownOff`

True only once the server confirmed that password email is off.

### `usePasswordEmail`

Reads the capability when `enabled` turns on, and exposes `retry` for a failed read. Results that arrive after unmount or after a newer read are dropped.

## redirects.ts

### `isInternalPath`

A path of this application, safe to return to after sign-in.

## refresh-lock.ts

One session refresh at a time across every tab of this origin.

A refresh token Tokevo issued works once, so two tabs that refresh with the same one sign the person out. Web Locks settle that where they exist. They need a secure context, and a self-hosted install is often plain HTTP on a private network, so a short lease in localStorage stands in there.

### `LEASE_MS`

Longer than a refresh can take (see REFRESH_TIMEOUT_MS), so a live holder never loses it.

### `SETTLE_MS`

How long a claim has to survive before it counts: two tabs can write at once.

### `REFRESH_TIMEOUT_MS`

How long one refresh request may take before it counts as unreachable.

### `leaseHolder`

- `return id && left > 0 && left <= LEASE_MS ? id : null;`: A lease further away than a lease can last was written under another clock.

### `withLease`

- `return run();`: Without storage the tabs share no session either, so there is nothing to guard.
- `} catch {`: it runs out by itself

## types.ts

### `OAuthTokenResponse`

What every sign-in and refresh route answers with.
