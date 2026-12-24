# tokevo-services/services/auth/internal/domain/appaccess

## appaccess.go

Package appaccess is how an application such as example-app uses Tokevo as its identity and organization authority:

- eligibility: may this signed-in person enter the application in this organization, right now;
- directory: an organization's members and change feed, read with a directory token the organization issued to the application;
- delegation: a member's consent that the application may act for them on the MCP resource.

An application is registered by deployment configuration with the realm client it signs people in with; an organization admin enables it.

### `DirectoryTokenPrefix`

DirectoryTokenPrefix marks a directory token.

### `MaxActiveDirectoryTokens`

MaxActiveDirectoryTokens bounds an organization's live tokens per application, so a rotation can overlap but tokens do not pile up.

### `Application`

Application is one registered application.

### `Registry`

Registry is the deployment's applications, in configuration order.

### `ParseRegistry`

ParseRegistry reads TOKEVO_AUTH_APPLICATIONS: comma-separated `id=client_id` or `id=client_id=Display name` entries. Each application signs people in with its own realm client; ids and client ids are unique.

### `Registry.ByAudience`

ByAudience is the application a token's audience names. A token may carry several audiences; it must name exactly one registered application, or the caller cannot be told apart.

### `DelegationScopes`

DelegationScopes are the scopes a member may delegate: the reads a service token can hold on the MCP resource. A delegated request never exceeds the member's own permissions either (insightsaccess.DelegatedPermissions).

### `NormalizeScopes`

NormalizeScopes validates and sorts delegated scopes.

### `ValidName`

ValidName checks a credential label.

### `Days`

Days resolves a requested lifetime in days.

### `Cursor`

Cursor is a position in the change feed: events are ordered by the writing transaction, then by id. The feed serves only events of finished transactions, so no event can later appear behind a cursor.

### `ParseCursor`

ParseCursor reads a cursor; empty is the start of the retained history.

### `Event`

Event is one change in an organization, in the feed's order.

### `Member`

Member is one person in an organization's directory snapshot.

### `DirectoryToken`

DirectoryToken is an organization's credential for an application's directory sync.

### `Delegation`

Delegation is a member's consent that an application may act for them.

### `CredentialStatus`

CredentialStatus is the single state a UI shows.

## eligibility.go

### `ResultAllow`

Results of an eligibility decision. Unknown is never an allow: a consumer that cannot get a fresh allow denies.

### `OrganizationFacts`

OrganizationFacts is what auth knows about one person in one organization.

### `Decision`

Decision is one evaluated answer. Revision is the change-feed position the answer reflects: a consumer that has applied events past it holds newer facts.

### `Decide`

Decide evaluates one organization for a live (not suspended) account.

### `ValidUntil`

ValidUntil bounds an allow by the configured freshness and the token the person presented: no decision outlives the credential it was made for.
