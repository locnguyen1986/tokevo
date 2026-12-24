# tokevo-services/services/core/internal/handlers/people/orgsso

## handler.go

Package orgsso is the organization-admin surface of enterprise single sign-on (/v1/admin/active-org/sso). Auth owns the connection and its Keycloak identity provider; this handler decides who may change it and which domains it may claim — only domains the organization has verified by DNS (domain/people/orgdomain). Auth's answers, including its error codes, are passed through unchanged.

### `Auth`

Auth is the connection store in auth (infra/auth.SSOClient).

### `Domains`

Domains answers which domains the organization holds (domain/people/orgdomain) and serializes an SSO save with domain removal and revocation.

### `Eligibility`

Eligibility refuses personal and archived organizations.

### `Handler`

Handler serves the SSO routes.

### `NewHandler`

NewHandler wires the handler; audit may be nil.

### `Handler.Get`

Get answers GET /active-org/sso: {connection|null, service_provider}.

### `Handler.Put`

Put answers PUT /active-org/sso. Every domain must be verified for the active organization; the secret is never logged.

- `var status int`: Held across the verified-domain check and the save in auth: a domain removed or revoked meanwhile would otherwise be re-attached to the connection after its release (Remove and revocation take this lock).

### `Handler.Delete`

Delete answers DELETE /active-org/sso. It holds the same organization lock as Put, so a delete cannot land between a save's Keycloak write and its policy record.
