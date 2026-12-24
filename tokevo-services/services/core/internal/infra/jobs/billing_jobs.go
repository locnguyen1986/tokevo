package jobs

import (
	"context"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingoutbox"
)

type BillingAdmissionReaperJob struct {
	panics   atomic.Uint64
	reaper   *billingadmission.Reaper
	interval time.Duration
	log      zerolog.Logger
	stop     chan struct{}
	stopOnce sync.Once

	mismatches     ProtocolMismatchCounter
	lastMismatches int64

	enabled bool
	pending PendingWorkCounter

	ctx       context.Context
	cancelCtx context.CancelFunc
}

type ProtocolMismatchCounter interface {
	ProtocolMismatches() int64
}

func NewBillingAdmissionReaperJob(
	reaper *billingadmission.Reaper,
	mismatches ProtocolMismatchCounter,
	interval time.Duration,
	enabled bool,
	pending PendingWorkCounter,
	log zerolog.Logger,
) *BillingAdmissionReaperJob {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ctx, cancel := newJobContext()
	return &BillingAdmissionReaperJob{
		reaper:     reaper,
		mismatches: mismatches,
		interval:   interval,
		enabled:    enabled,
		pending:    pending,
		ctx:        ctx,
		cancelCtx:  cancel,
		log:        log.With().Str("component", "billing-admission-reaper-job").Logger(),
		stop:       make(chan struct{}),
	}
}

type PendingWorkCounter interface {
	Pending(ctx context.Context) (int64, error)
}

const probeTimeout = 10 * time.Second

const disabledProbeInterval = 5 * time.Minute

func pendingWorkDecision(pending PendingWorkCounter, log zerolog.Logger, what string) bool {
	if pending == nil {
		return false
	}

	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()

	n, err := pending.Pending(ctx)
	switch {
	case err != nil:
		log.Warn().Err(err).
			Msgf("%s is disabled but its pending-work probe failed; running anyway "+
				"because an unreadable queue is not an empty one", what)
		return true
	case n > 0:
		log.Error().Int64("pending", n).
			Msgf("%s is disabled by configuration but %d item(s) of durable work remain; "+
				"running anyway — recovery cannot be disabled while it is still owed. "+
				"Set TOKEVO_BILLING_JOBS_ENABLED=true until the queue drains", what, n)
		return true
	case n < 0:
		log.Warn().Int64("pending", n).
			Msgf("%s got a negative pending count from its probe; running anyway", what)
		return true
	default:
		return false
	}
}

func awaitWork(stop <-chan struct{}, pending PendingWorkCounter, log zerolog.Logger, what string) bool {
	if stopped(stop) {
		return false
	}
	if pendingWorkDecision(pending, log, what) {
		return !stopped(stop)
	}
	if pending == nil {
		log.Info().Msgf("%s not started (disabled, and it has no way to detect outstanding work)", what)
		return false
	}

	log.Info().Dur("recheck", disabledProbeInterval).
		Msgf("%s is idle (disabled, nothing outstanding); it will keep watching for work "+
			"it would owe, because another pod may still be producing", what)

	ticker := time.NewTicker(disabledProbeInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return false
		case <-ticker.C:
			if pendingWorkDecision(pending, log, what) {
				return !stopped(stop)
			}
		}
	}
}

func stopped(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

func newJobContext() (context.Context, context.CancelFunc) {
	return context.WithCancel(context.Background())
}

func (j *BillingAdmissionReaperJob) Start() {
	if j.enabled {
		go j.run()
		j.log.Info().Dur("interval", j.interval).Msg("billing admission reaper started")
		return
	}
	go func() {
		if !awaitWork(j.stop, j.pending, j.log, "billing admission reaper") {
			return
		}
		j.log.Info().Dur("interval", j.interval).
			Msg("billing admission reaper started (forced by outstanding work)")
		j.run()
	}()
}

func (j *BillingAdmissionReaperJob) Stop() {
	j.stopOnce.Do(func() {
		if j.cancelCtx != nil {
			j.cancelCtx()
		}
		close(j.stop)
		j.log.Info().Msg("billing admission reaper stopped")
	})
}

func (j *BillingAdmissionReaperJob) jobContext() context.Context {
	if j.ctx == nil {
		return context.Background()
	}
	return j.ctx
}

func (j *BillingAdmissionReaperJob) run() {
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

func (j *BillingAdmissionReaperJob) recoverCycle() {
	r := recover()
	if r == nil {
		return
	}
	j.log.Error().
		Interface("panic", r).
		Uint64("panics_total", j.panics.Add(1)).
		Str("stack", string(debug.Stack())).
		Msg("PAGE: billing cycle panicked; the cycle was abandoned and the loop continues")
}

func (j *BillingAdmissionReaperJob) PanicCount() uint64 {
	if j == nil {
		return 0
	}
	return j.panics.Load()
}

func (j *BillingAdmissionReaperJob) sweep() {
	defer j.recoverCycle()

	if j.reaper == nil {
		return
	}
	ctx, cancel := context.WithTimeout(j.jobContext(), 60*time.Second)
	defer cancel()

	res, err := j.reaper.Sweep(ctx)
	if err != nil {
		j.log.Warn().Err(err).Msg("billing admission reaper sweep failed")
		return
	}
	if res.Cancelled > 0 || res.Stranded > 0 || res.StrandsRetried > 0 {
		j.log.Info().
			Int("cancelled", res.Cancelled).
			Int("stranded", res.Stranded).
			Int("strands_retried", res.StrandsRetried).
			Int("skipped", res.Skipped).
			Msg("billing admission reaper swept")
	}
	if res.Failed > 0 {
		j.log.Error().Int("failed", res.Failed).
			Msg("billing compensations failed — holds may still be outstanding; " +
				"inspect billing_attempts.last_error")
	}
	if res.Uncertain > 0 {
		reportUncertainBacklogSeen(j.log, res.Uncertain)
	}
	j.reportProtocolMismatches()
}

func (j *BillingAdmissionReaperJob) reportProtocolMismatches() {
	if j.mismatches == nil {
		return
	}
	total := j.mismatches.ProtocolMismatches()
	if total <= j.lastMismatches {
		return
	}
	since := total - j.lastMismatches
	j.lastMismatches = total
	j.log.Error().
		Int64("since_last_sweep", since).
		Int64("total", total).
		Msg("billing answered outside the ADR-0001 protocol — every one of these was failed " +
			"closed with 503 and left its obligation owed, so a rising count means holds are " +
			"not being released and alarms are not being raised (AZ-31)")
}

type BillingLifecycleDispatcherJob struct {
	panics     atomic.Uint64
	dispatcher *billingoutbox.Dispatcher
	interval   time.Duration
	log        zerolog.Logger
	stop       chan struct{}
	stopOnce   sync.Once

	enabled  bool
	pending  PendingWorkCounter
	source   LifecycleSource
	reported time.Time

	ctx       context.Context
	cancelCtx context.CancelFunc
}

type LifecycleSource interface {
	ReportMissing(ctx context.Context) (int, error)
	DispatchRequests() <-chan struct{}
}

func (j *BillingLifecycleDispatcherJob) WithSource(source LifecycleSource) *BillingLifecycleDispatcherJob {
	j.source = source
	return j
}

func NewBillingLifecycleDispatcherJob(
	dispatcher *billingoutbox.Dispatcher,
	interval time.Duration,
	enabled bool,
	pending PendingWorkCounter,
	log zerolog.Logger,
) *BillingLifecycleDispatcherJob {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ctx, cancel := newJobContext()
	return &BillingLifecycleDispatcherJob{
		dispatcher: dispatcher,
		interval:   interval,
		enabled:    enabled,
		pending:    pending,
		ctx:        ctx,
		cancelCtx:  cancel,
		log:        log.With().Str("component", "billing-lifecycle-dispatcher-job").Logger(),
		stop:       make(chan struct{}),
	}
}

func (j *BillingLifecycleDispatcherJob) Start() {
	if j.enabled {
		go j.run()
		j.log.Info().Dur("interval", j.interval).Msg("billing lifecycle dispatcher started")
		return
	}
	go func() {
		if !awaitWork(j.stop, j.pending, j.log, "billing lifecycle dispatcher") {
			return
		}
		j.log.Info().Dur("interval", j.interval).
			Msg("billing lifecycle dispatcher started (forced by outstanding work)")
		j.run()
	}()
}

func (j *BillingLifecycleDispatcherJob) Stop() {
	j.stopOnce.Do(func() {
		if j.cancelCtx != nil {
			j.cancelCtx()
		}
		close(j.stop)
		j.log.Info().Msg("billing lifecycle dispatcher stopped")
	})
}

func (j *BillingLifecycleDispatcherJob) jobContext() context.Context {
	if j.ctx == nil {
		return context.Background()
	}
	return j.ctx
}

func (j *BillingLifecycleDispatcherJob) run() {
	j.dispatch()

	var wake <-chan struct{}
	if j.source != nil {
		wake = j.source.DispatchRequests()
	}
	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			j.dispatch()
		case <-wake:
			j.dispatch()
		case <-j.stop:
			return
		}
	}
}

func (j *BillingLifecycleDispatcherJob) recoverCycle() {
	r := recover()
	if r == nil {
		return
	}
	j.log.Error().
		Interface("panic", r).
		Uint64("panics_total", j.panics.Add(1)).
		Str("stack", string(debug.Stack())).
		Msg("PAGE: billing cycle panicked; the cycle was abandoned and the loop continues")
}

func (j *BillingLifecycleDispatcherJob) PanicCount() uint64 {
	if j == nil {
		return 0
	}
	return j.panics.Load()
}

func (j *BillingLifecycleDispatcherJob) dispatch() {
	defer j.recoverCycle()

	if j.dispatcher == nil {
		return
	}
	ctx, cancel := context.WithTimeout(j.jobContext(), 60*time.Second)
	defer cancel()

	j.reportMissing(ctx)
	res, err := j.dispatcher.DispatchPending(ctx)
	if err != nil {
		j.log.Warn().Err(err).Msg("billing lifecycle dispatch cycle failed")
		return
	}
	if res.Skipped {
		j.log.Debug().Msg("billing lifecycle delivery is disabled; events are accumulating")
		return
	}
	if res.Delivered > 0 {
		j.log.Debug().Int("delivered", res.Delivered).Msg("billing lifecycle events delivered")
	}
	if res.Deferred > 0 {
		j.log.Warn().Int("deferred", res.Deferred).Int64("pending", res.Pending).
			Msg("billing lifecycle events deferred — inspect billing_outbox.last_error")
	}
}

func (j *BillingLifecycleDispatcherJob) reportMissing(ctx context.Context) {
	if !j.enabled || j.source == nil || time.Since(j.reported) < disabledProbeInterval {
		return
	}
	n, err := j.source.ReportMissing(ctx)
	if err != nil {
		j.log.Warn().Err(err).Msg("could not report organizations to billing; trying again at the next tick")
		return
	}
	j.reported = time.Now()
	if n > 0 {
		j.log.Info().Int("organizations", n).Msg("reported organizations that changed while billing was off")
	}
}
