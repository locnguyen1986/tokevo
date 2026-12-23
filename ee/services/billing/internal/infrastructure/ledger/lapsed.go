package ledger

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
)

// lapsedCreditSQL is LG-4's `lapsed` term for one wallet: value still on the
// books in lots whose term has elapsed, minus what live holds name on them.
//
// It is the exact complement of what [txn.loadSpendableLots] offers admission,
// so `ledger_balance - reserved - lapsed` is what an Authorize can plan against.
// The two exclusions keep a unit from being subtracted twice: a held unit is
// already in `reserved_authorizations`, and a REFUND_PENDING lot is already in
// `reserved_refunds`.
//
// Every surface that computes `available` uses this one fragment. `walletID` and
// `now` are SQL expressions (a column reference and a bind parameter), never
// values.
func lapsedCreditSQL(walletID, now string) string {
	return `(SELECT coalesce(sum(lapsed_lot.remaining - coalesce((
      SELECT sum(aa.amount) FROM authorization_allocations aa
      JOIN credit_authorizations ca ON ca.charge_event_id = aa.charge_event_id
      WHERE aa.grant_id = lapsed_lot.grant_id AND aa.released_at IS NULL
        AND ca.state IN ('ACTIVE','STRANDED')), 0)), 0)
    FROM credit_grants lapsed_lot
    WHERE lapsed_lot.wallet_id = ` + walletID + `
      AND lapsed_lot.remaining > 0
      AND lapsed_lot.refund_reservation_state = 'NONE'
      AND lapsed_lot.expires_at <= ` + now + `::timestamptz)`
}

// availableSQL is LG-4 over a wallet alias, for the queries that compare or
// render `available` without loading a [billing.Wallet].
func availableSQL(alias, now string) string {
	return `greatest(0, ` + alias + `.ledger_balance - ` + alias + `.reserved_authorizations - ` +
		alias + `.reserved_refunds - ` + lapsedCreditSQL(alias+".wallet_id", now) + `)`
}

// scanWalletWithLapsed scans the wallet projection, then a
// `lapsedCreditSQL(...)::text` column, then `extra`.
func scanWalletWithLapsed(row pgx.Row, extra ...any) (billing.Wallet, error) {
	var lapsed string
	w, err := scanWalletWithExtra(row, append([]any{&lapsed}, extra...)...)
	if err != nil {
		return billing.Wallet{}, err
	}
	if w.LapsedCredit, err = money.Parse(lapsed); err != nil {
		return billing.Wallet{}, billing.ErrInvariant("LG-I2",
			"the lapsed credit of wallet "+w.WalletID+" does not fit the money type: "+lapsed)
	}
	return w, nil
}

// loadLapsed fills the locked wallet's LapsedCredit.
//
// It is a statement of its own rather than part of the `FOR UPDATE` read. A
// locking read that waited re-reads only the wallet row it waited for; a
// subquery beside it still sees the lots as they were BEFORE the wait, so the
// two halves of `available` would describe different moments.
func (t *txn) loadLapsed(ctx context.Context, now time.Time) error {
	var lapsed string
	if err := t.tx.QueryRow(ctx, `SELECT `+lapsedCreditSQL("$1::uuid", "$2")+`::text`,
		t.wallet.WalletID, now).Scan(&lapsed); err != nil {
		return billing.ErrInternal("read lapsed credit", err)
	}
	v, err := money.Parse(lapsed)
	if err != nil {
		return billing.ErrInvariant("LG-I2", "the lapsed credit of wallet "+t.wallet.WalletID+
			" does not fit the money type: "+lapsed)
	}
	t.wallet.LapsedCredit = v
	return nil
}

// ListLapsedGrants returns lots an expiry can be written for now, oldest term
// first.
//
// The lots ExpireGrant would defer (live holds, a refund reservation, a frozen
// wallet) are left out by the query, so a page of deferred lots can never keep
// the lots behind them from being reached.
func (s *Store) ListLapsedGrants(ctx context.Context, now time.Time, limit int) ([]billing.LapsedGrant, error) {
	rows, err := s.pool.Query(ctx, `
SELECT g.org_public_id, g.grant_id::text
FROM credit_grants g
JOIN wallets w ON w.wallet_id = g.wallet_id
WHERE g.remaining > 0
  AND g.expires_at <= $1
  AND g.refund_reservation_state = 'NONE'
  AND w.frozen_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM authorization_allocations aa
    JOIN credit_authorizations ca ON ca.charge_event_id = aa.charge_event_id
    WHERE aa.grant_id = g.grant_id AND aa.released_at IS NULL
      AND ca.state IN ('ACTIVE','STRANDED'))
ORDER BY g.expires_at ASC, g.grant_id ASC
LIMIT $2`, now, limit)
	if err != nil {
		return nil, billing.ErrInternal("list lapsed grants", err)
	}
	defer rows.Close()
	var out []billing.LapsedGrant
	for rows.Next() {
		var g billing.LapsedGrant
		if err := rows.Scan(&g.SubjectID, &g.GrantID); err != nil {
			return nil, billing.ErrInternal("scan lapsed grant", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// LapsedCreditTotals is the whole deployment's lapsed credit that is still on
// the ledger, with no page bound. It includes the lots an expiry has to wait for.
func (s *Store) LapsedCreditTotals(ctx context.Context, now time.Time) (billing.LapsedCreditTotals, error) {
	var out billing.LapsedCreditTotals
	if err := s.pool.QueryRow(ctx, `
SELECT count(*), coalesce(sum(remaining), 0)::text
FROM credit_grants WHERE remaining > 0 AND expires_at <= $1`, now).Scan(&out.Lots, &out.Amount); err != nil {
		return billing.LapsedCreditTotals{}, billing.ErrInternal("total lapsed credit", err)
	}
	return out, nil
}
