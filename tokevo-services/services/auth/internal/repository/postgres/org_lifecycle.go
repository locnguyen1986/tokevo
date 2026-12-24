package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type OrgLifecycleFact struct {
	Kind                 string
	OrgID                int64
	BillingSubjectID     string
	SubjectVersion       int64
	OccurredAt           time.Time
	Actor                string
	IntoOrgID            int64
	IntoBillingSubjectID string
}

type OrgLifecycleOutcome struct {
	Applied     bool
	Refusal     string
	KeysRevoked int64
	MirrorFound bool
}

const (
	RefusalSubjectTerminal = "subject_terminal"

	RefusalSubjectMismatch = "subject_mismatch"
)

func (s *Store) SetOrganizationMirrorArchived(ctx context.Context, orgID int64, billingSubjectID string, archived bool, at time.Time) (OrgLifecycleOutcome, error) {
	out := OrgLifecycleOutcome{}
	if s == nil {
		return out, ErrNoCredential
	}
	if orgID <= 0 {
		return out, fmt.Errorf("organization id is required")
	}
	state, found, err := s.mirrorState(ctx, orgID)
	if err != nil {
		return out, err
	}
	out.MirrorFound = found
	if !found {
		return out, nil
	}
	if state.mismatched(billingSubjectID) {
		out.Refusal = RefusalSubjectMismatch
		return out, nil
	}
	if state.deleted {
		out.Refusal = RefusalSubjectTerminal
		return out, nil
	}

	var result sql.Result
	if archived {
		result, err = s.db.ExecContext(ctx, `
UPDATE organizations SET archived_at = $2, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL AND archived_at IS NULL`, orgID, at.UTC())
	} else {
		result, err = s.db.ExecContext(ctx, `
UPDATE organizations SET archived_at = NULL, updated_at = now()
WHERE id = $1 AND deleted_at IS NULL AND archived_at IS NOT NULL`, orgID)
	}
	if err != nil {
		return out, fmt.Errorf("set organization mirror archived: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return out, fmt.Errorf("set organization mirror archived rows: %w", err)
	}
	out.Applied = rows > 0
	return out, nil
}

func (s *Store) TerminalizeOrganizationMirror(ctx context.Context, orgID int64, billingSubjectID string, at time.Time) (OrgLifecycleOutcome, error) {
	out := OrgLifecycleOutcome{}
	if s == nil {
		return out, ErrNoCredential
	}
	if orgID <= 0 {
		return out, fmt.Errorf("organization id is required")
	}
	stamp := at.UTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, fmt.Errorf("begin organization terminalize: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	var deleted bool
	var publicID string
	err = tx.QueryRowContext(ctx, `
SELECT deleted_at IS NOT NULL, COALESCE(public_id, '')
FROM organizations WHERE id = $1 FOR UPDATE`, orgID).Scan(&deleted, &publicID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, nil
		}
		return out, fmt.Errorf("lock organization mirror: %w", err)
	}
	out.MirrorFound = true
	if mirrorSubjectMismatch(publicID, billingSubjectID) {
		out.Refusal = RefusalSubjectMismatch
		return out, nil
	}

	revoked, err := tx.ExecContext(ctx, `
UPDATE api_keys SET revoked_at = $2, updated_at = now()
WHERE organization_id = $1 AND revoked_at IS NULL`, orgID, stamp)
	if err != nil {
		return out, fmt.Errorf("revoke organization api keys: %w", err)
	}
	revokedRows, err := revoked.RowsAffected()
	if err != nil {
		return out, fmt.Errorf("revoke organization api keys rows: %w", err)
	}

	tombstoned, err := tx.ExecContext(ctx, `
UPDATE organizations
SET deleted_at = COALESCE(deleted_at, $2),
    archived_at = COALESCE(archived_at, $2),
    updated_at = now()
WHERE id = $1 AND deleted_at IS NULL`, orgID, stamp)
	if err != nil {
		return out, fmt.Errorf("tombstone organization mirror: %w", err)
	}
	tombstonedRows, err := tombstoned.RowsAffected()
	if err != nil {
		return out, fmt.Errorf("tombstone organization mirror rows: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return OrgLifecycleOutcome{}, fmt.Errorf("commit organization terminalize: %w", err)
	}
	tx = nil

	out.KeysRevoked = revokedRows
	out.Applied = tombstonedRows > 0 || revokedRows > 0
	return out, nil
}

func (s *Store) RecordOrgLifecycleFact(ctx context.Context, fact OrgLifecycleFact, outcome OrgLifecycleOutcome) error {
	if s == nil {
		return ErrNoCredential
	}
	after := map[string]any{
		"billing_subject_id": fact.BillingSubjectID,
		"subject_version":    fact.SubjectVersion,
		"occurred_at":        fact.OccurredAt.UTC(),
		"actor":              fact.Actor,
		"applied":            outcome.Applied,
		"mirror_found":       outcome.MirrorFound,
		"keys_revoked":       outcome.KeysRevoked,
	}
	if outcome.Refusal != "" {
		after["refusal"] = outcome.Refusal
	}
	if fact.IntoOrgID != 0 || fact.IntoBillingSubjectID != "" {
		after["into_organization_id"] = fact.IntoOrgID
		after["into_billing_subject_id"] = fact.IntoBillingSubjectID
	}
	raw, err := json.Marshal(after)
	if err != nil {
		return fmt.Errorf("encode org lifecycle audit payload: %w", err)
	}
	reason := outcome.Refusal
	if reason == "" && !outcome.MirrorFound {
		reason = "mirror_absent"
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO rbac_audit_log (actor_kind, actor_id, action, target_kind, target_id, before, after, reason)
VALUES ('system', NULL, $1, 'org', $2, NULL, $3, NULLIF($4, ''))`,
		strings.TrimSpace(fact.Kind), fact.OrgID, raw, reason); err != nil {
		return fmt.Errorf("record org lifecycle fact: %w", err)
	}
	return nil
}

type orgMirrorState struct {
	deleted  bool
	publicID string
}

func (s orgMirrorState) mismatched(billingSubjectID string) bool {
	return mirrorSubjectMismatch(s.publicID, billingSubjectID)
}

func mirrorSubjectMismatch(mirrorPublicID, billingSubjectID string) bool {
	mirrorPublicID = strings.TrimSpace(mirrorPublicID)
	billingSubjectID = strings.TrimSpace(billingSubjectID)
	if mirrorPublicID == "" || billingSubjectID == "" {
		return false
	}
	return mirrorPublicID != billingSubjectID
}

func (s *Store) mirrorState(ctx context.Context, orgID int64) (orgMirrorState, bool, error) {
	var state orgMirrorState
	err := s.db.QueryRowContext(ctx, `
SELECT deleted_at IS NOT NULL, COALESCE(public_id, '')
FROM organizations WHERE id = $1`, orgID).Scan(&state.deleted, &state.publicID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return orgMirrorState{}, false, nil
		}
		return orgMirrorState{}, false, fmt.Errorf("read organization mirror state: %w", err)
	}
	return state, true, nil
}
