# tokevo-services/services/auth/internal/domain/passwordauth

## link.go

### `LinkPurpose`

LinkPurpose separates what a signed link may be used for. A verification link can never be replayed as a reset link, because the purpose is inside the signed payload.

### `PurposeSecondFactor`

The two second-factor purposes sign what a correct password earns while a code is still missing. `PurposeSecondFactor` can only be completed with a code. `PurposeSecondFactorSetup` can only enrol. Neither is an access token, and the purposes are not interchangeable. The fingerprint is that of the password that was checked, so a new password ends every challenge issued before it.

### `keyLabel`

keyLabel domain-separates the link key from every other use of the auth encryption secret.

### `maxLinkLength`

maxLinkLength bounds what Verify will parse from an untrusted caller.

### `LinkClaims`

LinkClaims is the signed content of an emailed link.

### `LinkClaims.UserID`

UserID is the identity-provider account id the link acts on.

### `LinkClaims.Email`

Email binds the link to the address it was sent to. A link stops working if the account's email changes.

### `LinkClaims.ExpiresAt`

ExpiresAt is a Unix timestamp.

### `LinkClaims.Fingerprint`

Fingerprint is a digest of the account's password credential when the link was issued. Setting a new password changes it, which makes a reset link single-use without any server-side state. Empty for verification links, which are idempotent.

### `LinkClaims.Nonce`

Nonce makes two links issued in the same second differ.

### `LinkSigner`

LinkSigner issues and checks signed links. It holds no state beyond its key, so every auth replica accepts every link.

### `NewLinkSigner`

NewLinkSigner derives the link key from the service's encryption secret.

### `LinkSigner.Issue`

Issue signs claims valid for ttl from now.

### `LinkSigner.Verify`

Verify checks the signature, version, purpose and expiry and returns the claims. Every failure is ErrInvalidLink, so a caller learns nothing about which check refused it.

### `CredentialFingerprint`

CredentialFingerprint digests the identity of a password credential. An account with no password yet (for example one created through Google) gets a fixed value, so its first reset link is still single-use.

## passwordauth.go

Package passwordauth holds the rules for Tokevo's own email-and-password sign-in: what a valid email, password and display name are, the typed refusals the flow can produce, and the signed one-time links that carry email verification and password reset.

The credential lives in the configured directory. With Keycloak, the realm holds the password hash, enforces its password policy and brute-force lockout, and issues the session tokens; the local directory (package localpassword) stores a hash in auth's own database. This package only describes the contract around them, so it imports no HTTP or database package (R1).

### `MinPasswordLength`

MinPasswordLength is Tokevo's floor. The realm policy may be stricter; its refusal is passed through as ErrWeakPassword.

### `MaxPasswordLength`

MaxPasswordLength bounds the work a hash costs and the request size.

### `MaxEmailLength`

MaxEmailLength follows RFC 5321's path limit.

### `MaxNameLength`

MaxNameLength bounds the display name stored on the identity.

### `ErrDisabled`

Typed refusals. Handlers map each to a stable wire code; callers compare with errors.Is.

### `WeakPasswordError`

WeakPasswordError reports a password the Tokevo floor or the realm policy refused. Message is safe to show the person typing it.

### `IsWeakPassword`

IsWeakPassword reports whether err is a password-policy refusal and returns its user-facing message.

### `NormalizeEmail`

NormalizeEmail trims and lower-cases an address and checks that it is a single bare address. Display-name forms ("Ann \<a@b.c>") are refused so the stored value is exactly what the person typed.

### `ValidatePassword`

ValidatePassword applies Tokevo's floor. It never trims: leading and trailing spaces are part of the secret.

### `NormalizeName`

NormalizeName trims a display name and refuses control characters, which would otherwise reach email headers and the profile.

### `SplitName`

SplitName turns a display name into the first/last pair a directory stores. Everything after the first space is the last name.

### `TokenSet`

TokenSet is the session a successful password sign-in returns. It has the same shape as the OIDC token response the redirect flow produces, so the clients store and refresh it the same way.

### `TokenSet.EmailVerified`

EmailVerified is read from the issued access token. It is a second check behind the realm's own verify-email requirement.

### `DirectoryUser`

DirectoryUser is the identity-provider account behind an email address.

### `DirectoryUser.RequiredActions`

RequiredActions are the steps the directory still wants this account to complete (an authenticator to configure, a password to update, ...).

### `DirectoryUser.PendingActions`

PendingActions lists the required actions other than confirming the email address, which a proven email code satisfies itself.

### `DirectoryUser.DisplayName`

DisplayName joins the stored first and last names.

### `NewUser`

NewUser is a self-service registration request after validation. An empty Password creates an account with no password (sign-in by emailed code, or later through an identity provider); EmailVerified is set only when the caller has already proven the address.
