# tokevo-services/services/core/internal/bootstrap/httpserver/routes

## routes_provider.go

The SYSTEM_ADMIN_EMAIL → platform-owner seed moved to the auth service (the single RBAC store). Core no longer seeds platform grants at boot.

### `RouteProvider`

The delegation key and the JWKS document published from it.

- `modelgate.NewGate,`: Resolves a generation's model before traffic-guard.
- `infraauth.NewOrgInviteClient,`: Bind the auth-side invitation client to the contract.OrgInviteDirectory interface the org-invite handler depends on — same fence as the impersonation adapter above: core handlers may not import internal/infra/auth directly.
- `authhandler.NewImpersonationAdapter,`: Bind the TokenIssuer to the contract.ImpersonationTokenIssuer interface the handler depends on. The impersonation handler lives in the core handler tree and may not import internal/gateway/auth or internal/infra/auth directly.
- `outcomeshandler.NewHandler,`: Outcome reporting (Tokenomics value link).
- `generationhandler.NewHandler,`: The generation read (C3a). It scopes on the signed billing-subject claim alone and takes no resolver.
- `infraauth.NewRBACAdminClient,`: Auth-backed RBAC admin client: core's admin surface forwards to auth's service-token-gated internal RBAC API (auth is the single RBAC store). The same client backs the admin People-page role toggles.
- `wire.Bind(new(adminhandler.AuthDirectory), new(*infraauth.RBACAdminClient)),`: The People directory's auth half: keys, credential leases, suspension and the batched platform-admin flag. Same client, a separate port so the handler declares only what it reads.
- `wire.Bind(new(adminhandler.SuspendedAccounts), new(*infraauth.RBACAdminClient)),`: The org Members list hides accounts auth has suspended.
- `internalapihandler.NewHandler,`: /v1/internal/\* surface for gateway → core.

### `ProvideUsageReportsHandler`

ProvideUsageReportsHandler serves the monthly usage reports; the feature switch resolves through the organization service.

### `ProvideGuardrailHandler`

ProvideGuardrailHandler serves the guardrail admin routes; the feature switch resolves through the organization service.

### `ProvideOrgDomainsHandler`

ProvideOrgDomainsHandler serves the verified-domain admin routes.

### `ProvideOrgSSOHandler`

ProvideOrgSSOHandler serves the organization SSO admin routes; the organization repository answers claim eligibility.

### `ProvidePlatformStatusHandler`

ProvidePlatformStatusHandler serves /v1/admin/status and /v1/status from one cached collector over the environment reports, sign-in state and probes.
