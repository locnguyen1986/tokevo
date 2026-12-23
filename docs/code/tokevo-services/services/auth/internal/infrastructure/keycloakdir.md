# tokevo-services/services/auth/internal/infrastructure/keycloakdir

## directory.go

Package keycloakdir implements application.CredentialDirectory against a Keycloak realm.

Two clients are involved and they must not be confused:

- The LOGIN client is the realm's public browser client (the one the SPAs use for the redirect flow). The password grant is made with it so the resulting refresh token is redeemable through core's existing /v1/auth/oidc/token proxy, which only ever sends that client's id. The client needs "Direct access grants" enabled.
- The SERVICE client is a confidential client with a service account holding realm-management's manage-users and view-users roles for account administration (create, verify, reset). Organization single sign-on (identity_providers.go) also manages identity providers, the login client's claims and realm settings, and needs the matching roles. Its secret never leaves this service.

### `tokenRefreshMargin`

tokenRefreshMargin renews the service token before it expires so an in-flight admin call never carries a just-expired bearer.

### `Config`

Config names the realm and the two clients.

### `Config.BaseURL`

BaseURL is Keycloak's address as THIS service reaches it (often an in-cluster name), not the public hostname browsers use.

### `Directory`

Directory talks to one Keycloak realm.

### `New`

New validates cfg. It returns nil, nil when password sign-in is not configured at all, so callers can wire it unconditionally.

### `Directory.PasswordGrant`

PasswordGrant implements application.CredentialDirectory.

### `classifyGrantError`

classifyGrantError maps Keycloak's token-endpoint refusals. Disabled and temporarily locked accounts deliberately read as invalid credentials, so the response does not reveal an account's state to a guesser.

- `log.Error().Str("error", oe.Error).Str("description", oe.ErrorDescription).`: Configuration, not the caller: the login client is missing or has direct access grants turned off.

### `Directory.EndSession`

EndSession implements application.CredentialDirectory.

### `Directory.FindUserByEmail`

FindUserByEmail implements application.CredentialDirectory.

### `Directory.GetUser`

GetUser implements application.CredentialDirectory.

### `Directory.AccountState`

AccountState implements application.IdPDirectory for the lifecycle sync. It is deliberately stricter than GetUser about what counts as an answer:

- 200 with a parsable body: enabled or disabled, as the account says.
- 404 whose body is Keycloak's own "User not found": the account is gone. A 404 with any other body (a proxy, a renamed realm path) proves nothing about the account and reads as an outage.
- transport errors, 5xx, 429, and 401/403 (the service client lost its credential or its view-users role) are directory-wide failures, so the run stops instead of treating every account as missing.
- anything else is an unexpected answer about this one account.

### `Directory.CreateUser`

CreateUser implements application.CredentialDirectory.

- `user, ok, err := d.FindUserByEmail(ctx, in.Email)`: Older servers omit Location; look the new account up instead.

### `policyError`

policyError turns a 400 from user creation or password reset into a user-facing refusal. Keycloak reports password-policy failures there.

### `Directory.MarkEmailVerified`

MarkEmailVerified implements application.CredentialDirectory. A stored VERIFY_EMAIL required action is removed with it; other required actions (for example an administrator-requested TOTP setup) are kept.

### `Directory.SetPassword`

SetPassword implements application.CredentialDirectory.

### `Directory.ClearPassword`

ClearPassword implements application.CredentialDirectory: it deletes every password credential the account holds and leaves its other credentials alone.

### `Directory.HasSecondFactor`

HasSecondFactor implements application.CredentialDirectory: whether the account has an authenticator-app, security-key or passkey credential.

### `Directory.PasswordFingerprint`

PasswordFingerprint implements application.CredentialDirectory.

### `Directory.LogoutAllSessions`

LogoutAllSessions implements application.CredentialDirectory.

### `Directory.postForm`

- `if clientIP != "" {`: Best-effort attribution in Keycloak's event log, as core's token proxy does. Not a security control: the value derives from caller headers.

### `Directory.adminWithLocation`

- `if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {`: A 401 means the cached service token was revoked or rotated early; fetch a fresh one once.

### `Directory.accessToken`

accessToken returns a cached client-credentials token for the service client, fetching a new one when it is close to expiry or force is set.

### `emailVerifiedClaim`

emailVerifiedClaim reads email_verified from a token this service just received from Keycloak over its own back channel. The token is not trusted for anything else here; every later request validates it in full.

## identity_providers.go

### `IdentityProvider`

IdentityProvider is the slice of Keycloak's IdentityProviderRepresentation an organization connection writes.

### `IdentityProviderMapper`

IdentityProviderMapper is an IdentityProviderMapperRepresentation.

### `Directory.ImportProviderDocument`

ImportProviderDocument has Keycloak parse an OIDC discovery document or SAML metadata that the caller already fetched, and returns the provider config it derives. The document is uploaded, so Keycloak itself fetches nothing.

### `Directory.GetIdentityProvider`

GetIdentityProvider returns the provider with alias, or (nil, nil).

### `Directory.SaveIdentityProvider`

SaveIdentityProvider creates the provider, or replaces it when it exists.

### `Directory.DeleteIdentityProvider`

DeleteIdentityProvider removes the provider; a missing one is not an error.

### `Directory.EnsureIdentityProviderMapper`

EnsureIdentityProviderMapper creates the mapper unless one with its name exists on the provider.

### `IdentityProviderClaim`

IdentityProviderClaim is the access-token claim that names the provider a login was brokered through. Keycloak records it as the user-session note `identity_provider`; EnsureIdentityProviderClaim maps that note into the login client's tokens so auth can bind a brokered login to its domains.

### `Directory.EnsureIdentityProviderClaim`

EnsureIdentityProviderClaim adds the session-note mapper to the login client unless it is already there.

### `Directory.FederatedIdentities`

FederatedIdentities returns the aliases of the identity providers a realm user is linked to (the providers that brokered it). A missing user has none.

### `Directory.UserAttribute`

UserAttribute returns the values of one attribute of a realm user. A missing user has none.

### `UserProfileAttribute`

UserProfileAttribute is a declared attribute of the realm's user profile.

### `Directory.UserProfileAttribute`

UserProfileAttribute returns the realm user profile's declaration of name, or nil when the profile does not declare it. Keycloak silently drops an undeclared attribute written by a mapper.
