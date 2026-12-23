# tokevo-services/services/core/internal/domain

## principal.go

### `AuthMethod`

AuthMethod describes how a caller authenticated with the API.

### `Principal`

Principal captures normalized caller identity independent of auth mechanism.

## provider.go

### `ServiceProvider`

ServiceProvider provides all domain services

- `model.NewVirtualModelService,`: Virtual models (ADR-0005): chains of catalog models with fallback.
- `model.NewProviderServiceWithSync,`: The sync mode comes from config through infra.
- `modelrouter.NewService,`: tokevo/auto routing policies (the router itself is built in infra, where the classifier and resolver live).
- `ProvideUserServiceWithHooks,`: User domain, built by ProvideUserServiceWithHooks (user_hooks.go).
- `persondirectory.NewService,`: Platform People directory: the read model behind the admin console's person page, plus the login history writer the bootstrap path calls.
- `outcome.NewService,`: Outcomes: what the spend produced (Tokenomics value link).
- `usagetracking.NewService,`: Cross-channel usage tracking

### `ProvideInviteService`

ProvideInviteService creates the invite service with config. OAUTH_FRONTEND_URL is hot-reloadable, so the service receives a runtime snapshot read instead of a boot-time copy of the value.

### `ProvideOTLPIngestService`

ProvideOTLPIngestService wires the telemetry ingest with the organization switch that decides whether prompt text may be kept for summarising (organization.FeatureInsightsPromptSummaries). A lookup failure reads as OFF: an unreadable switch must never keep text the organization did not ask for.

### `ProvideInsightsSummaryService`

ProvideInsightsSummaryService builds the summariser. The generator may be nil (no model configured); the service then reports itself disabled and every summary route answers 503 without failing boot.

## user_hooks.go

### `ProvideUserServiceWithHooks`

ProvideUserServiceWithHooks constructs the user.Service and registers any cross-domain post-upsert callbacks that need to fire on every EnsureUser (preview login, GitHub OAuth, Keycloak refresh).

No post-upsert hooks are registered here today — the team-member denormalization sync no longer exists. The platform.member RBAC grant hook is registered later in infra/infrastructure_provider.go::ProvideRBACMirrorWiring so the wiring depends on \*rbac.Service without forcing wire to reorder this constructor.

This wiring lives in a Wire-aware provider (rather than wire_gen.go) because wire_gen.go is auto-generated — patching it directly means any hook silently disappears on the next `wire` run.
