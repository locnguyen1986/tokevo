# tokevo-services/services/core/internal/domain/people/user

## user.go

Package user provides user domain models and behaviors.

### `User`

User models an application user resolved from an external identity provider.

### `Identity`

Identity encapsulates the externally provided identity attributes.

### `ListParams`

ListParams holds parameters for listing users.

IDs constrains the result to the given user ids. When IDs is non-empty Limit/Offset/Search are ignored and the repository returns only those rows that exist (missing ids are silently dropped). Total reflects the returned slice length, not a paged total.

### `ListResult`

ListResult holds a page of users and the total count.

### `Repository`

Repository defines storage operations for users.

### `Repository.ProvisionByID`

ProvisionByID inserts a user row under a caller-supplied primary key (the auth-service user id a gateway delegation carries as `sub`), idempotently. Unlike Upsert (which keys on issuer/subject and lets the DB assign the id), this mirrors an already-provisioned auth account into Core under the SAME id so delegated tokens resolve via FindByID. No-op when the id already exists; returns the persisted row either way.

### `Repository.RenameServicePrincipal`

RenameServicePrincipal sets an agent's backing row's display name. It touches only service_account rows and writes only when the name differs, so calling it on every agent request is cheap.

### `ErrInvalidIdentity`

ErrInvalidIdentity indicates missing issuer or subject on the identity payload.

### `PostUpsertHook`

PostUpsertHook is a best-effort callback fired after EnsureUser persists a user. Used to keep denormalized snapshots elsewhere (e.g. pm_team_members display_name/email) in step with the canonical row in `users`. Errors are logged but do not fail the upsert — the canonical write has already landed.

### `Service`

Service persists and resolves users from external identities.

### `Service.principalRegistrar`

- `principalRegistrar PrincipalRegistrar`: optional; nil mints core-local agent ids (tests)

### `NewService`

NewService constructs a Service with required dependencies.

### `Service.AddPostUpsertHook`

AddPostUpsertHook registers a best-effort callback fired after every successful EnsureUser. Wire registers the team-member denormalization syncer this way so the user package doesn't depend on team internals.

### `Service.EnsureUser`

EnsureUser persists the given identity and returns the internal user record.

### `Service.firePostUpsertHooks`

firePostUpsertHooks runs the registered hooks best-effort: the canonical users row has already landed, so a hook failure (denorm sync, RBAC mirror, team-link, org enroll) is logged but never fails the caller's login/ provision path.

### `Service.ProvisionByID`

ProvisionByID mirrors an already-authenticated account into Core under the supplied id — the auth-service user id that gateway delegations carry as their `sub`. Core's users table is a separate id space from Auth's, so a freshly-provisioned Auth account has no Core row and a delegated token's FindByID(sub) misses; creating the row under that id makes this and subsequent delegated calls resolve. issuer/subject are provisioning placeholders the caller supplies (the delegation does not carry the upstream IdP identity) — email is the meaningful field. No-op when the id already exists; returns the persisted row.

- `s.firePostUpsertHooks(ctx, persisted)`: Self-healed accounts must run the same post-upsert hooks as EnsureUser (team-link by email, org enroll, RBAC platform-member). This is the only reachable materialization point for new SSO users — /auth/post-login is gateway-shadowed and never runs.

### `Service.ProvisionServicePrincipalByID`

ProvisionServicePrincipalByID mirrors an agent's backing principal (from auth) into Core under its auth id. Unlike ProvisionByID it fires NO post-upsert hooks: those bootstrap a person (personal org, team links by email, platform membership), and an agent is none of that.

### `Service.SyncServicePrincipalName`

SyncServicePrincipalName keeps an agent's backing row named after the agent (auth's service_accounts.name, carried on the agent key's delegation). Core labels the agent's usage with users.name, so a row first mirrored under its sa_… id, or an agent renamed since, is corrected here. Only service rows are touched and only when the name differs; an empty name is a no-op.

### `Service.GetByID`

GetByID retrieves a user by internal ID.

### `Service.GetByIssuerAndSubject`

GetByIssuerAndSubject retrieves a user by issuer and subject (e.g., Keycloak UUID).

### `Service.List`

List retrieves a paginated list of users with optional search.

### `Service.FindByEmail`

FindByEmail retrieves a user by email address.

### `Service.UpdateLastLogin`

UpdateLastLogin records the current time as the user's last login.

### `PrincipalRegistrar`

PrincipalRegistrar mints principal identities in the auth service — the owner of ALL principal ids. Implemented by the auth HTTP client; tests pass nil (agents then mint a core-local id, matching the legacy behavior, which keeps unit tests infrastructure-free).

### `Service.SetPrincipalRegistrar`

SetPrincipalRegistrar wires the auth registrar onto an existing service (setter to keep the Wire DI graph acyclic).
