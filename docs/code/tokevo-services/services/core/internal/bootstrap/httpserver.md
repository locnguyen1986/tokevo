# tokevo-services/services/core/internal/bootstrap/httpserver

## http_server.go

### `placeholderHealthOK`

placeholder handlers — replaced at boot by the runtime via SetLivenessHandler / SetReadinessHandler.

### `HTTPServer`

HTTPServer is core's listener. Every request passes AcceptGatewayJWT, which answers 401 to one the gateway did not sign, before any route is considered.

### `HTTPServer.liveness`

liveness/readiness are atomic pointers swapped by the runtime at boot via SetLivenessHandler / SetReadinessHandler. The /healthz and /readyz routes deref the current pointer per request; gateway and core wire mode-specific probes.

### `HTTPServer.SetLivenessHandler`

SetLivenessHandler replaces the placeholder /healthz handler. The runtime calls this once at boot with a mode-specific implementation (gateway: never depends on peer; core: db-ping with 100ms deadline).

### `HTTPServer.SetReadinessHandler`

SetReadinessHandler replaces the placeholder /readyz handler. Gateway: 503 when core's /healthz is unreachable (5s cache). Core: 503 when db is unreachable or migrations are pending.

### `HTTPServer.bindSwagger`

bindSwagger mounts the canonical swagger UI at /api/swagger/\*any and the legacy compatibility alias at /swagger/\*any. The design marks the swagger surface gateway-owned.

- `if c.Param("any") == "/doc.json" {`: If requesting doc.json, serve the combined version
- `ginSwagger.WrapHandler(swaggerFiles.Handler)(c)`: Otherwise serve from swagger assets

### `NewHttpServer`

- `_rbacMirrorWired infrastructure.RBACMirrorWired,`: _rbacMirrorWired forces Wire DI to instantiate the side-effect provider that hooks org / team mutation paths to rbac.Service. Without this the provider is pruned as unused and the centralized rbac_assignments table drifts on every legacy write. Param is unused at runtime — its value (a zero-size marker struct) is uninteresting; the existence of the dependency is the point.
- `_orgLifecycleWired billing.OrgLifecycleWiring,`: _orgLifecycleWired forces Wire to instantiate the provider that attaches the billing lifecycle emitter to the organization service. Same reason as above: that provider's whole job is a side effect, so without a consumed value it is pruned, the billing outbox stays empty forever, and nothing fails to say so.
- `if cfg != nil && cfg.AuthServiceURL != "" && cfg.AuthServiceToken != "" {`: Repoint the internal/invited gate at the auth service when the split is wired (same URL+token pair the system-key minter uses). Auth owns the canonical tokevo_auth.invite_requests table; the injected GORM checker reads core's legacy tokevo_core.invite_requests, which no longer receives approvals — reading it locked out every externally-invited user. Falls back to the GORM checker for non-split/local runs where auth isn't configured.
- `server.engine.Use(middleware.ExtractTraceparent())`: Plan §4.1: extract inbound W3C traceparent/baggage from headers into the request context BEFORE any other middleware runs, so the trace the gateway started continues here. No-op when the request carries no traceparent.
- `server.engine.Use(otelgin.Middleware("tokevo-core"))`: Inbound server span per request. Mounted AFTER ExtractTraceparent so the span parents off the propagated remote trace (gateway → core stays one trace), and before the auth/business middleware so their work nests under it. Non-recording no-op when OTEL_ENABLED is off.
- `server.engine.Use(middleware.InferenceAdmissionClock())`: Inference admission clock: handler entry for tokevo_inference_admission_stage_seconds. Before the inbound JWT check and the auth chain so their cost is the identity stage; a no-op map write skipped on every non-generation route.
- `server.engine.Use(middleware.StripAuthzHeaders())`: Strip auth-bearing client-supplied headers BEFORE any auth middleware runs. Removes the X-Tokevo-Authz-\* family (gateway → core auth contract), X-Forwarded-{User,Email,Groups} (reverse-proxy spoofing), and the legacy identity headers (X-Auth-Method, X-Principal-\*, X-User-\*, X-Scopes). Bare X-Tokevo-\* application headers (Dispatch-Source, Event, TaskId, ...) pass through untouched.
- `healthReg := contract.NewRegistrar(server.engine, server.engine, contract.ServiceGateway, nil)`: Root health probes — gateway-owned. Public, unauthed.

  /healthz and /readyz start as placeholder handlers (always 200) and are SWAPPED at boot by the runtime via SetLivenessHandler / SetReadinessHandler so the gateway can wire core-reachability and core can wire DB-ping + migrations checks.
- `healthReg.Register(http.MethodGet, "/healthcheck", healthPolicy, func(c *gin.Context) {`: Legacy probe alias kept for back-compat with older orchestrators.

### `HTTPServer.MountGatewayInboundMiddleware`

MountGatewayInboundMiddleware appends middleware to the public engine, after the ones NewHttpServer installed and before the routes Run mounts. The runtime mounts AcceptGatewayJWT here.

### `HTTPServer.Run`

Run serves until ctx is cancelled, then drains in-flight requests.

It TAKES A CONTEXT, and that is the whole of the graceful-shutdown story on this side. `gw.Run(addr)` blocks forever with no `*http.Server` to shut down, so a SIGTERM that cancelled the application context still left this goroutine running — and because `Application.Start` waits on an errgroup, Start never unwound, so no job's Stop() was ever called. The billing pass was terminated mid-step by the OS rather than cancelled, which is exactly what this branch's shutdown work claims to have fixed.

Mirrors ee/services/billing/internal/http/server.go's `serve`, including the ErrServerClosed exemption and a bounded drain on a background context — the cancelled one cannot time-box its own drain.

### `httpShutdownGrace`

httpShutdownGrace bounds the drain. Long enough for an in-flight completion to finish, short enough that a pod's termination grace period is not spent here.

### `HTTPServer.mountRoutes`

mountRoutes wires every route family onto the public engine.

- `root := httpServer.engine.Group("/")`: Public routes (no auth required)
- `protected := httpServer.engine.Group("/")`: Protected routes (auth middleware applied) Note: CORS is already applied globally, no need to duplicate here
- `if httpServer.inviteChecker != nil {`: Enforce internal/invited email access on all protected routes
- `httpServer.v1Route.RegisterRouter(protected)`: Register v1 routes (with auth middleware)

## swagger_handler.go

### `ServeCombinedSwagger`

ServeCombinedSwagger serves the combined swagger JSON if it exists, otherwise falls back to regular swagger

- `combinedPath := filepath.Join(".", "docs", "swagger", "swagger-combined.json")`: Check if combined swagger exists
- `data, err := ioutil.ReadFile(combinedPath)`: Combined swagger exists, serve it
- `docPath := filepath.Join(".", "docs", "swagger", "swagger.json")`: Fall back to regular doc.json
