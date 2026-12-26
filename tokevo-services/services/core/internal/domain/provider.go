package domain

import (
	"context"
	"github.com/google/wire"
	"github.com/rs/zerolog"
	"tokevo/core/internal/domain/content/promptregistry"
	"tokevo/core/internal/domain/insights/projectcost"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/content/media"
	"tokevo/core/internal/domain/insights/clientsessions"
	"tokevo/core/internal/domain/insights/clienttelemetry"
	"tokevo/core/internal/domain/insights/insightlink"
	"tokevo/core/internal/domain/insights/insightsummary"
	"tokevo/core/internal/domain/insights/outcome"
	"tokevo/core/internal/domain/insights/routinginsights"
	"tokevo/core/internal/domain/insights/toolinsights"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/people/domainmapping"
	"tokevo/core/internal/domain/people/invite"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/people/persondirectory"
	"tokevo/core/internal/domain/people/team"
	"tokevo/core/internal/domain/people/userbootstrap"
	"tokevo/core/internal/domain/platform/adminconfig"
	"tokevo/core/internal/domain/routing/claudepool"
	"tokevo/core/internal/domain/routing/computer"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/routing/routeadvice"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/domain/usage/usagetracking"
)

var ServiceProvider = wire.NewSet(

	model.NewProviderModelService,
	model.NewModelAliasService,
	model.NewVirtualModelService,
	model.NewModelCatalogService,
	model.NewProviderServiceWithSync,
	computer.NewRelay,
	computer.NewService,
	promptregistry.NewService,
	projectcost.NewService,
	modelrouter.NewService,

	ProvideUserServiceWithHooks,
	userbootstrap.NewService,

	persondirectory.NewService,

	organization.NewService,
	claudepool.NewService,

	team.NewService,

	media.NewService,

	tokenusage.NewService,
	toolinsights.NewService,
	routinginsights.NewService,
	routeadvice.NewService,
	clientsessions.NewService,

	outcome.NewService,

	usagelimits.NewService,

	usagetracking.NewService,

	ProvideInviteService,

	adminconfig.NewService,

	domainmapping.NewService,

	ProvideOTLPIngestService,
	ProvideInsightsSummaryService,
	insightlink.NewService,
)

func ProvideInviteService(repo invite.Repository, cfg *config.Config) *invite.Service {
	return invite.NewService(repo, func() string {
		if rc := config.Runtime(); rc != nil {
			return rc.OAuthFrontendURL
		}
		return cfg.OAuthFrontendURL
	})
}

func ProvideOTLPIngestService(repo clienttelemetry.Repository, orgs *organization.Service) *clienttelemetry.Service {
	return clienttelemetry.NewServiceWithCapture(repo, promptCapturePolicy{orgs: orgs})
}

type promptCapturePolicy struct{ orgs *organization.Service }

func (p promptCapturePolicy) PromptCaptureEnabled(ctx context.Context, organizationID uint) bool {
	if p.orgs == nil || organizationID == 0 {
		return false
	}
	on, err := p.orgs.FeatureEnabled(ctx, organizationID, organization.FeatureInsightsPromptSummaries)
	return err == nil && on
}

func ProvideInsightsSummaryService(store insightsummary.Store, generator insightsummary.Generator, log zerolog.Logger) *insightsummary.Service {
	return insightsummary.NewService(store, generator, log)
}
