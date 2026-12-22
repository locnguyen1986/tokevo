package domain

import (
	"context"
	"github.com/google/wire"
	"github.com/rs/zerolog"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/adminconfig"
	"tokevo/core/internal/domain/apikey"
	"tokevo/core/internal/domain/archive"
	"tokevo/core/internal/domain/claudepool"
	"tokevo/core/internal/domain/clientsessions"
	"tokevo/core/internal/domain/clienttelemetry"
	"tokevo/core/internal/domain/domainmapping"
	"tokevo/core/internal/domain/insightlink"
	"tokevo/core/internal/domain/insightsummary"
	"tokevo/core/internal/domain/invite"
	"tokevo/core/internal/domain/media"
	"tokevo/core/internal/domain/model"
	"tokevo/core/internal/domain/modelrouter"
	"tokevo/core/internal/domain/organization"
	"tokevo/core/internal/domain/outcome"
	"tokevo/core/internal/domain/persondirectory"
	"tokevo/core/internal/domain/routinginsights"
	"tokevo/core/internal/domain/team"
	"tokevo/core/internal/domain/tokenusage"
	"tokevo/core/internal/domain/toolinsights"
	"tokevo/core/internal/domain/usagelimits"
	"tokevo/core/internal/domain/usagetracking"
	"tokevo/core/internal/domain/user"
	"tokevo/core/internal/domain/userbootstrap"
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

	// User domain — wired through ProvideUserServiceWithHooks so the
	// pm_team_members denormalization sync runs after every EnsureUser.
	// Bypassing user.NewService directly would skip the hook on every
	// `wire` regeneration. See user_hooks.go.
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
	ProvideAPIKeyConfig,
	ProvideAPIKeyService,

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

	// Archive service
	archive.NewService,

	// OTLP ingest service
	ProvideOTLPIngestService,
	ProvideInsightsSummaryService,
	insightlink.NewService,
)

func ProvideAPIKeyConfig(cfg *config.Config) apikey.Config {
	return apikey.Config{
		DefaultTTL: cfg.APIKeyDefaultTTL,
		MaxTTL:     cfg.APIKeyMaxTTL,
		MaxPerUser: cfg.APIKeyMaxPerUser,
		KeyPrefix:  cfg.APIKeyPrefix,
	}
}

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

// ProvideAPIKeyService constructs the API-key service. The trust-plane
// actor-scope hooks that used to hang off create/revoke went away with the
// trust plane; the service is a plain constructor again.
func ProvideAPIKeyService(
	repo apikey.Repository,
	userRepo user.Repository,
	cfg apikey.Config,
	logger zerolog.Logger,
) *apikey.Service {
	return apikey.NewService(repo, userRepo, cfg, logger)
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
