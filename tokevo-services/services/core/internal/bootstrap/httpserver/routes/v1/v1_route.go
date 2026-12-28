package v1

import (
	"context"
	"net/http"
	"strings"

	"tokevo/contract"
	"tokevo/core/internal/bootstrap/httpserver/routes/v1/admin"
	"tokevo/core/internal/config"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/content/capture"
	"tokevo/core/internal/domain/content/guardrail"
	"tokevo/core/internal/domain/insights/requestprompt"
	"tokevo/core/internal/domain/limits/trafficlimit"
	model "tokevo/core/internal/handlers/catalog/models"
	"tokevo/core/internal/handlers/content/prompts"
	"tokevo/core/internal/handlers/inference/audio"
	"tokevo/core/internal/handlers/inference/capturehook"
	"tokevo/core/internal/handlers/inference/chat"
	"tokevo/core/internal/handlers/inference/fusion"
	"tokevo/core/internal/handlers/inference/generation"
	"tokevo/core/internal/handlers/inference/guardrailhook"
	"tokevo/core/internal/handlers/inference/image"
	mediaroute "tokevo/core/internal/handlers/inference/media"
	"tokevo/core/internal/handlers/inference/messages"
	"tokevo/core/internal/handlers/inference/modelgate"
	"tokevo/core/internal/handlers/inference/realtime"
	"tokevo/core/internal/handlers/inference/refusaldialect"
	"tokevo/core/internal/handlers/inference/requestprompthook"
	response "tokevo/core/internal/handlers/inference/responses"
	"tokevo/core/internal/handlers/inference/sessionroute"
	"tokevo/core/internal/handlers/inference/systemone"
	"tokevo/core/internal/handlers/inference/trafficguard"
	"tokevo/core/internal/handlers/inference/websearch"
	"tokevo/core/internal/handlers/insights/insightsmcp"
	otlpingestroute "tokevo/core/internal/handlers/insights/otlpingest"
	"tokevo/core/internal/handlers/insights/outcomes"
	"tokevo/core/internal/handlers/insights/projects"
	"tokevo/core/internal/handlers/people/mebootstrap"
	rbacadmin "tokevo/core/internal/handlers/people/rbac"
	"tokevo/core/internal/handlers/platform/internalapi"
	"tokevo/core/internal/handlers/routing/claudepooladmin"
	"tokevo/core/internal/handlers/routing/computers"
	"tokevo/core/internal/handlers/usage/usage"
	"tokevo/core/internal/middleware"

	"github.com/gin-gonic/gin"
)

func (v1Route *V1Route) StartMCPActivityCleanup(ctx context.Context) {
	if v1Route.insightsMCP != nil {
		v1Route.insightsMCP.StartActivityCleanup(ctx)
	}
}

func (v1Route *V1Route) StartRealtime(ctx context.Context) {
	if v1Route.realtime != nil {
		go v1Route.realtime.Handler().Sweep(ctx)
	}
}

type V1Route struct {
	capacity    *trafficlimit.Service
	modelGate   *modelgate.Gate
	capture     *capture.Service
	prompts     *requestprompt.Service
	guardrail   *guardrail.Service
	model       *model.ModelRoute
	chat        *chat.ChatRoute
	image       *image.ImageRoute
	audio       *audio.Route
	realtime    *realtime.Route
	webSearch   *websearch.Route
	adminRoute  *admin.AdminRoute
	messages    *messages.MessagesRoute
	systemOne   *systemone.Route
	usage       *usage.UsageRoute
	generation  *generation.Route
	outcomes    *outcomes.Route
	response    *response.ResponseRoute
	media       *mediaroute.MediaRoute
	otlpIngest  *otlpingestroute.OTLPIngestRoute
	meBootstrap *mebootstrap.Route
	rbacAdmin   *rbacadmin.Route
	internalAPI *internalapi.Route
	insightsMCP *insightsmcp.Route
	computers   *computers.Handler
	registry    *prompts.Handler
	projects    *projects.Handler
	fusionSet   *domainmodel.VirtualModelService
	cfg         *config.Config
}

func NewV1Route(
	model *model.ModelRoute,
	chat *chat.ChatRoute,
	image *image.ImageRoute,
	audioRoute *audio.Route,
	realtimeRoute *realtime.Route,
	webSearchRoute *websearch.Route,
	adminRoute *admin.AdminRoute,
	messagesRoute *messages.MessagesRoute,
	systemOneRoute *systemone.Route,
	usageRoute *usage.UsageRoute,
	generationRoute *generation.Route,
	outcomesRoute *outcomes.Route,
	responseRoute *response.ResponseRoute,
	mediaRoute *mediaroute.MediaRoute,
	otlpIngestRoute *otlpingestroute.OTLPIngestRoute,
	meBootstrapRoute *mebootstrap.Route,
	rbacAdminRoute *rbacadmin.Route,
	internalAPIRoute *internalapi.Route,
	insightsMCPRoute *insightsmcp.Route,
	computerHandler *computers.Handler,
	promptHandler *prompts.Handler,
	projectHandler *projects.Handler,
	cfg *config.Config,
	capacity *trafficlimit.Service,
	modelGate *modelgate.Gate,
	captureService *capture.Service,
	guardrailService *guardrail.Service,
	requestPromptService *requestprompt.Service,
	virtualModels *domainmodel.VirtualModelService,
) *V1Route {
	if cfg != nil {
		modelGate = modelGate.WithRejectTTL(cfg.UnknownModelRejectTTL)
	}
	return &V1Route{
		capacity:    capacity,
		modelGate:   modelGate,
		capture:     captureService,
		prompts:     requestPromptService,
		guardrail:   guardrailService,
		model:       model,
		chat:        chat,
		image:       image,
		audio:       audioRoute,
		realtime:    realtimeRoute,
		webSearch:   webSearchRoute,
		adminRoute:  adminRoute,
		messages:    messagesRoute,
		systemOne:   systemOneRoute,
		usage:       usageRoute,
		generation:  generationRoute,
		outcomes:    outcomesRoute,
		response:    responseRoute,
		media:       mediaRoute,
		otlpIngest:  otlpIngestRoute,
		meBootstrap: meBootstrapRoute,
		rbacAdmin:   rbacAdminRoute,
		internalAPI: internalAPIRoute,
		insightsMCP: insightsMCPRoute,
		computers:   computerHandler,
		registry:    promptHandler,
		projects:    projectHandler,
		fusionSet:   virtualModels,
		cfg:         cfg,
	}
}

func (v1Route *V1Route) refusalRoutes() refusaldialect.Routes {
	if v1Route.cfg == nil {
		return refusaldialect.Routes{}
	}
	return refusaldialect.RoutesFrom(v1Route.cfg.InferenceDialectRefusals)
}

func (v1Route *V1Route) RegisterRouter(router gin.IRouter) {
	v1Router := router.Group("/v1")
	v1Router.Use(middlewares.AdmissionIdentityMark())
	v1Router.Use(refusaldialect.Middleware(v1Route.refusalRoutes()))
	v1Router.Use(fusion.New(v1Route.fusionSet, v1Route.textEngine()).Middleware())
	v1Route.useGuards(v1Router)

	v1Reg := contract.NewRegistrar(v1Router, nil, contract.ServiceCore, nil)
	metadataPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzAuthOnly,
		TargetAuthzKind: contract.AuthzAuthOnly,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	v1Reg.Register(http.MethodGet, "/version", metadataPolicy, GetVersion)
	v1Reg.Register(http.MethodGet, "/healthz", metadataPolicy, GetHealthz)
	v1Reg.Register(http.MethodGet, "/readyz", metadataPolicy, GetReadyz)

	v1Reg.Register(http.MethodGet, "/agent-pool/launch-auth", metadataPolicy, claudepooladmin.LegacyLaunchAuthStub)

	v1Route.adminRoute.RegisterRouter(v1Router)
	v1Route.model.RegisterRouter(v1Router)
	v1Route.chat.RegisterRouter(v1Router)
	v1Route.image.RegisterRouter(v1Router)
	if v1Route.audio != nil {
		v1Route.audio.RegisterRouter(v1Router)
	}
	if v1Route.realtime != nil {
		v1Route.realtime.RegisterRouter(v1Router)
	}
	if v1Route.webSearch != nil {
		v1Route.webSearch.RegisterRouter(v1Router)
	}
	v1Route.messages.RegisterRouter(v1Router)
	v1Route.systemOne.RegisterRouter(v1Router)
	v1Route.usage.RegisterRouter(v1Router)
	if v1Route.insightsMCP != nil {
		v1Route.insightsMCP.RegisterRouter(v1Router)
	}
	if v1Route.computers != nil {
		v1Route.computers.RegisterRouter(v1Router)
	}
	if v1Route.registry != nil {
		v1Route.registry.RegisterRouter(v1Router)
	}
	if v1Route.projects != nil {
		v1Route.projects.RegisterRouter(v1Router)
	}
	v1Route.generation.RegisterRouter(v1Router)
	v1Route.outcomes.RegisterRouter(v1Router)
	v1Route.response.RegisterRouter(v1Router)
	v1Route.media.RegisterRouter(v1Router)
	v1Route.meBootstrap.RegisterRouter(v1Router)

	if v1Route.internalAPI != nil {
		v1Route.internalAPI.RegisterRouter(v1Router)
	}
	if v1Route.rbacAdmin != nil {
		v1Route.rbacAdmin.RegisterAdminRouter(v1Router)
	}

}

func (v1Route *V1Route) useGuards(v1Router *gin.RouterGroup) {
	v1Router.Use(generationGuards(v1Route.modelGate, v1Route.capacity)...)
	v1Router.Use(capturehook.Middleware(v1Route.capture))
	v1Router.Use(guardrailhook.Middleware(v1Route.guardrail))
	v1Router.Use(requestprompthook.Middleware(v1Route.prompts))
	if v1Route.outcomes != nil {
		v1Router.Use(v1Route.outcomes.ValidateRun())
	}
}

func (v1Route *V1Route) textEngine() http.Handler {
	engine := gin.New()
	engine.Use(gin.Recovery(), middlewares.RequestID(), middlewares.RequireGatewayPrincipal(v1Route.issuer()))
	v1Router := engine.Group("/v1")
	v1Router.Use(refusaldialect.Middleware(v1Route.refusalRoutes()))
	v1Route.useGuards(v1Router)
	v1Route.chat.RegisterRouter(v1Router)
	v1Route.messages.RegisterRouter(v1Router)
	v1Route.response.RegisterRouter(v1Router)
	return engine
}

func (v1Route *V1Route) issuer() string {
	if v1Route.cfg == nil {
		return ""
	}
	return v1Route.cfg.JWTIssuer
}

func generationGuards(gate *modelgate.Gate, capacity *trafficlimit.Service) []gin.HandlerFunc {
	return []gin.HandlerFunc{gate.Middleware(), sessionroute.RepeatMiddleware(), trafficguard.Middleware(capacity)}
}

func (v1Route *V1Route) RegisterPublicRouter(router gin.IRouter) {
	v1Router := router.Group("/v1")
	if v1Route.outcomes != nil {
		v1Route.outcomes.RegisterPublicRouter(v1Router)
	}

	publicPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzNone,
		TargetAuthzKind: contract.AuthzNone,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}

	gwPublic := contract.NewRegistrar(v1Router, nil, contract.ServiceGateway, nil)
	gwPublic.Register(http.MethodGet, "/auth-config", publicPolicy, v1Route.GetAuthConfig)

	gwPublic.Register(http.MethodPost, "/auth/oidc/token", publicPolicy, v1Route.PostOIDCToken,
		middlewares.RateLimitMiddleware(100))

	v1Route.adminRoute.RegisterPublicRouter(v1Router)

	v1Route.otlpIngest.RegisterPublicRouter(v1Router)
}

// GetVersion godoc
// @Summary Get API build version
// @Description Returns the current build version of the API server and environment reload timestamp.
// @Tags Server API
// @Produce json
// @Success 200 {object} map[string]string "Version information including version number and environment reload timestamp"
// @Router /v1/version [get]
func GetVersion(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"version":         config.Version,
		"env_reloaded_at": config.GetEnvReloadedAt().Format("2006-01-02T15:04:05Z07:00"),
	})
}

// GetHealthz godoc
// @Summary Health check endpoint
// @Description Returns the health status of the API server. Used by orchestrators and monitoring systems.
// @Tags Server API
// @Produce json
// @Success 200 {object} map[string]string "Health status OK"
// @Router /v1/healthz [get]
func GetHealthz(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// GetReadyz godoc
// @Summary Readiness check endpoint
// @Description Returns the readiness status of the API server. Indicates if the service is ready to accept traffic.
// @Tags Server API
// @Produce json
// @Success 200 {object} map[string]string "Readiness status ready"
// @Router /v1/readyz [get]
func GetReadyz(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ready"})
}

// GetAuthConfig godoc
// @Summary Get frontend auth configuration
// @Description Returns OAuth/Keycloak configuration for the frontend. Allows a single frontend build to work across environments.
// @Tags Server API
// @Produce json
// @Success 200 {object} map[string]string "Auth configuration"
// @Router /v1/auth-config [get]
func (v1Route *V1Route) GetAuthConfig(c *gin.Context) {
	authMode := "oauth"
	if v1Route.cfg != nil && v1Route.cfg.PreviewAuthMode == "local" {
		authMode = "preview_local"
	}
	methods, command := v1Route.cfg.LoginMethods, v1Route.cfg.CLICommand
	if rt := config.Runtime(); rt != nil {
		methods, command = rt.LoginMethods, rt.CLICommand
	}
	if command == "" {
		command = config.DefaultCLICommand
	}
	if methods == nil {
		methods = []string{"google"}
	}
	buttons := make([]string, 0, len(methods))
	for _, m := range methods {
		if m == "google" || m == "microsoft" {
			buttons = append(buttons, m)
		}
	}
	authURL := strings.TrimRight(strings.TrimSpace(v1Route.cfg.KeycloakPublicURL), "/")
	if authURL == "" {
		authURL = v1Route.cfg.KeycloakBaseURL
	}
	c.JSON(http.StatusOK, gin.H{
		"auth_mode":          authMode,
		"auth_url":           authURL,
		"auth_realm":         v1Route.cfg.KeycloakRealm,
		"auth_client_id":     v1Route.cfg.KeycloakClientID,
		"oauth_redirect_uri": v1Route.cfg.OAuthRedirectURI,
		"login_methods":      buttons,
		"billing_enabled":    !v1Route.cfg.BillingUIDisabled,
		"cli_command":        command,
	})
}
