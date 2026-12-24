package ledger

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"tokevo/billing/internal/domain/billing"
	"tokevo/contract/billingcontract"
)

func newUUID() string { return uuid.NewString() }

func mustJSON(v map[string]any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic("ledger: provenance is not serialisable: " + err.Error())
	}
	return b
}

func (s *Store) ApplyLifecycleEvent(ctx context.Context, ev billing.LifecycleEvent) (billing.LifecycleDecision, error) {
	if ev.EventID == "" {
		return billing.LifecycleDecision{}, billing.ErrInvalidRequest("a lifecycle event must carry an event_id (BS-16)")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return billing.LifecycleDecision{}, billing.ErrInternal("begin lifecycle", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`,
		"tokevo_billing:subject", ev.SubjectID); err != nil {
		return billing.LifecycleDecision{}, billing.ErrInternal("take subject advisory lock", err)
	}

	var alreadySeen bool
	if err := tx.QueryRow(ctx, `
SELECT EXISTS (SELECT 1 FROM billing_subject_events
               WHERE event_kind = $1 AND billing_subject_id = $2 AND event_id = $3)`,
		string(ev.Kind), ev.SubjectID, ev.EventID).Scan(&alreadySeen); err != nil {
		return billing.LifecycleDecision{}, billing.ErrInternal("check lifecycle idempotency", err)
	}

	current := billing.SubjectAbsent
	var recordedVersion int64
	err = tx.QueryRow(ctx,
		`SELECT state, subject_version FROM billing_subjects WHERE billing_subject_id = $1 FOR UPDATE`,
		ev.SubjectID).Scan(&current, &recordedVersion)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return billing.LifecycleDecision{}, billing.ErrInternal("read subject projection", err)
	}

	decision := billing.DecideLifecycle(current, recordedVersion, ev.Kind, ev.SubjectVersion, alreadySeen)

	if decision.Outcome == billing.LifecycleApplied {
		if err := s.applySubjectState(ctx, tx, ev, decision); err != nil {
			return billing.LifecycleDecision{}, err
		}
	}

	payload, merr := json.Marshal(orEmptyMap(ev.Payload))
	if merr != nil {
		return billing.LifecycleDecision{}, billing.ErrInternal("marshal lifecycle payload", merr)
	}
	var refusal any
	if decision.Outcome == billing.LifecycleRefused {
		refusal = decision.Reason
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO billing_subject_events
  (event_kind, billing_subject_id, event_id, subject_version, payload, outcome, refusal_reason)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (event_kind, billing_subject_id, event_id) DO NOTHING`,
		string(ev.Kind), ev.SubjectID, ev.EventID, ev.SubjectVersion, payload,
		string(decision.Outcome), refusal); err != nil {
		return billing.LifecycleDecision{}, translateCommitError(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return billing.LifecycleDecision{}, translateCommitError(err)
	}
	committed = true
	return decision, nil
}

func (s *Store) applySubjectState(ctx context.Context, tx pgx.Tx, ev billing.LifecycleEvent, d billing.LifecycleDecision) error {
	tombstoned := d.NextState.IsTerminal()
	var mergedInto any
	if ev.Kind == billing.EventOrgMerged {
		mergedInto = ev.IntoSubjectID
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO billing_subjects
  (billing_subject_id, state, subject_version, is_personal,
   display_name, display_slug, merged_into_subject_id,
   tombstoned_at, tombstone_reason, tombstone_actor)
VALUES ($1, $2, $3, $4, nullif($5,''), nullif($6,''), $7,
        CASE WHEN $8 THEN now() ELSE NULL END,
        CASE WHEN $8 THEN $9 ELSE NULL END,
        CASE WHEN $8 THEN nullif($10,'') ELSE NULL END)
ON CONFLICT (billing_subject_id) DO UPDATE SET
  state = excluded.state,
  subject_version = excluded.subject_version,
  is_personal = billing_subjects.is_personal OR excluded.is_personal,
  display_name = coalesce(excluded.display_name, billing_subjects.display_name),
  display_slug = coalesce(excluded.display_slug, billing_subjects.display_slug),
  merged_into_subject_id = coalesce(excluded.merged_into_subject_id, billing_subjects.merged_into_subject_id),
  tombstoned_at = coalesce(billing_subjects.tombstoned_at, excluded.tombstoned_at),
  tombstone_reason = coalesce(billing_subjects.tombstone_reason, excluded.tombstone_reason),
  tombstone_actor = coalesce(billing_subjects.tombstone_actor, excluded.tombstone_actor),
  updated_at = now()`,
		ev.SubjectID, string(d.NextState), ev.SubjectVersion, ev.IsPersonal,
		ev.DisplayName, ev.DisplaySlug, mergedInto,
		tombstoned, string(ev.Kind), ev.Actor); err != nil {
		return translateCommitError(err)
	}

	switch ev.Kind {
	case billing.EventOrgCreated:
		if _, err := tx.Exec(ctx, `
INSERT INTO wallets (wallet_id, org_public_id, activation_state)
VALUES ($1, $2, 'DISABLED')
ON CONFLICT (org_public_id) DO NOTHING`, newUUID(), ev.SubjectID); err != nil {
			return translateCommitError(err)
		}
	case billing.EventOrgDeleted, billing.EventOrgMerged:
		if _, err := tx.Exec(ctx, `
UPDATE wallets SET
  frozen_at = coalesce(frozen_at, now()),
  frozen_reason = coalesce(frozen_reason, $2),
  freeze_epoch = freeze_epoch + 1,
  tombstoned_at = coalesce(tombstoned_at, now()),
  tombstone_reason = coalesce(tombstone_reason, $2),
  tombstone_actor = coalesce(tombstone_actor, nullif($3,'')),
  version = version + 1,
  updated_at = now()
WHERE org_public_id = $1`, ev.SubjectID, string(ev.Kind), ev.Actor); err != nil {
			return translateCommitError(err)
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO wallet_freeze_holds
  (wallet_id, org_public_id, hold_kind, hold_key, reason, actor, placed_at)
SELECT w.wallet_id, w.org_public_id, 'lifecycle', w.org_public_id, $2, nullif($3,''), now()
FROM wallets w
WHERE w.org_public_id = $1
ON CONFLICT (hold_kind, hold_key) WHERE released_at IS NULL DO NOTHING`,
			ev.SubjectID, string(ev.Kind), ev.Actor); err != nil {
			return translateCommitError(err)
		}
		if ev.Kind == billing.EventOrgMerged {
			if err := s.recordAliasTx(ctx, tx, billing.RecordAliasCommand{
				Kind:      billing.AliasMergedFromSubject,
				Value:     ev.SubjectID,
				SubjectID: ev.IntoSubjectID,
				Actor:     ev.Actor,
				Reason:    "org.merged " + ev.EventID,
			}); err != nil {
				return err
			}
		}
	case billing.EventOrgArchived, billing.EventOrgUnarchived, billing.EventOrgDeleteRequested,
		billing.EventOrgDeleteCancelled, billing.EventOrgRenamed:
	}
	return nil
}

func (s *Store) SetFreeze(ctx context.Context, cmd billing.FreezeCommand) (billing.Wallet, error) {
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return billing.Wallet{}, err
	}
	if cmd.Reason == "" {
		return billing.Wallet{}, billing.ErrInvalidRequest("a freeze change must carry a reason")
	}
	if cmd.Freeze {
		res, err := s.AcquireFreezeHold(ctx, billing.AcquireFreezeHoldCommand{
			SubjectID: cmd.SubjectID,
			Kind:      billing.FreezeHoldManual,
			Key:       billing.ManualFreezeHoldKey(cmd.SubjectID),
			Reason:    cmd.Reason,
			Actor:     cmd.Actor,
			Now:       cmd.Now,
		})
		return res.Wallet, err
	}
	res, err := s.ReleaseFreezeHold(ctx, billing.ReleaseFreezeHoldCommand{
		SubjectID: cmd.SubjectID,
		Kind:      billing.FreezeHoldManual,
		Key:       billing.ManualFreezeHoldKey(cmd.SubjectID),
		Reason:    cmd.Reason,
		Actor:     cmd.Actor,
		Force:     cmd.Force,
		Now:       cmd.Now,
	})
	return res.Wallet, err
}

func (s *Store) ResolveAlias(ctx context.Context, kind billing.AliasKind, value string) (string, billing.AliasResolution, error) {
	var subject string
	var retired bool
	err := s.pool.QueryRow(ctx, `
SELECT billing_subject_id, retired
FROM billing_subject_aliases
WHERE alias_kind = $1 AND alias_value = $2 AND superseded_at IS NULL`,
		string(kind), value).Scan(&subject, &retired)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", billing.AliasUnknown, nil
	case err != nil:
		return "", billing.AliasUnknown, billing.ErrInternal("resolve alias", err)
	case retired:
		return subject, billing.AliasGone, nil
	default:
		return subject, billing.AliasResolved, nil
	}
}

func (s *Store) RecordAlias(ctx context.Context, cmd billing.RecordAliasCommand) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return billing.ErrInternal("begin alias", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	if err := s.recordAliasTx(ctx, tx, cmd); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return translateCommitError(err)
	}
	committed = true
	return nil
}

func (s *Store) recordAliasTx(ctx context.Context, tx pgx.Tx, cmd billing.RecordAliasCommand) error {
	if cmd.Value == "" {
		return billing.ErrInvalidRequest("an alias needs a value")
	}
	if err := billing.ValidateSubjectID(cmd.SubjectID); err != nil {
		return err
	}
	var shadowed bool
	if err := tx.QueryRow(ctx, `
SELECT EXISTS (SELECT 1 FROM billing_subjects
               WHERE billing_subject_id = $1 AND state NOT IN ('DELETED','MERGED_AWAY'))`,
		cmd.Value).Scan(&shadowed); err != nil {
		return billing.ErrInternal("check alias shadowing", err)
	}
	if shadowed && cmd.Value != cmd.SubjectID {
		return billing.ErrConflict("alias_shadows_live_subject",
			"alias value "+cmd.Value+" is the canonical id of a live subject (BS-15)",
			"BS-15", billingcontract.AlertPage)
	}

	var priorID *int64
	var priorVersion int
	err := tx.QueryRow(ctx, `
SELECT id, version FROM billing_subject_aliases
WHERE alias_kind = $1 AND alias_value = $2 AND superseded_at IS NULL
FOR UPDATE`, string(cmd.Kind), cmd.Value).Scan(&priorID, &priorVersion)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return billing.ErrInternal("read active alias", err)
	}
	if priorVersion > 0 && (cmd.Actor == "" || cmd.Reason == "") {
		return billing.ErrInvalidRequest("superseding an alias requires an actor and a reason (BS-12a)")
	}

	var newID int64
	if err := tx.QueryRow(ctx, `
INSERT INTO billing_subject_aliases
  (alias_kind, alias_value, version, billing_subject_id, retired, actor, reason)
VALUES ($1, $2, $3, $4, $5, nullif($6,''), nullif($7,''))
RETURNING id`,
		string(cmd.Kind), cmd.Value, priorVersion+1, cmd.SubjectID, cmd.Retired,
		cmd.Actor, cmd.Reason).Scan(&newID); err != nil {
		return translateCommitError(err)
	}
	if priorID != nil {
		if _, err := tx.Exec(ctx, `
UPDATE billing_subject_aliases SET superseded_at = now(), superseded_by = $2 WHERE id = $1`,
			*priorID, newID); err != nil {
			return translateCommitError(err)
		}
	}

	var active int
	if err := tx.QueryRow(ctx, `
SELECT count(*) FROM billing_subject_aliases
WHERE alias_kind = $1 AND alias_value = $2 AND superseded_at IS NULL`,
		string(cmd.Kind), cmd.Value).Scan(&active); err != nil {
		return billing.ErrInternal("re-assert alias uniqueness", err)
	}
	if active != 1 {
		return billing.ErrInvariant("BS-12b",
			"alias would be left with "+itoa(active)+" active rows; exactly one is required")
	}
	return nil
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
