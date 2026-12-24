package jobs

import (
	"context"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/domain/billing/billingsettle"
)

const (
	chargeDispatcherLoop = "billing_charge_dispatcher"
	finalizerLoop        = "billing_settlement_finalizer"
	breakerWorkLoop      = "billing_breaker_work_drain"
	reconcilerLoop       = "billing_settlement_reconciler"
)

func recoverSettlementCycle(log zerolog.Logger, panics *atomic.Uint64, m SettlementMetrics, loop string) {
	r := recover()
	if r == nil {
		return
	}
	settlementMetricsOr(m).CyclePanic(loop)
	total := uint64(0)
	if panics != nil {
		total = panics.Add(1)
	}
	log.Error().
		Interface("panic", r).
		Str("loop", loop).
		Uint64("panics_total", total).
		Str("stack", string(debug.Stack())).
		Msg("PAGE: a billing settlement cycle panicked; the cycle was abandoned and the loop " +
			"continues. Money work is durable so nothing is lost, but a SUSTAINED rate on " +
			"tokevo_billing_job_panics_total means this loop is doing no work at all")
}

type BillingChargeDispatcherJob struct {
	panics     atomic.Uint64
	dispatcher *billingcharge.Dispatcher
	metrics    SettlementMetrics
	interval   time.Duration
	log        zerolog.Logger
	stop       chan struct{}
	stopOnce   sync.Once

	ctx       context.Context
	cancelCtx context.CancelFunc

	lastDLQ int64
}

func NewBillingChargeDispatcherJob(d *billingcharge.Dispatcher, m SettlementMetrics, interval time.Duration, log zerolog.Logger) *BillingChargeDispatcherJob {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ctx, cancel := newJobContext()
	return &BillingChargeDispatcherJob{
		dispatcher: d,
		metrics:    settlementMetricsOr(m),
		interval:   interval,
		ctx:        ctx,
		cancelCtx:  cancel,
		log:        log.With().Str("component", "billing-charge-dispatcher-job").Logger(),
		stop:       make(chan struct{}),
	}
}

func (j *BillingChargeDispatcherJob) jobContext() context.Context {
	if j.ctx == nil {
		return context.Background()
	}
	return j.ctx
}

func (j *BillingChargeDispatcherJob) PanicCount() uint64 {
	if j == nil {
		return 0
	}
	return j.panics.Load()
}

func (j *BillingChargeDispatcherJob) Start() {
	go j.run()
	j.log.Info().Dur("interval", j.interval).Msg("billing charge dispatcher started")
}

func (j *BillingChargeDispatcherJob) Stop() {
	j.stopOnce.Do(func() {
		if j.cancelCtx != nil {
			j.cancelCtx()
		}
		close(j.stop)
		j.log.Info().Msg("billing charge dispatcher stopped")
	})
}

func (j *BillingChargeDispatcherJob) run() {
	j.dispatch()
	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			j.dispatch()
		case <-j.stop:
			return
		}
	}
}

func (j *BillingChargeDispatcherJob) reportOutboxLag(res billingcharge.DispatchResult, err error) bool {
	if err != nil {
		j.log.Warn().Err(err).Msg("billing charge dispatch cycle failed; the outbox backlog is unmeasured")
		j.markOutboxLagUnknown()
		return false
	}
	j.metrics.ChargeOutboxLag(res.Pending, res.OldestPending, res.DLQDepth)
	return true
}

func (j *BillingChargeDispatcherJob) markOutboxLagUnknown() {
	j.metrics.ChargeOutboxLag(billingcharge.UnknownCount, billingcharge.UnknownAge, billingcharge.UnknownCount)
}

func (j *BillingChargeDispatcherJob) dispatch() {
	defer recoverSettlementCycle(j.log, &j.panics, j.metrics, chargeDispatcherLoop)

	if j.dispatcher == nil {
		return
	}
	measured := false
	defer func() {
		if !measured {
			j.markOutboxLagUnknown()
		}
	}()
	ctx, cancel := context.WithTimeout(j.jobContext(), 60*time.Second)
	defer cancel()

	res, err := j.dispatcher.DispatchPending(ctx)
	measured = true
	if !j.reportOutboxLag(res, err) {
		return
	}
	if res.Skipped {
		j.log.Debug().Msg("billing resolution delivery is disabled; envelopes are accumulating")
		return
	}
	if res.Delivered > 0 {
		j.log.Debug().Int("delivered", res.Delivered).Msg("billing resolutions delivered")
	}
	if res.Deferred > 0 {
		j.log.Warn().Int("deferred", res.Deferred).
			Int64("pending", res.Pending).
			Dur("oldest_pending", res.OldestPending).
			Msg("billing resolutions deferred — the customers' holds are still standing; " +
				"inspect billing_charge_outbox.last_error")
	}
	j.reportDLQ(res.DLQDepth)
}

func (j *BillingChargeDispatcherJob) reportDLQ(depth int64) {
	if depth < 0 {
		return
	}
	if depth > j.lastDLQ {
		j.log.Error().
			Int64("dead_lettered", depth).
			Int64("new_since_last_pass", depth-j.lastDLQ).
			Msg("undeliverable billing resolutions are accumulating in the dead-letter queue; " +
				"each one is a hold standing on the billing side until an operator redrives it")
	}
	j.lastDLQ = depth
}

type BillingSettlementFinalizerJob struct {
	panics    atomic.Uint64
	finalizer *billingsettle.Finalizer
	settler   *billingsettle.Settler
	metrics   SettlementMetrics
	interval  time.Duration
	log       zerolog.Logger
	stop      chan struct{}
	stopOnce  sync.Once

	ctx       context.Context
	cancelCtx context.CancelFunc
}

func NewBillingSettlementFinalizerJob(f *billingsettle.Finalizer, settler *billingsettle.Settler, m SettlementMetrics, interval time.Duration, log zerolog.Logger) *BillingSettlementFinalizerJob {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ctx, cancel := newJobContext()
	return &BillingSettlementFinalizerJob{
		finalizer: f,
		settler:   settler,
		metrics:   settlementMetricsOr(m),
		interval:  interval,
		ctx:       ctx,
		cancelCtx: cancel,
		log:       log.With().Str("component", "billing-settlement-finalizer-job").Logger(),
		stop:      make(chan struct{}),
	}
}

func (j *BillingSettlementFinalizerJob) jobContext() context.Context {
	if j.ctx == nil {
		return context.Background()
	}
	return j.ctx
}

func (j *BillingSettlementFinalizerJob) PanicCount() uint64 {
	if j == nil {
		return 0
	}
	return j.panics.Load()
}

func (j *BillingSettlementFinalizerJob) Start() {
	go j.run()
	j.log.Info().Dur("interval", j.interval).Msg("billing settlement finalizer started")
}

func (j *BillingSettlementFinalizerJob) Stop() {
	j.stopOnce.Do(func() {
		if j.cancelCtx != nil {
			j.cancelCtx()
		}
		close(j.stop)
		j.log.Info().Msg("billing settlement finalizer stopped")
	})
}

func (j *BillingSettlementFinalizerJob) run() {
	j.sweep()
	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			j.sweep()
		case <-j.stop:
			return
		}
	}
}

const breakerWorkBatch = 50

func (j *BillingSettlementFinalizerJob) drainBreakerWork() {
	defer recoverSettlementCycle(j.log, &j.panics, j.metrics, breakerWorkLoop)

	if j.settler == nil {
		return
	}
	depthReported := false
	defer func() {
		if !depthReported {
			j.metrics.BreakerWorkPending(billingcharge.UnknownCount)
		}
	}()
	ctx, cancel := context.WithTimeout(j.jobContext(), breakerWorkDrainTimeout)
	defer cancel()

	drained, failedTrips, err := j.settler.DrainBreakerWork(ctx, breakerWorkBatch)
	if err != nil {
		j.log.Warn().Err(err).Msg("could not read the owed failed-interaction breaker work; " +
			"the owed depth is unmeasured")
		return
	}
	if drained > 0 || failedTrips > 0 {
		j.log.Info().Int("drained", drained).Int("failed", failedTrips).
			Msg("discharged failed-interaction breaker work (AT-14)")
	}
	j.reportBreakerWorkDepth()
	depthReported = true
}

func (j *BillingSettlementFinalizerJob) reportBreakerWorkDepth() {
	ctx, cancel := context.WithTimeout(j.jobContext(), 15*time.Second)
	defer cancel()

	pending, err := j.settler.PendingBreakerWork(ctx)
	if err != nil {
		j.log.Warn().Err(err).Msg("could not read the owed breaker-work depth; it is unmeasured")
		j.metrics.BreakerWorkPending(billingcharge.UnknownCount)
		return
	}
	j.metrics.BreakerWorkPending(pending)
}

const breakerWorkDrainTimeout = time.Minute

func (j *BillingSettlementFinalizerJob) sweep() {
	defer recoverSettlementCycle(j.log, &j.panics, j.metrics, finalizerLoop)

	j.drainBreakerWork()

	if j.finalizer == nil {
		return
	}

	backlogReported := false
	defer func() {
		if !backlogReported {
			j.metrics.UncertainBacklog(billingcharge.UnknownCount)
		}
	}()

	ctx, cancel := context.WithTimeout(j.jobContext(), 5*time.Minute)
	defer cancel()

	res, err := j.finalizer.Sweep(ctx)
	if err != nil {
		j.log.Warn().Err(err).Msg("billing settlement finalizer sweep failed; the UNCERTAIN " +
			"backlog is unmeasured")
		return
	}
	j.metrics.UncertainBacklog(res.Backlog)
	backlogReported = true
	if res.Settled > 0 || res.Claimed > 0 {
		j.log.Info().
			Int("claimed", res.Claimed).
			Int("settled", res.Settled).
			Int("deferred", res.Deferred).
			Int("fenced_out", res.FencedOut).
			Msg("billing settlement finalizer swept")
	}
	if res.Failed > 0 {
		j.log.Error().Int("failed", res.Failed).
			Msg("settlements failed to commit — the customers' holds are still standing; " +
				"inspect billing_attempts.last_error")
	}
	if res.Backlog > 0 {
		reportUncertainBacklogAlert(j.log, res.Backlog, res.Deferred)
	}
}

type BillingSettlementReconcilerJob struct {
	panics     atomic.Uint64
	reconciler *billingsettle.Reconciler
	metrics    SettlementMetrics
	enabled    bool
	interval   time.Duration
	log        zerolog.Logger
	stop       chan struct{}
	stopOnce   sync.Once

	ctx       context.Context
	cancelCtx context.CancelFunc
}

func NewBillingSettlementReconcilerJob(r *billingsettle.Reconciler, m SettlementMetrics, enabled bool, interval time.Duration, log zerolog.Logger) *BillingSettlementReconcilerJob {
	if interval <= 0 {
		interval = time.Minute
	}
	ctx, cancel := newJobContext()
	return &BillingSettlementReconcilerJob{
		reconciler: r,
		metrics:    settlementMetricsOr(m),
		enabled:    enabled,
		interval:   interval,
		ctx:        ctx,
		cancelCtx:  cancel,
		log:        log.With().Str("component", "billing-settlement-reconciler-job").Logger(),
		stop:       make(chan struct{}),
	}
}

func (j *BillingSettlementReconcilerJob) jobContext() context.Context {
	if j.ctx == nil {
		return context.Background()
	}
	return j.ctx
}

func (j *BillingSettlementReconcilerJob) PanicCount() uint64 {
	if j == nil {
		return 0
	}
	return j.panics.Load()
}

func (j *BillingSettlementReconcilerJob) Start() {
	if !j.enabled {
		j.log.Warn().Msg("billing settlement reconciliation is DISABLED " +
			"(TOKEVO_BILLING_RECONCILE_ENABLED); nothing is checking that every settled " +
			"attempt has exactly one delivered resolution")
		return
	}
	go j.run()
	j.log.Info().Dur("interval", j.interval).Msg("billing settlement reconciler started")
}

func (j *BillingSettlementReconcilerJob) Stop() {
	j.stopOnce.Do(func() {
		if j.cancelCtx != nil {
			j.cancelCtx()
		}
		if j.enabled {
			j.log.Info().Msg("billing settlement reconciler stopped")
		}
		close(j.stop)
	})
}

func (j *BillingSettlementReconcilerJob) run() {
	j.check()
	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			j.check()
		case <-j.stop:
			return
		}
	}
}

func (j *BillingSettlementReconcilerJob) markReconcileStateUnknown() {
	j.metrics.ReconcileState(billingcharge.UnknownCount, billingcharge.UnknownCount)
}

func (j *BillingSettlementReconcilerJob) check() {
	defer recoverSettlementCycle(j.log, &j.panics, j.metrics, reconcilerLoop)

	if j.reconciler == nil {
		return
	}
	reported := false
	defer func() {
		if !reported {
			j.markReconcileStateUnknown()
		}
	}()
	ctx, cancel := context.WithTimeout(j.jobContext(), 2*time.Minute)
	defer cancel()

	rep, err := j.reconciler.Check(ctx)
	if err != nil {
		j.log.Warn().Err(err).Msg("billing settlement reconciliation pass failed; " +
			"the settlement consistency figures are unmeasured")
		return
	}
	history, err := j.reconciler.CheckHistorical(ctx)
	if err != nil {
		j.log.Warn().Err(err).Msg("historical reconciliation failed")
		return
	}
	rep.Inconsistent += history.Inconsistent
	rep.Checked += history.Checked
	reported = true
	j.metrics.ReconcileState(rep.Inconsistent, rep.UndeliveredEnvelopes)
	if rep.Clean() {
		j.log.Debug().Int64("checked", rep.Checked).
			Int64("dead_lettered", rep.DeadLettered).
			Msg("billing settlement reconciliation clean")
		return
	}
	j.log.Error().
		Int64("checked", rep.Checked).
		Int64("inconsistent", rep.Inconsistent).
		Int64("undelivered", rep.UndeliveredEnvelopes).
		Int64("dead_lettered", rep.DeadLettered).
		Int("reported", len(rep.Findings)).
		Msg("billing settlement reconciliation found inconsistencies; the watermark has NOT " +
			"advanced past them, so they will be re-reported until repaired")
}
