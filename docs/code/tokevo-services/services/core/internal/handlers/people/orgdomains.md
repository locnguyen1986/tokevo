# tokevo-services/services/core/internal/handlers/people/orgdomains

## handler.go

Package orgdomains is the HTTP surface of verified organization domains (/v1/admin/active-org/domains): an organization's admins add a domain, read the DNS TXT record that proves it, verify it, switch email auto-join on or off, and remove it. Every write is audit-logged.

### `Handler`

Handler serves the domain routes.

### `NewHandler`

NewHandler wires the handler; audit may be nil.

### `DomainResponse`

DomainResponse is one claim as the console shows it. The token is the organization's own proof material, so its admins may read it.

### `fail`

fail maps domain errors to responses. verified carries the row a failed verification recorded, so the page can show what was checked.

### `Handler.List`

List answers GET /active-org/domains.

### `Handler.Add`

Add answers POST /active-org/domains {"domain": "..."}.

### `Handler.Verify`

Verify answers POST /active-org/domains/:domainId/verify.

### `Handler.Update`

Update answers PATCH /active-org/domains/:domainId {"auto_join": bool}.

### `Handler.Remove`

Remove answers DELETE /active-org/domains/:domainId. Members stay.
