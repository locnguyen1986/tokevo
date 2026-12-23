package deposits

import (
	"context"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/billing/internal/domain/billing"
)

func (s *Service) SweepRefundOrders(
	ctx context.Context, minAge, retryAfter time.Duration, limit int,
) (int, error) {
	if s.refunds == nil {
		return 0, nil
	}
	orders, err := s.refunds.ListRefundOrdersForResume(ctx, billing.RefundOrderResumeQuery{
		Now: s.now(), MinAge: minAge, RetryAfter: retryAfter, Limit: limit,
	})
	if err != nil {
		return 0, err
	}
	resumed := 0
	for _, order := range orders {
		if serr := s.refunds.StampRefundOrderAttempt(ctx, order.RefundOrderID, s.now()); serr != nil {
			return resumed, serr
		}
		driven, settled, derr := s.driveRefundOrder(ctx, order, "sweep:refund-resume")
		if derr != nil {
			log.Warn().Err(derr).
				Str("refund_order_id", order.RefundOrderID).
				Str("deposit_id", order.DepositID).
				Str("state", string(driven.State)).
				Msg("the refund resume sweep could not move an order; it keeps its reservation")
			continue
		}
		if settled {
			resumed++
		}
	}
	if gerr := s.publishRefundGauges(ctx); gerr != nil {
		return resumed, gerr
	}
	return resumed, nil
}

func (s *Service) publishRefundGauges(ctx context.Context) error {
	snap, err := s.refunds.RefundGauges(ctx)
	if err != nil {
		return err
	}
	s.metrics.RefundOrdersInFlight.Set(float64(snap.InFlight))
	s.metrics.RefundReservedAmount.Set(amountFloat(snap.Reserved))
	if !snap.OldestCreatedAt.IsZero() {
		s.metrics.RefundOldestInFlight.Set(s.now().Sub(snap.OldestCreatedAt).Seconds())
	} else {
		s.metrics.RefundOldestInFlight.Set(0)
	}
	return nil
}

func (s *Service) driveDepositRefundOrders(ctx context.Context, depositID, source string) error {
	if s.refunds == nil {
		return nil
	}
	orders, err := s.refunds.RefundOrdersForDeposit(ctx, depositID)
	if err != nil {
		return err
	}
	for _, order := range orders {
		if order.State.Terminal() {
			continue
		}
		if _, _, derr := s.driveRefundOrder(ctx, order, source); derr != nil {
			return derr
		}
	}
	return nil
}

func (s *Service) claimedRefundIDs(ctx context.Context, depositID string) (map[string]bool, error) {
	if s.refunds == nil {
		return nil, nil
	}
	orders, err := s.refunds.RefundOrdersForDeposit(ctx, depositID)
	if err != nil {
		return nil, err
	}
	claimed := make(map[string]bool, len(orders))
	for _, o := range orders {
		if o.ProviderRefundID != "" {
			claimed[o.ProviderRefundID] = true
		}
	}
	return claimed, nil
}
