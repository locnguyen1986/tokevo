package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/app/deposits"
	"tokevo/billing/internal/app/ledgerjobs"
	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/infrastructure/airwallexgw"
	billingdatabase "tokevo/billing/internal/infrastructure/database"
	"tokevo/billing/internal/infrastructure/ledger"
	"tokevo/billing/internal/infrastructure/shedlock"
	"tokevo/billing/internal/infrastructure/stripegw"
	"tokevo/contract"
	pkgdelegation "tokevo/contract/authz/delegation"
	"tokevo/contract/serviceauth"
	"tokevo/contract/serviceruntime"
)

const ServiceName = "tokevo-billing"

const shutdownGracePeriod = 15 * time.Second

type Config struct {
	HTTPPort    int
	MetricsPort int
	DBDSN       string
	DBSchema    string

	DelegationJWKSURL  string
	DelegationAudience string

	InternalServiceTokens string

	Status billing.StatusPolicy

	CreditExpiryWriteOff bool

	Retention billing.RetentionPolicy

	OpsServiceTokens string

	Stripe    stripeConfig
	Airwallex airwallexConfig
}

type airwallexConfig struct {
	ClientID          string
	APIKey            string
	Env               string
	WebhookSecret     string
	BaseURL           string
	IdempotencyWindow time.Duration
}

func (a airwallexConfig) Enabled() bool {
	return strings.TrimSpace(a.ClientID) != "" || strings.TrimSpace(a.APIKey) != ""
}

func (a airwallexConfig) validate(band stripegw.Band) error {
	if strings.TrimSpace(a.ClientID) == "" || strings.TrimSpace(a.APIKey) == "" {
		return errors.New("TOKEVO_BILLING_AIRWALLEX_CLIENT_ID and TOKEVO_BILLING_AIRWALLEX_API_KEY are " +
			"configured together or not at all; half a credential cannot log in and has no other meaning")
	}
	env, err := airwallexgw.ParseEnvironment(a.Env)
	if err != nil {
		return fmt.Errorf("TOKEVO_BILLING_AIRWALLEX_ENV must be \"demo\" or \"prod\" whenever an Airwallex "+
			"credential is configured, and it has no default: %w", err)
	}
	live := band == stripegw.BandLive
	if env == airwallexgw.EnvProd && !live {
		return errors.New("TOKEVO_BILLING_AIRWALLEX_ENV=prod on TOKEVO_BILLING_DEPLOYMENT_BAND=test: a production " +
			"Airwallex credential in a test deployment charges real customers; refusing to boot")
	}
	if env == airwallexgw.EnvDemo && live {
		return errors.New("TOKEVO_BILLING_AIRWALLEX_ENV=demo on TOKEVO_BILLING_DEPLOYMENT_BAND=live: a demo " +
			"credential in a live deployment records revenue that does not exist; refusing to boot")
	}
	if live && strings.TrimSpace(a.BaseURL) != "" {
		return errors.New("TOKEVO_BILLING_AIRWALLEX_BASE_URL is refused on the live band: a live credential " +
			"pointed at something that is not Airwallex has no legitimate meaning")
	}
	return nil
}

func (c Config) paymentsEnabled() bool { return c.Stripe.Enabled() || c.Airwallex.Enabled() }

func (c Config) configuredProviders() []billing.ProviderName {
	var out []billing.ProviderName
	if c.Stripe.Enabled() {
		out = append(out, billing.ProviderStripe)
	}
	if c.Airwallex.Enabled() {
		out = append(out, billing.ProviderAirwallex)
	}
	return out
}

func loadAirwallexConfig() airwallexConfig {
	return airwallexConfig{
		ClientID:          serviceruntime.Env("TOKEVO_BILLING_AIRWALLEX_CLIENT_ID", ""),
		APIKey:            serviceruntime.Env("TOKEVO_BILLING_AIRWALLEX_API_KEY", ""),
		Env:               serviceruntime.Env("TOKEVO_BILLING_AIRWALLEX_ENV", ""),
		WebhookSecret:     serviceruntime.Env("TOKEVO_BILLING_AIRWALLEX_WEBHOOK_SECRET", ""),
		BaseURL:           serviceruntime.Env("TOKEVO_BILLING_AIRWALLEX_BASE_URL", ""),
		IdempotencyWindow: time.Duration(serviceruntime.IntEnv("TOKEVO_BILLING_AIRWALLEX_IDEMPOTENCY_WINDOW_HOURS", 0)) * time.Hour,
	}
}

type stripeConfig struct {
	SecretKey     string
	BaseURL       string
	WebhookSecret string
	Band          string

	ReturnBaseURL string
	AppReturnURL  string

	CreditLifetime            time.Duration
	RefundWindow              time.Duration
	CallbackTokenTTL          time.Duration
	CheckoutSessionTTL        time.Duration
	Currency                  string
	TerminalGrace             time.Duration
	BindingSecrets            []string
	ProviderIdempotencyWindow time.Duration

	Worker deposits.WorkerConfig

	SelfServe selfServeConfig
}

func (s stripeConfig) Enabled() bool { return strings.TrimSpace(s.SecretKey) != "" }

func LoadConfig() Config {
	return Config{
		HTTPPort:    serviceruntime.IntEnv("HTTP_PORT", 8093),
		MetricsPort: serviceruntime.IntEnv("METRICS_PORT", 9094),
		DBDSN:       serviceruntime.Env("TOKEVO_BILLING_DB_DSN", serviceruntime.Env("DB_POSTGRESQL_WRITE_DSN", "")),
		DBSchema:    serviceruntime.Env("TOKEVO_BILLING_DB_SCHEMA", billingdatabase.DefaultSchema),

		DelegationJWKSURL:  serviceruntime.Env("TOKEVO_DELEGATION_JWKS_URL", ""),
		DelegationAudience: serviceruntime.Env("TOKEVO_BILLING_DELEGATION_AUDIENCE", contract.AudienceBilling),

		InternalServiceTokens: serviceruntime.Env("TOKEVO_BILLING_INTERNAL_TOKENS", ""),
		OpsServiceTokens:      serviceruntime.Env("TOKEVO_BILLING_OPS_TOKENS", ""),
		Retention:             billing.DefaultRetentionPolicy(),
		Status:                billing.DefaultStatusPolicy(),
		CreditExpiryWriteOff:  serviceruntime.BoolEnv("TOKEVO_BILLING_CREDIT_EXPIRY_WRITEOFF"),
		Stripe:                loadStripeConfig(),
		Airwallex:             loadAirwallexConfig(),
	}.applyPaymentsSwitch()
}

func (c Config) applyPaymentsSwitch() Config {
	if strings.TrimSpace(c.Stripe.SelfServe.DefaultProvider) != "" {
		return c
	}
	c.Stripe.SecretKey, c.Stripe.WebhookSecret, c.Stripe.SelfServe.PublishableKey = "", "", ""
	c.Airwallex.ClientID, c.Airwallex.APIKey, c.Airwallex.WebhookSecret = "", "", ""
	return c
}

func loadStripeConfig() stripeConfig {
	hours := func(name string, def int) time.Duration {
		return time.Duration(serviceruntime.IntEnv(name, def)) * time.Hour
	}
	return stripeConfig{
		SecretKey:     serviceruntime.Env("TOKEVO_BILLING_STRIPE_SECRET_KEY", ""),
		WebhookSecret: serviceruntime.Env("TOKEVO_BILLING_STRIPE_WEBHOOK_SECRET", ""),
		Band:          serviceruntime.Env("TOKEVO_BILLING_DEPLOYMENT_BAND", ""),
		BaseURL:       serviceruntime.Env("TOKEVO_BILLING_STRIPE_BASE_URL", ""),

		ReturnBaseURL: serviceruntime.Env("TOKEVO_BILLING_CHECKOUT_RETURN_BASE_URL", ""),
		AppReturnURL:  serviceruntime.Env("TOKEVO_BILLING_CHECKOUT_APP_RETURN_URL", ""),

		CreditLifetime:     hours("TOKEVO_BILLING_CREDIT_LIFETIME_HOURS", 365*24),
		RefundWindow:       hours("TOKEVO_BILLING_REFUND_WINDOW_HOURS", 24),
		CallbackTokenTTL:   48 * time.Hour,
		CheckoutSessionTTL: 3600 * time.Second,
		Currency:           serviceruntime.Env("TOKEVO_BILLING_CURRENCY", "USD"),
		TerminalGrace: hours("TOKEVO_BILLING_TERMINAL_GRACE_HOURS",
			int(billing.DefaultTerminalGrace/time.Hour)),
		BindingSecrets:            csvEnv("TOKEVO_BILLING_DEPOSIT_BINDING_SECRETS"),
		ProviderIdempotencyWindow: 24 * time.Hour,

		Worker: deposits.WorkerConfig{
			DrainInterval:     10 * time.Second,
			DrainLease:        120 * time.Second,
			DrainLimit:        50,
			ShortScanInterval: 60 * time.Second,
			ShortScanWindow:   2 * time.Hour,
			ShortScanLimit:    100,
			FullSweepInterval: 900 * time.Second,
			FullSweepLimit:    500,
			StuckAfter:        6 * time.Hour,
			AutoTopupInterval: 30 * time.Second,
		},
		SelfServe: loadSelfServeConfig(),
	}
}

func csvEnv(name string) []string {
	raw := serviceruntime.Env(name, "")
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (c Config) validate() error {
	if strings.TrimSpace(c.DBDSN) == "" {
		return errors.New("billing db dsn is required: set TOKEVO_BILLING_DB_DSN (or DB_POSTGRESQL_WRITE_DSN)")
	}
	if err := c.Retention.Validate(); err != nil {
		return err
	}
	if err := c.Status.Validate(); err != nil {
		return err
	}
	if c.paymentsEnabled() {
		band, berr := stripegw.ParseBand(c.Stripe.Band)
		if berr != nil {
			return fmt.Errorf(
				"TOKEVO_BILLING_DEPLOYMENT_BAND must be \"test\" or \"live\" whenever a payment provider "+
					"credential is configured, and it has no default: %w", berr)
		}
		if c.Stripe.Enabled() {
			if verr := stripegw.VerifyBandAgainstKey(band, c.Stripe.SecretKey); verr != nil {
				return verr
			}
			if pk := strings.TrimSpace(c.Stripe.SelfServe.PublishableKey); pk != "" {
				if verr := stripegw.VerifyPublishableKeyBand(band, pk); verr != nil {
					return verr
				}
			}
		}
		if c.Airwallex.Enabled() {
			if err := c.Airwallex.validate(band); err != nil {
				return err
			}
		}
	}
	if err := c.Stripe.SelfServe.validate(); err != nil {
		return err
	}
	if c.paymentsEnabled() {
		configured := c.configuredProviders()
		names := make([]string, 0, len(configured))
		for _, p := range configured {
			names = append(names, string(p))
		}
		def := c.Stripe.SelfServe.defaultProvider()
		if def == "" {
			return errors.New("TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER is required whenever a payment " +
				"provider is configured, and it has no default: set it to one of " + strings.Join(names, ", "))
		}
		if !slices.Contains(configured, def) {
			return fmt.Errorf("TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER=%s names a provider that is not "+
				"configured on this deployment (configured: %s)", def, strings.Join(names, ", "))
		}
	}
	return nil
}

func Run() {
	cfg := LoadConfig()
	serviceruntime.InitOTel(ServiceName)
	stopProfiler := serviceruntime.StartPyroscope(ServiceName)
	defer stopProfiler()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	shutdownTracing := serviceruntime.StartTracing(ctx, ServiceName)
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer scancel()
		_ = shutdownTracing(sctx)
	}()
	serviceruntime.StartMetricsListener(ctx, ServiceName, cfg.MetricsPort)

	if err := cfg.validate(); err != nil {
		log.Fatal().Err(err).Msg("invalid billing configuration")
	}

	if err := billingdatabase.RunMigrations(ctx, billingdatabase.Config{DSN: cfg.DBDSN, Schema: cfg.DBSchema}); err != nil {
		log.Fatal().Err(err).Msg("run billing migrations")
	}

	store, err := ledger.Open(ctx, ledger.Config{
		DSN:       cfg.DBDSN,
		Schema:    cfg.DBSchema,
		Retention: cfg.Retention,
		MaxConns:  int32(serviceruntime.IntEnv("TOKEVO_BILLING_DB_MAX_CONNS", 16)), //nolint:gosec // G115: operator-set pool size from the environment, far below int32 range
	})
	if err != nil {
		log.Fatal().Err(err).Msg("open billing ledger store")
	}
	defer store.Close()

	if _, err := billing.DrainLifecycle(ctx, billing.PushLifecycleSource{},
		billing.StoreLifecycleHandler{Store: store}); err != nil {
		log.Error().Err(err).Msg("drain billing org-lifecycle events")
	}

	dep, err := buildDeposits(ctx, cfg, store)
	if err != nil {
		log.Fatal().Err(err).Msg("build billing deposit flow")
	}
	if dep != nil {
		dep.worker.Run(ctx)
	}

	jobLock, err := shedlock.New(store.CoordinationPool(), serviceruntime.Env("HOSTNAME", ""))
	if err != nil {
		log.Fatal().Err(err).Msg("build billing wallet jobs")
	}
	ledgerjobs.New(store, jobLock, cfg.CreditExpiryWriteOff, store.Now).Start(ctx)

	router, err := NewRouterWithDeposits(ctx, cfg, store, dep)
	if err != nil {
		log.Fatal().Err(err).Msg("build billing router")
	}
	log.Info().
		Int("http_port", cfg.HTTPPort).
		Int("metrics_port", cfg.MetricsPort).
		Str("db_schema", cfg.DBSchema).
		Str("delegation_audience", cfg.DelegationAudience).
		Dur("replay_horizon", cfg.Retention.ReplayHorizon).
		Dur("tombstone_retention", cfg.Retention.TombstoneRetention).
		Dur("activation_ttl", cfg.Status.ActivationTTL).
		Dur("status_lease_ttl", cfg.Status.LeaseTTL).
		Msg("tokevo-billing starting")
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", serviceruntime.ListenAddr(cfg.HTTPPort))
	if err != nil {
		log.Fatal().Err(err).Int("http_port", cfg.HTTPPort).Msg("tokevo-billing listen")
	}
	if err := serve(ctx, router, listener); err != nil {
		log.Fatal().Err(err).Msg("tokevo-billing stopped")
	}
	log.Info().Msg("tokevo-billing stopped")
}

func serve(ctx context.Context, handler http.Handler, listener net.Listener) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 30 * time.Second,
	}
	errs := make(chan error, 1)
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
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
	log.Info().Dur("grace", shutdownGracePeriod).Msg("tokevo-billing draining")
	sctx, scancel := context.WithTimeout(context.Background(), shutdownGracePeriod)
	defer scancel()
	if err := srv.Shutdown(sctx); err != nil {
		return err
	}
	return <-errs
}

var _ FeeScheduleSource = (*ledger.Store)(nil)

func NewRouter(ctx context.Context, cfg Config, store billing.Store) (*gin.Engine, error) {
	return NewRouterWithDeposits(ctx, cfg, store, nil)
}

func NewRouterWithDeposits(ctx context.Context, cfg Config, store billing.Store, dep *depositWiring) (*gin.Engine, error) {
	router := serviceruntime.NewRouter(ServiceName)
	serviceruntime.MountHealth(router, ServiceName, func(ctx context.Context) error {
		return billingdatabase.CheckReady(ctx, billingdatabase.Config{DSN: cfg.DBDSN, Schema: cfg.DBSchema})
	})

	var api *API
	if store != nil {
		api = &API{
			Store:           store,
			SubjectResolver: &SubjectResolver{Store: store},
			SubjectKinds:    subjectKindsOf(store),
			StatusPolicy:    cfg.Status,
			Lifecycle:       billing.StoreLifecycleHandler{Store: store},
			Currency:        cfg.Stripe.Currency,
		}
		if fs, ok := store.(FeeScheduleSource); ok {
			api.FeeSchedules = fs
		} else {
			log.Warn().Msg("store cannot resolve fee schedules; " +
				"/v1/billing/credits will omit its purchase bounds")
		}
	}

	if err := mountInternalAPI(router, cfg, api); err != nil {
		return nil, err
	}
	if err := mountOpsAPI(router, cfg, store, dep); err != nil {
		return nil, err
	}

	mountUnauthenticatedDepositRoutes(router, dep)

	gatewayJWT, err := newGatewayJWTMiddleware(ctx, cfg, store)
	if err != nil {
		return nil, err
	}
	if gatewayJWT == nil {
		log.Warn().Msg("TOKEVO_DELEGATION_JWKS_URL unset; /v1/billing routes NOT registered")
		return router, nil
	}

	billingGroup := router.Group("/v1/billing", gatewayJWT)
	billingGroup.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	configAPI := &BillingConfigAPI{Config: cfg.Stripe.SelfServe, Currency: cfg.Stripe.Currency,
		ClientConfig: providerClientConfig(cfg)}
	if dep != nil && dep.svc != nil {
		configAPI.Providers = dep.svc.Providers()
	}
	billingGroup.GET("/config", configAPI.GetConfig)
	if api != nil {
		billingGroup.GET("/credits", api.GetCredits)
	} else {
		log.Warn().Msg("billing store unavailable; /v1/billing/credits NOT registered")
	}
	if dep != nil {
		billingGroup.POST("/deposits", dep.api.PostDeposit)
		contract.NewRegistrar(billingGroup, nil, contract.ServiceBilling, nil).Register(http.MethodGet, "/deposit-quote", contract.RoutePolicy{
			AuthzKind: contract.AuthzPermission, TargetAuthzKind: contract.AuthzPermission,
			ScopeKind: contract.ScopeOrg, ScopeSource: contract.ScopeStatic, Permission: "org.billing.view",
		}, dep.api.GetDepositQuote)
		billingGroup.GET("/deposits/:depositId", dep.api.GetDeposit)
		billingGroup.GET("/deposits", dep.api.GetDeposits)
		mountSelfServeRoutes(billingGroup, dep)
	} else {
		log.Warn().Msg("no payment provider credential configured; /v1/billing/deposits NOT registered")
	}
	return router, nil
}

func mountUnauthenticatedDepositRoutes(router *gin.Engine, dep *depositWiring) {
	if dep == nil {
		return
	}
	router.GET("/v1/billing/checkout/success/:depositId", dep.api.GetSuccessCallback)
	router.GET("/v1/billing/checkout/cancel/:depositId", dep.api.GetCancelCallback)

	if len(dep.webhooks) == 0 {
		log.Warn().Msg("no provider webhook secret is set; no /v1/billing/webhooks/* route is registered")
	}
	for _, wh := range dep.webhooks {
		router.POST(wh.Path(), wh.PostWebhook)
		log.Info().Str("path", wh.Path()).Msg("provider webhook registered (signature-verified, outside the identity group)")
	}
}

func providerClientConfig(cfg Config) func(billing.PaymentProvider) map[string]any {
	return func(p billing.PaymentProvider) map[string]any {
		switch p.Name() {
		case billing.ProviderStripe:
			return map[string]any{"publishable_key": strings.TrimSpace(cfg.Stripe.SelfServe.PublishableKey)}
		case billing.ProviderAirwallex:
			env, err := airwallexgw.ParseEnvironment(cfg.Airwallex.Env)
			if err != nil {
				return map[string]any{}
			}
			return map[string]any{"env": string(env)}
		}
		return map[string]any{}
	}
}

func mountOpsAPI(router *gin.Engine, cfg Config, store billing.Store, dep *depositWiring) error {
	var api *OpsAPI
	if dep != nil {
		api = dep.ops
	} else if db, ok := store.(*ledger.Store); ok && db != nil {
		api = &OpsAPI{Store: db, Disputes: db, RefundReader: db, Activation: db, Report: db, Now: db.Now}
	} else {
		return nil
	}
	tokens, err := ParseServiceTokens(cfg.OpsServiceTokens)
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		log.Warn().Msg("TOKEVO_BILLING_OPS_TOKENS unset; /internal/v1/ops routes NOT registered")
		return nil
	}
	ops := router.Group("/internal/v1/ops", ServiceTokenAuth(tokens, "tokevo-billing-ops"))
	ops.GET("/inbox", api.GetInbox)
	ops.GET("/deposits", api.GetDeposits)
	ops.GET("/refund-orders", api.GetRefundOrders)
	if dep != nil {
		ops.POST("/inbox/:providerEventId/replay", api.PostInboxReplay)
		ops.POST("/deposits/:depositId/close", api.PostDepositClose)
		ops.POST("/deposits/:depositId/reconcile", api.PostDepositReconcile)
		ops.POST("/deposits/:depositId/refund", api.PostDepositRefund)
	}
	if api.Report != nil {
		ops.GET("/report", api.GetReport)
		ops.GET("/wallets", api.GetWallets)
		ops.GET("/wallets/:billingSubjectId", api.GetWallet)
		ops.GET("/fee-schedules", api.GetFeeSchedules)
	}
	if api.Activation != nil {
		ops.POST("/wallets/:billingSubjectId/activation", api.PostWalletActivation)
	}
	if api.Customers != nil {
		ops.POST("/wallets/:billingSubjectId/provider-customers/:provider", api.PostProviderCustomerBind)
	}
	if api.Disputes != nil {
		ops.GET("/disputes", api.GetDisputes)
		if dep != nil {
			ops.POST("/disputes/:disputeId/close", api.PostDisputeClose)
			ops.POST("/disputes/:disputeId/write-off", api.PostDisputeWriteOff)
		}
		ops.GET("/wallets/:billingSubjectId/freeze-holds", api.GetFreezeHolds)
		ops.POST("/wallets/:billingSubjectId/freeze-override", api.PostFreezeOverride)
	} else {
		log.Warn().Msg("the billing store does not implement the dispute port; " +
			"/internal/v1/ops/disputes NOT registered")
	}
	return nil
}

type depositWiring struct {
	svc      *deposits.Service
	worker   *deposits.Worker
	api      *DepositAPI
	ops      *OpsAPI
	webhooks []*WebhookAPI
	selfServ *SelfServeAPI
}

func buildDeposits(ctx context.Context, cfg Config, store *ledger.Store) (*depositWiring, error) {
	if !cfg.paymentsEnabled() {
		log.Warn().Msg("payments are off: TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER is unset or no payment " +
			"provider credential is configured (TOKEVO_BILLING_STRIPE_SECRET_KEY, " +
			"TOKEVO_BILLING_AIRWALLEX_CLIENT_ID/_API_KEY); the deposit surface is disabled")
		return nil, nil
	}
	band, err := stripegw.ParseBand(cfg.Stripe.Band)
	if err != nil {
		return nil, err
	}
	var adapters []billing.PaymentProvider
	if cfg.Stripe.Enabled() {
		gw, err := stripegw.New(stripegw.Config{
			SecretKey:         cfg.Stripe.SecretKey,
			WebhookSecret:     cfg.Stripe.WebhookSecret,
			Band:              band,
			BaseURL:           cfg.Stripe.BaseURL,
			SessionTTL:        cfg.Stripe.CheckoutSessionTTL,
			IdempotencyWindow: cfg.Stripe.ProviderIdempotencyWindow,
			Now:               store.Now,
		})
		if err != nil {
			return nil, err
		}
		adapters = append(adapters, gw)
	}
	if cfg.Airwallex.Enabled() {
		env, err := airwallexgw.ParseEnvironment(cfg.Airwallex.Env)
		if err != nil {
			return nil, err
		}
		awx, err := airwallexgw.New(airwallexgw.Config{
			ClientID:          cfg.Airwallex.ClientID,
			APIKey:            cfg.Airwallex.APIKey,
			Env:               env,
			Live:              band == stripegw.BandLive,
			BaseURL:           cfg.Airwallex.BaseURL,
			WebhookSecret:     cfg.Airwallex.WebhookSecret,
			IdempotencyWindow: cfg.Airwallex.IdempotencyWindow,
			Currency:          cfg.Stripe.Currency,
			Now:               store.Now,
			RetryContext:      ctx,
		})
		if err != nil {
			return nil, err
		}
		if cfg.Airwallex.IdempotencyWindow > 0 {
			log.Warn().Dur("window", cfg.Airwallex.IdempotencyWindow).
				Msg("TOKEVO_BILLING_AIRWALLEX_IDEMPOTENCY_WINDOW_HOURS asserts a request_id retention Airwallex does not " +
					"document; inside it an ambiguous create is RE-PRESENTED rather than parked")
		}
		adapters = append(adapters, awx)
	}
	registry, err := billing.NewProviderRegistry(cfg.Stripe.SelfServe.defaultProvider(), adapters...)
	if err != nil {
		return nil, err
	}

	svc, err := deposits.New(store, registry, deposits.Config{
		ReturnBaseURL:      cfg.Stripe.ReturnBaseURL,
		AppReturnURL:       cfg.Stripe.AppReturnURL,
		CreditLifetime:     cfg.Stripe.CreditLifetime,
		RefundWindow:       cfg.Stripe.RefundWindow,
		CallbackTokenTTL:   cfg.Stripe.CallbackTokenTTL,
		CheckoutSessionTTL: cfg.Stripe.CheckoutSessionTTL,
		Currency:           cfg.Stripe.Currency,
		TerminalGrace:      cfg.Stripe.TerminalGrace,
		BindingSecrets:     cfg.Stripe.BindingSecrets,

		CardEntry: cfg.Stripe.SelfServe.CardEntry,
		ClientConfigured: func(p billing.ProviderName) bool {
			if p == billing.ProviderStripe {
				return strings.TrimSpace(cfg.Stripe.SelfServe.PublishableKey) != ""
			}
			return true
		},
		AutoTopupMaxFailures: cfg.Stripe.SelfServe.AutoTopupMaxFailures,
	}, deposits.NewMetrics(), store.Now)
	if err != nil {
		return nil, err
	}

	lock, err := shedlock.New(store.CoordinationPool(), serviceruntime.Env("HOSTNAME", ""))
	if err != nil {
		return nil, err
	}

	w := &depositWiring{
		svc:    svc,
		worker: deposits.NewWorker(svc, lock, cfg.Stripe.Worker, store.Now),
		api: &DepositAPI{
			Service:         svc,
			Store:           store,
			SubjectResolver: &SubjectResolver{Store: store},
			Now:             store.Now,
			ReceiptMode:     cfg.Stripe.SelfServe.ReceiptMode,
			Providers:       registry,
		},
		ops: &OpsAPI{
			Store:         store,
			Disputes:      store,
			Reconciler:    svc,
			DisputeCloser: svc,
			Refunder:      svc,
			RefundReader:  store,
			Activation:    store,
			Report:        store,
			Customers:     svc,
			Now:           store.Now,
		},
		selfServ: &SelfServeAPI{
			Service:         svc,
			SubjectResolver: &SubjectResolver{Store: store},
		},
	}
	w.webhooks = webhookAPIs(svc, registry)
	log.Info().
		Str("band", string(band)).
		Bool("livemode", band == stripegw.BandLive).
		Strs("providers", providerNames(registry)).
		Str("default_provider", string(registry.DefaultName())).
		Int("webhooks_mounted", len(w.webhooks)).
		Str("currency", cfg.Stripe.Currency).
		Dur("terminal_grace", svc.TerminalGrace()).
		Bool("metadata_recovery_enabled", len(cfg.Stripe.BindingSecrets) > 0).
		Str("card_entry", string(cfg.Stripe.SelfServe.CardEntry)).
		Bool("elements_enabled", strings.TrimSpace(cfg.Stripe.SelfServe.PublishableKey) != "").
		Str("receipt_mode", string(cfg.Stripe.SelfServe.ReceiptMode)).
		Bool("auto_topup_job", svc.AutoTopupAvailable()).
		Msg("billing deposit surface enabled")
	return w, nil
}

func providerNames(registry *billing.ProviderRegistry) []string {
	var out []string
	for _, n := range registry.Names() {
		out = append(out, string(n))
	}
	return out
}

type webhookConfigured interface {
	WebhookConfigured() bool
}

func webhookAPIs(svc *deposits.Service, registry *billing.ProviderRegistry) []*WebhookAPI {
	var out []*WebhookAPI
	registry.Each(func(p billing.PaymentProvider) {
		if wc, ok := p.(webhookConfigured); !ok || !wc.WebhookConfigured() {
			log.Warn().Str("provider", string(p.Name())).
				Msg("no webhook signing secret is configured for this provider; its webhook route is NOT registered")
			return
		}
		out = append(out, &WebhookAPI{Service: svc, Provider: p})
	})
	return out
}

func mountInternalAPI(router *gin.Engine, cfg Config, api *API) error {
	tokens, err := ParseServiceTokens(cfg.InternalServiceTokens)
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		log.Warn().Msg("TOKEVO_BILLING_INTERNAL_TOKENS unset; /internal/v1 routes NOT registered")
		return nil
	}
	if api == nil {
		log.Warn().Msg("billing store unavailable; /internal/v1 routes NOT registered")
		return nil
	}
	internal := router.Group("/internal/v1", ServiceTokenAuth(tokens, "tokevo-billing-internal"))
	registerEnvironmentReport(internal)
	authorizations := internal.Group("/authorizations")
	authorizations.POST("", api.PostAuthorization)
	authorizations.GET("/:chargeEventId", api.GetAuthorization)
	authorizations.POST("/:chargeEventId/resolve", api.PostResolve)
	authorizations.POST("/:chargeEventId/cancel", api.PostCancel)
	authorizations.POST("/:chargeEventId/strand", api.PostStrand)
	internal.POST("/charges/:chargeEventId/late-evidence", api.PostLateEvidence)
	internal.GET("/subjects/:billingSubjectId/status", api.GetSubjectStatus)

	internal.POST("/subjects/lifecycle", api.PostSubjectLifecycle)
	return nil
}

func newGatewayJWTMiddleware(ctx context.Context, cfg Config, store billing.Store) (gin.HandlerFunc, error) {
	jwksURL := strings.TrimSpace(cfg.DelegationJWKSURL)
	if jwksURL == "" {
		return nil, nil
	}
	audience := strings.TrimSpace(cfg.DelegationAudience)
	if audience == "" {
		return nil, errors.New("billing delegation audience is required")
	}
	keys, err := serviceauth.NewJWKSClient(jwksURL, 5*time.Minute, nil)
	if err != nil {
		return nil, fmt.Errorf("build billing JWKS client: %w", err)
	}
	if err := keys.Refresh(ctx); err != nil {
		log.Warn().Err(err).Str("url", jwksURL).Msg("initial JWKS refresh failed; will retry on demand")
	}
	revocation, err := newRevocationChecker(ctx, store)
	if err != nil {
		return nil, err
	}
	return serviceauth.AcceptGatewayJWT(serviceauth.AcceptGatewayJWTConfig{
		AcceptedAudience: audience,
		AllowedPurposes:  []string{contract.PurposeBillingAccess},
		PublicKeys:       keys,
		Revocation:       revocation,
		LogPrefix:        "[billing/gateway-jwt]",
	}), nil
}

type RevocationSource interface {
	LiveDelegationRevocations(ctx context.Context) ([]string, error)
}

func newRevocationChecker(ctx context.Context, store billing.Store) (pkgdelegation.RevocationChecker, error) {
	if serviceruntime.Env("TOKEVO_DELEGATION_PERMISSIVE_REVOCATION", "") == "1" {
		log.Warn().Msg("permissive revocation checker selected (TOKEVO_DELEGATION_PERMISSIVE_REVOCATION=1); dev/CI only")
		return serviceauth.PermissiveRevocation{}, nil
	}
	src, ok := store.(RevocationSource)
	if !ok {
		return nil, errors.New("billing store cannot read delegation revocations; " +
			"set TOKEVO_DELEGATION_PERMISSIVE_REVOCATION=1 for dev/CI, which production rejects")
	}
	checker, err := serviceauth.NewSnapshotRevocation(ctx, serviceauth.SnapshotRevocationConfig{
		Load:       src.LiveDelegationRevocations,
		Refresh:    2 * time.Second,
		StaleAfter: 30 * time.Second,
		Timeout:    3 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("build billing revocation checker: %w", err)
	}
	checker.Start()
	log.Info().Msg("strict revocation checker active (snapshot over delegation_revocations)")
	return checker, nil
}
