package httpserver

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"

	"tokevo/contract"
	"tokevo/contract/serviceruntime"
	v1 "tokevo/core/internal/bootstrap/httpserver/routes/v1"
	"tokevo/core/internal/config"
	mediahandler "tokevo/core/internal/handlers/inference/media"
	"tokevo/core/internal/handlers/insights/insightsmcp"
	infrastructure "tokevo/core/internal/infra"
	infraauth "tokevo/core/internal/infra/auth"
	"tokevo/core/internal/infra/billing"
	middleware "tokevo/core/internal/middleware"

	_ "tokevo/core/swagger"
)

// placeholder handlers — replaced at boot by the runtime via
// SetLivenessHandler / SetReadinessHandler.
var (
	placeholderHealthOK = func() *http.HandlerFunc {
		h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
		})
		return &h
	}()
	placeholderHealthReady = func() *http.HandlerFunc {
		h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ready"}`))
		})
		return &h
	}()
)

// HTTPServer is core's listener. Every request passes AcceptGatewayJWT, which
// answers 401 to one the gateway did not sign, before any route is considered.
type HTTPServer struct {
	engine        *gin.Engine
	infra         *infrastructure.Infrastructure
	v1Route       *v1.V1Route
	config        *config.Config
	mediaHandler  *mediahandler.MediaHandler
	inviteChecker middleware.InviteChecker

	// liveness/readiness are atomic pointers swapped by the runtime at
	// boot via SetLivenessHandler / SetReadinessHandler. The /healthz
	// and /readyz routes deref the current pointer per request; gateway and core wire mode-specific probes.
	liveness  atomic.Pointer[http.HandlerFunc]
	readiness atomic.Pointer[http.HandlerFunc]
}

// SetLivenessHandler replaces the placeholder /healthz handler. The
// runtime calls this once at boot with a mode-specific implementation
// (gateway: never depends on peer; core: db-ping with 100ms deadline).
func (s *HTTPServer) SetLivenessHandler(h http.HandlerFunc) {
	if h == nil {
		return
	}
	s.liveness.Store(&h)
}

// SetReadinessHandler replaces the placeholder /readyz handler.
// Gateway: 503 when core's /healthz is unreachable (5s cache).
// Core: 503 when db is unreachable or migrations are pending.
func (s *HTTPServer) SetReadinessHandler(h http.HandlerFunc) {
	if h == nil {
		return
	}
	s.readiness.Store(&h)
}

// bindSwagger mounts the canonical swagger UI at /api/swagger/*any and
// the legacy compatibility alias at /swagger/*any.
// The design marks the swagger surface gateway-owned.
func (s *HTTPServer) bindSwagger() {
	reg := contract.NewRegistrar(s.engine, s.engine, contract.ServiceGateway, nil)
	policy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzNone,
		TargetAuthzKind: contract.AuthzNone,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	handler := func(c *gin.Context) {
		if any := c.Param("any"); any == "" || any == "/" {
			c.Redirect(http.StatusTemporaryRedirect, strings.TrimRight(c.Request.URL.Path, "/")+"/index.html")
			return
		}
		// If requesting doc.json, serve the combined version
		if c.Param("any") == "/doc.json" {
			ServeCombinedSwagger()(c)
			return
		}
		// Otherwise serve from swagger assets
		ginSwagger.WrapHandler(swaggerFiles.Handler)(c)
	}
	redirectHandler := func(c *gin.Context) {
		c.Redirect(http.StatusTemporaryRedirect, strings.TrimRight(c.Request.URL.Path, "/")+"/index.html")
	}
	reg.Register(http.MethodGet, "/api/swagger", policy, redirectHandler)
	reg.Register(http.MethodGet, "/api/swagger/*any", policy, handler)
	reg.Register(http.MethodGet, "/swagger", policy, redirectHandler)
	reg.Register(http.MethodGet, "/swagger/*any", policy, handler)
}

func NewHttpServer(
	v1Route *v1.V1Route,
	infra *infrastructure.Infrastructure,
	cfg *config.Config,
	mHandler *mediahandler.MediaHandler,
	inviteChecker middleware.InviteChecker,
	// _rbacMirrorWired forces Wire DI to instantiate the side-effect
	// provider that hooks org / team mutation paths to rbac.Service.
	// Without this the provider is pruned as unused and the centralized
	// rbac_assignments table drifts on every legacy write. Param is
	// unused at runtime — its value (a zero-size marker struct) is
	// uninteresting; the existence of the dependency is the point.
	_rbacMirrorWired infrastructure.RBACMirrorWired,
	// _orgLifecycleWired forces Wire to instantiate the provider that attaches
	// the billing lifecycle emitter to the organization service. Same reason as
	// above: that provider's whole job is a side effect, so without a consumed
	// value it is pruned, the billing outbox stays empty forever, and nothing
	// fails to say so.
	_orgLifecycleWired billing.OrgLifecycleWiring,
) *HTTPServer {
	gin.SetMode(gin.ReleaseMode)
	server := HTTPServer{
		engine:        gin.New(),
		infra:         infra,
		v1Route:       v1Route,
		config:        cfg,
		mediaHandler:  mHandler,
		inviteChecker: inviteChecker,
	}
	// Repoint the internal/invited gate at the auth service when the split
	// is wired (same URL+token pair the system-key minter uses). Auth owns
	// the canonical tokevo_auth.invite_requests table; the injected GORM
	// checker reads core's legacy tokevo_core.invite_requests, which no
	// longer receives approvals — reading it locked out every
	// externally-invited user. Falls back to the GORM checker for
	// non-split/local runs where auth isn't configured.
	if cfg != nil && cfg.AuthServiceURL != "" && cfg.AuthServiceToken != "" {
		server.inviteChecker = infraauth.NewInviteChecker(cfg.AuthServiceURL, cfg.AuthServiceToken)
		log.Info().Str("auth_url", cfg.AuthServiceURL).
			Msg("internal/invited gate: using auth service as canonical invite source")
	}
	// Plan §4.1: extract inbound W3C traceparent/baggage from headers
	// into the request context BEFORE any other middleware runs, so the
	// trace the gateway started continues here. No-op when the request carries no traceparent.
	server.engine.Use(middleware.ExtractTraceparent())

	// Inbound server span per request. Mounted AFTER
	// ExtractTraceparent so the span parents off the propagated remote
	// trace (gateway → core stays one trace), and before the auth/business
	// middleware so their work nests under it. Non-recording no-op when
	// OTEL_ENABLED is off.
	server.engine.Use(otelgin.Middleware("tokevo-core"))

	// Inference admission clock: handler entry for
	// tokevo_inference_admission_stage_seconds. Before the inbound JWT
	// check and the auth chain so their cost is the identity stage; a
	// no-op map write skipped on every non-generation route.
	server.engine.Use(middleware.InferenceAdmissionClock())

	server.engine.Use(middleware.RequestID())
	server.engine.Use(insightsmcp.HTTPObservability())
	server.engine.Use(middleware.LoggingMiddleware(infra.Logger))
	server.engine.Use(middleware.CORSMiddlewareWithConfig(cfg.CORSExtraOrigins))

	// Strip auth-bearing client-supplied
	// headers BEFORE any auth middleware runs. Removes the
	// X-Tokevo-Authz-* family (gateway → core auth contract),
	// X-Forwarded-{User,Email,Groups} (reverse-proxy spoofing),
	// and the legacy identity headers (X-Auth-Method, X-Principal-*,
	// X-User-*, X-Scopes). Bare X-Tokevo-* application headers
	// (Dispatch-Source, Event, TaskId, ...) pass through untouched.
	server.engine.Use(middleware.StripAuthzHeaders())

	// Root health probes — gateway-owned. Public, unauthed.
	//
	// /healthz and /readyz start as placeholder handlers (always 200) and
	// are SWAPPED at boot by the runtime via SetLivenessHandler /
	// SetReadinessHandler so the gateway can wire core-reachability and
	// core can wire DB-ping + migrations checks.
	healthReg := contract.NewRegistrar(server.engine, server.engine, contract.ServiceGateway, nil)
	healthPolicy := contract.RoutePolicy{
		AuthzKind:       contract.AuthzNone,
		TargetAuthzKind: contract.AuthzNone,
		ScopeKind:       contract.ScopeNone,
		ScopeSource:     contract.ScopeNotApplicable,
	}
	server.liveness.Store(placeholderHealthOK)
	server.readiness.Store(placeholderHealthReady)
	healthReg.Register(http.MethodGet, "/healthz", healthPolicy, func(c *gin.Context) {
		h := server.liveness.Load()
		if h != nil {
			(*h)(c.Writer, c.Request)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	healthReg.Register(http.MethodGet, "/readyz", healthPolicy, func(c *gin.Context) {
		h := server.readiness.Load()
		if h != nil {
			(*h)(c.Writer, c.Request)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})
	// Legacy probe alias kept for back-compat with older orchestrators.
	healthReg.Register(http.MethodGet, "/healthcheck", healthPolicy, func(c *gin.Context) {
		c.JSON(200, "ok")
	})

	server.bindSwagger()
	return &server
}

// MountGatewayInboundMiddleware appends middleware to the public engine, after
// the ones NewHttpServer installed and before the routes Run mounts. The runtime
// mounts AcceptGatewayJWT here.
func (s *HTTPServer) MountGatewayInboundMiddleware(mw gin.HandlerFunc) {
	if mw == nil {
		return
	}
	s.engine.Use(mw)
}

// Run serves until ctx is cancelled, then drains in-flight requests.
//
// It TAKES A CONTEXT, and that is the whole of the graceful-shutdown story on
// this side. `gw.Run(addr)` blocks forever with no `*http.Server` to shut down,
// so a SIGTERM that cancelled the application context still left this goroutine
// running — and because `Application.Start` waits on an errgroup, Start never
// unwound, so no job's Stop() was ever called. The billing pass was terminated
// mid-step by the OS rather than cancelled, which is exactly what this branch's
// shutdown work claims to have fixed.
//
// Mirrors ee/services/billing/internal/http/server.go's `serve`, including the
// ErrServerClosed exemption and a bounded drain on a background context — the
// cancelled one cannot time-box its own drain.
func (httpServer *HTTPServer) Run(ctx context.Context) error {
	if httpServer.v1Route != nil {
		httpServer.v1Route.StartMCPActivityCleanup(ctx)
		httpServer.v1Route.StartRealtime(ctx)
	}
	httpServer.mountRoutes()

	srv := &http.Server{
		Addr:              serviceruntime.ListenAddr(httpServer.config.HTTPPort),
		Handler:           httpServer.engine,
		ReadHeaderTimeout: 30 * time.Second,
	}
	errs := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
			return
		}
		errs <- nil
	}()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	sctx, scancel := context.WithTimeout(context.Background(), httpShutdownGrace)
	defer scancel()
	if err := srv.Shutdown(sctx); err != nil {
		return err
	}
	return <-errs
}

// httpShutdownGrace bounds the drain. Long enough for an in-flight completion to
// finish, short enough that a pod's termination grace period is not spent here.
const httpShutdownGrace = 25 * time.Second

// mountRoutes wires every route family onto the public engine.
func (httpServer *HTTPServer) mountRoutes() {
	// Public routes (no auth required)
	root := httpServer.engine.Group("/")

	// Protected routes (auth middleware applied)
	// Note: CORS is already applied globally, no need to duplicate here
	protected := httpServer.engine.Group("/")
	protected.Use(
		middleware.RequireGatewayPrincipal(httpServer.config.JWTIssuer),
	)

	// Enforce internal/invited email access on all protected routes
	if httpServer.inviteChecker != nil {
		log.Info().Msg("Enforcing internal/invited email access control on all protected routes")
		protected.Use(
			middleware.RequireInternalOrInvited(httpServer.inviteChecker),
		)
	}

	{
		// Register v1 routes (with auth middleware)
		httpServer.v1Route.RegisterRouter(protected)
		httpServer.v1Route.RegisterPublicRouter(root)
	}
}
