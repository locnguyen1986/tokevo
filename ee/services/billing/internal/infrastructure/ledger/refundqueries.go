package ledger

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

func (s *Store) ReadRefundOrder(ctx context.Context, refundOrderID string) (billing.RefundOrder, error) {
	if strings.TrimSpace(refundOrderID) == "" {
		return billing.RefundOrder{}, billing.ErrInvalidRequest("a refund order id is required")
	}
	o, err := scanRefundOrder(s.pool.QueryRow(ctx,
		`SELECT `+refundOrderColumns+` FROM refund_orders WHERE refund_order_id = $1::uuid`,
		refundOrderID))
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.RefundOrder{}, billing.ErrRefundOrderNotFound(refundOrderID)
	}
	if err != nil {
		if isInvalidUUID(err) {
			return billing.RefundOrder{}, billing.ErrRefundOrderNotFound(refundOrderID)
		}
		return billing.RefundOrder{}, billing.ErrInternal("read refund order", err)
	}
	return o, nil
}

func (s *Store) RefundOrdersForDeposit(ctx context.Context, depositID string) ([]billing.RefundOrder, error) {
	if strings.TrimSpace(depositID) == "" {
		return nil, billing.ErrInvalidRequest("a deposit id is required")
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+refundOrderColumns+` FROM refund_orders
		 WHERE deposit_id = $1::uuid ORDER BY created_at DESC, refund_order_id DESC`, depositID)
	if err != nil {
		return nil, billing.ErrInternal("list a deposit's refund orders", err)
	}
	defer rows.Close()
	return scanRefundOrders(rows)
}

func (s *Store) LatestRefundOrders(
	ctx context.Context, depositIDs []string,
) (map[string]billing.RefundOrder, error) {
	out := map[string]billing.RefundOrder{}
	if len(depositIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT DISTINCT ON (deposit_id) `+refundOrderColumns+`
FROM refund_orders
WHERE deposit_id = ANY($1::uuid[])
ORDER BY deposit_id, created_at DESC, refund_order_id DESC`, depositIDs)
	if err != nil {
		return nil, billing.ErrInternal("list the latest refund orders", err)
	}
	defer rows.Close()
	orders, serr := scanRefundOrders(rows)
	if serr != nil {
		return nil, serr
	}
	for _, o := range orders {
		out[o.DepositID] = o
	}
	return out, nil
}

func (s *Store) ListRefundOrders(
	ctx context.Context, q billing.RefundOrderQuery,
) ([]billing.RefundOrder, error) {
	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var before any
	if q.MinAge > 0 && !q.Now.IsZero() {
		before = q.Now.Add(-q.MinAge)
	}
	rows, err := s.pool.Query(ctx, `
SELECT `+refundOrderColumns+`
FROM refund_orders
WHERE ($1::bool IS NOT TRUE OR state IN ('PENDING','PROVIDER_REQUESTED'))
  AND ($2::text IS NULL OR org_public_id = $2)
  AND ($3::uuid IS NULL OR deposit_id = $3::uuid)
  AND ($4::timestamptz IS NULL OR created_at <= $4)
ORDER BY created_at ASC, refund_order_id ASC
LIMIT $5`,
		q.InFlightOnly, nullIfEmpty(q.SubjectID), nullIfEmpty(q.DepositID), before, limit)
	if err != nil {
		return nil, billing.ErrInternal("list refund orders", err)
	}
	defer rows.Close()
	return scanRefundOrders(rows)
}

func (s *Store) ListRefundOrdersForResume(
	ctx context.Context, q billing.RefundOrderResumeQuery,
) ([]billing.RefundOrder, error) {
	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 25
	}
	if q.Now.IsZero() {
		return nil, billing.ErrInvalidRequest("a resume query needs a clock")
	}
	rows, err := s.pool.Query(ctx, `
SELECT `+refundOrderColumns+`
FROM refund_orders
WHERE state IN ('PENDING','PROVIDER_REQUESTED')
  AND created_at <= $1
  AND (last_attempt_at IS NULL OR last_attempt_at <= $2)
ORDER BY last_attempt_at ASC NULLS FIRST, created_at ASC, refund_order_id ASC
LIMIT $3`, q.Now.Add(-q.MinAge), q.Now.Add(-q.RetryAfter), limit)
	if err != nil {
		return nil, billing.ErrInternal("list refund orders for resume", err)
	}
	defer rows.Close()
	return scanRefundOrders(rows)
}

func (s *Store) StampRefundOrderAttempt(ctx context.Context, refundOrderID string, now time.Time) error {
	if strings.TrimSpace(refundOrderID) == "" {
		return billing.ErrInvalidRequest("a refund attempt stamp needs an order id")
	}
	if _, err := s.pool.Exec(ctx,
		`UPDATE refund_orders SET last_attempt_at = $2, attempts = attempts + 1
		 WHERE refund_order_id = $1::uuid`, refundOrderID, now); err != nil {
		return translateCommitError(err)
	}
	return nil
}

func (s *Store) RefundGauges(ctx context.Context) (billing.RefundGaugeSnapshot, error) {
	var (
		out      billing.RefundGaugeSnapshot
		reserved string
		oldest   *time.Time
	)
	if err := s.pool.QueryRow(ctx, `
SELECT
  (SELECT count(*)::int FROM refund_orders WHERE state IN ('PENDING','PROVIDER_REQUESTED')),
  coalesce((SELECT sum(amount) FROM refund_orders
              WHERE state IN ('PENDING','PROVIDER_REQUESTED')), 0)::text,
  (SELECT min(created_at) FROM refund_orders WHERE state IN ('PENDING','PROVIDER_REQUESTED'))`).
		Scan(&out.InFlight, &reserved, &oldest); err != nil {
		return billing.RefundGaugeSnapshot{}, billing.ErrInternal("read refund gauges", err)
	}
	v, err := money.Parse(reserved)
	if err != nil {
		return billing.RefundGaugeSnapshot{}, billing.ErrInvariant("LG-I2",
			"the in-flight refund total does not fit the money type: "+reserved)
	}
	out.Reserved = v
	if oldest != nil {
		out.OldestCreatedAt = *oldest
	}
	return out, nil
}

func (s *Store) RecordRefundOpsAction(ctx context.Context, cmd billing.RefundOpsAuditCommand) error {
	if cmd.Action == "" || cmd.TargetID == "" {
		return billing.ErrInvalidRequest("a refund audit row needs an action and a target")
	}
	if strings.TrimSpace(cmd.Actor) == "" || strings.TrimSpace(cmd.Reason) == "" {
		return billing.ErrInvalidRequest("a refund audit row needs an actor and a reason")
	}
	if _, err := s.pool.Exec(ctx, `
INSERT INTO billing_ops_audit (action, target_id, actor, reason, detail, created_at, on_behalf_of)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		cmd.Action, cmd.TargetID, cmd.Actor, cmd.Reason,
		mustJSON(cmd.Detail), cmd.Now, nullIfEmpty(strings.TrimSpace(cmd.OnBehalfOf))); err != nil {
		return translateCommitError(err)
	}
	return nil
}

func scanRefundOrders(rows pgx.Rows) ([]billing.RefundOrder, error) {
	var out []billing.RefundOrder
	for rows.Next() {
		o, err := scanRefundOrder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, billing.ErrInternal("iterate refund orders", err)
	}
	return out, nil
}
