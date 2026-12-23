package infrastructure

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/google/wire"
	"github.com/rs/zerolog"

	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingbreaker"
	"tokevo/core/internal/domain/billing/billingceiling"
	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/domain/billing/billingoutbox"
	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/handlers/billing/billingadmin"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/billing"
	"tokevo/core/internal/infra/database/repository/billing/billingbreakerrepo"
	"tokevo/core/internal/infra/database/transaction"
	"tokevo/core/internal/infra/jobs"
)

var BillingProvider = wire.NewSet(
	ProvideBillingClientConfig,
	ProvideBillingOpsClient,
	ProvideBillingAdminHandler,
	ProvideBillingAuthorizationClient,
	ProvideBillingStatusClient,
	ProvideBillingActivationSource,
	ProvideBillingUnitOfWork,
	ProvideBillingClock,
	ProvideBillingIDSource,
	ProvideBillingLimitReserver,
	ProvideBillingSubjectResolver,
	ProvideBillingBreakerRepository,
	ProvideBillingOverageBreaker,
	ProvideBillingBreakerGate,
	ProvideBillingCeilingConfig,
	ProvideBillingCoordinatorConfig,
	ProvideBillingCoordinatorDeps,
	ProvideBillingCoordinator,
	ProvideBillingReaper,
	ProvideBillingAdmissionReaperJob,
	ProvideBillingLifecycleSender,
	ProvideBillingOutboxService,
	ProvideBillingOutboxDispatcher,
	ProvideBillingLifecycleDispatcherJob,
	ProvideOrgLifecycleAdapter,
	ProvideOrgLifecycleWiring,
	ProvideCreditGate,

	wire.Bind(new(billingadmission.AuthorizationClient), new(*billing.AuthorizationClient)),
	wire.Bind(new(billingadmission.ActivationSource), new(*billing.CachedActivationSource)),
	wire.Bind(new(billingadmission.SubjectStatusSource), new(*billing.CachedActivationSource)),
	wire.Bind(new(billingoutbox.DeliveryGate), new(*billing.CachedActivationSource)),
	wire.Bind(new(billing.SubjectSnapshotSource), new(*billing.StatusClient)),
	wire.Bind(new(billingattempt.UnitOfWork), new(*billing.UnitOfWork)),
	wire.Bind(new(billingadmission.LimitReserver), new(*billing.LimitReserver)),
	wire.Bind(new(billingadmission.SubjectResolver), new(*billing.SubjectResolver)),
	wire.Bind(new(billingadmission.BreakerGate), new(*billing.BreakerGate)),
	wire.Bind(new(billingbreaker.Repository), new(*billingbreakerrepo.PostgresRepository)),
	wire.Bind(new(billingoutbox.Sender), new(*billing.LifecycleSender)),

	wire.Bind(new(billingsettle.LimitFinalizer), new(*billing.LimitReserver)),
	wire.Bind(new(billingsettle.Clock), new(billing.SystemClock)),
	wire.Bind(new(billingcharge.Clock), new(billing.SystemClock)),
	wire.Bind(new(billingcharge.Resolver), new(*billing.AuthorizationClient)),
	wire.Bind(new(billingcharge.DeliveryGate), new(*billing.AuthorizationClient)),
)

func ProvideBillingOpsClient(cfg *config.Config) *billing.OpsClient {
	return billing.NewOpsClient(billing.OpsClientConfig{
		BaseURL: cfg.BillingURL,
		Token:   cfg.BillingOpsToken,
	})
}

func ProvideBillingAdminHandler(client *billing.OpsClient, log zerolog.Logger) *billingadmin.Handler {
	return billingadmin.NewHandler(client, log)
}

func ProvideBillingClientConfig(cfg *config.Config) billing.ClientConfig {
	return billing.ClientConfig{
		BaseURL:      cfg.BillingURL,
		ServiceToken: cfg.BillingServiceToken,
		TokenScope:   cfg.BillingServiceTokenScope,
		Timeout:      cfg.BillingHTTPTimeout,
	}
}

func ProvideBillingAuthorizationClient(cc billing.ClientConfig, log zerolog.Logger) *billing.AuthorizationClient {
	return billing.NewAuthorizationClient(cc, log)
}

func ProvideBillingStatusClient(cc billing.ClientConfig, log zerolog.Logger) *billing.StatusClient {
	return billing.NewStatusClient(cc, log)
}

func ProvideBillingActivationSource(
	cfg *config.Config,
	src billing.SubjectSnapshotSource,
	log zerolog.Logger,
) (*billing.CachedActivationSource, error) {
	ceiling := billing.ModeCeiling(cfg.BillingMode)
	out, err := billing.NewCachedActivationSource(src, ceiling, cfg.BillingClockSkewAllowance, log)
	if err != nil {
		return nil, fmt.Errorf("billing activation: %w", err)
	}
	log.Info().
		Str("billing_mode_ceiling", string(ceiling)).
		Bool("billing_peer_configured", cfg.BillingURL != "" && cfg.BillingServiceToken != "").
		Dur("clock_skew_allowance", cfg.BillingClockSkewAllowance).
		Msg("billing activation cache installed; per-org activation is billing's to decide and " +
			"this ceiling bounds what this process will act on")
	return out, nil
}

func ProvideBillingSubjectResolver(orgs billing.OrgReader) *billing.SubjectResolver {
	return billing.NewSubjectResolver(orgs)
}

func ProvideBillingBreakerRepository(db *transaction.Database) *billingbreakerrepo.PostgresRepository {
	return billingbreakerrepo.NewPostgresRepository(db)
}

func ProvideBillingOverageBreaker(repo billingbreaker.Repository, log zerolog.Logger) *billingbreaker.Breaker {
	return billingbreaker.New(repo, nil, 0, log)
}

func ProvideBillingBreakerGate(b *billingbreaker.Breaker) *billing.BreakerGate {
	return billing.NewBreakerGate(b)
}

func ProvideBillingCeilingConfig(cfg *config.Config) billingceiling.Config {
	return billingceiling.Config{
		InputSafetyBasisPoints:    cfg.BillingCeilingInputSafetyBasisPoints,
		OpaqueInputEnvelopeTokens: cfg.BillingCeilingOpaqueInputEnvelopeTokens,
	}
}

func ProvideBillingUnitOfWork(db *transaction.Database) *billing.UnitOfWork {
	return billing.NewUnitOfWork(db)
}

func ProvideBillingClock() billing.SystemClock { return billing.SystemClock{} }

func ProvideBillingIDSource() billing.UUIDSource { return billing.UUIDSource{} }

func ProvideBillingLimitReserver(svc *usagelimits.Service) *billing.LimitReserver {
	return billing.NewLimitReserver(svc)
}

func ProvideBillingCoordinatorConfig(cfg *config.Config) billingadmission.Config {
	return billingadmission.Config{
		Currency:                "USD",
		SettlementPolicyVersion: billingadmission.DefaultSettlementPolicyVersion,
		MaxRequestDuration:      cfg.BillingMaxRequestDuration,
		ClockSkewAllowance:      cfg.BillingClockSkewAllowance,
		EvidenceWindow:          cfg.BillingEvidenceWindow,
		StatusLeaseMaxLifetime:  cfg.BillingActivationLeaseTTL,
		MaxInFlightPerSubject:   cfg.BillingMaxInFlightPerSubject,
		MaxExposurePerSubject:   cfg.BillingMaxExposurePerSubjectDecimal(),
	}
}

func ProvideBillingCoordinatorDeps(
	attempts billingattempt.Repository,
	providers billingattempt.ProviderRepository,
	uow billingattempt.UnitOfWork,
	limits billingadmission.LimitReserver,
	client billingadmission.AuthorizationClient,
	activation billingadmission.ActivationSource,
	status billingadmission.SubjectStatusSource,
	breaker billingadmission.BreakerGate,
	exposure billingadmission.ExposureReader,
	clock billing.SystemClock,
	ids billing.UUIDSource,
) billingadmission.Deps {
	return billingadmission.Deps{
		Attempts:   attempts,
		Providers:  providers,
		UOW:        uow,
		Limits:     limits,
		Billing:    client,
		Activation: activation,
		Status:     status,
		Breaker:    breaker,
		Exposure:   exposure,
		Clock:      clock,
		IDs:        ids,
	}
}

func ProvideBillingCoordinator(
	deps billingadmission.Deps,
	coordCfg billingadmission.Config,
	log zerolog.Logger,
) *billingadmission.Coordinator {
	return billingadmission.NewCoordinator(deps, coordCfg, log)
}

func ProvideCreditGate(
	coord *billingadmission.Coordinator,
	subjects billingadmission.SubjectResolver,
	catalog pricing.CatalogSource,
	activation *billing.CachedActivationSource,
	ceilingCfg billingceiling.Config,
	reserver billingadmission.LimitReserver,
	settler *billingsettle.Settler,
	usage *usagetracking.Service,
	cfg *config.Config,
	log zerolog.Logger,
) *creditgate.Gate {
	return creditgate.New(creditgate.Deps{
		Coordinator: coord,
		Subjects:    subjects,
		Catalog:     catalog,
		Enabled:     activation.DeliveryEnabled,
		Authority:   func() bool { return activation.Ceiling() == billing.CeilingAuthority },
		Reserver:    reserver,
		Ceiling:     ceilingCfg,
		MaxImages:   cfg.BillingMaxImagesPerRequest,
		WebSearches: cfg.BillingMaxWebSearchesPerRequest,
		MaxChoices:  cfg.BillingMaxChoicesPerRequest,

		Settler:        settler,
		Usage:          usage,
		PersistTimeout: cfg.BillingSettlePersistTimeout,
	}, log)
}

func ProvideBillingReaper(c *billingadmission.Coordinator) *billingadmission.Reaper {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown-host"
	}
	return billingadmission.NewReaper(c, 0, "billing-reaper@"+host, 0, 0)
}

func ProvideBillingAdmissionReaperJob(
	reaper *billingadmission.Reaper,
	client *billing.AuthorizationClient,
	attempts billingattempt.Repository,
	cfg *config.Config,
	log zerolog.Logger,
) *jobs.BillingAdmissionReaperJob {
	enabled := cfg != nil && cfg.BillingJobsEnabled
	interval := time.Duration(0)
	if cfg != nil {
		interval = cfg.BillingReaperInterval
	}
	if !enabled && cfg != nil && (cfg.BillingURL == "" || cfg.BillingServiceToken == "") {
		log.Warn().Msg("billing loops are disabled and no billing peer is configured; " +
			"if outstanding work forces them on, compensations that need the peer cannot " +
			"complete until TOKEVO_BILLING_URL and TOKEVO_BILLING_SERVICE_TOKEN are set")
	}
	return jobs.NewBillingAdmissionReaperJob(
		reaper, client, interval, enabled, unfinishedAttempts{attempts}, log)
}

type unfinishedAttempts struct{ repo billingattempt.Repository }

func (u unfinishedAttempts) Pending(ctx context.Context) (int64, error) {
	if u.repo == nil {
		return 0, nil
	}
	return u.repo.CountUnfinished(ctx)
}

type pendingOutbox struct{ repo billingoutbox.Repository }

func (p pendingOutbox) Pending(ctx context.Context) (int64, error) {
	if p.repo == nil {
		return 0, nil
	}
	return p.repo.PendingCount(ctx)
}

func ProvideBillingLifecycleSender(cc billing.ClientConfig, log zerolog.Logger) *billing.LifecycleSender {
	cc.Timeout = 0
	return billing.NewLifecycleSender(cc, log)
}

func ProvideBillingOutboxService(
	repo billingoutbox.Repository,
	versions billingoutbox.VersionAllocator,
	clock billing.SystemClock,
	ids billing.UUIDSource,
) *billingoutbox.Service {
	return billingoutbox.NewService(repo, versions, clock, ids)
}

func ProvideBillingOutboxDispatcher(
	repo billingoutbox.Repository,
	sender billingoutbox.Sender,
	gate billingoutbox.DeliveryGate,
	clock billing.SystemClock,
	log zerolog.Logger,
) *billingoutbox.Dispatcher {
	return billingoutbox.NewDispatcher(repo, sender, gate, clock, billingoutbox.DispatcherConfig{}, log)
}

func ProvideOrgLifecycleAdapter(outbox *billingoutbox.Service) *billing.OrgLifecycleAdapter {
	return billing.NewOrgLifecycleAdapter(outbox)
}

func ProvideOrgLifecycleWiring(
	orgSvc *organization.Service,
	adapter *billing.OrgLifecycleAdapter,
	uow *billing.UnitOfWork,
	cfg *config.Config,
	log zerolog.Logger,
) billing.OrgLifecycleWiring {
	if orgSvc == nil || adapter == nil || uow == nil {
		return billing.OrgLifecycleWiring{}
	}
	if cfg == nil || !cfg.BillingJobsEnabled {
		log.Info().Msg("billing lifecycle emission is off (TOKEVO_BILLING_JOBS_ENABLED=false); " +
			"organizations are reported to billing when it is switched on")
		return billing.OrgLifecycleWiring{}
	}
	orgSvc.SetBillingLifecycle(adapter, uow)
	log.Info().Msg("organization lifecycle facts are emitted to the billing outbox")
	return billing.OrgLifecycleWiring{}
}

func ProvideBillingLifecycleDispatcherJob(
	dispatcher *billingoutbox.Dispatcher,
	source *billingoutbox.Service,
	outbox billingoutbox.Repository,
	cfg *config.Config,
	log zerolog.Logger,
) *jobs.BillingLifecycleDispatcherJob {
	enabled := cfg != nil && cfg.BillingJobsEnabled
	interval := time.Duration(0)
	if cfg != nil {
		interval = cfg.BillingOutboxDispatchInterval
	}
	return jobs.NewBillingLifecycleDispatcherJob(
		dispatcher, interval, enabled, pendingOutbox{outbox}, log).WithSource(source)
}
