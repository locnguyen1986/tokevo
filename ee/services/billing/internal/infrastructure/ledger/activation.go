package ledger

import (
	"context"

	"tokevo/billing/internal/domain/billing"
)

func (s *Store) SetActivation(ctx context.Context, cmd billing.SetActivationCommand) (billing.Wallet, error) {
	if err := cmd.Validate(); err != nil {
		return billing.Wallet{}, err
	}
	now := cmd.Now
	if now.IsZero() {
		now = s.now()
	}
	effectiveAt := cmd.EffectiveAt
	if effectiveAt == nil {
		at := now
		effectiveAt = &at
	}
	var out billing.Wallet
	_, err := s.withWallet(ctx, cmd.SubjectID, func(ctx context.Context, t *txn) error {
		if err := billing.ActivationTransitionAllowed(*t.wallet, cmd.State, now, cmd.Force); err != nil {
			return err
		}
		before := *t.wallet
		w, err := scanWallet(t.tx.QueryRow(ctx, `
UPDATE wallets SET
  activation_state = $2,
  activation_epoch = activation_epoch + 1,
  activation_effective_at = $3,
  version = version + 1,
  updated_at = now()
WHERE org_public_id = $1
RETURNING `+walletRowColumns, cmd.SubjectID, string(cmd.State), effectiveAt))
		if err != nil {
			return translateCommitError(err)
		}
		if _, err := t.tx.Exec(ctx, `
INSERT INTO billing_ops_audit (action, target_id, actor, reason, detail)
VALUES ('wallet_activation', $1, $2, $3, $4::jsonb)`,
			cmd.SubjectID, cmd.Actor, cmd.Reason,
			mustJSON(map[string]any{
				"from_state":        string(before.ActivationState),
				"to_state":          string(cmd.State),
				"from_epoch":        before.ActivationEpoch,
				"to_epoch":          w.ActivationEpoch,
				"from_effective_at": before.ActivationEffectiveAt,
				"to_effective_at":   effectiveAt,
				"force":             cmd.Force,
			})); err != nil {
			return translateCommitError(err)
		}
		*t.wallet = w
		out = w
		return nil
	})
	if err != nil {
		return billing.Wallet{}, err
	}
	return out, nil
}

func (s *Store) SubjectIsPersonal(ctx context.Context, subjectID string) (bool, error) {
	if err := billing.ValidateSubjectID(subjectID); err != nil {
		return false, err
	}
	var personal bool
	err := s.pool.QueryRow(ctx,
		`SELECT coalesce((SELECT is_personal FROM billing_subjects WHERE billing_subject_id = $1), false)`,
		subjectID).Scan(&personal)
	if err != nil {
		return false, billing.ErrInternal("read subject kind", err)
	}
	return personal, nil
}
