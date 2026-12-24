package domain

import (
	"context"
	"github.com/google/wire"
	"github.com/rs/zerolog"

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
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/domain/usage/usagetracking"
)

// ServiceProvider provides all domain services
var ServiceProvider = wire.NewSet(

	// Model domain
	model.NewProviderModelService,
	model.NewModelAliasService,
	// Virtual models (ADR-0005): chains of catalog models with fallback.
	model.NewVirtualModelService,
	model.NewModelCatalogService,
	// The sync mode comes from config through infra.
	model.NewProviderServiceWithSync,
	// tokevo/auto routing policies (the router itself is built in infra,
	// where the classifier and resolver live).
	modelrouter.NewService,

	// User domain, built by ProvideUserServiceWithHooks (user_hooks.go).
	ProvideUserServiceWithHooks,
	userbootstrap.NewService,

	// Platform People directory: the read model behind the admin console's
	// person page, plus the login history writer the bootstrap path calls.
	persondirectory.NewService,

	// Singleton organization boundary
	organization.NewService,
	claudepool.NewService,

	// Organization teams
	team.NewService,

	// API keys

	// MCP tools

	// Document services

	// Media service
	media.NewService,

	// Share domain

	// Token usage
	tokenusage.NewService,
	toolinsights.NewService,
	routinginsights.NewService,
	clientsessions.NewService,

	// Outcomes: what the spend produced (Tokenomics value link).
	outcome.NewService,

	// Usage limits
	usagelimits.NewService,

	// Cross-channel usage tracking
	usagetracking.NewService,

	// Invite system
	ProvideInviteService,

	// Admin config
	adminconfig.NewService,

	// Domain mapping
	domainmapping.NewService,

	// System settings

	// OTLP ingest service
	ProvideOTLPIngestService,
	ProvideInsightsSummaryService,
	insightlink.NewService,
)

// ProvideInviteService creates the invite service with config.
// OAUTH_FRONTEND_URL is hot-reloadable, so the service receives a runtime
// snapshot read instead of a boot-time copy of the value.
func ProvideInviteService(repo invite.Repository, cfg *config.Config) *invite.Service {
	return invite.NewService(repo, func() string {
		if rc := config.Runtime(); rc != nil {
			return rc.OAuthFrontendURL
		}
		return cfg.OAuthFrontendURL
	})
}

// ProvideOTLPIngestService wires the telemetry ingest with the organization
// switch that decides whether prompt text may be kept for summarising
// (organization.FeatureInsightsPromptSummaries). A lookup failure reads as OFF:
// an unreadable switch must never keep text the organization did not ask for.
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

// ProvideInsightsSummaryService builds the summariser. The generator may be nil
// (no model configured); the service then reports itself disabled and every
// summary route answers 503 without failing boot.
func ProvideInsightsSummaryService(store insightsummary.Store, generator insightsummary.Generator, log zerolog.Logger) *insightsummary.Service {
	return insightsummary.NewService(store, generator, log)
}
