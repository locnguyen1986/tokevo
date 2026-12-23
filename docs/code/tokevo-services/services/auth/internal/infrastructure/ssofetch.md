# tokevo-services/services/auth/internal/infrastructure/ssofetch

## fetch.go

Package ssofetch reads an identity provider's OIDC discovery document or SAML metadata on behalf of an organization admin, and checks the URLs the provider asks Keycloak to call later.

The URL comes from a tenant, so fetching it is a server-side request on their behalf. Every connection is made only to a public address: the check runs on the address actually dialed (so a name that resolves differently on the second lookup cannot slip through) and again on every redirect. Hosts an operator lists in SSO_ALLOWED_PRIVATE_HOSTS are exempt, for identity providers on a private network (and the local stack's Keycloak).

### `ErrBlocked`

ErrBlocked marks a destination the guard refuses.

### `Guard`

Guard decides which destinations identity-provider traffic may reach.

### `NewGuard`

NewGuard builds a guard; allowedPrivateHosts is a comma-separated host list.

### `publicAddr`

publicAddr reports whether addr is a globally routable unicast address.

### `Guard.CheckURL`

CheckURL validates a URL the provider configuration will make Keycloak call: https (http only for an allowed host), and a host whose every resolved address is public unless it is allowed.

### `Guard.dialContext`

dialContext connects to address, a host:port as the transport asks for it (no proxy is configured), refusing a private address unless that host is one the operator allowed. The exemption follows each connection's own host, so a redirect is dialed under its own target's rules, and the check runs on the address actually dialed.

### `Guard.Fetch`

Fetch downloads a provider document from rawURL under the guard.
