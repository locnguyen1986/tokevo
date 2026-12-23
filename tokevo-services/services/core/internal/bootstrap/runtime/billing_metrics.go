package runtime

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/infra/jobs"
)

var (
	billingChargeOutboxPendingGauge = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_billing_charge_outbox_pending",
		Help: "Settlement resolutions committed in core and not yet delivered to billing. Each one is a customer hold still standing. -1 means the count could not be read — alert on < 0 for 5m, and NEVER read a negative value as an empty queue.",
	})

	billingChargeOutboxOldestGauge = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_billing_charge_outbox_oldest_seconds",
		Help: "Age of the oldest undelivered settlement resolution, in seconds. 0 when the outbox is empty; -1 means the age could not be read — alert on < 0 for 5m.",
	})

	billingChargeOutboxDLQGauge = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_billing_charge_outbox_dead_lettered",
		Help: "Settlement resolutions parked as undeliverable. Above zero requires an audited operator redrive; -1 means the count could not be read — alert on < 0 for 5m.",
	})

	billingAttemptsUncertainGauge = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_billing_attempts_uncertain",
		Help: "Billing attempts in UNCERTAIN, each holding customer credit until the finalizer resolves it (ADR-0002 AT-11). -1 means the finalizer has not run or could not read the table — alert on < 0 for 5m, and never read a negative value as an empty backlog.",
	})

	billingReconcileInconsistentGauge = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_billing_reconcile_inconsistent",
		Help: "Settlement inconsistencies found by the last reconciliation pass. -1 when reconciliation has never run.",
	})

	billingReconcileUndeliveredGauge = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_billing_reconcile_undelivered",
		Help: "Undelivered settlement resolutions as seen by the reconciler. -1 when reconciliation has never run.",
	})

	billingBreakerWorkPendingGauge = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "tokevo_billing_breaker_work_pending",
		Help: "AZ-29 breaker trips owed by failed provider interactions (AT-14) and not yet discharged. Each row is a route that may be mispriced and is still serving. -1 means the depth could not be read — alert on < 0 for 5m.",
	})

	billingJobPanicsCounter = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "tokevo_billing_settlement_job_panics_total",
		Help: "Core settlement-loop passes that panicked and were recovered, by loop. Any non-zero rate means a loop is skipping work; a sustained one means it is doing none. Distinct from the billing service's own tokevo_billing_job_panics_total, which is a different label set on a different registry.",
	}, []string{"loop"})
)

func init() {
	promRegistry.MustRegister(
		billingChargeOutboxPendingGauge,
		billingChargeOutboxOldestGauge,
		billingChargeOutboxDLQGauge,
		billingAttemptsUncertainGauge,
		billingReconcileInconsistentGauge,
		billingReconcileUndeliveredGauge,
		billingBreakerWorkPendingGauge,
		billingJobPanicsCounter,
	)
	promRegistry.MustRegister(billingsettle.PrometheusCollectors()...)
	markBillingGaugesUnknown()
}

func markBillingGaugesUnknown() {
	billingReconcileInconsistentGauge.Set(-1)
	billingReconcileUndeliveredGauge.Set(-1)
	billingChargeOutboxPendingGauge.Set(-1)
	billingChargeOutboxOldestGauge.Set(-1)
	billingChargeOutboxDLQGauge.Set(-1)
	billingAttemptsUncertainGauge.Set(-1)
	billingBreakerWorkPendingGauge.Set(-1)
}

type billingSettlementMetrics struct{}

var _ jobs.SettlementMetrics = billingSettlementMetrics{}

func (billingSettlementMetrics) ChargeOutboxLag(pending int64, oldest time.Duration, deadLettered int64) {
	billingChargeOutboxPendingGauge.Set(float64(pending))
	billingChargeOutboxOldestGauge.Set(oldest.Seconds())
	billingChargeOutboxDLQGauge.Set(float64(deadLettered))
}

func (billingSettlementMetrics) UncertainBacklog(n int64) {
	billingAttemptsUncertainGauge.Set(float64(n))
}

func (billingSettlementMetrics) BreakerWorkPending(n int64) {
	billingBreakerWorkPendingGauge.Set(float64(n))
}

func (billingSettlementMetrics) ReconcileState(inconsistent, undelivered int64) {
	billingReconcileInconsistentGauge.Set(float64(inconsistent))
	billingReconcileUndeliveredGauge.Set(float64(undelivered))
}

func (billingSettlementMetrics) CyclePanic(loop string) {
	billingJobPanicsCounter.WithLabelValues(loop).Inc()
}

func ProvideBillingSettlementMetrics() jobs.SettlementMetrics { return billingSettlementMetrics{} }
