# tokevo-services/services/contract/insightsaccess

## access.go

### `ServiceTokenPrefix`

ServiceTokenPrefix marks an MCP service token: an organization's long-lived, read-only credential for Endpoint.

### `OwnerOrganization`

OwnerOrganization marks a service grant its organization owns (auth the schema): the token acts as the organization's MCP principal.

### `MaxTokenName`

MaxTokenName bounds a service token's label.

### `AuthMethodService`

AuthMethodService is the auth method of an identity resolved from a service token; human grants resolve as "mcp".

### `ActForHeader`

ActForHeader names, by account id (usr_…), the member an application's service token acts for under that member's delegation. It replaces EmailHeader for service tokens: an email is a claim the caller makes, a delegation is consent the member gave.

### `Grant.Owner`

Owner is OwnerOrganization on an organization's service token, empty on a person's grant. A service grant carries no email: its authority is its scopes, never a person's role.

### `Grant.TokenName`

TokenName labels an organization's service token. A label only.

### `Grant.ServiceAccountID`

ServiceAccountID is the agent (sa_…) behind a service token issued before that schema change. Auth no longer answers one; the gateway and core accept it only while a release that did may still be in flight.

### `Grant.OnBehalfOf`

OnBehalfOf is the member a service token acts for on one request: the verified email its trusted caller sent in EmailHeader. The grant then reads as that member, with the member's own permissions capped by the token's — never more than the token could read for the organization.

### `Grant.RequestedAs`

RequestedAs is the address the caller named, when it differs from the member's own: the organization's identity domains made it the same person (x@corp.test for x@example.com). Empty when the caller named the member's own address.

### `Grant.ActingFor`

ActingFor is the member's account id when a service token acts for them by delegation (ActForHeader); DelegationID is that consent and ApplicationID the application the token was issued to. Empty on the legacy email path.

### `Grant.ByDelegation`

ByDelegation reports whether a service token acts for a member under that member's delegation rather than by a caller-named email.

### `Grant.ActsFor`

ActsFor reports whether a delegated grant answers the account id a caller sent in ActForHeader.

### `ValidAccountID`

ValidAccountID reports whether s is an account id (usr_ and 32 hex).

### `IntersectScopes`

IntersectScopes keeps the scopes in both lists, in a's order.

### `Grant.AliasConsistent`

AliasConsistent reports whether a grant's RequestedAs is one an identity domain could have produced: absent, or on a delegated grant the same local part as the member's address on another domain.

### `Grant.NamedBy`

NamedBy reports whether a delegated grant answers the address a caller sent: the member's own, or the identity-domain alias auth resolved it from.

### `Grant.serviceToken`

serviceToken reports whether the grant comes from a service token: owned by its organization, or by an agent before that schema change.

### `Grant.Service`

Service reports whether the grant acts behind a service token for no person: as its organization, or as its agent.

### `Grant.Delegated`

Delegated reports whether a service token acts for the member OnBehalfOf.

### `Grant.OrganizationOwned`

OrganizationOwned reports whether the grant comes from a token its organization owns.

### `Grant.ValidOwner`

ValidOwner reports whether the grant names at most one owner: a person's grant names none, an organization's token names no agent, and an agent's names no token label.

### `ValidTokenName`

ValidTokenName reports whether a service token label is 1 to MaxTokenName characters of printable text.

### `ValidServiceScopes`

ValidServiceScopes admits the scopes a service token may hold: usage and insights, at least one, no duplicates. Generated summaries are never issuable to a service token.

### `ServicePermissions`

ServicePermissions is the fixed organization authority a service token's scopes convey. It replaces the live role snapshot a person's grant uses.

### `DelegatedPermissions`

DelegatedPermissions is what a service token acting for a member may use: the member's own permissions, kept only where the token's scopes convey them too. Delegation narrows a token; it never widens one.
