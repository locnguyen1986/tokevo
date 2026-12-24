package ledger

import (
	"context"
	"time"

	"tokevo/billing/internal/domain/billing"
)

func (s *Store) DepositGauges(ctx context.Context) (billing.DepositGaugeSnapshot, error) {
	var (
		out          billing.DepositGaugeSnapshot
		oldest       *time.Time
		oldestParked *time.Time
	)
	if err := s.pool.QueryRow(ctx, `
SELECT
  (SELECT count(*)::int FROM deposits
     WHERE payment_status NOT IN ('SUCCEEDED','FAILED','CANCELLED')
       AND manually_closed_at IS NULL
       AND parked_at IS NULL),
  (SELECT min(created_at) FROM deposits
     WHERE payment_status NOT IN ('SUCCEEDED','FAILED','CANCELLED')
       AND manually_closed_at IS NULL
       AND parked_at IS NULL),
  (SELECT count(*)::int FROM deposits
     WHERE parked_at IS NOT NULL AND manually_closed_at IS NULL),
  (SELECT min(parked_at) FROM deposits
     WHERE parked_at IS NOT NULL AND manually_closed_at IS NULL)`).
		Scan(&out.Nonterminal, &oldest, &out.Parked, &oldestParked); err != nil {
		return billing.DepositGaugeSnapshot{}, billing.ErrInternal("read deposit gauges", err)
	}
	if oldest != nil {
		out.OldestCreatedAt = *oldest
	}
	if oldestParked != nil {
		out.OldestParkedAt = *oldestParked
	}
	return out, nil
}
