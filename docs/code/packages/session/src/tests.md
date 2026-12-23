# packages/session/src: tests

## api-client.test.ts

### `shares one in-flight GET between overlapping callers of the same session only`

- `request.mockImplementation(async () => new Response(JSON.stringify({ id: "42" }), { status: 200 }));`: Settled requests are not cached, and another session never shares one.

## auth-store.test.ts

### `singleUseServer`

An auth service whose refresh tokens work once.

### `openTab`

One browser tab: its own module instances over the shared localStorage.

### `webLocks`

Navigator.locks as browsers implement it, for one lock name.

## callback-uri.test.ts

### `uses an application's own callback in both steps`

Keycloak refuses an exchange whose redirect_uri differs from the authorize request's.

## oauth.test.ts

The token exchange must go to Tokevo's own origin, never straight to Keycloak. Keycloak can resolve to a private network address while the SPA is served from a public one, and Chrome refuses a public-origin fetch aimed at a local-address subresource without a per-origin, per-profile permission — so a direct call dies as net::ERR_FAILED and the authorization code expires unredeemed. These tests pin the destination and the payload shape.

## password-email-read.test.ts

The password-email capability is read apart from the cached auth config: a confirmed answer (or a backend without the endpoint) is kept, a failed read stays unknown (null) and is asked again on the next sign-in render.
