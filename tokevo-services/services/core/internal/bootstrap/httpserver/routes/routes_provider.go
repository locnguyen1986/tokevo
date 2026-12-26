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
	"tokevo/core/internal/handlers/content/prompts"
	"tokevo/core/internal/handlers/insights/projects"
	"tokevo/core/internal/handlers/people/orgdomains"
	"tokevo/core/internal/handlers/people/orgsso"
	autosetuphandler "tokevo/core/internal/handlers/platform/autosetup"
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
	"tokevo/core/internal/handlers/routing/computers"
	"tokevo/core/internal/handlers/routing/evaladmin"
	"tokevo/core/internal/handlers/routing/modelrouteradmin"
	orgcredentials "tokevo/core/internal/handlers/routing/orgcredentials"
	"tokevo/core/internal/handlers/usage/usage"
	infraauth "tokevo/core/internal/infra/auth"
	"tokevo/core/internal/infra/database/repository/people/organizationrepo"
	infraplatformstatus "tokevo/core/internal/infra/platformstatus"
)

var RouteProvider = wire.NewSet(
	authhandler.ProvideAuthHandler,
	chathandler.NewChatHandler,
	modelhandler.NewProviderHandler,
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
	infraauth.NewOrgInviteClient,
	wire.Bind(new(contract.OrgInviteDirectory), new(*infraauth.OrgInviteClient)),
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
	outcomeshandler.NewHandler,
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
	computers.NewHandler,
	prompts.NewHandler,
	projects.NewHandler,
	evaladmin.NewHandler,
	modelrouteradmin.NewHandler,
	autosetuphandler.NewHandler,

	adminconfighandler.NewHandler,
	adminhandler.NewHandler,
	mediaroute.NewMediaHandler,
	mebootstrap.NewHandler,
	mebootstrap.NewOrgFeaturesHandler,
	otlpingesthandler.NewHandler,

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
	infraauth.NewRBACAdminClient,
	wire.Bind(new(rbacadminhandler.RBACAdmin), new(*infraauth.RBACAdminClient)),
	wire.Bind(new(adminhandler.RBACAdmin), new(*infraauth.RBACAdminClient)),
	wire.Bind(new(adminhandler.AuthDirectory), new(*infraauth.RBACAdminClient)),
	wire.Bind(new(adminhandler.SuspendedAccounts), new(*infraauth.RBACAdminClient)),

	internalapihandler.NewHandler,
	internalapihandler.NewRoute,

	insightsmcp.NewRoute,
)

func ProvideUsageReportsHandler(svc *usagereport.Service, orgSvc *organization.Service) *usagereports.Handler {
	return usagereports.NewHandler(svc, orgSvc)
}

func ProvideGuardrailHandler(svc *guardrail.Service, orgSvc *organization.Service, auditLogger *audit.AdminAuditLogger) *guardrailadmin.Handler {
	return guardrailadmin.NewHandler(svc, orgSvc, auditLogger)
}

func ProvideOrgDomainsHandler(svc *orgdomain.Service, auditLogger *audit.AdminAuditLogger) *orgdomains.Handler {
	return orgdomains.NewHandler(svc, auditLogger)
}

func ProvideOrgSSOHandler(client *infraauth.SSOClient, domains *orgdomain.Service, repo *organizationrepo.PostgresRepository, auditLogger *audit.AdminAuditLogger) *orgsso.Handler {
	return orgsso.NewHandler(client, domains, repo, auditLogger)
}

func ProvidePlatformStatusHandler(cfg *config.Config, db *gorm.DB, environment *adminconfig.Service, signIn signinsettings.Client) *platformstatushandler.Handler {
	return platformstatushandler.NewHandler(infraplatformstatus.NewCollector(cfg, db, environment, signIn))
}
