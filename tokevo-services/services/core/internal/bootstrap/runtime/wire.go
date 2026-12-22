//go:build wireinject

package runtime

import (
	"github.com/google/wire"

	"tokevo/contract"
	interfaces "tokevo/core/internal/bootstrap"
	"tokevo/core/internal/bootstrap/httpserver/routes"
	"tokevo/core/internal/domain"
	"tokevo/core/internal/domain/archive"
	"tokevo/core/internal/domain/clientsessions"
	"tokevo/core/internal/domain/domainmapping"
	"tokevo/core/internal/domain/insightsummary"
	"tokevo/core/internal/domain/invite"
	"tokevo/core/internal/domain/organization"
	"tokevo/core/internal/domain/outcome"
	"tokevo/core/internal/domain/routinginsights"
	"tokevo/core/internal/domain/toolinsights"
	"tokevo/core/internal/domain/usagelimits"
	"tokevo/core/internal/domain/usagetracking"
	gatewayauth "tokevo/core/internal/gateway/auth"
	domainmappinghandler "tokevo/core/internal/handlers/adminusers"
	internalapihandler "tokevo/core/internal/handlers/internalapi"
	usagehandler "tokevo/core/internal/handlers/usage"
	infrastructure "tokevo/core/internal/infra"
	authinfra "tokevo/core/internal/infra/auth"
	"tokevo/core/internal/infra/database/repository/archiverepo"
	"tokevo/core/internal/infra/storage"
	middleware "tokevo/core/internal/middleware"
)

// AllProviders is the single source of every provider and interface
// binding the runtime needs. The wire injectors below consume it —
// the gateway / core split is expressed at the wire.Build level via
// the struct targets, not via separate generated files. Plan §10
// step 0.9.
var AllProviders = wire.NewSet(
	// --- Foundational provider sets ---
	domain.ServiceProvider,
	infrastructure.InfrastructureProvider,
	infrastructure.BillingProvider,
	infrastructure.BillingSettlementProvider,
	ProvideBillingSettlementMetrics,
	routes.RouteProvider,
	interfaces.InterfacesProvider,

	wire.Bind(new(contract.AuthGate), new(*gatewayauth.AuthHandler)),

	// Invite + domain-mapping checkers used by middleware.
	wire.Bind(new(middleware.InviteChecker), new(*invite.Service)),
	wire.Bind(new(domainmappinghandler.DomainMappingService), new(*domainmapping.Service)),

	// Archive domain interfaces.
	wire.Bind(new(archive.Repository), new(*archiverepo.PostgresRepository)),
	wire.Bind(new(archive.Storage), new(*storage.ArchiveS3Storage)),

	// Usage tracking finalizes preflight usage-limit reservations after
	// actual token/cost accounting is persisted, and reuses the limit
	// subject resolution to attribute org-less events (OTLP, webhooks).
	wire.Bind(new(usagetracking.UsageLimitFinalizer), new(*usagelimits.Service)),
	wire.Bind(new(usagetracking.SubjectResolver), new(*usagelimits.Service)),

	// Member-facing active-org usage reads resolve the platform default org
	// through the organization service.
	wire.Bind(new(usagehandler.OrgDirectory), new(*organization.Service)),
	// The analytics value view reads outcomes through the reader interface the
	// usage handler declares; the outcome service is the one implementation.
	wire.Bind(new(usagehandler.ValueReader), new(*outcome.Service)),
	wire.Bind(new(usagehandler.ToolReader), new(*toolinsights.Service)),
	wire.Bind(new(usagehandler.RoutingReader), new(*routinginsights.Service)),
	// Insights reads client sessions through the reader the usage handler declares.
	wire.Bind(new(usagehandler.SessionReader), new(*clientsessions.Service)),
	wire.Bind(new(usagehandler.SummaryReader), new(*insightsummary.Service)),
	// Agent budget targets are checked against auth's service-principal directory.
	wire.Bind(new(usagehandler.AgentDirectory), new(*authinfra.RBACAdminClient)),

	// /v1/internal/* — gateway-only endpoints (plan §4.5). Bind the
	// concrete *auth.RefreshTokenStore (gateway-side infra) to the
	// narrow RefreshTokenSweeper interface declared in
	// internal/core/internalapi/ so core handlers never import
	// internal/infrastructure/auth (depguard fence, plan §6.2).
	wire.Bind(new(internalapihandler.RefreshTokenSweeper), new(*authinfra.RefreshTokenStore)),
)

// CreateCoreApp builds the core-side App.
func CreateCoreApp() (*CoreApp, error) {
	wire.Build(
		AllProviders,
		wire.Struct(new(CoreApp), "*"),
	)
	return nil, nil
}

// CreateApplication resolves the Core Application struct. GatewayApp remains
// in this Wire file only as a migration artifact until the provider graph is
// regenerated without gateway-era ownership.
func CreateApplication() (*Application, error) {
	wire.Build(
		AllProviders,
		wire.Struct(new(Application), "*"),
	)
	return nil, nil
}

func CreateDataInitializer() (*DataInitializer, error) {
	wire.Build(
		domain.ServiceProvider,
		infrastructure.InfrastructureProvider,
		wire.Struct(new(DataInitializer), "*"),
	)
	return nil, nil
}
