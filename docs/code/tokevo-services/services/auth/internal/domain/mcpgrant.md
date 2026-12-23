# tokevo-services/services/auth/internal/domain/mcpgrant

## client.go

### `ErrInvalidClient`

ErrInvalidClient is a client id in the registered shape with no registration behind it: never registered, or cleaned up as unused. OAuth reports it as invalid_client, which MCP clients answer by registering again.

### `RegisteredClient`

RegisteredClient is an MCP client that registered itself (RFC 7591). It is public: no secret, PKCE only. It is never verified; the consent page says so.

### `ClientStore`

ClientStore persists registered MCP clients.

### `ClientStore.MCPClient`

MCPClient returns ErrNotFound for an unknown (or cleaned up) client.

### `ClientStore.TouchMCPClient`

TouchMCPClient records a use; false when the client no longer exists.

## grant.go

### `Grant.RegisteredClient`

RegisteredClient asks CreateMCPGrant to record the use on the client's registration in the grant's own transaction (not persisted on the grant).

### `OrganizationSettings.IdentityDomains`

IdentityDomains are email domains one directory serves: x@ on each is the same person. Empty, or at least two.

### `OrganizationSettings.LegacyEmailActor`

LegacyEmailActor lets a service token act for a member the caller names by email. Off, a token acts for a member only by that member's delegation.

## identity_domains.go

### `MaxIdentityDomains`

MaxIdentityDomains bounds an organization's identity domains.

### `ErrIdentityDomains`

ErrIdentityDomains: identity domains must be empty or two to ten valid, distinct domain names — one domain alone names nobody else.

### `NormalizeIdentityDomains`

NormalizeIdentityDomains lowercases, trims a leading "@" and sorts the domains, or refuses the list.

### `IdentityCandidates`

IdentityCandidates is every address that names the same person as email under the identity domains: email itself first, then its local part on each other domain when its own domain is one of them.

## service_token.go

### `MaxActiveServiceTokens`

MCP service tokens (organization-owned since that schema change): an organization's long-lived, read-only credential for the insights MCP. Authority is the scopes fixed at issue time; the issuer must hold every permission they convey.

### `ErrServiceMember`

ErrServiceMember: no live, verified, active member of the token's organization has the email the token was asked to act for.

### `ErrLegacyEmailActor`

ErrLegacyEmailActor: the organization accepts members only by delegation, not by a caller-named email.

### `ErrDelegation`

ErrDelegation: the token was not issued to an application, or the named account holds no live delegation to it in the organization.

### `DelegatedMember`

DelegatedMember is the member a token acts for under their delegation.

### `OrganizationPrincipalIssuer`

OrganizationPrincipalIssuer is the issuer of an organization's MCP principal: the backing users row its tokens act as. No identity provider issues it, so nobody signs in as that row.

### `ServiceToken.PrincipalUserID`

PrincipalUserID is the organization's MCP principal.

### `ServiceToken.ApplicationID`

ApplicationID is the application the token was issued to; only such a token may act by delegation.

### `ServiceToken.Status`

Status is the single state the UI shows.

### `ServiceIdentity`

ServiceIdentity is a resolved, live service token.

### `ServiceMember`

ServiceMember is the member a service token acts for on one request.
