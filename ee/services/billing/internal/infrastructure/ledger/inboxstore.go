package ledger

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

const inboxColumns = `provider_event_id, provider, event_type, livemode,
	coalesce(api_version,''), payload,
	state, coalesce(settlement_command,''), coalesce(deposit_id::text,''),
	coalesce(claimed_by,''), claimed_at, claim_expires_at, claim_generation,
	attempts, next_attempt_at, coalesce(last_error,''),
	received_at, processed_at, replayed_at, coalesce(replayed_by,''),
	coalesce(outcome,''), coalesce(outcome_detail,''), updated_at`

func scanInboxEvent(row pgx.Row) (billing.PaymentEvent, error) {
	var (
		e              billing.PaymentEvent
		state, outcome string
	)
	err := row.Scan(
		&e.ProviderEventID, &e.Provider, &e.EventType, &e.Livemode,
		&e.APIVersion, &e.Payload,
		&state, &e.SettlementCommand, &e.DepositID,
		&e.ClaimedBy, &e.ClaimedAt, &e.ClaimExpiresAt, &e.ClaimGeneration,
		&e.Attempts, &e.NextAttemptAt, &e.LastError,
		&e.ReceivedAt, &e.ProcessedAt, &e.ReplayedAt, &e.ReplayedBy,
		&outcome, &e.OutcomeDetail, &e.UpdatedAt)
	if err != nil {
		return billing.PaymentEvent{}, err
	}
	e.State = billing.InboxState(state)
	e.Outcome = billing.InboxOutcome(outcome)
	return e, nil
}

func (s *Store) InsertInboxEvent(ctx context.Context, ev billing.PaymentEvent) (bool, error) {
	if strings.TrimSpace(ev.ProviderEventID) == "" {
		return false, billing.ErrInvalidRequest("a provider event id is required: it is the inbox's primary key")
	}
	if len(ev.Payload) == 0 {
		return false, billing.ErrInvalidRequest("a provider event must carry its payload")
	}
	provider := ev.Provider
	if provider == "" {
		provider = "stripe"
	}
	tag, err := s.pool.Exec(ctx, `
INSERT INTO payment_events
  (provider_event_id, provider, event_type, livemode, api_version, payload,
   state, next_attempt_at, received_at, updated_at)
VALUES ($1, $2, $3, $4, nullif($5,''), $6::jsonb, 'received', $7, $7, $7)
ON CONFLICT (provider_event_id) DO NOTHING`,
		ev.ProviderEventID, provider, ev.EventType, ev.Livemode, ev.APIVersion,
		string(ev.Payload), ev.ReceivedAt)
	if err != nil {
		return false, translateCommitError(err)
	}
	return tag.RowsAffected() == 0, nil
}

func (s *Store) ClaimInboxEvents(ctx context.Context, owner string, lease time.Duration, limit int, now time.Time) ([]billing.PaymentEvent, error) {
	if strings.TrimSpace(owner) == "" {
		return nil, billing.ErrInternal("an inbox claim needs an owner id", nil)
	}
	if lease <= 0 {
		return nil, billing.ErrInternal("an inbox claim needs a positive lease", nil)
	}
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
WITH due AS (
  -- Aliased to pid so the RETURNING list below is unambiguous. Without the
  -- alias, both the target table and this CTE expose provider_event_id, and
  -- every unqualified column in RETURNING becomes an ambiguous reference — a
  -- whole-query failure, and one that appears only against a real database.
  SELECT provider_event_id AS pid
  FROM payment_events
  WHERE next_attempt_at <= $3
    AND (state IN ('received','failed')
         OR (state = 'processing' AND claim_expires_at <= $3))
  ORDER BY received_at ASC
  LIMIT $4
  FOR UPDATE SKIP LOCKED
)
UPDATE payment_events e SET
  state            = 'processing',
  claimed_by       = $1,
  -- The fencing token advances on EVERY claim. A worker holds the generation it
  -- was handed, so a worker whose lease expired cannot finish or fail the event
  -- afterwards: its token is out of date and its write matches nothing.
  claim_generation = e.claim_generation + 1,
  -- The lease is passed as SECONDS through make_interval rather than as a Go
  -- duration string: Postgres cannot parse "2m0s", and the failure mode is a
  -- driver error on every claim rather than a wrong lease, which is at least
  -- loud — but it is loud in the wrong place.
  claimed_at       = $3,
  claim_expires_at = $3 + make_interval(secs => $2::double precision),
  attempts         = e.attempts + 1
FROM due
WHERE e.provider_event_id = due.pid
RETURNING `+inboxColumns, owner, lease.Seconds(), now, limit)
	if err != nil {
		return nil, billing.ErrInternal("claim inbox events", err)
	}
	defer rows.Close()
	var out []billing.PaymentEvent
	for rows.Next() {
		ev, serr := scanInboxEvent(rows)
		if serr != nil {
			return nil, billing.ErrInternal("scan claimed inbox event", serr)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) FinishInboxEvent(
	ctx context.Context, claim billing.InboxClaim, res billing.InboxResult, now time.Time,
) error {
	var depositArg any
	if res.DepositID != "" {
		depositArg = res.DepositID
	}
	if res.Outcome == "" {
		return billing.ErrInvalidRequest("an inbox event cannot be finished without an outcome")
	}
	tag, err := s.pool.Exec(ctx, `
UPDATE payment_events SET
  state              = 'processed',
  processed_at       = $2,
  settlement_command = nullif($3,''),
  deposit_id         = coalesce($4::uuid, deposit_id),
  outcome            = $7,
  outcome_detail     = nullif($8,''),
  dispute_id         = coalesce(nullif($9,''), dispute_id),
  claimed_by         = NULL,
  claimed_at         = NULL,
  claim_expires_at   = NULL,
  last_error         = NULL
WHERE provider_event_id = $1 AND state <> 'processed'
  AND claimed_by = $5 AND claim_generation = $6`,
		claim.ProviderEventID, now, res.SettlementCommand, depositArg,
		claim.ClaimedBy, claim.Generation,
		string(res.Outcome), truncateError(res.Detail), res.DisputeID)
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() == 0 {
		return billing.ErrInboxClaimFenced(claim)
	}
	return nil
}

func (s *Store) FailInboxEvent(
	ctx context.Context, claim billing.InboxClaim, reason string, nextAt time.Time,
	blockedOnDepositID string,
) error {
	if strings.TrimSpace(reason) == "" {
		reason = "unspecified failure"
	}
	tag, err := s.pool.Exec(ctx, `
UPDATE payment_events SET
  state                 = 'failed',
  last_error            = $2,
  next_attempt_at       = $3,
  blocked_on_deposit_id = $6::uuid,
  claimed_by            = NULL,
  claimed_at            = NULL,
  claim_expires_at      = NULL
WHERE provider_event_id = $1 AND state <> 'processed'
  AND claimed_by = $4 AND claim_generation = $5`,
		claim.ProviderEventID, truncateError(reason), nextAt,
		claim.ClaimedBy, claim.Generation, nullIfEmpty(blockedOnDepositID))
	if err != nil {
		return translateCommitError(err)
	}
	if tag.RowsAffected() == 0 {
		return billing.ErrInboxClaimFenced(claim)
	}
	return nil
}

func truncateError(s string) string {
	const max = 2000
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "…(truncated)"
}

func (s *Store) InboxBacklog(ctx context.Context, cutoff time.Time) (int, time.Time, error) {
	var (
		n      int
		oldest *time.Time
	)
	if err := s.pool.QueryRow(ctx, `
SELECT count(*), min(received_at) FROM payment_events
WHERE state <> 'processed' AND received_at <= $1`, cutoff).Scan(&n, &oldest); err != nil {
		return 0, time.Time{}, billing.ErrInternal("count the inbox backlog", err)
	}
	if oldest == nil {
		return n, time.Time{}, nil
	}
	return n, *oldest, nil
}

func (s *Store) ListInboxEvents(ctx context.Context, q billing.InboxQuery) ([]billing.PaymentEvent, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 1000)
	now := q.Now
	if now.IsZero() {
		now = s.now()
	}
	states := make([]string, 0, len(q.States))
	for _, st := range q.States {
		states = append(states, string(st))
	}
	var cutoff any
	if q.MinAge > 0 {
		cutoff = now.Add(-q.MinAge)
	}
	rows, err := s.pool.Query(ctx, `
SELECT `+inboxColumns+`
FROM payment_events
-- Parenthesised explicitly. AND binds tighter than OR, so the intended reading
-- happens to be the default one — but a future edit that adds a third disjunct
-- would silently change the meaning, and this is the query an operator uses to
-- find money that has not landed.
WHERE ((cardinality($1::text[]) = 0 AND state <> 'processed')
       OR state = ANY($1::text[]))
  AND ($2::timestamptz IS NULL OR received_at <= $2)
ORDER BY received_at ASC
LIMIT $3`, states, cutoff, limit)
	if err != nil {
		return nil, billing.ErrInternal("list inbox events", err)
	}
	defer rows.Close()
	var out []billing.PaymentEvent
	for rows.Next() {
		ev, serr := scanInboxEvent(rows)
		if serr != nil {
			return nil, billing.ErrInternal("scan inbox event", serr)
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) ReplayInboxEvent(ctx context.Context, providerEventID, actor, onBehalfOf, reason string, now time.Time) (billing.PaymentEvent, error) {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return billing.PaymentEvent{}, billing.ErrInvalidRequest("a replay requires an actor and a reason")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return billing.PaymentEvent{}, billing.ErrInternal("begin inbox replay", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()

	ev, err := scanInboxEvent(tx.QueryRow(ctx, `
UPDATE payment_events SET
  state            = 'received',
  next_attempt_at  = $2,
  claimed_by       = NULL,
  claimed_at       = NULL,
  claim_expires_at = NULL,
  -- The fencing token advances here too, and this is the case it exists for: a
  -- worker whose lease expired while the operator was pressing replay must not
  -- be able to fail or finish the event afterwards, because either would make
  -- the replay look like it did nothing.
  claim_generation = claim_generation + 1,
  -- The replay MARK. It changes how the drain treats the payload: an operator
  -- replay re-runs HISTORY, so the drain must re-check the provider's CURRENT
  -- state before crediting rather than trusting a stored "paid" claim. A payment
  -- refunded or disputed since it was received must not credit because the bytes
  -- still say it settled once.
  replayed_at      = $2,
  replayed_by      = $3
WHERE provider_event_id = $1 AND state <> 'processed'
RETURNING `+inboxColumns, providerEventID, now, actor))
	if errors.Is(err, pgx.ErrNoRows) {
		var state string
		if serr := tx.QueryRow(ctx,
			`SELECT state FROM payment_events WHERE provider_event_id = $1`, providerEventID).Scan(&state); serr != nil {
			if errors.Is(serr, pgx.ErrNoRows) {
				return billing.PaymentEvent{}, &billing.ProtocolError{
					Code: billing.CodeDepositNotFound, Status: http.StatusNotFound,
					Message: "no inbox event " + providerEventID + " exists", NoStore: true,
				}
			}
			return billing.PaymentEvent{}, billing.ErrInternal("read inbox event state", serr)
		}
		return billing.PaymentEvent{}, &billing.ProtocolError{
			Code: billing.CodeDepositTerminal, Status: http.StatusConflict,
			Message: "inbox event " + providerEventID + " is already processed; " +
				"replaying it would record a repair that did not happen",
			Alert: billingcontract.AlertWarn,
		}
	}
	if err != nil {
		return billing.PaymentEvent{}, translateCommitError(err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO billing_ops_audit (action, target_id, actor, reason, detail, on_behalf_of)
VALUES ('inbox_replay', $1, $2, $3, $4::jsonb, $5)`,
		providerEventID, actor, reason,
		mustJSON(map[string]any{
			"event_type":     ev.EventType,
			"prior_attempts": ev.Attempts,
			"prior_error":    ev.LastError,
		}), nullIfEmpty(strings.TrimSpace(onBehalfOf))); err != nil {
		return billing.PaymentEvent{}, translateCommitError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return billing.PaymentEvent{}, translateCommitError(err)
	}
	committed = true
	return ev, nil
}
