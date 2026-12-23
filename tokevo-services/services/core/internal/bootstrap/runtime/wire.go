//go:build wireinject

package runtime

import (
	"github.com/google/wire"

	"tokevo/contract"
	interfaces "tokevo/core/internal/bootstrap"
	"tokevo/core/internal/bootstrap/httpserver/routes"
	"tokevo/core/internal/domain"
	"tokevo/core/internal/domain/insights/clientsessions"
	"tokevo/core/internal/domain/insights/insightsummary"
	"tokevo/core/internal/domain/insights/outcome"
	"tokevo/core/internal/domain/insights/routinginsights"
	"tokevo/core/internal/domain/insights/toolinsights"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/people/domainmapping"
	"tokevo/core/internal/domain/people/invite"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/usage/usagetracking"
	gatewayauth "tokevo/core/internal/gateway/auth"
	domainmappinghandler "tokevo/core/internal/handlers/people/adminusers"
	usagehandler "tokevo/core/internal/handlers/usage/usage"
	infrastructure "tokevo/core/internal/infra"
	authinfra "tokevo/core/internal/infra/auth"
	middleware "tokevo/core/internal/middleware"
)

var AllProviders = wire.NewSet(
	domain.ServiceProvider,
	infrastructure.InfrastructureProvider,
	infrastructure.BillingProvider,
	infrastructure.BillingSettlementProvider,
	ProvideBillingSettlementMetrics,
	routes.RouteProvider,
	interfaces.InterfacesProvider,

	wire.Bind(new(contract.AuthGate), new(*gatewayauth.AuthHandler)),

	wire.Bind(new(middleware.InviteChecker), new(*invite.Service)),
	wire.Bind(new(domainmappinghandler.DomainMappingService), new(*domainmapping.Service)),

	wire.Bind(new(usagetracking.UsageLimitFinalizer), new(*usagelimits.Service)),
	wire.Bind(new(usagetracking.SubjectResolver), new(*usagelimits.Service)),

	wire.Bind(new(usagehandler.OrgDirectory), new(*organization.Service)),
	wire.Bind(new(usagehandler.ValueReader), new(*outcome.Service)),
	wire.Bind(new(usagehandler.ToolReader), new(*toolinsights.Service)),
	wire.Bind(new(usagehandler.RoutingReader), new(*routinginsights.Service)),
	wire.Bind(new(usagehandler.SessionReader), new(*clientsessions.Service)),
	wire.Bind(new(usagehandler.SummaryReader), new(*insightsummary.Service)),
	wire.Bind(new(usagehandler.AgentDirectory), new(*authinfra.RBACAdminClient)),
)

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
