# Authentication and delegation

Authentication, authorization, and the cross-service delegation token the gateway uses to call core. Three services participate: **tokevo-gateway** terminates the caller, **tokevo-auth** validates the credential and answers the authorization question, **tokevo-core** trusts only a gateway-minted delegation JWT.

For the broader service topology, see [microservices.md](./microservices.md). For RBAC permission semantics, see [rbac.md](./rbac.md).

## Authentication Methods

Tokevo supports three authentication methods at the public edge:

| Method | Token Format | Use Case |
|--------|--------------|----------|
| JWT Bearer | `Authorization: Bearer <jwt>` | User authentication: a token issued by auth (HS256: Tokevo Lite's local sign-in, emailed codes, preview stacks) or by Keycloak (RS256). See [Obtaining a user session](#obtaining-a-user-session) |
| API Key | `X-API-Key: sk_...` or `Authorization: Bearer sk_...` | Service/API access |
| Delegation Token | `Authorization: Bearer <jws>` (gateway → service hop) | Cross-service calls only — never client-facing |

### Authentication Priority

When multiple auth methods are present:

1. `X-API-Key` header — highest priority for internal services
2. `Bearer` with `sk_` / `sk-` prefix — API key in Authorization header
3. JWT Bearer — user/service JWT

Example: if both `X-API-Key` and `Authorization: Bearer <jwt>` are present, the API key takes precedence.

## Naming Rules

| Layer | Name |
|---|---|
| DB columns | `organization_id` |
| JSON API fields | `organization_id` |
| JWT custom claims | `tokevo.principal.organization_id`, `tokevo.scope.organization_id` |
| New headers | `X-Tokevo-Authz-Organization-ID` |
| Go internal fields | `OrgID` or `OrganizationID`, following local style |

Legacy `tokevo.principal.org_id` claims may be accepted by verifiers while old tokens age out; new minting emits `tokevo.principal.organization_id`. Do not use `tenant_id` for Tokevo product auth — `organization_id` is the top-level tenant boundary.

## End-to-End Auth Flow

```mermaid
sequenceDiagram
  participant Client as Web / CLI / SDK
  participant Gateway as tokevo-gateway
  participant Auth as tokevo-auth
  participant Core as tokevo-core

  Client->>Auth: POST /api/auth/preview-login, POST /auth/password/login, or Keycloak PKCE (out of band)
  Auth-->>Client: lightweight access JWT + refresh token

  Client->>Gateway: request with access JWT or X-API-Key
  Gateway->>Auth: GET /api/auth/identity
  Auth-->>Gateway: principal + organization ids + rbac_version

  Gateway->>Gateway: matchRoutePolicy(method, path) → permission + scope kind
  Gateway->>Auth: authorize(permission, scope)
  Auth-->>Gateway: allowed + snapshot version

  Gateway->>Core: forward with short-lived delegation JWT<br/>(raw credential stripped)
  Core->>Core: AcceptGatewayJWT — verify signature, audience, purpose, expiry
  Core-->>Gateway: response
  Gateway-->>Client: response
```

Implementation notes:

- The gateway calls auth **twice** per forwarded request: once to resolve identity, once to authorize (the second call is skipped when the matched policy has no `Permission`).
- The exact checked permission lands in `tokevo.delegation.permissions`; the purpose is `core-access`.
- The gateway **strips** `X-API-Key` and `Cookie` before forwarding, and replaces `Authorization` with the delegation JWT, so core never sees a raw caller credential.
- Auth owns token issuance, refresh-token revocation, API-key lifecycle, identity reads, API-key validation, and authorization checks against `tokevo_auth.*`. `TOKEVO_AUTH_ENABLE_CORE_COMPAT` survives only as an auth-side legacy proxy flag for unmatched `/api/auth/*` routes.

## JWT Authentication

### Validated claims

- Signature (RS256 for Keycloak, HS256 for self-signed, Ed25519 for gateway delegation tokens)
- Expiration (`exp`)
- Not-before (`nbf`)
- Issuer (`iss`)
- Audience (`aud`)

### Extracted claims → `domain.Principal`

```go
Principal{
    ID:              claims.Subject,
    AuthMethod:      AuthMethodJWT,
    Subject:         claims.Subject,
    Issuer:          claims.Issuer,
    AuthorizedParty: claims.AuthorizedParty,
    Audience:        claims.Audience,
    Username:        claims.PreferredUsername,
    Email:           claims.Email,
    Name:            claims.Name,
    Roles:           claims.Roles,         // from realm_access.roles
    Scopes:          claims.Scopes,
    Attributes:      claims.Attributes,    // custom claims (e.g., is_admin)
}
```

### Client Auth JWT (lightweight)

Auth-issued access JWTs stay lightweight. They do **not** carry ACL lists, org/role documents, or policy documents.

```json
{
  "iss": "tokevo-auth",
  "aud": "tokevo-gateway",
  "sub": "23",
  "email": "user@example.com",
  "tokevo.principal.type": "user",
  "tokevo.principal.organization_id": 7,
  "tokevo.rbac_version": 1042,
  "tokevo.token.lightweight": true,
  "sid": "sess_abc",
  "jti": "jwt_abc",
  "iat": 1779252000,
  "exp": 1779252900
}
```

`tokevo.principal.organization_id` is only the active/default organization context. Gateway must still check permission for the route scope.

## Obtaining a user session

**Tokevo Lite** uses the local password directory (`PasswordDirectory` = `local`): auth stores an argon2id hash and issues its own HS256 sessions, optionally with Google sign-in. Setup is in the [deployment guide](../../../docs/deployment.md#tokevo-lite). The rest of this section describes the **multi-container stack**, where Keycloak holds the accounts.

Interactive user sessions there are Keycloak RS256 token pairs, except two kinds tokevo-auth issues itself as HS256 pairs: preview stacks, and the emailed one-time code (Keycloak has no passwordless sign-in). Clients pick the refresh endpoint from the token's own `alg` — `/auth/refresh-token` for HS256, core's `/v1/auth/oidc/token` for RS256 — because one deployment holds both kinds. The clients render the sign-in options core advertises on `GET /v1/auth-config` as `login_methods`, in order; a backend without the field means Google only.

| Method | Path | Who talks to Keycloak |
|---|---|---|
| `google`, `microsoft` | Browser redirect to the realm's authorize endpoint with `kc_idp_hint=<alias>` and PKCE; the code is redeemed through core's `POST /v1/auth/oidc/token` | Browser (top-level navigation), then core |
| `password` | Tokevo's own form posts to tokevo-auth `POST /auth/password/login` | tokevo-auth (direct grant) |
| `email_code` | tokevo-auth emails a 6-digit code and a link; redeeming either returns a Tokevo session for the address's Keycloak account | tokevo-auth (account lookup and, with sign-up on, creation) |
| organization SSO | `POST /auth/sso/discover` maps the work email's domain to the organization's brokered provider, then the same redirect as `google` with `kc_idp_hint=tokevo-org-<id>`; every such login is bound to the organization's verified domains ([enterprise SSO](../reference/enterprise-sso.md)) | Browser, then core |
| hosted fallback | Redirect with no hint, used when an account has a pending Keycloak step (for example administrator-required OTP setup) | Browser, then core |

The page draws two sources, merged in the clients (`mergeLoginMethods`): core's `/v1/auth-config` supplies the **provider buttons**, and tokevo-auth's public `GET /auth/signin-methods` supplies the **Tokevo-served methods** and whether self sign-up is open. If the auth call fails the page draws the provider buttons alone.

Core settings: `LOGIN_METHODS` (default `google`; values `google`, `microsoft`, or `none` alone; hot, so `/v1/auth-config` reads the runtime snapshot) decides only which provider buttons are drawn, since the providers themselves are enabled in the realm. `TOKEVO_OIDC_PUBLIC_URL` is for when browsers reach Keycloak at a different address from core (it becomes `auth_url`; server-side calls keep `TOKEVO_OIDC_BASE_URL`).

### Choosing the methods from the console

The platform console's **Sign-in methods** page (`/sign-in-methods`, typed `GET`/`PUT`/`DELETE /v1/admin/sign-in-methods`, permission `admin.settings.manage`) turns each method on or off without a restart. Two rules decide what is live:

- **Env is the default and the ceiling.** `PASSWORD_LOGIN_ENABLED`, `EMAIL_CODE_LOGIN_ENABLED` and `SELF_SIGNUP_ENABLED` supply each switch's default. A method is *built* whenever the deployment can serve it (Keycloak and its service client, SMTP, `JWT_SIGNING_SECRET`, the encryption secret), and one it cannot serve is reported `available: false` with the missing piece, and refused with 409 `not_configured` if the console tries to enable it. An env switch that is on while its dependencies are missing is still a boot failure.
- **Auth owns and enforces the switches.** Overrides live in `tokevo_auth.signin_settings` (one row per switch, a CHECK limits the keys to `password`, `email_code`, `self_signup` and `admin_second_factor`, no row means the env default). Core cannot be a source of truth here because tokevo-auth holds no credential to call core, so core writes through auth's service-token-gated `GET`/`PUT`/`DELETE /api/auth/internal/signin-settings`. Both sign-in services consult one `SignInPolicy` on every request (5-second cache, invalidated on write, last-known value on a database error), so turning a method off also stops redemption of codes and links already sent.

A save writes whichever halves it touches: the auth half first (it can refuse for configuration reasons), then the provider list as `LOGIN_METHODS`. It refuses a result with no way in (409 `no_sign_in_method`); self sign-up alone is not a way in. It cannot know whether a provider button is backed by a working realm, so "at least one on" is the strongest guard it can give. The audit record names the changed switches and their new on/off value; a reset removes every override. If the auth service does not answer, the page shows the email methods as unavailable and the provider buttons remain editable. Timing differs by half: the email switches are read from auth's database on every request (a 5-second cache, dropped on write), so they change at once on every replica; the provider list is a core setting, which the replica that handled the save applies at once and other core replicas pick up on the settings poller's next tick (up to 30 seconds).

### Email and password (tokevo-auth `/auth/password/*`)

With the Keycloak directory, Keycloak is the credential store: Tokevo does not store or hash a password. tokevo-auth signs in with the **browser's public client** (`KEYCLOAK_CLIENT_ID`), so the refresh token is redeemable through core's existing token proxy, and administers accounts with a separate **confidential service client** (`KEYCLOAK_SERVICE_CLIENT_ID` / `_SECRET`) whose service account holds realm-management `manage-users`, `view-users` and `query-users`.

Password registration preserves a supplied surname. When the name has no surname, the normalized email's local part (before `@`, including any plus tag) supplies the surname for Keycloak profile compatibility. An empty optional name also uses that local part as the first name. This is a profile placeholder, not evidence of a legal name or verified identity; email ownership still requires the confirmation link and password. Existing accounts and their profiles are never changed by a repeated signup.

| Route | Answer |
|---|---|
| `POST /auth/password/login` `{email,password}` | 200 OIDC token pair; 401 `invalid_credentials`; 403 `email_not_verified`; 409 `account_setup_required`; 503 `identity_provider_unavailable` |
| `POST /auth/password/register` `{email,password,name}` | 202 whether or not the address has an account; an existing owner gets an "already have an account" email and the password is never changed |
| `POST /auth/password/verify-email` `{token,password}` | Confirms the address and signs in. The password is required as well as the link, so a stranger who registers someone else's address cannot have the owner confirm it for them |
| `POST /auth/password/verify-email/resend`, `POST /auth/password/forgot` `{email}` | 202 for every address |
| `POST /auth/password/reset` `{token,password}` | Sets the password, marks the address verified, ends every other Keycloak session, signs in; 400 `invalid_link` when spent or expired |
| `POST /auth/password/invitation/lookup` `{token}` | Local passwords only: 200 `{email, account}`, where `account` is `new`, `exists` or `ask_administrator`; 400 `invalid_link` |
| `POST /auth/password/invitation` `{token,name,password}` | Local passwords only: 201 with a session. Creates the account of the invited address when a platform administrator sent the invitation ([ADR-0026](../../../docs/adr/0026-an-administrators-invitation-creates-the-account.md)); 409 `account_exists`, 403 `administrator_required` |
| `POST /auth/password/login/second-factor` and `/setup`, `/confirm` under it | Local passwords only: the second step of a sign-in ([below](#authenticator-codes)) |
| `GET /auth/password/second-factor`; `POST` `/setup`, `/confirm`, `/recovery-codes`, `/disable` under it | Local passwords only, with the account's own session: manage its authenticator |
| `GET /auth/password/capabilities` | Which parts this replica serves (`login`, `signup`, `email`, `invitation`) |

#### Authenticator codes

With local passwords ([ADR-0030](../../../docs/adr/0030-authenticator-codes.md)), `POST /auth/password/login` answers 200 with `{status, challenge, expires_in}` and no tokens when a correct password is not enough:

| `status` | Next step | Valid for |
|---|---|---|
| `second_factor` | `POST /auth/password/login/second-factor` `{challenge, code}`: a session. `code` is a 6-digit code or a recovery code | 5 minutes |
| `second_factor_setup` | `/setup` `{challenge}`: `{secret, otpauth_uri}`; then `/confirm` `{challenge, code}`: a session with `recovery_codes`. For a platform administrator without an authenticator while `admin_second_factor` is on | 15 minutes |

The challenge is signed, bound to its purpose and to the password that was checked, and kept nowhere. `POST /auth/google/link` answers the same way and takes `code` next to `password`.

A signed-in person reads `{available, enabled, required, recovery_codes_left, confirmed_at}` and changes it with `/setup` `{password}`, `/confirm` `{code}`, `/recovery-codes` `{password, code}` and `/disable` `{password, code}`. A session made from an API key gets 403 `account_login_required`.

| Refusal | Meaning |
|---|---|
| 400 `invalid_code` | Wrong, expired or already used |
| 400 `sign_in_expired` | The challenge expired, or the password changed since |
| 400 `invalid_password` | Managing the authenticator with a wrong password |
| 429 `rate_limited` | The password limits, or the account is locked. Wrong passwords and wrong codes share one count |
| 409 `second_factor_already_enabled`, `second_factor_not_enabled`, `second_factor_restarted`, `second_factor_required_by_policy` | The account's state does not allow it |

A platform administrator resets another person's with `DELETE /v1/admin/users/:id/second-factor`, which core sends to `DELETE /api/auth/internal/users/{id}/second-factor`. Auth records `second_factor.enabled`, `.disabled`, `.reset`, `.recovery_codes_replaced` and `.recovery_code_used` in `rbac_audit_log`.

Properties worth preserving:

- **Unverified addresses never get a session.** The realm must have *Verify email* on (the direct grant then answers "Account is not fully set up"), and tokevo-auth also refuses and ends any session whose token says `email_verified: false`. Email-keyed provisioning — invitations, domain enrolment, the verified-email relink in `UpsertUser` — therefore only ever sees proven addresses.
- **Links are stateless and scoped.** Each is an HMAC (key derived from `TOKEVO_AUTH_ENCRYPTION_SECRET`) over purpose, Keycloak user id, email and expiry (24 h confirm, 1 h reset). A reset link also binds a fingerprint of the current password credential, so it works once. Links carry the token in the URL fragment, which never reaches a server log or `Referer`.
- **Outage is not a wrong password.** Keycloak 5xx, timeouts and a misconfigured client answer 503; only credential refusals answer 401, which the gateway's brute-force gate counts on the `/auth` mount. Disabled and locked accounts read as invalid credentials.
- **Rate limits.** Per IP and per account in auth (sign-in 30/min per IP and 10/min per address; emails 3 per 10 min per address), on top of the gateway's IP limits and the realm's brute-force detection.

Auth settings: `PASSWORD_LOGIN_ENABLED` (the default for the switch; turning it on requires `KEYCLOAK_ENABLED`, `KEYCLOAK_BASE_URL`, `KEYCLOAK_REALM`, `KEYCLOAK_CLIENT_ID` and the service client, and boot fails if any is missing), `SELF_SIGNUP_ENABLED` (the default for sign-up), and the `INVITATION_SMTP_*` / `INVITATION_APP_URL` mail settings, which the account emails share with invitations. The effective self-signup policy also admits verified human customers to personal-organization onboarding outside the internal email domains. It uses the same capability checks and live console overrides as registration, not a separate environment-only decision. Email verification, account suspension, service-account exclusion and the platform-only operator exclusion still apply; shared organizations require an exact match on one of their DNS-verified auto-join domains ([verified domains](../reference/organization-domains.md)) or an authorized invitation. With self-signup off, internal-domain and approved-invitation admission remain unchanged. Without SMTP, sign-in works and sign-up, confirmation and reset are off. Realm requirements: *Direct access grants* on the browser client, *Verify email* on, *User registration* and Keycloak's own *Forgot password* off (Tokevo serves both), duplicate emails off, brute-force detection and a password policy on. The local realm in [`ee/infra/docker/keycloak/realm-tokevo.local.json`](../../../ee/infra/docker/keycloak/realm-tokevo.local.json) is a working reference, run by [`compose.keycloak.yml`](../../../ee/infra/docker/compose.keycloak.yml).

In the `stag` and `prod` profiles, the non-secret settings (`KEYCLOAK_BASE_URL`, `KEYCLOAK_REALM`, `KEYCLOAK_SERVICE_CLIENT_ID`, `INVITATION_SMTP_HOST`/`PORT`/`FROM`/`REQUIRE_TLS` and `INVITATION_APP_URL`) live in the embedded profiles under [`configenv/environments/`](../../services/contract/configenv/environments/). The service client secret and the SMTP username and password are secrets: inject them from your deployment's secret store, never from a profile. Add the username and password together, and only once a release carrying the SMTP host is live: a username without a password, or any mail setting without a host, stops auth at boot. The method switches stay off in the profiles and are turned on from the console.

Gateway requests Auth's onboarding eligibility when resolving credentials for
customer requests, not only for bootstrap. Auth limits that lookup to human
sessions; API keys and service credentials cannot acquire it.
Core's customer admission gate also accepts a human session whose gateway-signed
principal carries both `EmailVerified` and Auth's `OnboardingEligible`. This lets
eligible external customers read their permission snapshot and use their personal
workspace after signup. Admission grants no RBAC permissions: org/team checks and
platform restrictions still apply. Internal-only usage dashboards retain their
separate internal-email gate. Raw email claims, API keys and service principals
cannot claim this signup admission path.

When a human session has no persisted active organization, Auth's implicit
organization selection also supplies that live membership's canonical `public_id`
as `billing_subject_id`. The scope and payer therefore describe the same selected
organization on the first visit to billing. Only active memberships in live,
non-archived organizations are candidates. The numeric organization ID is never
used as a payer, and API-key/service bindings are not rewritten by this default.

### Emailed one-time code (tokevo-auth `/auth/email-code/*`)

One request sends one email carrying a 6-digit code **and** a link. The code is typed where the request started, so it works across devices and a mail scanner fetching links cannot spend it; the link opens `/auth/email-login`, which signs in only on a click, for the same reason.

| Route | Answer |
|---|---|
| `POST /auth/email-code/start` `{email}` | 202 `{challenge_id, expires_in}` for every address. An address that may not sign in (no account with sign-up off, or a disabled account) gets a decoy id and no email |
| `POST /auth/email-code/verify` `{challenge_id, code}` or `{challenge_id, link_secret}` | 200 Tokevo token pair (and the `refresh_token` cookie); 401 `invalid_code` for every refusal |

Properties worth preserving:

- **Nothing redeemable is stored.** `tokevo_auth.email_login_challenges` keeps HMACs of the code and link secret, keyed from `TOKEVO_AUTH_ENCRYPTION_SECRET`.
- **Single-use, short, bounded.** A challenge lasts 10 minutes, is consumed under a row lock (two concurrent redemptions cannot both win), dies after 5 wrong guesses, and is superseded by the next request for the same address. Expired rows are pruned on later requests.
- **The account is resolved only after the address is proven.** Redemption looks the address up in Keycloak, marks it verified, and — with `SELF_SIGNUP_ENABLED` — creates a passwordless, verified account. The session's user row is keyed by Keycloak's issuer and that account's id, so a code sign-in lands on the same Tokevo user as a Google, Microsoft or password sign-in; `auth_provider` records `email_code`.
- **Limits.** 10 requests per 10 minutes per IP and 5 per address; 30 verifications per minute per IP; wrong codes answer 401, which the gateway's brute-force gate counts.

Auth settings: `EMAIL_CODE_LOGIN_ENABLED` (the default for the switch), which needs the same Keycloak settings, `KEYCLOAK_ISSUER`, `JWT_SIGNING_SECRET` (it issues Tokevo sessions), the `INVITATION_SMTP_*` mail settings and the database; boot fails without any of them.

## Account suspension and directory lifecycle sync

`tokevo_auth.users.disabled_at` is the one suspension flag. While it is set, every credential path refuses the account on its next request: API keys and CLI keys (`ValidateAPIKey`), HS256 sessions and refresh rotation, and Keycloak bearers (the OIDC path upserts the profile, then refuses). Core's People pages read it through auth's `GET /api/auth/internal/users/disabled`.

`users.disabled_source` records who set it: `admin` for an operator's deactivate (`POST /api/auth/internal/users/{id}/deactivate`, behind the console's suspend action), `idp_sync` for the lifecycle sync below, and `NULL` for suspensions made by the agent (service-account) paths. An operator's deactivate writes `admin` even over a sync suspension, and re-activating clears both columns.

### Directory lifecycle sync

Keycloak federates Google, Microsoft and LDAP, so it is the directory Tokevo reconciles with. With `IDP_SYNC_ENABLED`, tokevo-auth periodically reads Keycloak's admin API (`GET /admin/realms/{realm}/users/{id}`, using the confidential service client password sign-in already needs, with `view-users`) for every live human whose `issuer` is `KEYCLOAK_ISSUER`. The stored OIDC `subject` is the Keycloak account id. Users of any other issuer (preview, legacy JWT issuers, agent principals) are never read or touched.

| Directory answer | Tokevo user | Effect |
|---|---|---|
| `enabled: false`, or 404 `User not found` | active | Suspended with source `idp_sync`; every live refresh token is revoked in the same transaction |
| `enabled: true` | suspended by the sync | Restored: both columns cleared; API keys work again without re-issue, and the person signs in again for a new session |
| anything | suspended by an operator (or `NULL` source) | Never a candidate; the sync cannot lift it |

Safety properties:

- **An outage is not evidence.** A transport error, 5xx, 429, a 401/403 from the admin API, or a 404 without Keycloak's own `User not found` body stops the run before any write; the run is recorded as `directory_unavailable`. A per-account oddity (an unparsable body, an unexpected 4xx) skips only that account and counts an error.
- **The run decides first and writes second.** All candidates are read, then the mass-suspension guard is checked: more than `IDP_SYNC_MAX_SUSPENSIONS_PER_RUN` planned suspensions, or more than `IDP_SYNC_MAX_SUSPENSION_PERCENT` of the checked users (once more than one is planned), applies **no** suspension, logs at error level and records `guard_tripped`. Restorations still apply. An operator who has looked can re-run once with `POST /api/auth/internal/idp-sync/run` and `{"allow_mass_suspension": true}`; the run records the override.
- **Conditional writes.** A suspension lands only on a still-active row of the same issuer and subject, and a restoration only lifts a still-`idp_sync` suspension, so an operator acting during a run wins. Each change commits with its audit row.
- **One replica sweeps.** Every replica ticks; a session advisory lock keyed on the auth schema lets one of them run. Directory reads are paced by `IDP_SYNC_REQUESTS_PER_SECOND` and candidates are read 100 at a time in primary-key order.
- **Operator activation is not permanent while the directory still says no.** Re-activating a sync-held user in the console clears the suspension; if the Keycloak account is still disabled the next run suspends it again. Fix the account in the directory, or suspend as an operator to take ownership.

A user deleted in Keycloak and recreated with the same email is a **new** Tokevo account: the guarded email rebind only moves a row across issuers, never between two subjects of one realm, so the recreated account gets a new row with no memberships, grants or API keys, and the old row stays suspended by the sync. Nothing restores it automatically. To carry the person over, add them to their organizations again from the new account (an invitation or a verified-domain auto-join), and have an operator review and revoke the old row's API keys; do not reactivate the old row while its Keycloak subject no longer exists, because the next run suspends it again.

**Audit and visibility.** Each change writes `rbac_audit_log` with `actor_kind = 'system'`, action `user.idp_suspended` or `user.idp_restored`, `target_kind = 'user'`, the directory state and reason, and `request_id = 'idp-sync-run:<id>'`. Runs are kept in `tokevo_auth.idp_sync_runs` (the latest 2000) with their outcome and counts. `GET /api/auth/internal/idp-sync/status` (service token, audience `tokevo-auth`) returns the effective settings, the last 20 runs and the users the sync currently holds suspended. Metrics: `tokevo_auth_idp_sync_runs_total{outcome}`, `tokevo_auth_idp_sync_users_total{result}`, `tokevo_auth_idp_sync_last_run_timestamp_seconds{outcome}`, `tokevo_auth_idp_sync_last_success_timestamp_seconds` and `tokevo_auth_idp_sync_planned_suspensions`. Alert on a stale last success and on any `guard_tripped` run.

**Known gaps.**

- Core's `login_events` is written by core's bootstrap and auth has no path to it, so the sync is recorded in auth's `rbac_audit_log` and run table, not in the People login history.
- A delegation JWT already minted by the gateway lives until it expires (60 seconds). Nothing publishes delegation revocations. Suspension stops the next gateway request, so the window is one delegation lifetime.
- The console has no sync status card; use the status route or the metrics.
- The sync sees what Keycloak sees. An LDAP-federated account removed from LDAP normally reads as missing, because Keycloak re-validates imported users against LDAP on lookup (an unreachable LDAP surfaces as a 5xx, so as an outage; not yet verified against a live LDAP), but an account brokered from Google or Microsoft keeps its Keycloak state when the upstream account is disabled; disable it in Keycloak, because Tokevo has no SCIM endpoint.

Settings (all tokevo-auth, prefixed `TOKEVO_AUTH_` at runtime): `IDP_SYNC_ENABLED` (default off; boot fails if it is on without the Keycloak settings and service client, `KEYCLOAK_ISSUER` and the database), `IDP_SYNC_INTERVAL` (default `5m`, minimum `30s`; the first run is 20 seconds after boot), `IDP_SYNC_REQUESTS_PER_SECOND` (20; `0` is unthrottled), `IDP_SYNC_MAX_SUSPENSIONS_PER_RUN` (25; `0` turns the absolute cap off) and `IDP_SYNC_MAX_SUSPENSION_PERCENT` (10; `0` turns it off) and `IDP_SYNC_RUN_TIMEOUT` (`2h`; one sweep reads every candidate before writing, so it must cover candidates ÷ `IDP_SYNC_REQUESTS_PER_SECOND` — 144,000 accounts at the defaults — and a run that hits it changes nothing and records `failed`). [`compose.keycloak.yml`](../../../ee/infra/docker/compose.keycloak.yml) turns the sync on locally with a one-minute interval.

## API Key Authentication

API keys are detected by prefix:

- `sk_` — standard API key
- `sk-` — provider-style API key

Both `X-API-Key` header and `Authorization: Bearer sk_*` are supported.

Auth validates the key: it must exist, match the stored hash, be unexpired and not revoked or disabled, and its owner must be active. Behind the gateway, core never sees the key; `apikey.Service.ValidateAPIKey` in core serves the routes that receive one directly (telemetry ingest). It asks auth first and falls back to core's own table.

An API key's permissions in core come from `NewAPIKeySnapshotForOrg`, not from the owner's full access. An unbound key gets the fixed Member set. A key bound to an organization gets the Member set plus its owner's standing in that one organization. Platform standing never reaches a key this way.

### Agent keys (service accounts)

An organization's agent authenticates with keys it holds itself. On such a key `api_keys.user_id` is NULL, `service_account_id` names the agent and `team_id` its fixed container. `ValidateAPIKey` resolves it through the agent's **backing principal** (`service_accounts.principal_user_id`, a `users` row with `principal_kind = 'service'`), so `Identity.ID` stays numeric and every downstream user-keyed path works unchanged. Validation also refuses the key while its agent is disabled or deleted. The identity carries `service_account_id`; the gateway mints it as `tokevo.principal.service_account_id`, and core admits the agent's emailless principal on that claim without running the person bootstrap hooks.

Agent keys are inference keys only (`ck_api_keys_service_inference`), and the auth dispatcher refuses them on every account route with `403 service_account_forbidden` — they reach only `/api/auth/authorize`, the identity endpoint and API-key validation. The backing principal has no membership and no role assignment. Full reference: [Agents on service accounts](../reference/agents.md).

## Gateway Delegation JWT

For cross-service communication, Gateway mints short-lived Ed25519-signed delegation tokens. These are never client-facing — only present on the gateway → service hop.

### When Delegation Is Used

- **Gateway → core** and **gateway → billing**, on every forwarded request.
- The gateway mints its own token to read its runtime settings (`GET /v1/internal/runtime-config/:service`) and to send its environment report.
- `mintForward(audience, purpose)` exists on the gateway's core proxy for minting a token aimed at a different audience. It fails closed: identity-resolution error or an anonymous caller returns 401 rather than minting.

### Delegation Token Structure

```json
{
  "iss": "tokevo-gateway",
  "aud": "tokevo-core",
  "sub": "23",
  "jti": "gw_del_abc",
  "iat": 1779252000,
  "nbf": 1779252000,
  "exp": 1779252060,

  "tokevo.principal.type": "user",
  "tokevo.principal.email": "user@example.com",
  "tokevo.principal.organization_id": 7,

  "tokevo.scope.kind": "org",
  "tokevo.scope.id": 7,
  "tokevo.scope.organization_id": 7,

  "tokevo.delegation.purpose": "core-access",
  "tokevo.delegation.permissions": [
    "org.usage_limits.manage"
  ],

  "tokevo.snapshot.version": 1042,
  "tokevo.request_id": "req_abc"
}
```

Token rules:

- `iss` is always `tokevo-gateway`.
- `aud` is the target service: `tokevo-core` or `tokevo-billing`.
- TTL is short: 60 seconds by default, 300 seconds production hard cap.
- Scope represents **the request**, not the user's entire access.
- Permissions are route-specific — exactly what the matched policy required and auth approved.

### Scope Rules

The live scope kinds are `platform`, `org`, `team` and `none`.

- `organization_id` — include when known, especially for org-scoped and audit-sensitive requests.
- **Nothing in the token comes from the request alone.** The organization is the one the credential resolved to, or the one auth's authorize answer names. The scope claims are filled only when auth was asked for a permission at that scope and allowed it. On a route without a permission check, an organization or team named in the query, path or body is not signed; the target service reads it from the request and applies its own membership check.
- Purpose-based routes (`/v1/internal/*`) ask auth for `core-access` without the caller's scope, so an organization role cannot satisfy that check.
- **A platform-scoped route mints with no org attribution at all.** When the matched route policy says `ScopePlatform`, the minter zeroes `organization_id` and the whole scope triple. Leaving the caller's active org on the token would make core's `orgscope` filters — which trust `Principal.OrgID` / `Scope.OrganizationID` unconditionally — silently exclude platform-wide rows the caller is entitled to see.
- `team` scope resolves like the others: its roles and permissions are seeded.

### Purposes and Audiences

`contract` declares the vocabulary (`services/contract/delegation_forwarder.go`):

| Constant | Value | Status |
|---|---|---|
| `AudienceCore` | `tokevo-core` | Every gateway → core request |
| `AudienceBilling` | `tokevo-billing` | Every gateway → billing request |
| `PurposeCoreAccess` | `core-access` | Requests to core |
| `PurposeBillingAccess` | `billing-access` | Requests to billing |
| `PurposeResponsesToolCall` | `responses.tool-call` | Accepted by core's `AcceptGatewayJWT` |

The other audiences and purposes in that file (MCP, media, image, LLM API, task agent) have no listener; do not use them.

Core's `AcceptGatewayJWT` accepts audience `tokevo-core` and purpose ∈ `{core-access, responses.tool-call}`; everything else is a 401.

### Verification

Target services verify delegation tokens against the Gateway JWKS:

```
Service → Gateway: GET /.well-known/tokevo-authz-jwks.json
  ↓
Returns public keys (Ed25519)
  ↓
Service validates JWT signature, issuer, audience, scope, permission, expiration
```

Core's `JWKSClient` reads `TOKEVO_DELEGATION_JWKS_URL`, refreshes every 5 minutes, and lazily refreshes on an unknown `kid`. The initial refresh at boot is non-fatal (the background path retries). Core does not start when `TOKEVO_DELEGATION_JWKS_URL` is unset. The JWKS document is non-sensitive by design: public keys only.

Core does not check revocation (`permissiveRevocation` in `bootstrap/runtime/run.go`): the 60-second lifetime bounds a leaked token. Billing checks a snapshot of its own `delegation_revocations` table and fails closed when it cannot read it; nothing writes that table, so the set is empty.

### Service Behavior

- Gateway validates the external caller, resolves route scope, and mints the delegation JWT.
- Core trusts only gateway delegation JWTs. `RequireGatewayPrincipal` answers 401 to any request whose context has no verified caller.
- Services still verify domain invariants — e.g. core still checks that a media object belongs to the caller's organization.
- Auth owns token / session / API-key / RBAC policy.

## Authorization After Authentication

`RequireGatewayPrincipal` puts `domain.Principal` in the context. Authorization is a separate step:

```
1. LoadAccessIntoContext() — loads RBAC snapshot for user
2. Require*Permission() — checks snapshot against required permission
3. Handler — processes request with known identity and permissions
```

### Permission Check Pattern

```go
// Org permission, either on a named org or on any org the caller belongs to.
// Both live in services/core/internal/middleware/rbac.go.
func SnapshotCanOrgPermission(snap *rbac.Snapshot, orgID uint, permission string) bool
func SnapshotCanAnyOrgPermission(snap *rbac.Snapshot, permission string) bool
```

Route middleware to reach for:

| Helper | Gates on |
|---|---|
| `RequirePermission(perm)` | the caller's active organization, or the platform scope for `admin.*` and `platform.*` permissions. A permission verified in the delegation token also satisfies it |
| `RequireOrgPermission(perm, orgIDFn)` | an explicitly resolved organization |
| `RequireScopePermission(kind, param, perm)` | an entity scope read from a path param |

### Platform Admin Check

Platform admin is checked by permission, not by role name:

```go
func IsCentralPlatformAdmin(snap *rbac.Snapshot) bool {
    bucket := snap.Permissions["platform:"]
    return bucket[rbac.PermAdminUsersManage] || bucket[rbac.PermAdminWorkspaceManage]
}
```

## Context Values Set by Auth

After authentication:

| Key | Type | Description |
|-----|------|-------------|
| `principal` | `domain.Principal` | Authenticated principal |
| `user_id` | `string` | Principal ID |
| `user_email` | `string` | Principal email |
| `realm_roles` | `[]string` | Realm roles (transition) |
| `organization_id` | `uint` | Active organization |
| `rbac_snapshot` | `*rbac.Snapshot` | RBAC permissions, set by `LoadAccessIntoContext` |

## Error Responses

| Status | Condition |
|--------|-----------|
| 401 Unauthorized | No credentials, invalid JWT, expired API key |
| 403 Forbidden | Valid credentials but insufficient permissions |
| 429 Too Many Requests | Rate limit exceeded |
