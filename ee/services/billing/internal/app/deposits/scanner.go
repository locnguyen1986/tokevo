package deposits

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
)

type ScanKind string

const (
	ScanShort ScanKind = "short"
	ScanFull  ScanKind = "full"
)

type ScanOptions struct {
	Kind         ScanKind
	RecentWindow time.Duration
	Limit        int
	AlertAfter   time.Duration
}

type ScanResult struct {
	Visited         int
	Resolved        int
	Failed          int
	GraceRevisits   int
	LateSettlements int
	Oldest          time.Duration
}

func (s *Service) Scan(ctx context.Context, opts ScanOptions) (ScanResult, error) {
	now := s.now()
	q := billing.DepositSweepQuery{Limit: opts.Limit, Now: now}
	if opts.Kind == ScanFull && s.cfg.TerminalGrace > 0 {
		q.NegativeTerminalSince = now.Add(-s.cfg.TerminalGrace)
	}
	if opts.Kind == ScanShort {
		q.DueBefore = now
		if opts.RecentWindow > 0 {
			q.CreatedAfter = now.Add(-opts.RecentWindow)
		}
	}

	threshold := opts.AlertAfter
	if threshold == 0 {
		threshold = 6 * time.Hour
	}

	deposits, err := s.store.ListNonterminalDeposits(ctx, q)
	if err != nil {
		s.metrics.ReconcileSweeps.WithLabelValues(string(opts.Kind), "error").Inc()
		if opts.Kind == ScanFull {
			if gerr := s.publishDepositGauges(ctx, pageFallback{}, threshold); gerr != nil {
				return ScanResult{}, errors.Join(err, gerr)
			}
		}
		return ScanResult{}, err
	}

	var out ScanResult
	nonterminal := 0
	for _, dep := range deposits {
		if ctx.Err() != nil {
			break
		}
		grace := !dep.Nonterminal()
		if grace {
			out.GraceRevisits++
			s.metrics.TerminalGraceRevisits.Inc()
		} else {
			nonterminal++
			if age := now.Sub(dep.CreatedAt); age > out.Oldest {
				out.Oldest = age
			}
		}
		out.Visited++
		updated, rerr := s.Reconcile(ctx, dep)
		if rerr != nil {
			out.Failed++
			s.recordReconcileFailure(ctx, dep, rerr)
			continue
		}
		if !updated.Nonterminal() && !grace {
			out.Resolved++
		}
		if grace && updated.CreditedPrincipal.IsPositive() {
			out.LateSettlements++
			s.metrics.LateSettlements.Inc()
			log.Warn().
				Str("deposit_id", dep.DepositID).
				Str("prior_status", string(dep.PaymentStatus)).
				Str("credited", updated.CreditedPrincipal.String()).
				Dur("after_refusal", now.Sub(dep.PaymentStatusAt)).
				Msg("a payment settled after the provider had already refused it; credited by the grace-window sweep")
		}
		next := now.Add(reconcileBackoff(dep.ReconcileAttempts + 1))
		if grace || !updated.Nonterminal() {
			next = now.Add(graceRecheck(s.cfg.TerminalGrace))
		}
		if err := s.store.RecordReconcileOutcome(ctx, dep.DepositID,
			dep.ReconcileAttempts+1, next, ""); err != nil {
			log.Warn().Err(err).Str("deposit_id", dep.DepositID).
				Msg("could not record the reconcile outcome; the deposit will be revisited sooner than intended")
		}
	}

	var gaugeErr error
	if opts.Kind == ScanFull {
		gaugeErr = s.publishDepositGauges(ctx,
			pageFallback{known: true, count: nonterminal, oldest: out.Oldest}, threshold)
	}
	s.metrics.ReconcileSweeps.
		WithLabelValues(string(opts.Kind), sweepOutcome(out.Failed, gaugeErr)).Inc()
	return out, gaugeErr
}

type pageFallback struct {
	known  bool
	count  int
	oldest time.Duration
}

func sweepOutcome(failed int, gaugeErr error) string {
	switch {
	case failed > 0 && gaugeErr != nil:
		return "partial_gauge_error"
	case failed > 0:
		return "partial"
	case gaugeErr != nil:
		return "gauge_error"
	default:
		return "ok"
	}
}

func (s *Service) publishDepositGauges(
	ctx context.Context, page pageFallback, threshold time.Duration,
) error {
	reader, ok := s.store.(billing.DepositGaugeReader)
	if !ok {
		if page.known {
			s.AgeAlert("deposit", page.count, page.oldest, threshold)
		}
		return nil
	}
	snap, err := reader.DepositGauges(ctx)
	if err != nil {
		log.Error().Err(err).
			Msg("could not read the deposit gauge aggregates; the deposit gauges keep their " +
				"previous values and this pass records no success — alert on the staleness of " +
				"tokevo_billing_job_last_success_timestamp_seconds{job=\"deposit-sweep\"}")
		return err
	}
	now := s.now()
	var oldest time.Duration
	if !snap.OldestCreatedAt.IsZero() {
		oldest = now.Sub(snap.OldestCreatedAt)
	}
	s.AgeAlert("deposit", snap.Nonterminal, oldest, threshold)

	var parkedFor time.Duration
	if !snap.OldestParkedAt.IsZero() {
		parkedFor = now.Sub(snap.OldestParkedAt)
	}
	s.metrics.ParkedDeposits.Set(float64(snap.Parked))
	s.metrics.OldestParkedAgeSeconds.Set(parkedFor.Seconds())
	return nil
}

func (s *Service) recordReconcileFailure(ctx context.Context, dep billing.Deposit, cause error) {
	pe := billing.AsProtocolError(cause)
	attempts := dep.ReconcileAttempts + 1
	delay := reconcileBackoff(attempts)
	if pe != nil && pe.Terminal {
		delay = 12 * time.Hour
	}
	log.Warn().Err(cause).
		Str("deposit_id", dep.DepositID).
		Str("payment_status", string(dep.PaymentStatus)).
		Int("attempts", attempts).
		Dur("next_in", delay).
		Msg("deposit reconcile failed; the deposit stays nonterminal")
	if err := s.store.RecordReconcileOutcome(ctx, dep.DepositID, attempts,
		s.now().Add(delay), cause.Error()); err != nil {
		log.Error().Err(err).Str("deposit_id", dep.DepositID).
			Msg("could not record the reconcile failure")
	}
}

func graceRecheck(grace time.Duration) time.Duration {
	const (
		floor = 15 * time.Minute
		ceil  = 6 * time.Hour
	)
	d := grace / 8
	if d < floor {
		return floor
	}
	if d > ceil {
		return ceil
	}
	return d
}

func reconcileBackoff(attempts int) time.Duration {
	const (
		base = 30 * time.Second
		max  = 30 * time.Minute
	)
	d := base
	for i := 1; i < attempts && d < max; i++ {
		d *= 2
	}
	if d > max {
		return max
	}
	return d
}

func (s *Service) SweepInbox(ctx context.Context, threshold time.Duration) (int, error) {
	now := s.now()
	count, first, err := s.store.InboxBacklog(ctx, now.Add(-threshold))
	if err != nil {
		return 0, err
	}
	var oldest time.Duration
	if count > 0 {
		oldest = now.Sub(first)
	}
	s.AgeAlert("inbox", count, oldest, threshold)
	return count, nil
}
