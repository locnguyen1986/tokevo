# Browser OAuth and local session security

The customer app and platform console use opaque, random OAuth state. The
PKCE verifier and intended redirect stay in tab-scoped session storage, never
in the authorization URL. A transaction expires after ten minutes and is
consumed once. Unsolicited, mismatched, malformed or replayed callbacks fail
closed without consuming a different pending flow. Storage loss requires
restarting sign-in.

Auth and core issue local access JWTs with `type=access`. Both auth's identity
resolver and core's HS256 validator require expiry and reject every other
explicit purpose, including through core's composite validator. Auth enforces its
configured issuer and audience; core enforces its configured issuer on the
legacy local-validation path. In the normal gateway-delegated deployment,
`AcceptGatewayJWT` verifies the gateway's EdDSA delegation first, so local HMAC
validation is not the ordinary ingress path. It applies only when delegation verification is not
configured and the token has a compatible local signing key and issuer.

An untyped access JWT is accepted only with the issuer's
`tokevo.token.lightweight=true` marker. Untyped third-party HMAC JWTs are refused. API keys and external RS256 OIDC
tokens retain their separate paths. Local refresh JWTs never authorize resource
requests.

Refresh rotation locks the active account, atomically consumes one unrevoked,
unexpired refresh hash and inserts the replacement in the same PostgreSQL
transaction. Concurrent attempts have one winner. Failed insertion rolls back
consumption, and any rotation/storage/commit error returns no token pair.
Disabled or deleted accounts cannot rotate. Clients must serialize refreshes
for one session and retain the successful replacement; a consumed token cannot
be retried. Losing the successful response requires sign-in again.

The customer app keeps one session for all its tabs. One tab at a time refreshes
it, held by a browser lock (Web Locks, or a short lease in local storage where
those are missing), and the other tabs take over the new pair. A refresh result
is used only if the session it started from is still the current one, so a late
answer never signs anyone in or out of another session. The app signs out only
when the refresh endpoint answers 400, 401 or 403. When it is offline, or the
endpoint answers 429 or 5xx, the session stays and the app tries again.

## Refresh cookies and browser origins

Auth's self-issued sessions (preview, refresh and emailed-code verification) use
`refresh_token`, a host-only cookie with `Path=/`, `HttpOnly` and `SameSite=Lax`.
`TOKEVO_AUTH_REFRESH_COOKIE_SECURE` defaults to `true` and controls `Secure` on
both issuance and deletion. It is deployment-owned, not selected by request
`Host`, TLS or forwarded headers. Cookie expiration is the refresh JWT's signed
expiration, also passed to persistence; the public `expires_at` remains the
access token expiration, and no refresh-expiration field is added to JSON.

`TOKEVO_AUTH_BROWSER_ORIGINS` is a comma-separated allowlist of exact
`scheme://host[:port]` origins. Startup rejects paths (including a trailing `/`),
userinfo, wildcards, queries, fragments, invalid ports and nonlocal HTTP origins.
The dev/stag/prod settings profiles include their customer and admin HTTPS
origins. Explicit deployment values override profiles; review these values
alongside the release, especially deployments serving additional frontends.
An empty allowlist fails closed for requests supplying browser origins and for
cookie-selected refresh/logout. This is independent of global CORS and does not
change bearer/API-key inference authentication.

Refresh credential precedence is JSON `refresh_token`, then the cookie, then
Authorization. The customer app and the platform console can share one API host,
and so one cookie, while signed in to different accounts; the token a client
names in the body is therefore the one that is used. A present cookie, including
an empty one, always selects cookie policy, whatever else the request carries:
refresh/logout requires exactly one valid allowlisted `Origin`. Missing, `null`,
malformed, duplicate and unapproved origins are refused before token validation,
rotation, revocation or cookie mutation. Adding body/header credentials cannot
bypass that check. Origin-less explicit body/header clients without a refresh
cookie remain supported. Preview and emailed-code start/verify validate any
supplied origin and require one when a refresh cookie is present; rejection
precedes identity/session creation or challenge redemption. Non-browser
session-setting clients without cookies may omit Origin.

Auth answers 401 only when it refuses the credential. When it cannot check one
(its database or the identity provider's signing keys are unreachable) it answers
`503` with `Retry-After`; clients keep the session and try again. Identity
resolution and API-key validation follow the same rule with code
`identity_unavailable`, so an outage neither signs people out nor counts as a
failed attempt at the gateway's brute-force limit.

Logout is POST-only on `/auth/logout` and `/api/auth/logout`. Other methods return
405 with `Allow: POST`, never fall through to CoreCompat and do not revoke or
delete cookies. Credential routes set `Cache-Control: no-store` and
`Pragma: no-cache` before validation, origin refusal, disabled-service and error
responses as well as success/logout. Core's OIDC token proxy does the same while
preserving the upstream status and response body. The public gateway applies both
headers before its own body-limit, admission, rate-limit, IP-access and transport
refusals for these routes, `/v1/auth/oidc/token` and Auth's MCP OAuth routes
(`/auth/mcp/`), each with or without the `/api` prefix, so responses that never
reach Auth or Core are not cacheable either.

### Local HTTP and proxies

Local Compose defaults remain secure. For an explicitly HTTP-only local browser
setup, set `TOKEVO_AUTH_REFRESH_COOKIE_SECURE=false` **and** configure only local
HTTP origins (for example `http://localhost:3001,http://localhost:3003`). Insecure
policy requires a nonempty list limited to localhost/loopback; production refuses
the opt-out. Do not rely on browser-specific exceptions for Secure cookies on
localhost, or weaken the policy for a public HTTP deployment.

Gateway recognizes forwarded HTTPS for HSTS only from a configured trusted
immediate peer (`TOKEVO_GATEWAY_TRUSTED_PROXIES`); native TLS remains
valid. Duplicate, list-shaped, malformed or untrusted forwarded schemes fail
closed. Configure the real ingress peer networks rather than caller-provided
forwarded client addresses. This does not change auth's cookie Secure policy.

## Ending a session

Each sign-in is one session. Its access tokens carry the session id in the `sid`
claim, and all its refresh tokens are stored under that id. A refresh continues the
session: the access token from before the refresh keeps working until it expires.

Auth accepts an access token with a `sid` only while that session has a refresh
token that is neither revoked nor expired. These end a session, and with it every
access token it issued:

| What | Which sessions end |
|---|---|
| Sign-out (`POST /auth/logout`) | The one its refresh token belongs to, also when that token was already replaced by a refresh. Other browsers stay signed in |
| A new local password, or a password reset | All of that person's |
| **Revoke sessions** in the console (`POST /v1/admin/users/:id/sessions/revoke`) | All of that person's |
| A suspension by the directory sync | All of that person's |

The gateway asks auth about the credential on every request and keeps no answer, so
the next request is refused with 401. Core never sees the access token: the gateway
sends its own delegation, which lasts at most a minute and never leaves the
deployment.

A sign-out does not end:

- a request that is already running, such as a stream or a voice session, which
  finishes;
- access tokens issued before sessions had an id (3.1 and earlier). They work until
  they expire, an hour by default. The first refresh after the upgrade gives the
  session an id;
- an impersonation token, which lasts an hour by default and is not tied to the administrator's session;
- Keycloak access tokens. Auth checks their signature, not the Keycloak session, so
  one works until it expires. Keep their lifetime short in the realm;
- what a person authorized separately: API keys, `tokevo auth` on a computer, MCP
  grants and connected applications. Revoke those where they are listed. Disabling
  the person refuses their API keys as well as their sessions.

`tokevo admin` signs in as its own session and keeps the access token in
`session.json`. When that session ends, the next command signs in again.
