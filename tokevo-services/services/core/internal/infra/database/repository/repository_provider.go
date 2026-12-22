package repository

import (
	"tokevo/core/internal/domain/authsync"
	"tokevo/core/internal/domain/billingadmission"
	"tokevo/core/internal/domain/billingattempt"
	"tokevo/core/internal/domain/billinggeneration"
	"tokevo/core/internal/domain/billingoutbox"
	"tokevo/core/internal/domain/claudepool"
	"tokevo/core/internal/domain/domainmapping"
	"tokevo/core/internal/domain/insightsaccess"
	"tokevo/core/internal/domain/mcpactivity"
	"tokevo/core/internal/domain/media"
	domainmodel "tokevo/core/internal/domain/model"
	"tokevo/core/internal/domain/modelrouter"
	"tokevo/core/internal/domain/organization"
	"tokevo/core/internal/domain/outcome"
	"tokevo/core/internal/domain/responseroute"
	"tokevo/core/internal/domain/team"
	"tokevo/core/internal/infra/billing"
	"tokevo/core/internal/infra/database/repository/accesspolicyrepo"
	"tokevo/core/internal/infra/database/repository/adminconfigrepo"
	"tokevo/core/internal/infra/database/repository/apikeyrepo"
	"tokevo/core/internal/infra/database/repository/archiverepo"
	"tokevo/core/internal/infra/database/repository/authsyncoutboxrepo"
	"tokevo/core/internal/infra/database/repository/billingattemptrepo"
	"tokevo/core/internal/infra/database/repository/billinggenerationrepo"
	"tokevo/core/internal/infra/database/repository/billingoutboxrepo"
	"tokevo/core/internal/infra/database/repository/claudepoolrepo"
	"tokevo/core/internal/infra/database/repository/clientsessionsrepo"
	"tokevo/core/internal/infra/database/repository/clienttelemetryrepo"
	"tokevo/core/internal/infra/database/repository/domainmappingrepo"
	"tokevo/core/internal/infra/database/repository/insightsaccessrepo"
	"tokevo/core/internal/infra/database/repository/inviterepo"
	"tokevo/core/internal/infra/database/repository/mcpactivityrepo"
	"tokevo/core/internal/infra/database/repository/mediarepo"
	"tokevo/core/internal/infra/database/repository/modelrepo"
	"tokevo/core/internal/infra/database/repository/modelrouterrepo"
	"tokevo/core/internal/infra/database/repository/organizationrepo"
	"tokevo/core/internal/infra/database/repository/outcomerepo"
	"tokevo/core/internal/infra/database/repository/persondirectoryrepo"
	"tokevo/core/internal/infra/database/repository/responserouterepo"
	"tokevo/core/internal/infra/database/repository/teamrepo"
	"tokevo/core/internal/infra/database/repository/tokenusagerepo"
	"tokevo/core/internal/infra/database/repository/usagelimitsrepo"
	"tokevo/core/internal/infra/database/repository/userrepo"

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
	apikeyrepo.NewAPIKeyRepository,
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
	archiverepo.NewPostgresRepository,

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
	// The A0 BS-3 numeric-org to billing-subject read (C1). A one-method port
	// rather than organization.Store whole, so the translation's dependency is as
	// narrow as the fact it needs.
	wire.Bind(new(billing.OrgReader), new(*organizationrepo.PostgresRepository)),
	organizationrepo.NewPermissionRepository,
	wire.Bind(new(organization.PermissionStore), new(*organizationrepo.PermissionRepository)),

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
	// of plan §4.3 are a query over the attempt rows rather than a counter, because
	// a counter forgets every hold it was holding when the process died — and the
	// reaper exists precisely because those holds outlive the process.
	wire.Bind(new(billingadmission.ExposureReader), new(*billingattemptrepo.PostgresRepository)),

	// The generation READ (C3a, plan §4.6). A separate, read-only port on its own
	// implementation rather than a method on billingattempt.Repository: that
	// interface is money-critical and every method added to it is a method a mock
	// has to implement correctly, whereas this one can only ever answer questions.
	billinggenerationrepo.NewPostgresRepository,
	wire.Bind(new(billinggeneration.Repository), new(*billinggenerationrepo.PostgresRepository)),

	// Billing lifecycle outbox (core -> billing org facts, A0 BS-16). Also two
	// ports on one implementation: the outbox is append-only, the version
	// allocator is a compare-and-increment on one row per subject.
	billingoutboxrepo.NewPostgresRepository,
	wire.Bind(new(billingoutbox.Repository), new(*billingoutboxrepo.PostgresRepository)),
	wire.Bind(new(billingoutbox.VersionAllocator), new(*billingoutboxrepo.PostgresRepository)),

	// Domain mapping repository
	domainmappingrepo.NewDomainMappingRepository,
	wire.Bind(new(domainmapping.Repository), new(*domainmappingrepo.PostgresRepository)),
)
