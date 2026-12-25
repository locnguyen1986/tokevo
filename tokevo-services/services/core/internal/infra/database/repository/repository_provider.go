package repository

import (
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billinggeneration"
	"tokevo/core/internal/domain/billing/billingoutbox"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/content/media"
	"tokevo/core/internal/domain/content/promptregistry"
	"tokevo/core/internal/domain/insights/insightsaccess"
	"tokevo/core/internal/domain/insights/mcpactivity"
	"tokevo/core/internal/domain/insights/outcome"
	"tokevo/core/internal/domain/insights/projectcost"
	"tokevo/core/internal/domain/people/authsync"
	"tokevo/core/internal/domain/people/domainmapping"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/people/team"
	"tokevo/core/internal/domain/routing/claudepool"
	"tokevo/core/internal/domain/routing/computer"
	"tokevo/core/internal/domain/routing/evalrun"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/routing/responseroute"
	"tokevo/core/internal/infra/billing"
	"tokevo/core/internal/infra/database/repository/billing/billingattemptrepo"
	"tokevo/core/internal/infra/database/repository/billing/billinggenerationrepo"
	"tokevo/core/internal/infra/database/repository/billing/billingoutboxrepo"
	"tokevo/core/internal/infra/database/repository/catalog/modelrepo"
	"tokevo/core/internal/infra/database/repository/content/mediarepo"
	"tokevo/core/internal/infra/database/repository/content/promptrepo"
	"tokevo/core/internal/infra/database/repository/insights/clientsessionsrepo"
	"tokevo/core/internal/infra/database/repository/insights/clienttelemetryrepo"
	"tokevo/core/internal/infra/database/repository/insights/insightsaccessrepo"
	"tokevo/core/internal/infra/database/repository/insights/mcpactivityrepo"
	"tokevo/core/internal/infra/database/repository/insights/outcomerepo"
	"tokevo/core/internal/infra/database/repository/insights/projectrepo"
	"tokevo/core/internal/infra/database/repository/limits/usagelimitsrepo"
	"tokevo/core/internal/infra/database/repository/people/authsyncoutboxrepo"
	"tokevo/core/internal/infra/database/repository/people/domainmappingrepo"
	"tokevo/core/internal/infra/database/repository/people/inviterepo"
	"tokevo/core/internal/infra/database/repository/people/organizationrepo"
	"tokevo/core/internal/infra/database/repository/people/persondirectoryrepo"
	"tokevo/core/internal/infra/database/repository/people/teamrepo"
	"tokevo/core/internal/infra/database/repository/people/userrepo"
	"tokevo/core/internal/infra/database/repository/platform/adminconfigrepo"
	"tokevo/core/internal/infra/database/repository/routing/accesspolicyrepo"
	"tokevo/core/internal/infra/database/repository/routing/claudepoolrepo"
	"tokevo/core/internal/infra/database/repository/routing/computerrepo"
	"tokevo/core/internal/infra/database/repository/routing/evalrunrepo"
	"tokevo/core/internal/infra/database/repository/routing/modelrouterrepo"
	"tokevo/core/internal/infra/database/repository/routing/responserouterepo"
	"tokevo/core/internal/infra/database/repository/usage/tokenusagerepo"

	"github.com/google/wire"
)

var RepositoryProvider = wire.NewSet(
	clienttelemetryrepo.NewRepository,
	clientsessionsrepo.NewRepository,
	insightsaccessrepo.NewRepository,
	mcpactivityrepo.NewRepository,
	wire.Bind(new(mcpactivity.Repository), new(*mcpactivityrepo.Repository)),
	wire.Bind(new(insightsaccess.Members), new(*insightsaccessrepo.Repository)),
	modelrepo.NewProviderGormRepository,
	modelrepo.NewProviderModelGormRepository,
	modelrepo.NewModelCatalogGormRepository,
	modelrepo.NewModelAliasGormRepository,
	modelrepo.NewVirtualModelGormRepository,
	modelrepo.NewOfferingPriceRepository,
	wire.Bind(new(domainmodel.OfferingPriceRepository), new(*modelrepo.OfferingPriceRepository)),
	modelrepo.NewDiscoveryRepository,
	wire.Bind(new(domainmodel.DiscoveryRepository), new(*modelrepo.DiscoveryRepository)),
	userrepo.NewUserGormRepository,
	persondirectoryrepo.New,
	tokenusagerepo.NewTokenUsageGormRepository,
	tokenusagerepo.NewToolInsightsRepository,
	tokenusagerepo.NewRoutingInsightsRepository,
	tokenusagerepo.NewEscalationSpendReader,
	outcomerepo.NewRepository,
	wire.Bind(new(outcome.Repository), new(*outcomerepo.Repository)),
	usagelimitsrepo.NewRepository,
	inviterepo.NewInviteGormRepository,
	responserouterepo.NewPostgresRepository,
	wire.Bind(new(responseroute.Repository), new(*responserouterepo.PostgresRepository)),

	adminconfigrepo.NewGormRepository,

	mediarepo.NewMediaRepository,
	wire.Bind(new(media.Repository), new(*mediarepo.MediaRepository)),

	organizationrepo.NewPostgresRepository,
	claudepoolrepo.NewPostgresRepository,
	wire.Bind(new(claudepool.Repository), new(*claudepoolrepo.PostgresRepository)),

	promptrepo.NewPostgresRepository,
	wire.Bind(new(promptregistry.Repository), new(*promptrepo.PostgresRepository)),
	projectrepo.NewPostgresRepository,
	wire.Bind(new(projectcost.Repository), new(*projectrepo.PostgresRepository)),
	computerrepo.NewPostgresRepository,
	wire.Bind(new(computer.Repository), new(*computerrepo.PostgresRepository)),
	evalrunrepo.NewPostgresRepository,
	wire.Bind(new(evalrun.Repository), new(*evalrunrepo.PostgresRepository)),
	modelrouterrepo.NewPostgresRepository,
	wire.Bind(new(modelrouter.Repository), new(*modelrouterrepo.PostgresRepository)),
	accesspolicyrepo.NewPostgresRepository,
	wire.Bind(new(modelrouter.AccessPolicies), new(*accesspolicyrepo.PostgresRepository)),
	wire.Bind(new(organization.Store), new(*organizationrepo.PostgresRepository)),
	wire.Bind(new(billing.OrgReader), new(*organizationrepo.PostgresRepository)),

	teamrepo.NewPostgresRepository,
	wire.Bind(new(team.Store), new(*teamrepo.PostgresRepository)),

	authsyncoutboxrepo.NewPostgresRepository,
	wire.Bind(new(authsync.Outbox), new(*authsyncoutboxrepo.PostgresRepository)),

	billingattemptrepo.NewPostgresRepository,
	wire.Bind(new(billingattempt.Repository), new(*billingattemptrepo.PostgresRepository)),
	wire.Bind(new(billingattempt.ProviderRepository), new(*billingattemptrepo.PostgresRepository)),
	wire.Bind(new(billingadmission.ExposureReader), new(*billingattemptrepo.PostgresRepository)),

	billinggenerationrepo.NewPostgresRepository,
	wire.Bind(new(billinggeneration.Repository), new(*billinggenerationrepo.PostgresRepository)),

	billingoutboxrepo.NewPostgresRepository,
	wire.Bind(new(billingoutbox.Repository), new(*billingoutboxrepo.PostgresRepository)),
	wire.Bind(new(billingoutbox.VersionAllocator), new(*billingoutboxrepo.PostgresRepository)),

	domainmappingrepo.NewDomainMappingRepository,
	wire.Bind(new(domainmapping.Repository), new(*domainmappingrepo.PostgresRepository)),
)
