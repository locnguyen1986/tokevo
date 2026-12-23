// Package ledgerjobs runs the background work that concerns wallets rather than
// payments: writing off credit whose term has elapsed, and re-deriving each
// wallet's invariants from its rows. It runs whether or not a payment provider
// is configured, because credit lapses either way.
package ledgerjobs

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/serviceruntime"
)

const (
	jobCreditExpiry    = "credit-expiry" //nolint:gosec // G101: a job name, not a credential
	jobWalletReconcile = "wallet-reconcile"

	expiryInterval    = 15 * time.Minute
	reconcileInterval = 15 * time.Minute

	// expiryLimit and reconcileLimit bound one pass, so a backlog drains over
	// several passes instead of holding a lease for as long as it takes.
	expiryLimit    = 500
	reconcileLimit = 200
)

// Store is what the jobs need from the ledger. Every write goes through the
// typed ExpireGrant operation.
type Store interface {
	ListLapsedGrants(ctx context.Context, now time.Time, limit int) ([]billing.LapsedGrant, error)
	LapsedCreditTotals(ctx context.Context, now time.Time) (billing.LapsedCreditTotals, error)
	ExpireGrant(ctx context.Context, cmd billing.ExpireGrantCommand) (billing.EffectResult, error)
	ListWalletSubjects(ctx context.Context, after string, limit int) ([]string, error)
	CheckWalletInvariants(ctx context.Context, subjectID string) ([]billing.InvariantFailure, error)
}

// Leaser is the ShedLock surface: one replica runs a pass at a time.
type Leaser interface {
	Guarded(ctx context.Context, name string, atMostFor, atLeastFor time.Duration,
		now func() time.Time, fn func(context.Context) error) (bool, error)
}

type metrics struct {
	lapsedAmount prometheus.Gauge
	lapsedLots   prometheus.Gauge
	expiries     *prometheus.CounterVec
	violations   *prometheus.CounterVec
	lastSuccess  *prometheus.GaugeVec
	panics       *prometheus.CounterVec
}

func newMetrics() *metrics {
	m := &metrics{
		lapsedAmount: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_lapsed_credit_usd",
			Help: "Credit whose term has elapsed and whose expiry is not written yet, over every " +
				"wallet. Customers cannot spend it and it is still in their ledger balance.",
		}),
		lapsedLots: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "tokevo_billing_lapsed_credit_lots",
			Help: "Credit lots behind tokevo_billing_lapsed_credit_usd.",
		}),
		expiries: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_credit_expiries_total",
			Help: "Lapsed lots the expiry sweep handled, by outcome (written, deferred, error).",
		}, []string{"outcome"}),
		violations: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_wallet_invariant_failures_total",
			Help: "Ledger invariants a wallet failed when re-derived from its rows, by rule. " +
				"Never expected: any increment needs a person.",
		}, []string{"rule"}),
		lastSuccess: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "tokevo_billing_ledger_job_last_success_timestamp_seconds",
			Help: "Unix time at which each wallet job last completed a clean pass. Alert on max by (job).",
		}, []string{"job"}),
		panics: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "tokevo_billing_ledger_job_panics_total",
			Help: "Wallet job passes that panicked and were recovered, by job.",
		}, []string{"job"}),
	}
	serviceruntime.RegisterMetrics(m.lapsedAmount, m.lapsedLots, m.expiries, m.violations, m.lastSuccess, m.panics)
	return m
}

// Runner holds the two jobs.
type Runner struct {
	store Store
	lock  Leaser
	now   func() time.Time
	// writeOff is TOKEVO_BILLING_CREDIT_EXPIRY_WRITEOFF. Off, the expiry job only
	// publishes how much credit has lapsed.
	writeOff bool
	metrics  *metrics
	// reconcileAfter is where the next reconcile pass resumes. It is in memory: a
	// restart starts the rotation again, which costs only repeated reads.
	reconcileAfter string
}

// New builds the runner.
func New(store Store, lock Leaser, writeOff bool, now func() time.Time) *Runner {
	return &Runner{store: store, lock: lock, now: now, writeOff: writeOff, metrics: newMetrics()}
}

// Start launches one goroutine per job and returns. They stop when ctx is done.
func (r *Runner) Start(ctx context.Context) {
	go r.loop(ctx, jobCreditExpiry, expiryInterval, r.expireOnce)
	go r.loop(ctx, jobWalletReconcile, reconcileInterval, r.reconcileOnce)
	log.Info().Bool("credit_expiry_writeoff", r.writeOff).Msg("billing wallet jobs started")
}

func (r *Runner) loop(ctx context.Context, job string, interval time.Duration, fn func(context.Context) error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		r.runCycle(ctx, job, interval, fn)
	}
}

// runCycle runs one pass under the job's lease. A panic is contained to the
// pass: these goroutines share a process with every payment job.
func (r *Runner) runCycle(ctx context.Context, job string, interval time.Duration, fn func(context.Context) error) {
	defer func() {
		if p := recover(); p != nil {
			r.metrics.panics.WithLabelValues(job).Inc()
			log.Error().Interface("panic", p).Str("job", job).Str("stack", string(debug.Stack())).
				Msg("PAGE: a billing wallet job panicked; the pass was abandoned and the loop continues")
		}
	}()
	// The pass ends before its lease does, so two replicas never overlap.
	atMostFor := interval * 2
	ran, err := r.lock.Guarded(ctx, "billing:"+job, atMostFor, interval/2, r.now,
		func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, interval)
			defer cancel()
			return fn(ctx)
		})
	if err != nil {
		log.Error().Err(err).Str("job", job).Msg("billing wallet job failed")
		return
	}
	if ran {
		r.metrics.lastSuccess.WithLabelValues(job).Set(float64(r.now().Unix()))
	}
}

// expireOnce writes off lapsed lots when the operator asked for it, then
// publishes what is still lapsed and on the books.
func (r *Runner) expireOnce(ctx context.Context) error {
	var errs []error
	if r.writeOff {
		if err := r.writeOffLapsed(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	totals, err := r.store.LapsedCreditTotals(ctx, r.now())
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	amount, err := strconv.ParseFloat(totals.Amount, 64)
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("lapsed credit total %q: %w", totals.Amount, err))...)
	}
	r.metrics.lapsedAmount.Set(amount)
	r.metrics.lapsedLots.Set(float64(totals.Lots))
	return errors.Join(errs...)
}

func (r *Runner) writeOffLapsed(ctx context.Context) error {
	lots, err := r.store.ListLapsedGrants(ctx, r.now(), expiryLimit)
	if err != nil {
		return err
	}
	var errs []error
	written := 0
	for _, lot := range lots {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		_, err := r.store.ExpireGrant(ctx, billing.ExpireGrantCommand{
			SubjectID: lot.SubjectID, GrantID: lot.GrantID, Now: r.now(), DeferIfFrozen: true,
		})
		switch {
		case err == nil:
			written++
			r.metrics.expiries.WithLabelValues("written").Inc()
		case deferred(err):
			// A hold, a refund or a freeze arrived after the list was read. Nothing
			// was written, so a later pass picks the lot up again.
			r.metrics.expiries.WithLabelValues("deferred").Inc()
		default:
			r.metrics.expiries.WithLabelValues("error").Inc()
			errs = append(errs, fmt.Errorf("expire lot %s: %w", lot.GrantID, err))
		}
	}
	if written > 0 {
		log.Info().Int("written", written).Int("listed", len(lots)).Msg("wrote off lapsed credit")
	}
	return errors.Join(errs...)
}

// deferred reports whether ExpireGrant refused a lot because of its state right
// now, having written nothing. Any other refusal is a fault to report.
func deferred(err error) bool {
	var pe *billing.ProtocolError
	if !errors.As(err, &pe) {
		return false
	}
	switch pe.Code {
	case billing.CodeGrantHasActiveHolds, billing.CodeGrantHasRefundReservation, billing.CodeGrantWalletFrozen:
		return true
	}
	return false
}

// reconcileOnce re-derives the invariants of the next page of wallets. It only
// reads: a divergence is reported for a person, never repaired here.
func (r *Runner) reconcileOnce(ctx context.Context) error {
	subjects, err := r.store.ListWalletSubjects(ctx, r.reconcileAfter, reconcileLimit)
	if err != nil {
		return err
	}
	var errs []error
	for _, subject := range subjects {
		if ctx.Err() != nil {
			return errors.Join(append(errs, ctx.Err())...)
		}
		failures, err := r.store.CheckWalletInvariants(ctx, subject)
		if err != nil {
			errs = append(errs, fmt.Errorf("reconcile wallet %s: %w", subject, err))
		}
		for _, f := range failures {
			r.metrics.violations.WithLabelValues(f.Rule).Inc()
			log.Error().Str("billing_subject_id", subject).Str("rule", f.Rule).Str("alert", "page").
				Msg("PAGE: a wallet does not reconcile with its rows: " + f.Message)
		}
		r.reconcileAfter = subject
	}
	if len(subjects) < reconcileLimit {
		r.reconcileAfter = ""
	}
	return errors.Join(errs...)
}
