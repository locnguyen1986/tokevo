package routes

import (
	"context"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/adminconfig"
	"tokevo/core/internal/domain/guardrail"
	"tokevo/core/internal/domain/orgdomain"
	"tokevo/core/internal/domain/signinsettings"
	"tokevo/core/internal/domain/usagereport"
	"tokevo/core/internal/handlers/guardrailadmin"
	"tokevo/core/internal/handlers/orgdomains"
	"tokevo/core/internal/handlers/orgsso"
	platformstatushandler "tokevo/core/internal/handlers/platformstatus"
	"tokevo/core/internal/handlers/usagereports"

	"github.com/google/wire"
	"gorm.io/gorm"

	"tokevo/contract"
	v1 "tokevo/core/internal/bootstrap/httpserver/routes/v1"
	"tokevo/core/internal/bootstrap/httpserver/routes/v1/admin"
	"tokevo/core/internal/domain/organization"
	"tokevo/core/internal/domain/user"
	authhandler "tokevo/core/internal/gateway/auth"
	gwdelegation "tokevo/core/internal/gateway/delegation"
	internalkeyhandler "tokevo/core/internal/gateway/identity"
	adminconfighandler "tokevo/core/internal/handlers/adminconfig"
	adminhandler "tokevo/core/internal/handlers/adminusers"
	archivehandler "tokevo/core/internal/handlers/archive"
	"tokevo/core/internal/handlers/audio"
	"tokevo/core/internal/handlers/captureadmin"
	chathandler "tokevo/core/internal/handlers/chat"
	claudepooladmin "tokevo/core/internal/handlers/claudepooladmin"
	generationhandler "tokevo/core/internal/handlers/generation"
	"tokevo/core/internal/handlers/image"
	"tokevo/core/internal/handlers/insightsmcp"
	internalapihandler "tokevo/core/internal/handlers/internalapi"
	"tokevo/core/internal/handlers/mebootstrap"
	mediaroute "tokevo/core/internal/handlers/media"
	messageshandler "tokevo/core/internal/handlers/messages"
	"tokevo/core/internal/handlers/modelgate"
	"tokevo/core/internal/handlers/modelrouteradmin"
	modelhandler "tokevo/core/internal/handlers/models"
	orgcredentials "tokevo/core/internal/handlers/orgcredentials"
	otlpingesthandler "tokevo/core/internal/handlers/otlpingest"
	outcomeshandler "tokevo/core/internal/handlers/outcomes"
	rbacadminhandler "tokevo/core/internal/handlers/rbac"
	"tokevo/core/internal/handlers/realtime"
	responsehandler "tokevo/core/internal/handlers/responses"
	systemonehandler "tokevo/core/internal/handlers/systemone"
	teamshandler "tokevo/core/internal/handlers/teams"
	"tokevo/core/internal/handlers/usage"
	websearchhandler "tokevo/core/internal/handlers/websearch"
	infraauth "tokevo/core/internal/infra/auth"
	"tokevo/core/internal/infra/database/repository/organizationrepo"
	infraplatformstatus "tokevo/core/internal/infra/platformstatus"
	middlewares "tokevo/core/internal/middleware"
)

var RouteProvider = wire.NewSet(
	// Gateway-side delegation: minter, JWKS, and the
	// contract.DelegationForwarder handlers consume to forward
	// outbound calls without reading raw bearer tokens (plan §5.4).
	gwdelegation.ProviderSet,

	// Handlers
	authhandler.ProvideAuthHandler,
	authhandler.NewHandler,
	chathandler.NewChatHandler,
	modelhandler.NewProviderHandler,
	// Resolves a generation's model before traffic-guard.
	modelgate.NewGate,
	modelhandler.NewModelHandler,
	modelhandler.NewModelCatalogHandler,
	modelhandler.NewProviderModelHandler,
	modelhandler.NewCatalogAdminHandler,
	adminhandler.NewAdminUserHandler,
	adminhandler.NewPersonHandler,
	adminhandler.NewAdminGroupHandler,
	adminhandler.NewAdminOrganizationHandler,
	adminhandler.NewFeatureFlagHandler,
	adminhandler.NewImpersonateHandler,
	adminhandler.NewOrgInviteHandler,
	// Bind the auth-side invitation client to the contract.OrgInviteDirectory
	// interface the org-invite handler depends on — same fence as the
	// impersonation adapter above: core handlers may not import
	// internal/infra/auth directly.
	infraauth.NewOrgInviteClient,
	wire.Bind(new(contract.OrgInviteDirectory), new(*infraauth.OrgInviteClient)),
	// Bind the gateway-side TokenIssuer + RefreshTokenStore to the
	// contract.ImpersonationTokenIssuer interface the handler depends
	// on. Plan §4.6 / §6.2: the impersonation handler lives in the
	// core handler tree and may not import internal/gateway/auth or
	// internal/infra/auth directly.
	authhandler.NewImpersonationAdapter,
	wire.Bind(new(contract.ImpersonationTokenIssuer), new(*authhandler.ImpersonationAdapter)),
	teamshandler.NewHandler,
	image.NewImageHandler,
	audio.NewHandler,
	realtime.NewHandler,
	websearchhandler.NewHandler,
	messageshandler.NewMessagesHandler,
	systemonehandler.NewHandler,
	systemonehandler.NewRoute,
	usage.ProvideUsageHandler,
	// Outcome reporting (Tokenomics value link).
	outcomeshandler.NewHandler,
	// The plan §4.6 generation read (C3a). It scopes on the signed billing-subject
	// claim alone and takes no resolver.
	generationhandler.NewHandler,
	adminhandler.NewInviteHandler,
	responsehandler.NewResponseHandler,
	archivehandler.NewArchiveHandler,
	claudepooladmin.NewHandler,
	orgcredentials.NewHandler,
	captureadmin.NewHandler,
	ProvideUsageReportsHandler,
	ProvideGuardrailHandler,
	ProvideOrgDomainsHandler,
	ProvideOrgSSOHandler,
	ProvidePlatformStatusHandler,
	modelrouteradmin.NewHandler,

	adminconfighandler.NewHandler,
	adminhandler.NewHandler,
	mediaroute.NewMediaHandler,
	mebootstrap.NewHandler,
	mebootstrap.NewOrgFeaturesHandler,
	internalkeyhandler.NewHandler,
	otlpingesthandler.NewHandler,

	// Per-org feature gates (middlewares.RequireOrgFeature) resolve through
	// the organization service.
	ProvideOrgFeatureSource,

	// Utilities
	ProvideUserEmailLookup,

	// Routes
	v1.NewV1Route,
	outcomeshandler.NewRoute,
	admin.NewAdminRoute,
	modelhandler.NewAdminModelRoute,
	modelhandler.NewAdminProviderRoute,
	chathandler.NewChatRoute,
	chathandler.NewChatCompletionRoute,
	modelhandler.NewModelRoute,
	modelhandler.NewModelProviderRoute,
	image.NewImageRoute,
	audio.NewRoute,
	realtime.NewRoute,
	websearchhandler.NewRoute,
	messageshandler.NewMessagesRoute,
	usage.NewUsageRoute,
	generationhandler.NewRoute,
	responsehandler.NewResponseRoute,
	mediaroute.NewMediaRoute,
	internalkeyhandler.NewInternalKeyRoute,
	otlpingesthandler.NewOTLPIngestRoute,
	mebootstrap.NewRoute,
	rbacadminhandler.NewRoute,
	rbacadminhandler.NewHandler,
	// Auth-backed RBAC admin client: core's admin surface forwards to
	// auth's service-token-gated internal RBAC API (auth is the single
	// RBAC store). The same client backs the admin People-page role toggles.
	infraauth.NewRBACAdminClient,
	wire.Bind(new(rbacadminhandler.RBACAdmin), new(*infraauth.RBACAdminClient)),
	wire.Bind(new(adminhandler.RBACAdmin), new(*infraauth.RBACAdminClient)),
	// The People directory's auth half: keys, credential leases, suspension
	// and the batched platform-admin flag. Same client, a separate port so
	// the handler declares only what it reads.
	wire.Bind(new(adminhandler.AuthDirectory), new(*infraauth.RBACAdminClient)),
	// The org Members list hides accounts auth has suspended.
	wire.Bind(new(adminhandler.SuspendedAccounts), new(*infraauth.RBACAdminClient)),

	// /v1/internal/* surface for gateway → core (plan §4.5).
	internalapihandler.NewHandler,
	internalapihandler.NewRoute,

	// MCP route providers
	insightsmcp.NewRoute,
)

// The SYSTEM_ADMIN_EMAIL → platform-owner seed moved to the auth service
// (the single RBAC store). Core no longer seeds platform grants at boot.

// ProvideUsageReportsHandler serves the monthly usage reports; the feature
// switch resolves through the organization service.
func ProvideUsageReportsHandler(svc *usagereport.Service, orgSvc *organization.Service) *usagereports.Handler {
	return usagereports.NewHandler(svc, orgSvc)
}

// ProvideGuardrailHandler serves the guardrail admin routes; the feature
// switch resolves through the organization service.
func ProvideGuardrailHandler(svc *guardrail.Service, orgSvc *organization.Service, auditLogger *audit.AdminAuditLogger) *guardrailadmin.Handler {
	return guardrailadmin.NewHandler(svc, orgSvc, auditLogger)
}

// ProvideOrgDomainsHandler serves the verified-domain admin routes.
func ProvideOrgDomainsHandler(svc *orgdomain.Service, auditLogger *audit.AdminAuditLogger) *orgdomains.Handler {
	return orgdomains.NewHandler(svc, auditLogger)
}

// ProvideOrgSSOHandler serves the organization SSO admin routes; the
// organization repository answers claim eligibility.
func ProvideOrgSSOHandler(client *infraauth.SSOClient, domains *orgdomain.Service, repo *organizationrepo.PostgresRepository, auditLogger *audit.AdminAuditLogger) *orgsso.Handler {
	return orgsso.NewHandler(client, domains, repo, auditLogger)
}

// ProvidePlatformStatusHandler serves /v1/admin/status and /v1/status from
// one cached collector over the environment reports, sign-in state and probes.
func ProvidePlatformStatusHandler(cfg *config.Config, db *gorm.DB, environment *adminconfig.Service, signIn signinsettings.Client) *platformstatushandler.Handler {
	return platformstatushandler.NewHandler(infraplatformstatus.NewCollector(cfg, db, environment, signIn))
}

// ProvideOrgFeatureSource adapts the organization service to the middleware
// feature-gate port (middlewares.RequireOrgFeature).
func ProvideOrgFeatureSource(orgSvc *organization.Service) middlewares.OrgFeatureSource {
	return orgSvc
}

// ProvideUserEmailLookup creates a UserEmailLookup function backed by the user service.
// Used by EnrichPrincipalEmail middleware to fill in missing email from JWT tokens.
func ProvideUserEmailLookup(userService *user.Service) middlewares.UserEmailLookup {
	return func(ctx context.Context, issuer, subject string) string {
		dbUser, err := userService.GetByIssuerAndSubject(ctx, issuer, subject)
		if err != nil || dbUser == nil || dbUser.Email == nil {
			return ""
		}
		return *dbUser.Email
	}
}
