# tokevo-services/services/core/internal/gateway/auth

## app_user.go

### `toContractAppUser`

toContractAppUser copies a domain user into the contract-level type that crosses the gateway → core boundary. The two structs are field-for-field aligned by design; the duplication is the explicit trade contract makes for module independence from the domain tree (contract cannot import internal/domain/people/user once it becomes its own Go module).

### `fromContractAppUser`

fromContractAppUser is the inverse of toContractAppUser. Gateway-side callers that need a \*user.User (to invoke user.Service methods) read the contract value off the context and convert back. Fields stay identical, so the round-trip is lossless.

### `GetUserFromContext`

GetUserFromContext returns the ensured application user from the request context.

Internally the context stores a \*contract.AppUser (the boundary type that core handlers read via contract.AppUserFromContext). Gateway callers that need a \*user.User for domain-service calls get a fresh copy from fromContractAppUser; the conversion is field-for-field.

### `AuthHandler.ensureAppUser`

- `loadStart := time.Now()`: The user_load admission stage, recorded only for an inference request; every exit below is either a refusal or c.Next.
- `if saID := delegatedServiceAccountID(c); saID != "" && principal.Email == "" {`: Self-heal: a gateway-minted delegation carries the auth-service user id as its `sub` plus a vouched email (tokevo.principal.email). A freshly-provisioned auth account has no Core row yet, so FindByID misses. Mirror it into Core under the same id so this and subsequent /v1 calls resolve. issuer/subject are provisioning placeholders; email is the meaningful field (see user.Service.ProvisionByID). An agent key arrives as its agent's backing principal, which has no email by design. The gateway signs the agent's id beside it; that, not an email, is what admits it. It is mirrored WITHOUT the person-only post-upsert bootstrap (personal org, team links by email, platform membership).
- `if name := delegatedServiceAccountName(c); name != "" {`: An agent's backing row carries the agent's current name: analytics label its usage with users.name, and an agent can be renamed. A failed rename is logged, never fatal: it is a label.
- `if ar, ok := contract.AuthorizedRequestFromContext(c); ok {`: Carry the resolved numeric users.id on the contract.AuthorizedRequest, so handlers read the canonical id rather than a Keycloak UUID.
- `if h.attachSnapshot != nil {`: Attach the caller's auth-service permission snapshot so the platform/org standing helpers work on every authenticated request, not just route families that mount the RBAC middlewares explicitly.

### `delegatedServiceAccountID`

delegatedServiceAccountID is the agent id (sa_…) the gateway signed onto an agent key's delegation, or "".

### `delegatedServiceAccountName`

delegatedServiceAccountName is the agent's display name the gateway signed beside its id, or "".

### `delegatedServiceAccountLabel`

delegatedServiceAccountLabel names a newly mirrored agent row: the agent's name, or its sa_… id from a gateway that does not sign the name yet.

## auth_extras.go

### `appUserContextKey`

appUserContextKey aliases contract.AppUserContextKey so the gateway-side accessors (GetUserFromContext, ensureAppUser) keep their existing names while core reads through contract. Plan §6.2 / step 0.3: core must not import internal/gateway/auth.

### `AuthHandler`

AuthHandler coordinates per-request authentication helpers.

### `AuthHandler.attachSnapshot`

attachSnapshot loads the caller's auth-service permission snapshot into the request context (middlewares.RBACMiddlewares.AttachSnapshot). Wired at startup so EVERY authenticated request carries the snapshot regardless of which route-family middlewares are mounted — the platform/org standing helpers depend on it. Nil in tests that don't exercise permission helpers.

### `AuthHandler.SetSnapshotAttacher`

SetSnapshotAttacher wires the per-request snapshot loader (setter to keep the Wire DI graph acyclic).

### `NewAuthHandler`

NewAuthHandler creates a new auth handler.

### `ProvideAuthHandler`

ProvideAuthHandler wires the AuthHandler for the Wire DI graph.

### `AuthHandler.WithAppUserAuthChain`

WithAppUserAuthChain ensures the authenticated app user exists before executing handlers.

### `AuthHandler.RequireAuth`

RequireAuth currently delegates to WithAppUserAuthChain for backwards compatibility.

## impersonation_adapter.go

### `ImpersonationAdapter`

ImpersonationAdapter wraps the TokenIssuer to satisfy contract.ImpersonationTokenIssuer. The admin-impersonation handler (core/internal/handlers/people/adminusers/) depends on the contract interface so the cross-fence import of internal/infra/auth lives in gateway-owned code, not in the handler.

The adapter converts contract.AppUser -> \*user.User at the boundary; the field set is identical by design (see services/contract/app_user.go).

### `NewImpersonationAdapter`

NewImpersonationAdapter wires a contract.ImpersonationTokenIssuer over the gateway-side infra/auth primitives. Wire calls this at composition time.

### `toDomainUser`

toDomainUser converts the contract-level AppUser into the domain type the TokenIssuer expects. Fields are field-for-field aligned.
