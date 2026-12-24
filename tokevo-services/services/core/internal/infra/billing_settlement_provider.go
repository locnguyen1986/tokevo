package infrastructure

import (
	"os"

	"github.com/google/wire"
	"github.com/rs/zerolog"

	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingbreaker"
	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/handlers/billing/billingops"
	"tokevo/core/internal/infra/billing"
	"tokevo/core/internal/infra/database/repository/billing/billingchargerepo"
	"tokevo/core/internal/infra/database/repository/billing/billingsettlerepo"
	"tokevo/core/internal/infra/database/transaction"
	"tokevo/core/internal/infra/jobs"
)

var BillingSettlementProvider = wire.NewSet(
	ProvideBillingOpsHandler,
	ProvidePricingBreakerHandler,
	ProvideSettlementResolutions,
	ProvideChargeOutboxRepository,
	ProvideSettlementUsageWriter,
	ProvideSettlementBreakerTripper,
	ProvideProviderEvidence,
	ProvideSettlementDeps,
	ProvideSettler,
	ProvideSettlementFinalizerConfig,
	ProvideSettlementFinalizer,
	ProvideSettlementReconciler,
	ProvideSettlementOps,
	ProvideChargeDispatcherConfig,
	ProvideChargeDispatcher,
	ProvideBillingChargeDispatcherJob,
	ProvideBillingSettlementFinalizerJob,
	ProvideBillingSettlementReconcilerJob,

	wire.Bind(new(billingsettle.SettlementEvidence), new(*billingsettlerepo.PostgresRepository)),
	wire.Bind(new(billingsettle.Resolutions), new(*billingsettlerepo.PostgresRepository)),
	wire.Bind(new(billingsettle.Observations), new(*billingsettlerepo.PostgresRepository)),
	wire.Bind(new(billingsettle.BreakerWork), new(*billingsettlerepo.PostgresRepository)),
	wire.Bind(new(billingsettle.RepairRepository), new(*billingsettlerepo.PostgresRepository)),
	wire.Bind(new(billingsettle.ReconcileRepository), new(*billingsettlerepo.PostgresRepository)),
	wire.Bind(new(billingcharge.Repository), new(*billingchargerepo.PostgresRepository)),
	wire.Bind(new(billingsettle.Outbox), new(*billingchargerepo.PostgresRepository)),
	wire.Bind(new(billingsettle.UsageWriter), new(*billing.SettlementUsageWriter)),
	wire.Bind(new(billingsettle.BreakerTripper), new(*billing.SettlementBreakerTripper)),
)

func ProvideSettlementResolutions(db *transaction.Database) *billingsettlerepo.PostgresRepository {
	return billingsettlerepo.NewPostgresRepository(db)
}

func ProvideChargeOutboxRepository(db *transaction.Database) *billingchargerepo.PostgresRepository {
	return billingchargerepo.NewPostgresRepository(db)
}

func ProvideSettlementUsageWriter(svc *tokenusage.Service) *billing.SettlementUsageWriter {
	return billing.NewSettlementUsageWriter(svc)
}

func ProvideSettlementBreakerTripper(b *billingbreaker.Breaker) *billing.SettlementBreakerTripper {
	return billing.NewSettlementBreakerTripper(b)
}

func ProvideProviderEvidence() billingsettle.ProviderEvidence {
	return billing.NoProviderEvidence{}
}

func ProvideSettlementDeps(
	evidence billingsettle.SettlementEvidence,
	attempts billingattempt.Repository,
	uow billingattempt.UnitOfWork,
	resolutions billingsettle.Resolutions,
	observations billingsettle.Observations,
	usage billingsettle.UsageWriter,
	limits billingsettle.LimitFinalizer,
	outbox billingsettle.Outbox,
	breaker billingsettle.BreakerTripper,
	breakerWork billingsettle.BreakerWork,
	clock billingsettle.Clock,
) billingsettle.Deps {
	return billingsettle.Deps{
		Evidence:     evidence,
		Attempts:     attempts,
		UOW:          uow,
		Resolutions:  resolutions,
		Observations: observations,
		Usage:        usage,
		Limits:       limits,
		Outbox:       outbox,
		Breaker:      breaker,
		BreakerWork:  breakerWork,
		Clock:        clock,
	}
}

func ProvideSettler(deps billingsettle.Deps, log zerolog.Logger) *billingsettle.Settler {
	return billingsettle.NewSettler(deps, log)
}

func ProvideSettlementFinalizerConfig(cfg *config.Config) billingsettle.FinalizerConfig {
	return billingsettle.FinalizerConfig{
		Batch:   cfg.BillingFinalizerBatch,
		Lease:   cfg.BillingFinalizerLease,
		OwnerID: workerID("billing-finalizer"),
	}
}

func ProvideSettlementFinalizer(
	settler *billingsettle.Settler,
	attempts billingattempt.Repository,
	providers billingattempt.ProviderRepository,
	evidence billingsettle.ProviderEvidence,
	clock billingsettle.Clock,
	cfg billingsettle.FinalizerConfig,
	log zerolog.Logger,
) *billingsettle.Finalizer {
	return billingsettle.NewFinalizer(settler, attempts, providers, evidence, clock, cfg, log)
}

func ProvideSettlementReconciler(
	repo billingsettle.ReconcileRepository,
	clock billingsettle.Clock,
	cfg *config.Config,
	log zerolog.Logger,
) *billingsettle.Reconciler {
	return billingsettle.NewReconciler(repo, clock, cfg.BillingReconcileBatch, log)
}

func ProvideSettlementOps(
	outbox billingcharge.Repository,
	repairs billingsettle.RepairRepository,
	uow billingattempt.UnitOfWork,
	clock billingsettle.Clock,
	log zerolog.Logger,
) *billingsettle.Ops {
	return billingsettle.NewOps(outbox, repairs, uow, clock, log)
}

func workerID(prefix string) string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown-host"
	}
	return prefix + "@" + host
}

func ProvideChargeDispatcherConfig(cfg *config.Config) billingcharge.DispatcherConfig {
	return billingcharge.DispatcherConfig{
		Batch:       cfg.BillingChargeDispatchBatch,
		ClaimLease:  cfg.BillingChargeClaimLease,
		BackoffBase: cfg.BillingChargeBackoffBase,
		BackoffMax:  cfg.BillingChargeBackoffMax,
		MaxAttempts: cfg.BillingChargeMaxAttempts,
	}
}

func ProvideChargeDispatcher(
	repo billingcharge.Repository,
	resolver billingcharge.Resolver,
	gate billingcharge.DeliveryGate,
	clock billingcharge.Clock,
	cfg billingcharge.DispatcherConfig,
	log zerolog.Logger,
) *billingcharge.Dispatcher {
	return billingcharge.NewDispatcher(repo, resolver, gate, clock,
		workerID("billing-charge-dispatcher"), cfg, log)
}

func ProvideBillingChargeDispatcherJob(
	d *billingcharge.Dispatcher,
	m jobs.SettlementMetrics,
	cfg *config.Config,
	log zerolog.Logger,
) *jobs.BillingChargeDispatcherJob {
	return jobs.NewBillingChargeDispatcherJob(d, m, cfg.BillingChargeDispatchInterval, log)
}

func ProvideBillingSettlementFinalizerJob(
	f *billingsettle.Finalizer,
	settler *billingsettle.Settler,
	m jobs.SettlementMetrics,
	cfg *config.Config,
	log zerolog.Logger,
) *jobs.BillingSettlementFinalizerJob {
	return jobs.NewBillingSettlementFinalizerJob(f, settler, m, cfg.BillingFinalizerInterval, log)
}

func ProvideBillingSettlementReconcilerJob(
	r *billingsettle.Reconciler,
	m jobs.SettlementMetrics,
	cfg *config.Config,
	log zerolog.Logger,
) *jobs.BillingSettlementReconcilerJob {
	return jobs.NewBillingSettlementReconcilerJob(r, m,
		cfg.BillingReconcileEnabled, cfg.BillingReconcileInterval, log)
}

func ProvideBillingOpsHandler(
	ops *billingsettle.Ops,
	outbox billingcharge.Repository,
	log zerolog.Logger,
) *billingops.Handler {
	return billingops.NewHandler(ops, outbox, log)
}

func ProvidePricingBreakerHandler(
	breaker *billingbreaker.Breaker,
	auditLog *audit.AdminAuditLogger,
	log zerolog.Logger,
) *billingops.BreakerHandler {
	return billingops.NewBreakerHandler(breaker, auditLog, log)
}
