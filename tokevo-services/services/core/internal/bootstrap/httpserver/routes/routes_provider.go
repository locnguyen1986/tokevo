package routes

import (
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/content/guardrail"
	"tokevo/core/internal/domain/people/orgdomain"
	"tokevo/core/internal/domain/people/signinsettings"
	"tokevo/core/internal/domain/platform/adminconfig"
	"tokevo/core/internal/domain/usage/usagereport"
	"tokevo/core/internal/handlers/content/guardrailadmin"
	"tokevo/core/internal/handlers/people/orgdomains"
	"tokevo/core/internal/handlers/people/orgsso"
	platformstatushandler "tokevo/core/internal/handlers/platform/platformstatus"
	"tokevo/core/internal/handlers/usage/usagereports"

	"github.com/google/wire"
	"gorm.io/gorm"

	"tokevo/contract"
	v1 "tokevo/core/internal/bootstrap/httpserver/routes/v1"
	"tokevo/core/internal/bootstrap/httpserver/routes/v1/admin"
	"tokevo/core/internal/domain/people/organization"
	authhandler "tokevo/core/internal/gateway/auth"
	modelhandler "tokevo/core/internal/handlers/catalog/models"
	"tokevo/core/internal/handlers/content/captureadmin"
	"tokevo/core/internal/handlers/inference/audio"
	chathandler "tokevo/core/internal/handlers/inference/chat"
	generationhandler "tokevo/core/internal/handlers/inference/generation"
	"tokevo/core/internal/handlers/inference/image"
	mediaroute "tokevo/core/internal/handlers/inference/media"
	messageshandler "tokevo/core/internal/handlers/inference/messages"
	"tokevo/core/internal/handlers/inference/modelgate"
	"tokevo/core/internal/handlers/inference/realtime"
	responsehandler "tokevo/core/internal/handlers/inference/responses"
	systemonehandler "tokevo/core/internal/handlers/inference/systemone"
	websearchhandler "tokevo/core/internal/handlers/inference/websearch"
	"tokevo/core/internal/handlers/insights/insightsmcp"
	otlpingesthandler "tokevo/core/internal/handlers/insights/otlpingest"
	outcomeshandler "tokevo/core/internal/handlers/insights/outcomes"
	adminhandler "tokevo/core/internal/handlers/people/adminusers"
	"tokevo/core/internal/handlers/people/mebootstrap"
	rbacadminhandler "tokevo/core/internal/handlers/people/rbac"
	teamshandler "tokevo/core/internal/handlers/people/teams"
	adminconfighandler "tokevo/core/internal/handlers/platform/adminconfig"
	internalapihandler "tokevo/core/internal/handlers/platform/internalapi"
	claudepooladmin "tokevo/core/internal/handlers/routing/claudepooladmin"
	"tokevo/core/internal/handlers/routing/modelrouteradmin"
	orgcredentials "tokevo/core/internal/handlers/routing/orgcredentials"
	"tokevo/core/internal/handlers/usage/usage"
	infraauth "tokevo/core/internal/infra/auth"
	"tokevo/core/internal/infra/database/repository/people/organizationrepo"
	infraplatformstatus "tokevo/core/internal/infra/platformstatus"
)

var RouteProvider = wire.NewSet(
	// The delegation key and the JWKS document published from it.

	// Handlers
	authhandler.ProvideAuthHandler,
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
	adminhandler.NewAdminOrganizationHandler,
	adminhandler.NewImpersonateHandler,
	adminhandler.NewOrgInviteHandler,
	// Bind the auth-side invitation client to the contract.OrgInviteDirectory
	// interface the org-invite handler depends on — same fence as the
	// impersonation adapter above: core handlers may not import
	// internal/infra/auth directly.
	infraauth.NewOrgInviteClient,
	wire.Bind(new(contract.OrgInviteDirectory), new(*infraauth.OrgInviteClient)),
	// Bind the TokenIssuer to the
	// contract.ImpersonationTokenIssuer interface the handler depends
	// on. The impersonation handler lives in the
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
	// The generation read (C3a). It scopes on the signed billing-subject
	// claim alone and takes no resolver.
	generationhandler.NewHandler,
	adminhandler.NewInviteHandler,
	responsehandler.NewResponseHandler,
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
	otlpingesthandler.NewHandler,

	// Utilities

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

	// /v1/internal/* surface for gateway → core.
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
