package ledger

import (
	"context"
	"time"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func (s *Store) AcquireFreezeHold(ctx context.Context, cmd billing.AcquireFreezeHoldCommand) (billing.FreezeResult, error) {
	if err := cmd.Validate(); err != nil {
		return billing.FreezeResult{}, err
	}
	if cmd.Kind == billing.FreezeHoldDispute {
		return billing.FreezeResult{}, billing.ErrInvalidRequest(
			"a dispute freeze hold is taken by the dispute settlement, not by the generic freeze verb")
	}
	var out billing.FreezeResult
	wallet, err := s.withWallet(ctx, cmd.SubjectID, func(ctx context.Context, t *txn) error {
		var err error
		out, err = t.acquireFreezeHold(ctx, cmd)
		return err
	})
	if err != nil {
		return billing.FreezeResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func (s *Store) ReleaseFreezeHold(ctx context.Context, cmd billing.ReleaseFreezeHoldCommand) (billing.FreezeResult, error) {
	if err := cmd.Validate(); err != nil {
		return billing.FreezeResult{}, err
	}
	var out billing.FreezeResult
	wallet, err := s.withWallet(ctx, cmd.SubjectID, func(ctx context.Context, t *txn) error {
		var err error
		out, err = t.releaseFreezeHold(ctx, cmd)
		return err
	})
	if err != nil {
		return billing.FreezeResult{}, err
	}
	out.Wallet = wallet
	return out, nil
}

func (s *Store) ListFreezeHolds(ctx context.Context, subjectID string, activeOnly bool) ([]billing.FreezeHold, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
SELECT hold_id, wallet_id::text, org_public_id, hold_kind, hold_key, reason,
       coalesce(actor,''), placed_at, released_at, coalesce(release_reason,''),
       coalesce(release_actor,'')
FROM wallet_freeze_holds
WHERE org_public_id = $1
  AND ($2::bool IS NOT TRUE OR released_at IS NULL)
ORDER BY (released_at IS NULL) DESC, placed_at ASC, hold_id ASC`, subjectID, activeOnly)
	if err != nil {
		return nil, billing.ErrInternal("list freeze holds", err)
	}
	defer rows.Close()
	var out []billing.FreezeHold
	for rows.Next() {
		var h billing.FreezeHold
		var kind string
		if err := rows.Scan(&h.HoldID, &h.WalletID, &h.SubjectID, &kind, &h.Key, &h.Reason,
			&h.Actor, &h.PlacedAt, &h.ReleasedAt, &h.ReleaseReason, &h.ReleaseActor); err != nil {
			return nil, billing.ErrInternal("scan freeze hold", err)
		}
		h.Kind = billing.FreezeHoldKind(kind)
		out = append(out, h)
	}
	return out, rows.Err()
}

func (t *txn) acquireFreezeHold(ctx context.Context, cmd billing.AcquireFreezeHoldCommand) (billing.FreezeResult, error) {
	var out billing.FreezeResult
	if t.wallet == nil {
		return out, billing.ErrInternal("a freeze hold needs a locked wallet", nil)
	}
	if cmd.Kind == billing.FreezeHoldDispute {
		overrideVersion, overridden, oerr := t.freezeHoldOverride(ctx, cmd.Kind, cmd.Key)
		if oerr != nil {
			return out, oerr
		}
		if overridden && overrideVersion >= cmd.OverrideFloorVersion {
			out.Suppressed = true
			out.RemainingHolds, oerr = t.countActiveFreezeHolds(ctx)
			return out, oerr
		}
	}
	tag, err := t.tx.Exec(ctx, `
INSERT INTO wallet_freeze_holds
  (wallet_id, org_public_id, hold_kind, hold_key, reason, actor, placed_at)
VALUES ($1, $2, $3, $4, $5, nullif($6,''), $7)
ON CONFLICT (hold_kind, hold_key) WHERE released_at IS NULL DO NOTHING`,
		t.wallet.WalletID, t.wallet.OrgPublicID, string(cmd.Kind), cmd.Key,
		cmd.Reason, cmd.Actor, t.now)
	if err != nil {
		return out, translateCommitError(err)
	}
	out.Changed = tag.RowsAffected() == 1
	if !out.Changed {
		var owner string
		if err := t.tx.QueryRow(ctx, `
SELECT wallet_id::text FROM wallet_freeze_holds
WHERE hold_kind = $1 AND hold_key = $2 AND released_at IS NULL`,
			string(cmd.Kind), cmd.Key).Scan(&owner); err != nil {
			return out, billing.ErrInternal("read the conflicting freeze hold", err)
		}
		if owner != t.wallet.WalletID {
			return out, billing.ErrConflict("freeze_hold_foreign_wallet",
				"freeze hold "+string(cmd.Kind)+":"+cmd.Key+" is already held by another wallet",
				"B4a-freeze-holds", billingcontract.AlertPage)
		}
	}
	froze, remaining, err := t.syncFreezeColumns(ctx)
	if err != nil {
		return out, err
	}
	out.FrozeWallet, out.RemainingHolds = froze, remaining
	return out, nil
}

func (t *txn) releaseFreezeHold(ctx context.Context, cmd billing.ReleaseFreezeHoldCommand) (billing.FreezeResult, error) {
	var out billing.FreezeResult
	if t.wallet == nil {
		return out, billing.ErrInternal("a freeze release needs a locked wallet", nil)
	}
	if cmd.Force {
		return t.forceReleaseFreezeHolds(ctx, cmd)
	}
	tag, err := t.tx.Exec(ctx, `
UPDATE wallet_freeze_holds
SET released_at = $4, release_reason = $5, release_actor = nullif($6,'')
WHERE hold_kind = $1 AND hold_key = $2 AND wallet_id = $3 AND released_at IS NULL`,
		string(cmd.Kind), cmd.Key, t.wallet.WalletID, t.now, cmd.Reason, cmd.Actor)
	if err != nil {
		return out, translateCommitError(err)
	}
	out.Changed = tag.RowsAffected() == 1
	if !out.Changed {
		out.RemainingHolds, err = t.countActiveFreezeHolds(ctx)
		return out, err
	}
	thawed, remaining, err := t.syncFreezeColumns(ctx)
	if err != nil {
		return out, err
	}
	out.ThawedWallet, out.RemainingHolds = thawed, remaining
	return out, nil
}

func (t *txn) forceReleaseFreezeHolds(ctx context.Context, cmd billing.ReleaseFreezeHoldCommand) (billing.FreezeResult, error) {
	var out billing.FreezeResult
	rows, err := t.tx.Query(ctx, `
UPDATE wallet_freeze_holds
SET released_at = $2, release_reason = $3, release_actor = $4,
    force_released = TRUE, release_wallet_version = $5
WHERE wallet_id = $1 AND released_at IS NULL
RETURNING hold_kind || ':' || hold_key`,
		t.wallet.WalletID, t.now, cmd.Reason, cmd.Actor, t.wallet.Version)
	if err != nil {
		return out, translateCommitError(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return out, billing.ErrInternal("scan released freeze hold", err)
		}
		out.ReleasedHolds = append(out.ReleasedHolds, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, billing.ErrInternal("release freeze holds", err)
	}
	out.Changed = len(out.ReleasedHolds) > 0
	if out.Changed {
		t.freezeReasonMoved = true
	}
	if t.wallet.Frozen() {
		if _, err := t.tx.Exec(ctx,
			`UPDATE wallets SET frozen_at = NULL, frozen_reason = NULL WHERE org_public_id = $1`,
			t.wallet.OrgPublicID); err != nil {
			return out, translateCommitError(err)
		}
		t.bumpFreeze = true
		t.wallet.FrozenAt, t.wallet.FrozenReason = nil, ""
		out.ThawedWallet = true
		out.Changed = true
	}
	return out, nil
}

func (t *txn) syncFreezeColumns(ctx context.Context) (changed bool, remaining int, err error) {
	var reason string
	err = t.tx.QueryRow(ctx, `
SELECT count(*)::int,
       coalesce((SELECT reason FROM wallet_freeze_holds
                 WHERE wallet_id = $1 AND released_at IS NULL
                 ORDER BY placed_at ASC, hold_id ASC LIMIT 1), '')
FROM wallet_freeze_holds
WHERE wallet_id = $1 AND released_at IS NULL`, t.wallet.WalletID).Scan(&remaining, &reason)
	if err != nil {
		return false, 0, billing.ErrInternal("count active freeze holds", err)
	}

	switch {
	case remaining > 0 && !t.wallet.Frozen():
		if _, err := t.tx.Exec(ctx, `
UPDATE wallets SET frozen_at = $2, frozen_reason = $3 WHERE org_public_id = $1`,
			t.wallet.OrgPublicID, t.now, reason); err != nil {
			return false, remaining, translateCommitError(err)
		}
		at := t.now
		t.wallet.FrozenAt, t.wallet.FrozenReason = &at, reason
		t.bumpFreeze = true
		return true, remaining, nil
	case remaining == 0 && t.wallet.Frozen():
		if _, err := t.tx.Exec(ctx,
			`UPDATE wallets SET frozen_at = NULL, frozen_reason = NULL WHERE org_public_id = $1`,
			t.wallet.OrgPublicID); err != nil {
			return false, remaining, translateCommitError(err)
		}
		t.wallet.FrozenAt, t.wallet.FrozenReason = nil, ""
		t.bumpFreeze = true
		return true, remaining, nil
	case remaining > 0 && t.wallet.FrozenReason != reason:
		if _, err := t.tx.Exec(ctx, `
UPDATE wallets SET frozen_reason = $2 WHERE org_public_id = $1`,
			t.wallet.OrgPublicID, reason); err != nil {
			return false, remaining, translateCommitError(err)
		}
		t.wallet.FrozenReason = reason
		t.freezeReasonMoved = true
		return false, remaining, nil
	}
	return false, remaining, nil
}

func (t *txn) freezeHoldOverride(
	ctx context.Context, kind billing.FreezeHoldKind, key string,
) (int64, bool, error) {
	var version *int64
	if err := t.tx.QueryRow(ctx, `
SELECT max(release_wallet_version) FROM wallet_freeze_holds
WHERE wallet_id = $1 AND hold_kind = $2 AND hold_key = $3 AND force_released`,
		t.wallet.WalletID, string(kind), key).Scan(&version); err != nil {
		return 0, false, billing.ErrInternal("check a freeze-hold override", err)
	}
	if version == nil {
		return 0, false, nil
	}
	return *version, true, nil
}

func (t *txn) countActiveFreezeHolds(ctx context.Context) (int, error) {
	var n int
	if err := t.tx.QueryRow(ctx,
		`SELECT count(*)::int FROM wallet_freeze_holds WHERE wallet_id = $1 AND released_at IS NULL`,
		t.wallet.WalletID).Scan(&n); err != nil {
		return 0, billing.ErrInternal("count active freeze holds", err)
	}
	return n, nil
}

func disputeFreezeReason(disputeID string) string { return "dispute " + disputeID }

func freezeHoldForDispute(
	subjectID, disputeID string, debitVersion int64, now time.Time,
) billing.AcquireFreezeHoldCommand {
	return billing.AcquireFreezeHoldCommand{
		SubjectID:            subjectID,
		Kind:                 billing.FreezeHoldDispute,
		Key:                  disputeID,
		Reason:               disputeFreezeReason(disputeID),
		Now:                  now,
		OverrideFloorVersion: debitVersion,
	}
}
