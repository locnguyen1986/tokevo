package deposits

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/infrastructure/shedlock"
)

type Worker struct {
	svc  *Service
	lock leaser
	cfg  WorkerConfig
	now  func() time.Time
}

type leaser interface {
	Owner() string
	Guarded(
		ctx context.Context, name string,
		atMostFor, atLeastFor time.Duration,
		now func() time.Time,
		fn func(context.Context) error,
	) (bool, error)
}

const (
	jobInboxDrain       = "inbox-drain"
	jobDepositScanShort = "deposit-scan-short"
	jobDepositScanFull  = "deposit-scan-full"
	jobAutoTopup        = "auto-topup"

	jobDepositSweep     = "deposit-sweep"
	jobInboxSweep       = "inbox-sweep"
	jobDisputeSweep     = "dispute-sweep"
	jobRefundOrderSweep = "refund-order-sweep"
)

type WorkerConfig struct {
	DrainInterval time.Duration
	DrainLease    time.Duration
	DrainLimit    int

	ShortScanInterval time.Duration
	ShortScanWindow   time.Duration
	ShortScanLimit    int

	FullSweepInterval time.Duration
	FullSweepLimit    int

	StuckAfter time.Duration

	AutoTopupInterval time.Duration
}

func (c WorkerConfig) withDefaults() WorkerConfig {
	if c.DrainInterval <= 0 {
		c.DrainInterval = 10 * time.Second
	}
	if c.DrainLease <= 0 {
		c.DrainLease = 2 * time.Minute
	}
	if c.DrainLimit <= 0 {
		c.DrainLimit = 50
	}
	if c.ShortScanInterval <= 0 {
		c.ShortScanInterval = time.Minute
	}
	if c.ShortScanWindow <= 0 {
		c.ShortScanWindow = 2 * time.Hour
	}
	if c.ShortScanLimit <= 0 {
		c.ShortScanLimit = 100
	}
	if c.FullSweepInterval <= 0 {
		c.FullSweepInterval = 15 * time.Minute
	}
	if c.FullSweepLimit <= 0 {
		c.FullSweepLimit = 500
	}
	if c.StuckAfter <= 0 {
		c.StuckAfter = 6 * time.Hour
	}
	if c.AutoTopupInterval <= 0 {
		c.AutoTopupInterval = 30 * time.Second
	}
	return c
}

func NewWorker(svc *Service, lock *shedlock.Lock, cfg WorkerConfig, now func() time.Time) *Worker {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	w := &Worker{svc: svc, cfg: cfg.withDefaults(), now: now}
	if lock != nil {
		w.lock = lock
	}
	return w
}

type loopSpec struct {
	name                            string
	job                             string
	kind                            string
	interval, atMostFor, atLeastFor time.Duration
}

func (w *Worker) Run(ctx context.Context) {
	go w.loop(ctx, loopSpec{
		name: "billing:inbox-drain", job: jobInboxDrain, kind: "drain",
		interval: w.cfg.DrainInterval, atMostFor: w.drainLease(), atLeastFor: w.drainHold(),
	}, w.drainOnce)
	go w.loop(ctx, loopSpec{
		name: "billing:deposit-scan-short", job: jobDepositScanShort, kind: string(ScanShort),
		interval: w.cfg.ShortScanInterval, atMostFor: w.cfg.ShortScanInterval * 4,
		atLeastFor: w.cfg.ShortScanInterval / 2,
	}, w.shortScanOnce)
	go w.loop(ctx, loopSpec{
		name: "billing:deposit-scan-full", job: jobDepositScanFull, kind: string(ScanFull),
		interval: w.cfg.FullSweepInterval, atMostFor: w.cfg.FullSweepInterval * 2,
		atLeastFor: w.cfg.FullSweepInterval / 2,
	}, w.fullSweepOnce)
	if w.svc.AutoTopupAvailable() {
		go w.loop(ctx, loopSpec{
			name: "billing:auto-topup", job: jobAutoTopup, kind: "auto-topup",
			interval: w.cfg.AutoTopupInterval, atMostFor: w.cfg.AutoTopupInterval * 4,
			atLeastFor: w.cfg.AutoTopupInterval / 2,
		}, w.autoTopupOnce)
	}
	log.Info().
		Dur("drain_interval", w.cfg.DrainInterval).
		Dur("short_scan_interval", w.cfg.ShortScanInterval).
		Dur("full_sweep_interval", w.cfg.FullSweepInterval).
		Dur("stuck_after", w.cfg.StuckAfter).
		Msg("billing deposit workers started")
}

func (w *Worker) drainLease() time.Duration {
	if d := w.cfg.DrainLease * 2; d > w.cfg.DrainInterval {
		return d
	}
	return w.cfg.DrainInterval * 4
}

func (w *Worker) drainHold() time.Duration { return w.cfg.DrainInterval / 2 }

func (w *Worker) loop(ctx context.Context, spec loopSpec, fn func(context.Context) error) {
	ticker := time.NewTicker(spec.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		w.runCycle(ctx, spec, fn)
	}
}

func (w *Worker) runCycle(ctx context.Context, spec loopSpec, fn func(context.Context) error) {
	defer w.recoverCycle(spec)
	if w.lock == nil {
		log.Error().Str("job", spec.name).Msg("no distributed lease available; skipping the run rather than running unguarded")
		return
	}
	ran, err := w.lock.Guarded(ctx, spec.name, spec.atMostFor, spec.atLeastFor, w.now, fn)
	if err != nil {
		log.Error().Err(err).Str("job", spec.name).Msg("billing background job failed")
		return
	}
	if !ran {
		w.svc.countSweep(spec.kind, "skipped_lock")
		log.Debug().Str("job", spec.name).Msg("lease held elsewhere; skipping")
		return
	}
	w.svc.markJobSuccess(spec.job)
}

func (w *Worker) recoverCycle(spec loopSpec) {
	r := recover()
	if r == nil {
		return
	}
	w.svc.countJobPanic(spec.job)
	log.Error().
		Interface("panic", r).
		Str("job", spec.name).
		Str("stack", string(debug.Stack())).
		Msg("PAGE: a billing background cycle panicked; the cycle was abandoned and the loop continues")
}

func (w *Worker) drainOnce(ctx context.Context) error {
	n, err := w.svc.Drain(ctx, DrainOptions{
		Owner: w.lock.Owner(),
		Lease: w.cfg.DrainLease,
		Limit: w.cfg.DrainLimit,
	})
	if err != nil {
		return err
	}
	if n > 0 {
		log.Info().Int("events", n).Msg("drained provider inbox events")
	}
	return nil
}

func (w *Worker) shortScanOnce(ctx context.Context) error {
	res, err := w.svc.Scan(ctx, ScanOptions{
		Kind:         ScanShort,
		RecentWindow: w.cfg.ShortScanWindow,
		Limit:        w.cfg.ShortScanLimit,
		AlertAfter:   w.cfg.StuckAfter,
	})
	if err != nil {
		return err
	}
	if res.Visited > 0 {
		log.Info().Int("visited", res.Visited).Int("resolved", res.Resolved).
			Int("failed", res.Failed).Msg("short deposit reconcile scan")
	}
	return nil
}

func (w *Worker) autoTopupOnce(ctx context.Context) error {
	res, err := w.svc.RunAutoTopup(ctx, w.cfg.AutoTopupInterval)
	if err != nil {
		return err
	}
	if res.Candidates > 0 {
		log.Info().Int("candidates", res.Candidates).Int("charged", res.Charged).
			Int("declined", res.Declined).Int("errors", res.Errors).Msg("auto top-up pass")
	}
	return nil
}

func (w *Worker) fullSweepOnce(ctx context.Context) error {
	var errs []error

	res, err := w.svc.Scan(ctx, ScanOptions{
		Kind:       ScanFull,
		Limit:      w.cfg.FullSweepLimit,
		AlertAfter: w.cfg.StuckAfter,
	})
	switch {
	case err != nil:
		errs = append(errs, fmt.Errorf("deposit sweep: %w", err))
		log.Error().Err(err).Msg("the deposit reconcile sweep failed; the remaining passes still ran")
	default:
		w.svc.markJobSuccess(jobDepositSweep)
		log.Info().Int("visited", res.Visited).Int("resolved", res.Resolved).
			Int("failed", res.Failed).Dur("oldest_on_page", res.Oldest).
			Msg("full deposit reconcile sweep")
	}

	if _, serr := w.svc.SweepInbox(ctx, w.cfg.StuckAfter); serr != nil {
		errs = append(errs, fmt.Errorf("inbox sweep: %w", serr))
		log.Warn().Err(serr).Msg("could not refresh the stuck-inbox gauge")
	} else {
		w.svc.markJobSuccess(jobInboxSweep)
	}

	if _, derr := w.svc.SweepDisputes(ctx, w.cfg.StuckAfter, 500); derr != nil {
		errs = append(errs, fmt.Errorf("dispute sweep: %w", derr))
		log.Warn().Err(derr).Msg("could not refresh the open-dispute gauges")
	} else {
		w.svc.markJobSuccess(jobDisputeSweep)
	}

	if rep, xerr := w.svc.DiscoverDisputes(ctx, 2*w.cfg.FullSweepInterval+7*24*time.Hour); xerr != nil {
		errs = append(errs, fmt.Errorf("dispute discovery: %w", xerr))
		log.Warn().Err(xerr).Int("item_failures", rep.ItemFailures).
			Int("provider_failures", rep.ProviderFailures).Int("truncated", rep.Truncated).
			Msg("the dispute discovery pass did not complete")
	} else {
		w.svc.markJobSuccess(jobDisputeDiscovery)
		if rep.Providers > 0 {
			log.Info().Int("providers", rep.Providers).Int("settled", rep.Settled).
				Int("unattributable", rep.Unattributable).Int("truncated", rep.Truncated).
				Int("advanced", rep.Advanced).Msg("dispute discovery pass")
		}
	}

	if _, rerr := w.svc.SweepRefundOrders(ctx, time.Minute, w.cfg.ShortScanInterval, 100); rerr != nil {
		errs = append(errs, fmt.Errorf("refund resume: %w", rerr))
		log.Warn().Err(rerr).Msg("could not resume in-flight refund orders")
	} else {
		w.svc.markJobSuccess(jobRefundOrderSweep)
	}

	return errors.Join(errs...)
}
