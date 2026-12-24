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

type HTTPServer struct {
	engine        *gin.Engine
	infra         *infrastructure.Infrastructure
	v1Route       *v1.V1Route
	config        *config.Config
	mediaHandler  *mediahandler.MediaHandler
	inviteChecker middleware.InviteChecker

	liveness  atomic.Pointer[http.HandlerFunc]
	readiness atomic.Pointer[http.HandlerFunc]
}

func (s *HTTPServer) SetLivenessHandler(h http.HandlerFunc) {
	if h == nil {
		return
	}
	s.liveness.Store(&h)
}

func (s *HTTPServer) SetReadinessHandler(h http.HandlerFunc) {
	if h == nil {
		return
	}
	s.readiness.Store(&h)
}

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
		if c.Param("any") == "/doc.json" {
			ServeCombinedSwagger()(c)
			return
		}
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
	_rbacMirrorWired infrastructure.RBACMirrorWired,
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
	if cfg != nil && cfg.AuthServiceURL != "" && cfg.AuthServiceToken != "" {
		server.inviteChecker = infraauth.NewInviteChecker(cfg.AuthServiceURL, cfg.AuthServiceToken)
		log.Info().Str("auth_url", cfg.AuthServiceURL).
			Msg("internal/invited gate: using auth service as canonical invite source")
	}
	server.engine.Use(middleware.ExtractTraceparent())

	server.engine.Use(otelgin.Middleware("tokevo-core"))

	server.engine.Use(middleware.InferenceAdmissionClock())

	server.engine.Use(middleware.RequestID())
	server.engine.Use(insightsmcp.HTTPObservability())
	server.engine.Use(middleware.LoggingMiddleware(infra.Logger))
	server.engine.Use(middleware.CORSMiddlewareWithConfig(cfg.CORSExtraOrigins))

	server.engine.Use(middleware.StripAuthzHeaders())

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
	healthReg.Register(http.MethodGet, "/healthcheck", healthPolicy, func(c *gin.Context) {
		c.JSON(200, "ok")
	})

	server.bindSwagger()
	return &server
}

func (s *HTTPServer) MountGatewayInboundMiddleware(mw gin.HandlerFunc) {
	if mw == nil {
		return
	}
	s.engine.Use(mw)
}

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

const httpShutdownGrace = 25 * time.Second

func (httpServer *HTTPServer) mountRoutes() {
	root := httpServer.engine.Group("/")

	protected := httpServer.engine.Group("/")
	protected.Use(
		middleware.RequireGatewayPrincipal(httpServer.config.JWTIssuer),
	)

	if httpServer.inviteChecker != nil {
		log.Info().Msg("Enforcing internal/invited email access control on all protected routes")
		protected.Use(
			middleware.RequireInternalOrInvited(httpServer.inviteChecker),
		)
	}

	{
		httpServer.v1Route.RegisterRouter(protected)
		httpServer.v1Route.RegisterPublicRouter(root)
	}
}
