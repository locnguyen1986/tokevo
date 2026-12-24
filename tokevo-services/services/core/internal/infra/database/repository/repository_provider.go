package repository

import (
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billinggeneration"
	"tokevo/core/internal/domain/billing/billingoutbox"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/content/media"
	"tokevo/core/internal/domain/insights/insightsaccess"
	"tokevo/core/internal/domain/insights/mcpactivity"
	"tokevo/core/internal/domain/insights/outcome"
	"tokevo/core/internal/domain/people/authsync"
	"tokevo/core/internal/domain/people/domainmapping"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/people/team"
	"tokevo/core/internal/domain/routing/claudepool"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/routing/responseroute"
	"tokevo/core/internal/infra/billing"
	"tokevo/core/internal/infra/database/repository/billing/billingattemptrepo"
	"tokevo/core/internal/infra/database/repository/billing/billinggenerationrepo"
	"tokevo/core/internal/infra/database/repository/billing/billingoutboxrepo"
	"tokevo/core/internal/infra/database/repository/catalog/modelrepo"
	"tokevo/core/internal/infra/database/repository/content/mediarepo"
	"tokevo/core/internal/infra/database/repository/insights/clientsessionsrepo"
	"tokevo/core/internal/infra/database/repository/insights/clienttelemetryrepo"
	"tokevo/core/internal/infra/database/repository/insights/insightsaccessrepo"
	"tokevo/core/internal/infra/database/repository/insights/mcpactivityrepo"
	"tokevo/core/internal/infra/database/repository/insights/outcomerepo"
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
	outcomerepo.NewRepository,
	wire.Bind(new(outcome.Repository), new(*outcomerepo.Repository)),
	usagelimitsrepo.NewRepository,
	inviterepo.NewInviteGormRepository,
	responserouterepo.NewPostgresRepository,
	wire.Bind(new(responseroute.Repository), new(*responserouterepo.PostgresRepository)),

	// Admin config repository
	adminconfigrepo.NewGormRepository,

	// Media repository
	mediarepo.NewMediaRepository,
	wire.Bind(new(media.Repository), new(*mediarepo.MediaRepository)),

	// Archive repository

	// Singleton organization repository
	organizationrepo.NewPostgresRepository,
	claudepoolrepo.NewPostgresRepository,
	wire.Bind(new(claudepool.Repository), new(*claudepoolrepo.PostgresRepository)),

	// tokevo/auto routing policies and the read-only
	// access-policy loader the router filters its candidates through.
	modelrouterrepo.NewPostgresRepository,
	wire.Bind(new(modelrouter.Repository), new(*modelrouterrepo.PostgresRepository)),
	accesspolicyrepo.NewPostgresRepository,
	wire.Bind(new(modelrouter.AccessPolicies), new(*accesspolicyrepo.PostgresRepository)),
	wire.Bind(new(organization.Store), new(*organizationrepo.PostgresRepository)),
	// The numeric-org to billing-subject read. A one-method port
	// rather than organization.Store whole, so the translation's dependency is as
	// narrow as the fact it needs.
	wire.Bind(new(billing.OrgReader), new(*organizationrepo.PostgresRepository)),

	// Organization teams
	teamrepo.NewPostgresRepository,
	wire.Bind(new(team.Store), new(*teamrepo.PostgresRepository)),

	// Auth-sync outbox (core -> auth membership/tenancy facts)
	authsyncoutboxrepo.NewPostgresRepository,
	wire.Bind(new(authsync.Outbox), new(*authsyncoutboxrepo.PostgresRepository)),

	// Billing attempts (ADR-0002). One implementation, two ports: the attempt is
	// a guarded state machine, a provider child is append-then-annotate, and
	// merging the interfaces would put an append with no state precondition next
	// to methods that are nothing but preconditions.
	billingattemptrepo.NewPostgresRepository,
	wire.Bind(new(billingattempt.Repository), new(*billingattemptrepo.PostgresRepository)),
	wire.Bind(new(billingattempt.ProviderRepository), new(*billingattemptrepo.PostgresRepository)),
	// A THIRD port on the same implementation (C1): the per-subject exposure caps
	// are a query over the attempt rows rather than a counter, because
	// a counter forgets every hold it was holding when the process died — and the
	// reaper exists precisely because those holds outlive the process.
	wire.Bind(new(billingadmission.ExposureReader), new(*billingattemptrepo.PostgresRepository)),

	// The generation READ. A separate, read-only port on its own
	// implementation rather than a method on billingattempt.Repository: that
	// interface is money-critical and every method added to it is a method a mock
	// has to implement correctly, whereas this one can only ever answer questions.
	billinggenerationrepo.NewPostgresRepository,
	wire.Bind(new(billinggeneration.Repository), new(*billinggenerationrepo.PostgresRepository)),

	// Billing lifecycle outbox (core -> billing org facts). Also two
	// ports on one implementation: the outbox is append-only, the version
	// allocator is a compare-and-increment on one row per subject.
	billingoutboxrepo.NewPostgresRepository,
	wire.Bind(new(billingoutbox.Repository), new(*billingoutboxrepo.PostgresRepository)),
	wire.Bind(new(billingoutbox.VersionAllocator), new(*billingoutboxrepo.PostgresRepository)),

	// Domain mapping repository
	domainmappingrepo.NewDomainMappingRepository,
	wire.Bind(new(domainmapping.Repository), new(*domainmappingrepo.PostgresRepository)),
)
