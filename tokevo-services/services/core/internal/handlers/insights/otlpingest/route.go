package otlpingest

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract"
	"tokevo/core/internal/domain/people/apikey"
	"tokevo/core/internal/middleware"
)

// OTLPIngestRoute handles OTLP telemetry ingestion routes.
type OTLPIngestRoute struct {
	handler *Handler
	apiKeys apikey.Validator
	logger  zerolog.Logger
}

// NewOTLPIngestRoute creates a new OTLPIngestRoute.
func NewOTLPIngestRoute(handler *Handler, apiKeys apikey.Validator, logger zerolog.Logger) *OTLPIngestRoute {
	return &OTLPIngestRoute{handler: handler, apiKeys: apiKeys, logger: logger}
}

// RegisterPublicRouter mounts /v1/metrics/:taskId/v1/logs and
// /v1/telemetry/users/:userId/v1/logs.
//
// AuthzOTLPAPIKey checks the API key at the gateway, puts the validated
// principal id in the context and strips X-API-Key and Authorization; the
// handler reads only that id.
func (r *OTLPIngestRoute) RegisterPublicRouter(router gin.IRouter) {
	reg := contract.NewRegistrar(router, nil, contract.ServiceCore, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzOTLPAPIKey,
		TargetAuthzKind: contract.AuthzOTLPAPIKey,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	otlpAuth := middlewares.OTLPAPIKey(r.apiKeys, r.logger)
	reg.Register(http.MethodPost, "/metrics/:taskId/v1/logs", policy, r.handler.HandleLogs, otlpAuth)
	reg.Register(http.MethodPost, "/telemetry/users/:userId/v1/logs", policy, r.handler.HandleUserLogs, otlpAuth)
	// All signals use the same authenticated, nonbilling ingestion boundary.
	reg.Register(http.MethodPost, "/metrics/:taskId/v1/metrics", policy, r.handler.HandleMetrics, otlpAuth)
	reg.Register(http.MethodPost, "/telemetry/users/:userId/v1/metrics", policy, r.handler.HandleMetrics, otlpAuth)
	reg.Register(http.MethodPost, "/metrics/:taskId/v1/traces", policy, r.handler.HandleTraces, otlpAuth)
	reg.Register(http.MethodPost, "/telemetry/users/:userId/v1/traces", policy, r.handler.HandleTraces, otlpAuth)
}
