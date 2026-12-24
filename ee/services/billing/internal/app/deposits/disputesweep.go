package deposits

import (
	"context"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
)

const (
	disputeRereadCap     = 25
	disputeRereadFailCap = 5
)

func (s *Service) SweepDisputes(ctx context.Context, threshold time.Duration, limit int) (int, error) {
	if s.disputes == nil {
		return 0, nil
	}
	pass := s.refreshStaleDisputes(ctx, threshold, limit)
	gauges, err := s.disputes.DisputeGauges(ctx)
	if err != nil {
		return 0, err
	}
	var oldest time.Duration
	if !gauges.OldestOpenedAt.IsZero() {
		oldest = s.now().Sub(gauges.OldestOpenedAt)
	}
	s.metrics.OpenDisputes.Set(float64(gauges.OpenDisputes))
	s.metrics.OldestOpenDisputeAgeSeconds.Set(oldest.Seconds())
	s.metrics.FrozenWallets.Set(float64(gauges.FrozenWallets))
	if oldest >= threshold && gauges.OpenDisputes > 0 {
		log.Error().
			Int("open_disputes", gauges.OpenDisputes).
			Int("frozen_wallets", gauges.FrozenWallets).
			Dur("oldest_age", oldest).
			Dur("threshold", threshold).
			Msg("billing has open disputes older than the alert threshold; wallets stay frozen until they close")
	}
	if pass.failed > 0 {
		return gauges.OpenDisputes, billing.ErrInternal(
			"re-read "+strconv.Itoa(pass.failed)+" of "+strconv.Itoa(pass.visited)+" stale disputes", nil)
	}
	return gauges.OpenDisputes, nil
}

type rereadPass struct {
	visited, failed, closed, thawed int
}

func (s *Service) refreshStaleDisputes(
	ctx context.Context, threshold time.Duration, limit int,
) rereadPass {
	var pass rereadPass
	if s.providers == nil || s.providers.Len() == 0 || threshold <= 0 {
		return pass
	}
	if limit <= 0 || limit > disputeRereadCap {
		limit = disputeRereadCap
	}
	rows, err := s.disputes.ListDisputesForReread(ctx, billing.DisputeRereadQuery{
		Now: s.now(), MinAge: threshold, RetryAfter: threshold, Limit: limit,
	})
	if err != nil {
		log.Warn().Err(err).Msg("could not list the disputes due for a re-read")
		pass.failed++
		return pass
	}
	now := s.now()
	for _, row := range rows {
		pass.visited++
		if serr := s.disputes.StampDisputeReread(ctx, row.Dispute.DisputeID, now); serr != nil {
			log.Warn().Err(serr).Str("dispute_id", row.Dispute.DisputeID).
				Msg("could not stamp a dispute re-read attempt; skipping it to keep the batch rotating")
			pass.failed++
			continue
		}
		res, err := s.SettleDisputeNow(ctx, row.Dispute.Provider, row.Dispute.ProviderDisputeID, "sweep:disputes",
			&billing.DisputeOpsAuditCommand{
				Action:    "dispute_sweep_settled",
				DisputeID: row.Dispute.DisputeID,
				Actor:     "system:dispute-sweep",
				Reason: "the reconcile sweep re-read this dispute because no notification had " +
					"moved it since " + row.Dispute.StateAt.UTC().Format(time.RFC3339),
				Detail: map[string]any{
					"from_state": string(row.Dispute.State),
					"read_at":    now,
					"source":     "sweep:disputes",
				},
				Now: now,
			})
		if err != nil {
			pass.failed++
			s.metrics.ReconcileSweeps.WithLabelValues("disputes", "failed").Inc()
			log.Warn().Err(err).
				Str("dispute_id", row.Dispute.DisputeID).
				Str("billing_subject_id", row.Dispute.SubjectID).
				Dur("age", row.Dispute.Age(now)).
				Msg("could not re-read a stale dispute; it stays as it is and any freeze stays with it")
			if pass.failed >= disputeRereadFailCap && pass.closed == 0 {
				log.Error().Int("failures", pass.failed).
					Msg("the dispute re-read pass is failing repeatedly; abandoning it for this sweep")
				return pass
			}
			continue
		}
		s.recordSweepRepair(row, res, now, &pass)
	}
	if pass.visited > 0 {
		log.Info().Int("visited", pass.visited).Int("closed", pass.closed).
			Int("thawed_wallets", pass.thawed).Int("failed", pass.failed).
			Msg("dispute re-read pass")
	}
	return pass
}

func (s *Service) recordSweepRepair(
	row billing.DisputeListing, res billing.SettleDisputeResult,
	now time.Time, pass *rereadPass,
) {
	if res.ThawedWallet {
		pass.thawed++
	}
	repaired := res.StateChanged || res.Compensated || res.Debited || res.ThawedWallet
	switch {
	case res.StateChanged && res.Dispute.State.Terminal():
		pass.closed++
		s.metrics.ReconcileSweeps.WithLabelValues("disputes", "closed").Inc()
		log.Warn().
			Str("dispute_id", res.Dispute.DisputeID).
			Str("billing_subject_id", row.Dispute.SubjectID).
			Str("state", string(res.Dispute.State)).
			Bool("compensated", res.Compensated).
			Bool("thawed_wallet", res.ThawedWallet).
			Dur("age", row.Dispute.Age(now)).
			Msg("a dispute the provider had already closed was settled by the sweep; " +
				"its closure notification never arrived")
	case repaired:
		s.metrics.ReconcileSweeps.WithLabelValues("disputes", "repaired").Inc()
		log.Warn().
			Str("dispute_id", res.Dispute.DisputeID).
			Str("billing_subject_id", row.Dispute.SubjectID).
			Str("from_state", string(row.Dispute.State)).
			Str("state", string(res.Dispute.State)).
			Bool("debited", res.Debited).
			Bool("froze_wallet", res.FrozeWallet).
			Msg("the sweep found a dispute the provider had moved and we had not heard about")
	default:
		s.metrics.ReconcileSweeps.WithLabelValues("disputes", "unchanged").Inc()
	}
}
