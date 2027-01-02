package runtime

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"syscall"
	"time"
	"tokevo/core/internal/infra/environmentreports"
	"tokevo/core/internal/infra/githubsignals"

	"golang.org/x/sync/errgroup"

	"tokevo/contract"
	"tokevo/contract/serviceruntime"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/routing/sessionrouting"
	"tokevo/core/internal/domain/usage/usagetracking"
	coreauth "tokevo/core/internal/handlers/platform/auth"
	coremw "tokevo/core/internal/handlers/platform/middleware"
	"tokevo/core/internal/infra/database"
	"tokevo/core/internal/infra/logger"
	"tokevo/core/internal/infra/usagejournal"

	_ "net/http/pprof" //nolint:gosec // G108: only reachable on the opt-in PPROF_ADDR listener, never on the public routers
)

func Run(mode Mode) {
	if _, err := logger.New("info", "console"); err != nil {
		log := logger.GetLogger()
		log.Fatal().Err(err).Msg("failed to initialize default logger")
	}

	cfg, err := config.Shared()
	if err != nil {
		log := logger.GetLogger()
		log.Fatal().Err(err).Msg("failed to load config")
	}

	if _, err := logger.New(cfg.LogLevel, cfg.LogFormat); err != nil {
		log := logger.GetLogger()
		log.Fatal().Err(err).Msg("failed to initialize logger")
	}

	if cfg.ModelProviderSecret == config.DefaultModelProviderSecret {
		log := logger.GetLogger()
		log.Warn().Msg("MODEL_PROVIDER_SECRET is the built-in default: provider keys and session routing keys are protected by a public value; set it on every replica")
	}
	sessionrouting.SetDefault(sessionrouting.NewKeyer(sessionrouting.SecretFrom(cfg.ModelProviderSecret)))

	if envMode := os.Getenv("TOKEVO_RUN_MODE"); envMode != "" {
		mode = Mode(envMode)
	}

	if os.Getenv("VERSION_TAG") == "" {
		_ = os.Setenv("VERSION_TAG", config.Version)
	}
	serviceruntime.InitOTel("tokevo-core")
	serviceName := os.Getenv("OTEL_SERVICE_NAME")
	stopProfiler := serviceruntime.StartPyroscope(serviceName)
	defer stopProfiler()

	log := logger.GetLogger()
	log.Info().
		Str("mode", string(mode)).
		Str("otel_service_name", serviceName).
		Int("http_port", cfg.HTTPPort).
		Msg("tokevo runtime starting")

	ctx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	shutdownTracing := serviceruntime.StartTracing(ctx, serviceName)
	defer func() {
		sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer scancel()
		_ = shutdownTracing(sctx)
	}()

	dataInitializer, err := newDataInitializer(ctx, cfg, CreateDataInitializer)
	if err != nil {
		log.Fatal().Err(err).Msg("create data initializer")
	}
	config.CapturePristine(cfg)
	if err := dataInitializer.Install(ctx); err != nil {
		log.Fatal().Err(err).Msg("install data")
	}
	if err := dataInitializer.ApplyOverrides(ctx, cfg); err != nil {
		log.Warn().Err(err).Msg("admin override errors; rejected entries retain environment values")
	}
	if err := cfg.ValidateStreamLifetime(); err != nil {
		log.Fatal().Err(err).Msg("invalid effective stream and billing lifetime configuration")
	}
	if err := dataInitializer.AdminConfigService.RebuildSnapshot(ctx); err != nil {
		log.Warn().Err(err).Msg("platform settings: initial snapshot rebuild")
	}
	startAdminConfigPoller(ctx, dataInitializer.AdminConfigService)
	environmentreports.Start(ctx, dataInitializer.AdminConfigService, cfg)

	application, err := CreateApplication()
	if err != nil {
		log.Fatal().Err(err).Msg("create application")
	}

	if cfg.GitHubAppID > 0 && application.OutcomeService != nil {
		client, err := githubsignals.New(cfg.GitHubAppID, cfg.GitHubPrivateKey, func() string {
			if rc := config.Runtime(); rc != nil {
				return rc.OAuthFrontendURL
			}
			return cfg.OAuthFrontendURL
		})
		if err != nil {
			log.Fatal().Err(err).Msg("configure GitHub evidence")
		}
		application.OutcomeService.ConfigureGitHub(client, cfg.GitHubWebhookSecret, cfg.GitHubBindings)
	}

	log.Info().
		Str("mode", string(mode)).
		Msg("core dispatcher initialized")

	jwksURL := os.Getenv("TOKEVO_DELEGATION_JWKS_URL")
	if jwksURL == "" {
		log.Fatal().Msg("TOKEVO_DELEGATION_JWKS_URL is required: core accepts only requests the gateway signed. Set it to the gateway's /.well-known/tokevo-authz-jwks.json")
	}
	audience := os.Getenv("TOKEVO_DELEGATION_AUDIENCE")
	if audience == "" {
		audience = contract.AudienceCore
	}
	keys, err := coreauth.NewJWKSClient(jwksURL, 5*time.Minute, nil)
	if err != nil {
		log.Fatal().Err(err).Msg("build JWKS client")
	}
	if err := keys.Refresh(ctx); err != nil {
		log.Warn().Err(err).Str("url", jwksURL).Msg("initial JWKS refresh failed; will retry on demand")
	}
	setJWKSClient(keys)
	application.HTTPServer.MountGatewayInboundMiddleware(coremw.AcceptGatewayJWT(coremw.AcceptGatewayJWTConfig{
		AcceptedAudience: audience,
		AllowedPurposes: []string{
			contract.PurposeCoreAccess,
			contract.PurposeResponsesToolCall,
		},
		PublicKeys: keys,
		Revocation: permissiveRevocation{},
	}, nil))
	log.Info().Str("audience", audience).Str("jwks_url", jwksURL).Msg("gateway signature check mounted")

	wireRuntimeMetrics(application)
	setMode(mode)
	wireProbes(application, mode)
	startMetricsListener(ctx, cfg.MetricsPort)

	application.Start(ctx, mode)
}

func wireProbes(app *Application, mode Mode) {
	switch mode {
	case ModeCore:
		app.HTTPServer.SetLivenessHandler(coreLivenessHandler(dbPingFunc()))
		app.HTTPServer.SetReadinessHandler(coreReadinessHandler(dbPingFunc(), migrationsReadyFunc()))
	}
}

func dbPingFunc() func(context.Context) error {
	return func(ctx context.Context) error {
		if database.DB == nil {
			return sql.ErrConnDone
		}
		sqlDB, err := database.DB.DB()
		if err != nil {
			return err
		}
		return sqlDB.PingContext(ctx)
	}
}

func newDataInitializer(ctx context.Context, cfg *config.Config, create func() (*DataInitializer, error)) (*DataInitializer, error) {
	if _, _, err := validatePriceSourceConfig(ctx, cfg); err != nil {
		return nil, err
	}
	return create()
}

func migrationsReadyFunc() func(context.Context) (bool, string) {
	return func(ctx context.Context) (bool, string) {
		if database.DB == nil {
			return false, "database not initialized"
		}
		return true, "ok"
	}
}

type permissiveRevocation struct{}

func (permissiveRevocation) IsRevoked(string) (bool, error) { return false, nil }

type jobOwner string

const (
	ownerCore jobOwner = "core"
)

func shouldRun(mode Mode, owner jobOwner) bool {
	return string(mode) == string(owner)
}

type startable interface {
	Start()
	Stop()
}

func jobIsAbsent(j startable) bool {
	if j == nil {
		return true
	}
	v := reflect.ValueOf(j)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	default:
		return false
	}
}

func runJob(mode Mode, owner jobOwner, name string, j startable) func() {
	log := logger.GetLogger()
	if jobIsAbsent(j) {
		log.Debug().
			Str("job", name).
			Msg("background job not constructed (feature disabled); nothing scheduled")
		return func() {}
	}
	if !shouldRun(mode, owner) {
		log.Debug().
			Str("job", name).
			Str("owner", string(owner)).
			Str("mode", string(mode)).
			Msg("background job skipped (owner != mode)")
		return func() {}
	}
	log.Info().
		Str("job", name).
		Str("owner", string(owner)).
		Str("mode", string(mode)).
		Msg("starting background job")
	j.Start()
	return j.Stop
}

func (application *Application) Start(parent context.Context, mode Mode) {
	log := logger.GetLogger()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	var eg errgroup.Group

	if serviceruntime.BoolEnv("PPROF_ENABLED") {
		pprofAddr := os.Getenv("PPROF_ADDR")
		if pprofAddr == "" {
			pprofAddr = "127.0.0.1:6060"
		}
		eg.Go(func() error {
			err := servePprof(ctx, pprofAddr)
			if err != nil {
				cancel()
			}
			return err
		})
	}

	if application.Crontab != nil && shouldRun(mode, ownerCore) {
		eg.Go(func() error {
			err := application.Crontab.Run(ctx)
			if err != nil {
				cancel()
			}
			return err
		})
	}

	if application.UsageTrackingService != nil {
		application.UsageTrackingService.ConfigureJournal(application.usageJournal(ctx, parent))
	}
	eg.Go(func() error {
		err := application.HTTPServer.Run(ctx)
		if err != nil {
			cancel()
		}
		return err
	})

	if application.UsageTrackingService != nil {
		cfg := config.GetGlobal()
		application.UsageTrackingService.ConfigureWriter(usagetracking.WriterConfig{
			BufferSize:    cfg.UsageWriterBuffer,
			BatchSize:     cfg.UsageWriterBatch,
			FlushInterval: time.Duration(cfg.UsageWriterFlushMS) * time.Millisecond,
		})
	}
	defer runJob(mode, ownerCore, "usage-batch-writer", application.UsageTrackingService)()
	if application.OutcomeService != nil && application.OutcomeService.GitHub != nil && shouldRun(mode, ownerCore) {
		eg.Go(func() error {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return nil
				case <-ticker.C:
					if err := application.OutcomeService.GitHub.Reconcile(ctx); err != nil {
						log.Warn().Err(err).Msg("GitHub evidence refresh failed")
					}
				}
			}
		})
	}

	if application.OutcomeService != nil && shouldRun(mode, ownerCore) {
		eg.Go(func() error {
			delay := 5 * time.Second
			timer := time.NewTimer(delay)
			defer timer.Stop()
			for {
				select {
				case <-ctx.Done():
					return nil
				case <-timer.C:
					if err := application.OutcomeService.Reconcile(ctx); err != nil {
						log.Error().Err(err).Msg("outcome_projection_pending")
						delay = nextOutcomeReconcileDelay(delay, true)
					} else {
						delay = nextOutcomeReconcileDelay(delay, false)
					}
					timer.Reset(delay)
				}
			}
		})
	}
	defer runJob(mode, ownerCore, "usage-partition-maintainer", application.UsagePartitionJob)()
	defer runJob(mode, ownerCore, "claude-pool-rekey", application.ClaudePoolRekeyJob)()
	defer runJob(mode, ownerCore, "byok-maintenance", application.BYOKMaintenanceJob)()
	defer runJob(mode, ownerCore, "service-principal-names", application.ServicePrincipalNamesJob)()
	defer runJob(mode, ownerCore, "response-route-reaper", application.ResponseRouteReaperJob)()
	defer runJob(mode, ownerCore, "budget-alerts", application.BudgetAlertJob)()
	defer runJob(mode, ownerCore, "capture-writer", application.CaptureService)()
	defer runJob(mode, ownerCore, "capture-uploader", application.CaptureUploader)()
	defer runJob(mode, ownerCore, "capture-retention", application.CaptureRetention)()
	defer runJob(mode, ownerCore, "capture-manifest", application.CaptureManifester)()
	defer runJob(mode, ownerCore, "capture-export", application.CaptureExporter)()
	defer runJob(mode, ownerCore, "capture-import", application.CaptureImporter)()
	defer runJob(mode, ownerCore, "langfuse-sync", application.LangfuseSyncer)()
	defer runJob(mode, ownerCore, "usage-reports", application.UsageReportJob)()
	defer runJob(mode, ownerCore, "guardrail-events", application.GuardrailService)()
	defer runJob(mode, ownerCore, "insights-summary", application.InsightsSummaryJob)()
	defer runJob(mode, ownerCore, "insights-link", application.InsightsLinkJob)()
	defer runJob(mode, ownerCore, "auth-sync-dispatcher", application.AuthSyncDispatcherJob)()
	defer runJob(mode, ownerCore, "billing-admission-reaper", application.BillingAdmissionReaperJob)()
	defer runJob(mode, ownerCore, "billing-lifecycle-dispatcher", application.BillingLifecycleDispatcherJob)()
	defer runJob(mode, ownerCore, "billing-charge-dispatcher", application.BillingChargeDispatcherJob)()
	defer runJob(mode, ownerCore, "billing-settlement-finalizer", application.BillingSettlementFinalizerJob)()
	defer runJob(mode, ownerCore, "billing-settlement-reconciler", application.BillingSettlementReconcilerJob)()

	defer runJob(mode, ownerCore, "org-provisioning-driver", application.OrgProvisioningDriverJob)()
	defer runJob(mode, ownerCore, "org-domain-recheck", application.OrgDomainRecheckJob)()

	if err := eg.Wait(); err != nil {
		log.Error().Err(err).Msg("runtime exited with error")
		os.Exit(1)
	}
}

func servePprof(ctx context.Context, addr string) error {
	srv := &http.Server{Addr: addr, ReadHeaderTimeout: 10 * time.Second}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func nextOutcomeReconcileDelay(current time.Duration, failed bool) time.Duration {
	if !failed {
		return 5 * time.Second
	}
	return min(current*2, 5*time.Minute)
}

func (application *Application) usageJournal(ctx, signals context.Context) usagetracking.JournalIntake {
	log := logger.GetLogger()
	dir := os.Getenv("USAGE_JOURNAL_DIR")
	if dir == "" {
		dir = "data/usage-journal"
	}
	mode := strings.ToLower(strings.TrimSpace(config.GetGlobal().UsageJournalMode))
	switch mode {
	case "file":
		journal, err := usagejournal.New(dir)
		if err != nil {
			log.Fatal().Err(err).Msg("cannot initialize durable usage journal")
		}
		log.Info().Str("mode", mode).Msg("usage journal: per-replica file journal")
		return journal
	case "", "db":
		if application.UsageJournalDB == nil {
			log.Fatal().Msg("USAGE_JOURNAL_MODE=db requires the core database")
		}
		fallback, err := usagejournal.New(dir)
		if err != nil {
			log.Warn().Err(err).Msg("usage journal file fallback unavailable; database outages will refuse usage intake")
			fallback = nil
		}
		journal := usagejournal.NewDB(application.UsageJournalDB, fallback, usagejournal.DBConfig{}, log)
		readyCtx, cancelReady := context.WithTimeout(ctx, 10*time.Second)
		err = journal.Ready(readyCtx)
		cancelReady()
		if err != nil {
			if stoppedDuringStartup(signals, err) {
				log.Info().Msg("shutdown signal received during startup; exiting")
				os.Exit(0)
			}
			log.Fatal().Err(err).Msg("USAGE_JOURNAL_MODE=db: the usage journal table is not usable")
		}
		drainCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		moved, err := journal.DrainAll(drainCtx)
		cancel()
		if err != nil {
			log.Warn().Err(err).Int("moved", moved).Msg("usage journal: leftover file entries not fully drained; replay keeps draining")
		} else if moved > 0 {
			log.Info().Int("moved", moved).Msg("usage journal: leftover file entries moved into the database journal")
		}
		log.Info().Str("mode", "db").Msg("usage journal: shared database journal")
		return journal
	default:
		log.Fatal().Str("mode", mode).Msg("USAGE_JOURNAL_MODE must be db or file")
		return nil
	}
}

func stoppedDuringStartup(signals context.Context, err error) bool {
	return signals.Err() != nil && errors.Is(err, context.Canceled)
}
