package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/contract/agentattr"
	pkgdelegation "tokevo/contract/authz/delegation"
	"tokevo/contract/billingcontract"
	"tokevo/contract/capturecap"
	"tokevo/contract/insightsaccess"
	"tokevo/contract/mcpobserve"
	"tokevo/contract/serviceruntime"
	"tokevo/gateway/internal/delegation"
)

const ServiceName = "tokevo-gateway"

func Run() {
	cfg := LoadConfig().normalize()
	serviceruntime.InitOTel(ServiceName)
	stopProfiler := serviceruntime.StartPyroscope(ServiceName)
	defer stopProfiler()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	shutdownTracing := serviceruntime.StartTracing(ctx, ServiceName)
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer scancel()
		_ = shutdownTracing(sctx)
	}()
	serviceruntime.StartMetricsListener(ctx, ServiceName, cfg.MetricsPort)

	minter, jwks, keyMaterial, err := delegation.NewMinterAndJWKSWithOptions(delegation.Options{
		RequirePersistent: cfg.RequirePersistentKey,
	})
	if err != nil {
		log.Fatal().Err(err).Msg("load gateway delegation key")
	}
	registerMetrics()
	if keyMaterial.Ephemeral {
		metricEphemeralKey.Set(1)
	} else {
		metricEphemeralKey.Set(0)
	}
	router, plane, err := newRouterWithPlane(cfg, minter, jwks)
	if err != nil {
		log.Fatal().Err(err).Msg("build gateway router")
	}
	log.Info().
		Int("http_port", cfg.HTTPPort).
		Int("metrics_port", cfg.MetricsPort).
		Str("core_url", cfg.CoreURL).
		Str("auth_url", cfg.AuthURL).
		Str("billing_url", cfg.BillingURL).
		Str("ratelimit_mode", string(cfg.RateLimitMode)).
		Dur("read_header_timeout", cfg.ReadHeaderTimeout).
		Dur("shutdown_grace", cfg.ShutdownGrace).
		Msg("tokevo-gateway starting")

	listening := func() {
		startRuntimeConfigPoller(ctx, cfg, minter, plane)
		startEnvironmentReporter(ctx, cfg, minter)
	}
	if err := serve(ctx, cfg, router, listening); err != nil {
		log.Fatal().Err(err).Msg("tokevo-gateway stopped")
	}
	log.Info().Msg("tokevo-gateway stopped cleanly")
}

func serve(ctx context.Context, cfg Config, handler http.Handler, listening func()) error {
	srv := &http.Server{
		Addr:              serviceruntime.ListenAddr(cfg.HTTPPort),
		Handler:           handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(signals)

	var lc net.ListenConfig
	listener, err := lc.Listen(ctx, "tcp", srv.Addr)
	if err != nil {
		return err
	}
	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()
	if listening != nil {
		listening()
	}

	select {
	case err := <-errCh:
		return err
	case sig := <-signals:
		log.Info().Str("signal", sig.String()).Msg("shutdown signal received; draining")
	case <-ctx.Done():
		log.Info().Msg("context cancelled; draining")
	}

	markNotReady()
	if cfg.ShutdownDrainDelay > 0 {
		timer := time.NewTimer(cfg.ShutdownDrainDelay)
		<-timer.C
		timer.Stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownGrace)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Warn().Err(err).Msg("graceful shutdown exceeded grace window; forcing close")
		return srv.Close()
	}
	return nil
}

var draining atomic.Bool

func markNotReady() { draining.Store(true) }

func NewRouter(cfg Config, minter *delegation.Minter, jwks *delegation.JWKS) (*gin.Engine, error) {
	router, _, err := newRouterWithPlane(cfg, minter, jwks)
	return router, err
}

func newRouterWithPlane(cfg Config, minter *delegation.Minter, jwks *delegation.JWKS) (*gin.Engine, *trafficPlane, error) {
	if cfg.MCPPublicURL != "" {
		parsed, err := url.Parse(cfg.MCPPublicURL)
		if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Path != "" ||
			(parsed.Scheme != "https" && (parsed.Scheme != "http" || (parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "localhost" && parsed.Hostname() != "::1"))) {
			return nil, nil, errors.New("MCP requires a valid public gateway origin")
		}
	}
	if minter == nil {
		return nil, nil, errors.New("gateway minter is required")
	}
	if jwks == nil {
		return nil, nil, errors.New("gateway JWKS is required")
	}
	cfg = cfg.normalize()
	if len(cfg.Issues) > 0 {
		return nil, nil, fmt.Errorf("gateway configuration: %s", strings.Join(cfg.Issues, "; "))
	}
	registerMetrics()

	router := serviceruntime.NewRouter(ServiceName)
	serviceruntime.RegisterMetrics(mcpMonitoring.Collectors()...)
	router.Use(mcpMonitoring.HTTP())

	limiter := newRateLimiter(cfg.RateLimitMaxKeys, cfg.RateLimitFailOpen)
	plane := newTrafficPlane(cfg, limiter, newConcurrencyLimiter(cfg))
	router.Use(credentialRouteCacheHeaders())
	router.Use(corsMiddlewareWithMode(cfg.AllowedOrigins, cfg.CORSStrict))
	trustedProxies, err := newClientIPResolver(cfg.TrustedProxies, "GATEWAY_TRUSTED_PROXIES")
	if err != nil {
		return nil, nil, err
	}
	ipGate, err := ipAccessControl(cfg.IPAllow, cfg.IPDeny)
	if err != nil {
		return nil, nil, err
	}
	router.Use(resolveClientIP(trustedProxies))
	router.Use(ipGate)
	router.Use(securityHeaders(cfg))
	router.Use(stripSpoofableIngressHeaders())
	router.Use(observeRequests())
	router.Use(limitConcurrency(plane.concurrency))
	router.Use(edgeRateLimit(plane, limiter))
	router.Use(limitRequestBody(cfg))

	setScopePeekLimit(cfg.ScopePeekBytes)

	ready, err := readinessCheck(cfg)
	if err != nil {
		return nil, nil, err
	}
	serviceruntime.MountHealth(router, ServiceName, ready)
	router.GET("/healthcheck", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "service": ServiceName})
	})
	router.GET("/.well-known/tokevo-authz-jwks.json", jwks.Handler())

	authProxy, err := serviceProxy(cfg, cfg.AuthURL, "auth")
	if err != nil {
		return nil, nil, err
	}
	coreProxy, err := newCoreProxy(cfg, minter)
	if err != nil {
		return nil, nil, err
	}
	coreProxy.limiter = limiter
	coreProxy.settings = plane
	coreProxy.keys = jwks

	mount(router, "/api/auth", authProxy)
	mount(router, "/auth", authProxy)
	mount(router, "/.well-known/oauth-authorization-server", authProxy)
	mount(router, "/.well-known/oauth-protected-resource/v1/mcp", authProxy)
	mount(router, "/v1/me/identity", authProxy)
	mount(router, "/v1/me/organizations", authProxy)
	mount(router, "/v1/me/active-organization", authProxy)

	if strings.TrimSpace(cfg.BillingURL) != "" {
		billingProxy, err := newBillingProxy(cfg.BillingURL, coreProxy)
		if err != nil {
			return nil, nil, err
		}
		mount(router, "/v1/billing", billingProxy)
	}

	mount(router, "/swagger", coreProxy.handler(""))
	mount(router, "/api/swagger", coreProxy.handler(""))
	mount(router, "/api/core", coreProxy.handler("/api/core"))
	router.NoRoute(coreProxy.handler(""))
	return router, plane, nil
}

func newBillingProxy(billingURL string, core *coreProxy) (gin.HandlerFunc, error) {
	inner, err := serviceProxy(core.cfg, billingURL, "billing")
	if err != nil {
		return nil, fmt.Errorf("invalid TOKEVO_BILLING_URL %q: %w", billingURL, err)
	}
	return wrapServiceProxy(
		contract.ServiceBilling,
		core.authz,
		inner,
		core.mintForward(contract.AudienceBilling, contract.PurposeBillingAccess),
	), nil
}

func serviceProxy(cfg Config, targetURL, targetName string) (gin.HandlerFunc, error) {
	proxy, err := serviceruntime.NewReverseProxy(serviceruntime.ProxyOptions{
		TargetURL:      targetURL,
		TargetName:     targetName,
		ModifyResponse: stripUpstreamHeaders,
		Transport:      newResilientTransport(newClassAwareTransport(cfg), targetName, cfg),
		ErrorHandler:   upstreamErrorResponder(targetName),
	})
	if err != nil {
		return nil, err
	}
	return func(c *gin.Context) {
		if targetName == "auth" {
			c.Request.Header.Set("X-Forwarded-For", callerIP(c))
			c.Request.Header.Del("X-Real-IP")
			c.Request.Header.Del("Forwarded")
		}
		proxy(c)
	}, nil
}

func upstreamErrorResponder(service string) func(http.ResponseWriter, *http.Request, error) {
	return func(w http.ResponseWriter, r *http.Request, err error) {
		reason := classifyUpstreamError(err)
		if bodyDeadlineFired(r) && (reason == "canceled" || errors.Is(err, errRequestBodyDeadline)) {
			reason = "body_deadline"
		}
		if reason == "body_deadline" {
			metricUpstreamErrors.WithLabelValues(service, reason).Inc()
		}
		if reason == "canceled" {
			markClientClosed(w)
			log.Debug().Str("path", r.URL.Path).Str("service", service).Msg("proxy: client disconnected")
			return
		}
		status, message := upstreamErrorStatus(reason)
		log.Error().
			Err(err).
			Str("method", r.Method).
			Str("path", r.URL.Path).
			Str("service", service).
			Str("reason", reason).
			Int("status", status).
			Msg("proxy error")
		if status == http.StatusServiceUnavailable {
			w.Header().Set("Retry-After", "1")
		}
		http.Error(w, message, status)
	}
}

func mount(router *gin.Engine, prefix string, handler gin.HandlerFunc) {
	serviceruntime.MountProxy(router, prefix, handler)
}

type coreProxy struct {
	upstream *url.URL
	authURL  string
	minter   *delegation.Minter
	authz    *authorizationClient
	proxy    *httputil.ReverseProxy
	cfg      Config
	limiter  *rateLimiter
	settings trafficSource

	authClient *http.Client

	keys pkgdelegation.KeyResolver
}

func newCoreProxy(cfg Config, minter *delegation.Minter) (*coreProxy, error) {
	coreURL, authURL := cfg.CoreURL, cfg.AuthURL
	upstream, err := url.Parse(coreURL)
	if err != nil || upstream.Scheme == "" || upstream.Host == "" {
		return nil, fmt.Errorf("invalid TOKEVO_CORE_URL %q", coreURL)
	}
	authClient := newAuthHTTPClient(cfg)
	p := &coreProxy{
		upstream:   upstream,
		authURL:    strings.TrimRight(authURL, "/"),
		minter:     minter,
		authz:      newAuthorizationClient(authURL, authClient),
		cfg:        cfg,
		settings:   cfg,
		authClient: authClient,
	}
	transport := newClassAwareTransport(cfg)
	p.proxy = &httputil.ReverseProxy{
		Transport:      newResilientTransport(transport, "core", cfg),
		FlushInterval:  -1,
		Director:       p.director, //nolint:staticcheck // SA1019: Rewrite alters hop-by-hop and X-Forwarded-* handling; the raw-forwarding contract keeps Director
		ModifyResponse: stripUpstreamHeaders,
		ErrorHandler:   p.errorHandler,
	}
	return p, nil
}

func stripSpoofableIngressHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Header.Del(contract.ActingOrganizationHeader)
		c.Request.Header.Del(realtimeEphemeralHeader)
		c.Next()
	}
}

func stripUpstreamHeaders(resp *http.Response) error {
	if resp == nil {
		return nil
	}
	for _, h := range []string{
		"Access-Control-Allow-Origin",
		"Access-Control-Allow-Methods",
		"Access-Control-Allow-Headers",
		"Access-Control-Allow-Credentials",
		"Access-Control-Expose-Headers",
		"Access-Control-Max-Age",
		contract.ActingOrganizationHeader,
	} {
		resp.Header.Del(h)
	}
	for _, h := range contract.LegacyIdentityHeaders() {
		resp.Header.Del(h)
	}
	for h := range resp.Header {
		if strings.HasPrefix(http.CanonicalHeaderKey(h), internalAuthzHeaderPrefix) {
			resp.Header.Del(h)
		}
	}
	return nil
}

const internalAuthzHeaderPrefix = "X-Tokevo-Authz-"

func (p *coreProxy) handler(stripPrefix string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodOptions {
			c.Status(http.StatusNoContent)
			return
		}
		if isOTLPIngestPath(c.Request.Method, c.Request.URL.Path) {
			if !ingestRateLimit(c, p.settings, p.limiter) {
				return
			}
			c.Request.Header.Set("X-Forwarded-For", callerIP(c))
			c.Request = withRouteClass(c.Request, classIngest)
			p.proxy.ServeHTTP(c.Writer, c.Request)
			return
		}

		class := classForContext(c)
		if p.serveRealtimeToken(c, class) {
			return
		}
		if c.Request.URL.Path == insightsaccess.Endpoint {
			c.Header("WWW-Authenticate", `Bearer resource_metadata="`+p.cfg.MCPPublicURL+`/.well-known/oauth-protected-resource/v1/mcp"`)
		}
		if !p.enforceUnmatchedPolicy(c) {
			return
		}
		if !hasCallerCredential(c.Request) && !isPublicCorePath(c.Request.Method, c.Request.URL.Path) {
			markCredentialRejected(c)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
			return
		}
		identity, ok, err := p.resolveIdentity(c.Request)
		if writeIdentityRefusal(c, err) {
			return
		}
		if err != nil {
			var idErr identityError
			if errors.As(err, &idErr) && idErr.CredentialRejected {
				markCredentialRejected(c)
				log.Warn().Err(err).Int("auth_status", idErr.StatusCode).
					Str("path", c.Request.URL.Path).Msg("gateway identity resolution rejected the credential")
				c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
				return
			}
			log.Warn().Err(err).Str("path", c.Request.URL.Path).Msg("gateway identity resolution unavailable")
			c.JSON(http.StatusBadGateway, gin.H{"error": "authorization unavailable"})
			return
		}
		markCredentialAccepted(c)
		if ok && identity.MCPGrant != nil {
			actorID, _ := strconv.ParseInt(identity.ID, 10, 64)
			mcpobserve.FromContext(c.Request.Context()).Identity(actorID, identity.MCPGrant.OrganizationID, identity.MCPGrant.ID)
		}
		if !principalRateLimit(c, p.settings, p.limiter, identity, ok) {
			return
		}
		notFound, admitted := checkNotFoundBudget(c, p.cfg, p.limiter, identity, ok, class)
		if !admitted {
			return
		}
		if !enforceKeyClass(c, identity, ok) {
			return
		}
		authzReq, authzResp, err := p.authorizeCoreRequest(c.Request)
		if err != nil {
			if errors.Is(err, errMissingAuthorizationScope) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "authorization scope required"})
				return
			}
			status := http.StatusBadGateway
			var authzErr authorizationError
			if errors.As(err, &authzErr) {
				status = authzErr.StatusCode
			}
			switch status {
			case http.StatusForbidden:
				c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
			case http.StatusUnauthorized:
				c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			default:
				log.Warn().Err(err).Str("path", c.Request.URL.Path).Msg("gateway authorization check failed")
				c.JSON(http.StatusBadGateway, gin.H{"error": "authorization unavailable"})
			}
			return
		}
		token, err := p.mintCoreToken(c.Request, identity, ok, authzReq, authzResp)
		if err != nil {
			metricDelegationMints.WithLabelValues(contract.AudienceCore, "error").Inc()
			log.Error().Err(err).Msg("mint core delegation token")
			c.JSON(http.StatusBadGateway, gin.H{"error": "delegation token unavailable"})
			return
		}
		metricDelegationMints.WithLabelValues(contract.AudienceCore, "ok").Inc()
		c.Request.Header.Set("Authorization", "Bearer "+token)
		c.Request.Header.Del("X-API-Key")
		c.Request.Header.Del("Cookie")
		stripCallerScopeHeaders(c.Request.Header)
		assertActingOrganization(c, mintedOrganizationID(identity, authzReq, authzResp))
		if stripPrefix == "/api/core" {
			c.Request.URL.Path = "/v1" + strings.TrimPrefix(c.Request.URL.Path, "/api/core")
			if c.Request.URL.Path == "/v1" {
				c.Request.URL.Path = "/v1/"
			}
		}
		c.Request = withRouteClass(c.Request, class)
		keepUpgradeOpen(c)
		p.proxy.ServeHTTP(c.Writer, c.Request)
		notFound.settle(c.Writer.Status())
	}
}

func (p *coreProxy) enforceUnmatchedPolicy(c *gin.Context) bool {
	if _, matched := matchRoutePolicy(c.Request.Method, coreAuthorizationPath(c.Request)); matched {
		return true
	}
	metricUnmatchedRoutes.Inc()
	switch p.cfg.PolicyUnmatched {
	case unmatchedDeny:
		log.Warn().
			Str("method", c.Request.Method).
			Str("path", c.Request.URL.Path).
			Msg("gateway refused request: no route policy matched")
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{
			"error": "not found",
			"code":  "no_route_policy",
		})
		return false
	case unmatchedWarn:
		log.Warn().
			Str("method", c.Request.Method).
			Str("path", c.Request.URL.Path).
			Msg("gateway route policy missing; forwarding as authenticated-only")
	case unmatchedAuthenticated:
	}
	return true
}

func (p *coreProxy) director(r *http.Request) {
	r.URL.Scheme = p.upstream.Scheme
	r.URL.Host = p.upstream.Host
	r.Host = p.upstream.Host
	r.Header.Del("Cookie")
	r.Header.Del("Set-Cookie")
}

func (p *coreProxy) errorHandler(w http.ResponseWriter, r *http.Request, err error) {
	reason := classifyUpstreamError(err)
	if bodyDeadlineFired(r) && (reason == "canceled" || errors.Is(err, errRequestBodyDeadline)) {
		reason = "body_deadline"
	}
	if reason == "body_deadline" {
		metricUpstreamErrors.WithLabelValues("core", reason).Inc()
	}
	if reason == "canceled" {
		markClientClosed(w)
		log.Debug().Str("path", r.URL.Path).Msg("core proxy: client disconnected")
		return
	}
	status, message := upstreamErrorStatus(reason)
	log.Error().
		Err(err).
		Str("method", r.Method).
		Str("path", r.URL.Path).
		Str("reason", reason).
		Int("status", status).
		Str("upstream_url", p.upstream.String()).
		Msg("core proxy error")
	if status == http.StatusServiceUnavailable {
		w.Header().Set("Retry-After", "1")
	}
	http.Error(w, message, status)
}

func (p *coreProxy) authHTTPClient() *http.Client {
	if p.authClient != nil {
		return p.authClient
	}
	return http.DefaultClient
}

type identityResponse struct {
	MCPGrant             *insightsaccess.Grant `json:"mcp_grant,omitempty"`
	EmailVerified        bool                  `json:"email_verified"`
	OnboardingEligible   bool                  `json:"onboarding_eligible"`
	TeamID               int64                 `json:"team_id"`
	ID                   string                `json:"id"`
	Email                string                `json:"email"`
	Subject              string                `json:"subject"`
	AuthMethod           string                `json:"auth_method"`
	Roles                []string              `json:"roles"`
	APIKeyID             string                `json:"api_key_id"`
	KeyClass             string                `json:"key_class"`
	BillingSubjectID     string                `json:"billing_subject_id"`
	OrganizationID       int64                 `json:"organization_id"`
	OrgID                int64                 `json:"org_id"`
	ActiveOrganizationID int64                 `json:"active_organization_id"`
	RBACVersion          int64                 `json:"rbac_version"`
	AgentType            string                `json:"agent_type"`
	AgentID              string                `json:"agent_id"`
	AgentRevision        int64                 `json:"agent_revision"`
	ServiceAccountID     string                `json:"service_account_id"`
	CaptureCap           string                `json:"capture_cap"`
	Name                 string                `json:"name"`
}

func (i identityResponse) serviceAccountID() string {
	if principalType(i.AuthMethod) != pkgdelegation.PrincipalAPIKey {
		return ""
	}
	return strings.TrimSpace(i.ServiceAccountID)
}

func (i identityResponse) captureCap() string {
	if i.serviceAccountID() == "" {
		return ""
	}
	return capturecap.FromClaim(i.CaptureCap).Claim()
}

func (i identityResponse) serviceAccountName() string {
	if i.serviceAccountID() == "" {
		return ""
	}
	name := strings.TrimSpace(i.Name)
	if !delegation.ValidServiceAccountName(name) {
		return ""
	}
	return name
}

func (i identityResponse) agentAttribution() (agentType, agentID string, revision int64) {
	if principalType(i.AuthMethod) != pkgdelegation.PrincipalAPIKey {
		return "", "", 0
	}
	id := strings.TrimSpace(i.AgentID)
	if !agentattr.ValidIdentity(id) || i.AgentRevision <= 0 {
		return "", "", 0
	}
	return string(agentattr.TypeOfIdentity(id)), id, i.AgentRevision
}

func (i identityResponse) billingSubjectID() string {
	return strings.TrimSpace(i.BillingSubjectID)
}

func (i identityResponse) credentialClass() string {
	if principalType(i.AuthMethod) != pkgdelegation.PrincipalAPIKey {
		return ""
	}
	return string(i.keyClass())
}

func (i identityResponse) keyClass() contract.KeyClass {
	return contract.KeyClass(strings.ToLower(strings.TrimSpace(i.KeyClass)))
}

func (i identityResponse) apiKeyID() string {
	if principalType(i.AuthMethod) != pkgdelegation.PrincipalAPIKey {
		return ""
	}
	id := strings.TrimSpace(i.APIKeyID)
	if id == "" {
		missingAPIKeyIDLogger.Warn().Str("principal", i.ID).
			Msg("api-key identity carried no api_key_id; per-key attribution unavailable (auth version skew?)")
	}
	return id
}

var missingAPIKeyIDLogger = log.Sample(&zerolog.BasicSampler{N: 100})

type identityError struct {
	StatusCode         int
	Message            string
	CredentialRejected bool
}

func (e identityError) Error() string { return e.Message }

func (p *coreProxy) resolveIdentity(r *http.Request) (identityResponse, bool, error) {
	if !hasCallerCredential(r) {
		return identityResponse{}, false, nil
	}
	ctx := r.Context()
	if timeout := p.cfg.AuthTimeout; timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	identityPath := "/api/auth/identity"
	if r.URL.Path == insightsaccess.Endpoint {
		identityPath = "/api/auth/mcp/identity"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.authURL+identityPath, nil)
	if err != nil {
		return identityResponse{}, false, identityError{Message: fmt.Sprintf("build auth identity request: %v", err)}
	}
	copyCredentialHeaders(req.Header, r.Header)
	forwardCallerIP(ctx, req.Header)
	if r.URL.Path == insightsaccess.Endpoint {
		if values, present := r.Header[http.CanonicalHeaderKey(insightsaccess.EmailHeader)]; present {
			req.Header[http.CanonicalHeaderKey(insightsaccess.EmailHeader)] = append([]string(nil), values...)
		}
		req.Header.Set(insightsaccess.ActForHeader, r.Header.Get(insightsaccess.ActForHeader))
	}
	req.URL.RawQuery = "include_onboarding=true"
	started := time.Now()
	resp, err := p.authHTTPClient().Do(req)
	metricIdentityDuration.Observe(time.Since(started).Seconds())
	if err != nil {
		metricIdentityResults.WithLabelValues("unavailable").Inc()
		return identityResponse{}, false, identityError{Message: fmt.Sprintf("call auth identity: %v", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if refusal, ok := decodeIdentityRefusal(resp); ok {
			metricIdentityResults.WithLabelValues("mirrored").Inc()
			return identityResponse{}, false, refusal
		}
		rejected := resp.StatusCode >= 400 && resp.StatusCode < 500
		if rejected {
			metricIdentityResults.WithLabelValues("rejected").Inc()
		} else {
			metricIdentityResults.WithLabelValues("unavailable").Inc()
		}
		return identityResponse{}, false, identityError{
			StatusCode:         resp.StatusCode,
			Message:            fmt.Sprintf("auth identity returned %d", resp.StatusCode),
			CredentialRejected: rejected,
		}
	}
	var identity identityResponse
	if err := json.NewDecoder(resp.Body).Decode(&identity); err != nil {
		metricIdentityResults.WithLabelValues("unavailable").Inc()
		return identityResponse{}, false, identityError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("decode auth identity response: %v", err),
		}
	}
	if r.URL.Path == insightsaccess.Endpoint {
		grant := identity.MCPGrant
		if (identity.AuthMethod != "mcp" && identity.AuthMethod != insightsaccess.AuthMethodService) || grant == nil || grant.ID == "" || grant.OrganizationID <= 0 || grant.OrganizationID != identity.OrganizationID || !insightsaccess.ValidScopes(grant.Scopes) || identity.ServiceAccountID != "" {
			return identityResponse{}, false, identityError{Message: "invalid MCP identity response"}
		}
		if identity.AuthMethod == insightsaccess.AuthMethodService {
			email := insightsaccess.NormalizeEmail(r.Header.Get(insightsaccess.EmailHeader))
			actFor := r.Header.Get(insightsaccess.ActForHeader)
			if !grant.ValidOwner() || (!grant.OrganizationOwned() && !delegation.ValidServiceAccountID(grant.ServiceAccountID)) || !insightsaccess.ValidServiceScopes(grant.Scopes) {
				return identityResponse{}, false, identityError{Message: "invalid MCP service identity response"}
			}
			switch {
			case email != "" && actFor != "":
				return identityResponse{}, false, identityError{Message: "invalid MCP service identity response"}
			case email == "" && actFor == "" && (!grant.Service() || identity.Email != "" || grant.ActingFor != "" || !slices.Equal(grant.Permissions, insightsaccess.ServicePermissions(grant.Scopes))):
				return identityResponse{}, false, identityError{Message: "invalid MCP service identity response"}
			case actFor != "" && (!grant.ActsFor(actFor) || insightsaccess.NormalizeEmail(identity.Email) != grant.OnBehalfOf || !identity.EmailVerified || !slices.Equal(grant.Permissions, insightsaccess.DelegatedPermissions(grant.Scopes, grant.Permissions))):
				return identityResponse{}, false, identityError{Message: "invalid MCP delegated identity response"}
			case email != "" && (grant.ActingFor != "" || !grant.NamedBy(email) || !grant.AliasConsistent() || insightsaccess.NormalizeEmail(identity.Email) != grant.OnBehalfOf || !identity.EmailVerified || !slices.Equal(grant.Permissions, insightsaccess.DelegatedPermissions(grant.Scopes, grant.Permissions))):
				return identityResponse{}, false, identityError{Message: "invalid MCP delegated identity response"}
			}
			if !delegation.ValidServiceAccountName(grant.ServiceAccountName) {
				grant.ServiceAccountName = ""
			}
			if !insightsaccess.ValidTokenName(grant.TokenName) {
				grant.TokenName = ""
			}
		} else if grant.Owner != "" || grant.TokenName != "" || grant.ServiceAccountID != "" || grant.ServiceAccountName != "" || grant.OnBehalfOf != "" || grant.RequestedAs != "" || grant.ActingFor != "" || grant.DelegationID != "" || r.Header.Get(insightsaccess.ActForHeader) != "" {
			return identityResponse{}, false, identityError{Message: "invalid MCP identity response"}
		} else if values, present := r.Header[http.CanonicalHeaderKey(insightsaccess.EmailHeader)]; present && (len(values) != 1 || insightsaccess.NormalizeEmail(values[0]) == "" || insightsaccess.NormalizeEmail(values[0]) != insightsaccess.NormalizeEmail(identity.Email)) {
			return identityResponse{}, false, identityRefusal{StatusCode: http.StatusForbidden, Code: "email_mismatch", Message: "caller email must match the authenticated account"}
		}
	} else if identity.MCPGrant != nil || identity.AuthMethod == "mcp" || identity.AuthMethod == insightsaccess.AuthMethodService {
		return identityResponse{}, false, identityError{StatusCode: http.StatusUnauthorized, Message: "MCP credentials are only valid on the MCP resource", CredentialRejected: true}
	}
	metricIdentityResults.WithLabelValues("ok").Inc()
	return identity, true, nil
}

type identityRefusal struct {
	StatusCode int
	Code       string
	Message    string
	RetryAfter string
}

func (e identityRefusal) Error() string {
	return fmt.Sprintf("auth identity refused: %d %s", e.StatusCode, e.Code)
}

var passthroughIdentityCodes = map[string]bool{
	"sso_required":                             true,
	"sso_domain_mismatch":                      true,
	"email_mismatch":                           true,
	"member_not_found":                         true,
	"delegation_required":                      true,
	"delegation_scope":                         true,
	"email_actor_disabled":                     true,
	"actor_conflict":                           true,
	"default_team_unavailable":                 true,
	"ip_not_allowed":                           true,
	billingcontract.CodeOrgProvisioningPending: true,
	billingcontract.CodeOrgProvisioningFailed:  true,
}

func decodeIdentityRefusal(resp *http.Response) (identityRefusal, bool) {
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<10)).Decode(&body); err != nil {
		return identityRefusal{}, false
	}
	if !passthroughIdentityCodes[body.Code] {
		return identityRefusal{}, false
	}
	return identityRefusal{
		StatusCode: resp.StatusCode,
		Code:       body.Code,
		Message:    body.Error,
		RetryAfter: resp.Header.Get("Retry-After"),
	}, true
}

func writeIdentityRefusal(c *gin.Context, err error) bool {
	var refusal identityRefusal
	if !errors.As(err, &refusal) {
		return false
	}
	if refusal.RetryAfter != "" {
		c.Header("Retry-After", refusal.RetryAfter)
	}
	message := refusal.Message
	if message == "" {
		message = "credential is not usable yet"
	}
	c.AbortWithStatusJSON(refusal.StatusCode, gin.H{"error": message, "code": refusal.Code})
	return true
}

func (p *coreProxy) authorizeCoreRequest(r *http.Request) (contract.AuthorizationCheckRequest, contract.AuthorizationCheckResponse, error) {
	scope := resolveRequestScope(r)
	req, err := coreAuthorizationRequest(r, scope)
	if err != nil {
		return req, contract.AuthorizationCheckResponse{}, err
	}
	if req.OrganizationID == 0 && req.Scope.Kind == contract.ScopeOrg {
		req.OrganizationID = req.Scope.ID
	}
	if strings.TrimSpace(req.Permission) == "" {
		return req, contract.AuthorizationCheckResponse{Allowed: true}, nil
	}
	resp, err := p.authz.Check(r.Context(), r.Header, req)
	if err != nil {
		return req, resp, err
	}
	return req, resp, nil
}

func (p *coreProxy) mintCoreToken(
	r *http.Request,
	identity identityResponse,
	ok bool,
	authzReq contract.AuthorizationCheckRequest,
	authzResp contract.AuthorizationCheckResponse,
) (string, error) {
	subject := "anonymous"
	pType := pkgdelegation.PrincipalService
	email := ""
	apiKeyID := ""
	credentialClass := ""
	billingSubject := ""
	agentType, agentID := "", ""
	agentRevision := int64(0)
	serviceAccountID := ""
	captureCap := ""
	serviceAccountName := ""
	snapshot := int64(0)
	if ok {
		subject = identity.ID
		if subject == "" {
			subject = identity.Subject
		}
		email = identity.Email
		pType = principalType(identity.AuthMethod)
		apiKeyID = identity.apiKeyID()
		credentialClass = identity.credentialClass()
		billingSubject = identity.billingSubjectID()
		agentType, agentID, agentRevision = identity.agentAttribution()
		serviceAccountID = identity.serviceAccountID()
		captureCap = identity.captureCap()
		serviceAccountName = identity.serviceAccountName()
		snapshot = identity.RBACVersion
	}
	scope := signedScope(authzReq, authzResp)
	orgID := mintedOrganizationID(identity, authzReq, authzResp)
	if snapshot == 0 {
		snapshot = authzResp.SnapshotVersion
	}

	requestID := r.Header.Get("X-Request-ID")
	if requestID == "" {
		requestID = uuid.NewString()
		r.Header.Set("X-Request-ID", requestID)
	}
	return p.minter.Mint(delegation.MintRequest{
		MCPGrant:            identity.MCPGrant,
		EmailVerified:       identity.EmailVerified,
		OnboardingEligible:  identity.OnboardingEligible,
		Subject:             subject,
		Type:                pType,
		Email:               email,
		APIKeyID:            apiKeyID,
		CredentialClass:     credentialClass,
		BillingSubjectID:    billingSubject,
		AgentType:           agentType,
		AgentID:             agentID,
		AgentRevision:       agentRevision,
		ServiceAccountID:    serviceAccountID,
		CaptureCap:          captureCap,
		ServiceAccountName:  serviceAccountName,
		OrganizationID:      orgID,
		PrincipalTeamID:     identity.principalTeamID(),
		Audience:            contract.AudienceCore,
		Purpose:             contract.PurposeCoreAccess,
		Permissions:         delegationPermissions(authzReq, authzResp),
		Snapshot:            snapshot,
		RequestID:           requestID,
		ScopeKind:           string(scope.Kind),
		ScopeID:             scope.ID,
		ScopeOrganizationID: scope.OrganizationID,
		ScopeParentTeamID:   scope.ParentTeamID,
		TTL:                 60 * time.Second,
	})
}

func mintedOrganizationID(identity identityResponse, authzReq contract.AuthorizationCheckRequest, authzResp contract.AuthorizationCheckResponse) int64 {
	scope := signedScope(authzReq, authzResp)
	if scope.Kind == contract.ScopePlatform {
		return 0
	}
	return cmp.Or(identity.organizationID(), authzResp.OrganizationID, scope.OrganizationID)
}

func assertActingOrganization(c *gin.Context, orgID int64) {
	if orgID == 0 {
		c.Writer.Header().Del(contract.ActingOrganizationHeader)
		return
	}
	c.Writer.Header().Set(contract.ActingOrganizationHeader, strconv.FormatInt(orgID, 10))
}

type forwardMinter struct {
	proxy    *coreProxy
	audience string
	purpose  string
}

func (p *coreProxy) mintForward(audience, purpose string) *forwardMinter {
	return &forwardMinter{proxy: p, audience: audience, purpose: purpose}
}

func (f *forwardMinter) ResolveIdentity(c *gin.Context) (identityResponse, bool) {
	identity, ok, err := f.proxy.resolveIdentity(c.Request)
	if writeIdentityRefusal(c, err) {
		return identityResponse{}, false
	}
	if err != nil {
		event := log.Warn().Err(err).Str("path", c.Request.URL.Path).Str("audience", f.audience)
		var idErr identityError
		if errors.As(err, &idErr) && idErr.CredentialRejected {
			markCredentialRejected(c)
			event.Int("auth_status", idErr.StatusCode).Msg("forward-mint refused: auth rejected the caller credential")
			c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return identityResponse{}, false
		}
		event.Msg("forward-mint failed: auth identity unavailable")
		c.JSON(http.StatusBadGateway, gin.H{"error": "authorization unavailable"})
		return identityResponse{}, false
	}
	if !ok {
		log.Warn().Str("path", c.Request.URL.Path).Str("audience", f.audience).Msg("forward-mint refused: caller has no identity")
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		return identityResponse{}, false
	}
	markCredentialAccepted(c)
	if !principalRateLimit(c, f.proxy.settings, f.proxy.limiter, identity, ok) {
		return identityResponse{}, false
	}
	if !enforceKeyClass(c, identity, ok) {
		return identityResponse{}, false
	}
	return identity, true
}

func (f *forwardMinter) Mint(
	c *gin.Context,
	identity identityResponse,
	authzReq contract.AuthorizationCheckRequest,
	authzResp contract.AuthorizationCheckResponse,
) bool {
	subject := identity.ID
	if subject == "" {
		subject = identity.Subject
	}
	email := identity.Email
	pType := principalType(identity.AuthMethod)
	apiKeyID := identity.apiKeyID()
	orgID := mintedOrganizationID(identity, authzReq, authzResp)
	snapshot := identity.RBACVersion
	scope := signedScope(authzReq, authzResp)
	if snapshot == 0 {
		snapshot = authzResp.SnapshotVersion
	}

	if err := verifyDecisionBinding(identity, authzReq, authzResp, orgID); err != nil {
		log.Warn().Err(err).
			Str("path", c.Request.URL.Path).
			Str("audience", f.audience).
			Msg("forward-mint refused: authorization decision does not match resolved identity")
		c.JSON(http.StatusBadGateway, gin.H{"error": "authorization unavailable"})
		return false
	}

	requestID := c.Request.Header.Get("X-Request-ID")
	if requestID == "" {
		requestID = uuid.NewString()
		c.Request.Header.Set("X-Request-ID", requestID)
	}
	class := classForContext(c)
	token, err := f.proxy.minter.Mint(delegation.MintRequest{
		EmailVerified:       identity.EmailVerified,
		OnboardingEligible:  identity.OnboardingEligible,
		Subject:             subject,
		Type:                pType,
		Email:               email,
		APIKeyID:            apiKeyID,
		BillingSubjectID:    identity.billingSubjectID(),
		OrganizationID:      orgID,
		PrincipalTeamID:     identity.principalTeamID(),
		Audience:            f.audience,
		Purpose:             f.purpose,
		Permissions:         delegationPermissions(authzReq, authzResp),
		Snapshot:            snapshot,
		RequestID:           requestID,
		ScopeKind:           string(scope.Kind),
		ScopeID:             scope.ID,
		ScopeOrganizationID: scope.OrganizationID,
		ScopeParentTeamID:   scope.ParentTeamID,
		TTL:                 60 * time.Second,
	})
	if err != nil {
		metricDelegationMints.WithLabelValues(f.audience, "error").Inc()
		log.Error().Err(err).Str("audience", f.audience).Msg("mint forward delegation token")
		c.JSON(http.StatusBadGateway, gin.H{"error": "delegation token unavailable"})
		return false
	}
	metricDelegationMints.WithLabelValues(f.audience, "ok").Inc()
	c.Request = withRouteClass(c.Request, class)
	c.Request.Header.Set("Authorization", "Bearer "+token)
	c.Request.Header.Del("X-API-Key")
	c.Request.Header.Del("Cookie")

	assertActingOrganization(c, orgID)
	return true
}

var _ serviceForwarder = (*forwardMinter)(nil)

var callerScopeHeaders = []string{
	"X-Tokevo-Team-ID",
	"X-Tokevo-Organization-ID",
}

func stripCallerScopeHeaders(h http.Header) {
	for _, name := range callerScopeHeaders {
		h.Del(name)
	}
}

func (i identityResponse) organizationID() int64 {
	switch {
	case i.OrganizationID != 0:
		return i.OrganizationID
	case i.ActiveOrganizationID != 0:
		return i.ActiveOrganizationID
	default:
		return i.OrgID
	}
}

type requestScope struct {
	Kind           contract.ScopeKind
	ID             int64
	OrganizationID int64
	ParentTeamID   int64
}

func resolveRequestScope(r *http.Request) requestScope {
	scope := requestScope{Kind: contract.ScopeNone}
	if r == nil || r.URL == nil {
		return scope
	}

	scope.mergeAuthoritative(scopeFromPath(r.URL.Path))
	if fromBody, ok := scopeFromBody(r); ok {
		scope.mergeAuthoritative(fromBody)
	}
	scope.mergeAuthoritative(scopeFromValues(r.URL.Query()))
	return scope
}

func (s *requestScope) mergeAuthoritative(next requestScope) {
	if s.OrganizationID == 0 && next.OrganizationID != 0 {
		s.OrganizationID = next.OrganizationID
	}
	if s.ParentTeamID == 0 && next.ParentTeamID != 0 {
		s.ParentTeamID = next.ParentTeamID
	}
	if s.ID == 0 && next.ID != 0 {
		s.Kind = next.Kind
		s.ID = next.ID
	}
}

func (s *requestScope) merge(next requestScope) {
	if next.OrganizationID != 0 {
		s.OrganizationID = next.OrganizationID
	}
	if next.ParentTeamID != 0 {
		s.ParentTeamID = next.ParentTeamID
	}
	if scopeRank(next.Kind) > scopeRank(s.Kind) && next.ID != 0 {
		s.Kind = next.Kind
		s.ID = next.ID
	}
}

func scopeRank(kind contract.ScopeKind) int {
	switch kind {
	case contract.ScopeTeam:
		return 2
	case contract.ScopeOrg:
		return 1
	default:
		return 0
	}
}

func scopeFromValues(values url.Values) requestScope {
	scope := requestScope{Kind: contract.ScopeNone}
	orgID := firstInt64(values, "organization_id", "organizationId", "org_id", "orgId")
	teamID := firstInt64(values, "team_id", "teamId")
	scope.OrganizationID = orgID
	scope.ParentTeamID = teamID
	switch {
	case teamID != 0:
		scope.Kind = contract.ScopeTeam
		scope.ID = teamID
	case orgID != 0:
		scope.Kind = contract.ScopeOrg
		scope.ID = orgID
	}
	return scope
}

func firstInt64(values url.Values, keys ...string) int64 {
	for _, key := range keys {
		if id := parseInt64(values.Get(key)); id != 0 {
			return id
		}
	}
	return 0
}

func scopeFromPath(path string) requestScope {
	scope := requestScope{Kind: contract.ScopeNone}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i := 0; i+1 < len(parts); i++ {
		id := parseInt64(parts[i+1])
		if id == 0 {
			continue
		}
		switch strings.ToLower(parts[i]) {
		case "organizations", "organization", "orgs", "org":
			scope.OrganizationID = id
			scope.merge(requestScope{Kind: contract.ScopeOrg, ID: id, OrganizationID: id})
		case "teams", "team":
			scope.ParentTeamID = id
			scope.merge(requestScope{Kind: contract.ScopeTeam, ID: id})
		}
	}
	return scope
}

func scopeFromBody(r *http.Request) (requestScope, bool) {
	if r.Body == nil || !bodyMayContainJSON(r) {
		return requestScope{}, false
	}
	limit := scopePeekLimit.Load()
	rest := r.Body
	peeked, err := io.ReadAll(io.LimitReader(rest, limit+1))
	if err != nil {
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(peeked), rest), rest}
		return requestScope{}, false
	}
	if int64(len(peeked)) > limit {
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(peeked), rest), rest}
		return requestScope{}, false
	}
	r.Body = io.NopCloser(bytes.NewReader(peeked))
	snapshot := append([]byte(nil), peeked...)
	r.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(snapshot)), nil
	}
	r.ContentLength = int64(len(peeked))
	body := peeked
	if len(body) == 0 {
		return requestScope{}, false
	}
	return scopeFromJSON(body)
}

func bodyMayContainJSON(r *http.Request) bool {
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	return strings.Contains(contentType, "application/json") || strings.Contains(contentType, "+json")
}

func parseInt64(raw string) int64 {
	id, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if id < 0 {
		return 0
	}
	return id
}

func principalType(authMethod string) pkgdelegation.PrincipalType {
	switch strings.ToLower(strings.TrimSpace(authMethod)) {
	case "api_key", "apikey":
		return pkgdelegation.PrincipalAPIKey
	case "service":
		return pkgdelegation.PrincipalService
	default:
		return pkgdelegation.PrincipalUser
	}
}

func hasCallerCredential(r *http.Request) bool {
	return strings.TrimSpace(r.Header.Get("Authorization")) != "" || strings.TrimSpace(r.Header.Get("X-API-Key")) != ""
}

func isOTLPIngestPath(method, path string) bool {
	if method != http.MethodPost {
		return false
	}
	if !strings.HasSuffix(path, "/v1/logs") && !strings.HasSuffix(path, "/v1/metrics") && !strings.HasSuffix(path, "/v1/traces") {
		return false
	}
	return strings.HasPrefix(path, "/v1/metrics/") || strings.HasPrefix(path, "/v1/telemetry/users/")
}

func isPublicCorePath(method, path string) bool {
	switch {
	case path == "/swagger",
		path == "/api/swagger",
		strings.HasPrefix(path, "/swagger/"),
		strings.HasPrefix(path, "/api/swagger/"):
		return true
	}
	if policy, ok := matchRoutePolicy(method, path); ok && policy.Public {
		return true
	}
	return false
}

func copyCredentialHeaders(dst, src http.Header) {
	for _, key := range []string{"Authorization", "X-API-Key", "Cookie", "X-Request-ID"} {
		if values := src.Values(key); len(values) > 0 {
			dst[http.CanonicalHeaderKey(key)] = append([]string(nil), values...)
		}
	}
}

func corsMiddlewareWithMode(allowedOrigins []string, strict bool) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if o = strings.TrimSpace(o); o != "" {
			allowed[o] = struct{}{}
		}
	}
	return func(c *gin.Context) {
		h := c.Writer.Header()
		origin := c.Request.Header.Get("Origin")
		if _, ok := allowed[origin]; ok && origin != "" {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Add("Vary", "Origin")
		} else if !strict {
			h.Set("Access-Control-Allow-Origin", "*")
		} else {
			h.Add("Vary", "Origin")
		}
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key, Idempotency-Key, X-Request-Id, X-Requested-With, Mcp-Session-Id, mcp-protocol-version, X-Tokevo-User-Email, X-Tool-Call-ID, X-Conversation-ID, X-PROVIDER-DATA, X-Tokevo-Run-Id, X-Tokevo-Workload-Class, X-Tokevo-Tag, Tokevo-Tag, X-Tokevo-Capture, X-Tokevo-Fallback-Models")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		h.Set("Access-Control-Expose-Headers", "WWW-Authenticate, X-Request-Id, X-Tokevo-Execution-Id, Content-Length, Mcp-Session-Id, Mcp-Protocol-Version, "+
			"RateLimit-Limit, RateLimit-Remaining, RateLimit-Reset, RateLimit-Policy, Retry-After, "+
			"X-Tokevo-Budget-Remaining, X-Tokevo-Budget-Reset, "+
			"Location, "+
			contract.ActingOrganizationHeader)
		h.Set("Access-Control-Max-Age", "3600")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func (i identityResponse) principalTeamID() int64 {
	if principalType(i.AuthMethod) != pkgdelegation.PrincipalAPIKey || i.TeamID < 0 {
		return 0
	}
	return i.TeamID
}
