# tokevo-services/services/auth/internal/domain/sso

## sso.go

Package sso is an organization's own identity provider: an OIDC or SAML connection brokered by the Keycloak realm, bound to email domains the organization has proven by DNS (core's verified domains).

Two rules make a connection safe to offer and optional to require:

- Domain binding. A login brokered through a connection must carry an email on one of the connection's domains. Without it, any organization could configure an IdP that asserts a stranger's address and have Tokevo create, rebind or enroll that account.
- Enforcement. An enforced connection is the only way in for its domains; password, emailed-code and social sign-ins are refused for them.

### `AliasPrefix`

AliasPrefix starts every connection's Keycloak alias. A token whose identity_provider claim carries it was brokered by a connection.

### `ProvenanceAttribute`

ProvenanceAttribute is the Keycloak user attribute an organization's provider sets, once, on an account it creates: the connection alias. The realm's user profile must declare it with admin-only permissions, so the account's owner can neither see nor change it.

### `ErrDomainTaken`

ErrDomainTaken: another organization's connection already serves it.

### `ErrDomainMismatch`

ErrDomainMismatch: a brokered login asserted an email outside the connection's domains, or arrived through an unknown or disabled one.

### `ErrRequired`

ErrRequired: the domain's organization requires its own SSO.

### `ErrProvider`

ErrProvider: Keycloak refused or could not reach the provider metadata.

### `Connection`

Connection is one organization's identity provider.

### `AliasFor`

AliasFor is the Keycloak alias of an organization's connection.

### `IsConnectionAlias`

IsConnectionAlias reports whether a token's identity_provider claim names a connection rather than a platform provider (google, microsoft).

### `Connection.HasDomain`

HasDomain reports whether domain is one of the connection's.

### `EmailDomain`

EmailDomain returns the lower-cased domain of a single-'@' address, or "".

### `Store.SaveSSOConnection`

SaveSSOConnection inserts or updates by organization and replaces the domain set; ErrDomainTaken when a domain belongs to another connection.

### `Store.RecordSSOAliasDomains`

RecordSSOAliasDomains appends domains to the alias's append-only history. Save calls it before touching Keycloak, so a provider that exists there is always covered by history even if the policy write never happens.

### `Store.AnySSOProvenance`

AnySSOProvenance reports whether any connection has ever existed, so a deployment that never used SSO skips the account check entirely.

### `Store.SSOAliasDomains`

SSOAliasDomains returns every domain the alias has ever covered.

### `CheckLogin`

CheckLogin applies both rules to a sign-in. identityProvider is the token's identity_provider claim ("" for password and emailed-code sign-ins). The lookups return (nil, nil) when nothing matches.

### `CheckAccountProvenance`

CheckAccountProvenance holds a realm account to its origin, whatever the current login used: for every organization alias the account is linked to or was created by (linked and provenance), the address must be on a domain that alias's connection has covered. The history is append-only, so deleting or replacing the connection, or unlinking the account, cannot lift the restriction.
