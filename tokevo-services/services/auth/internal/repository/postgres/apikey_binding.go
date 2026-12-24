package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/orgprovisioning"
	"tokevo/contract/billingcontract"
)

func (s *Store) organizationPublicID(ctx context.Context, orgID int64) (string, error) {
	if s == nil || orgID <= 0 {
		return "", nil
	}
	var publicID string
	err := s.db.QueryRowContext(ctx, `
SELECT COALESCE(public_id, '') FROM organizations
WHERE id = $1 AND deleted_at IS NULL AND archived_at IS NULL`, orgID).Scan(&publicID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("resolve organization public id: %w", err)
	}
	return strings.TrimSpace(publicID), nil
}

func (s *Store) ResolveOrgBinding(ctx context.Context, orgID int64) (string, error) {
	subject, err := s.organizationPublicID(ctx, orgID)
	if err != nil {
		return "", err
	}
	if subject == "" {
		return "", ErrOrgSubjectUnresolved
	}
	return subject, nil
}

var ErrOrgSubjectUnresolved = errors.New("organization has no mirrored public_id yet, or is not admissible")

var ErrOrgSubjectMalformed = errors.New("billing subject is not a canonical org_<16 hex> identifier")

func (s *Store) BindAPIKey(ctx context.Context, keyID string, orgID int64, subjectID string) (apikey.Key, bool, error) {
	if s == nil {
		return apikey.Key{}, false, ErrNoCredential
	}
	subjectID = strings.TrimSpace(subjectID)
	if orgID <= 0 || subjectID == "" {
		return apikey.Key{}, false, apikey.ErrOrganizationRequired
	}
	if !billingcontract.ValidBillingSubjectID(subjectID) {
		return apikey.Key{}, false, ErrOrgSubjectMalformed
	}
	if _, err := uuid.Parse(keyID); err != nil {
		return apikey.Key{}, false, nil
	}
	key, err := scanAPIKey(s.db.QueryRowContext(ctx, `
UPDATE api_keys
SET organization_id = $2, billing_subject_id = $3, updated_at = now()
WHERE id = $1::uuid
  AND revoked_at IS NULL
  AND organization_id IS NULL
  AND billing_subject_id IS NULL
RETURNING `+apiKeyColumns, keyID, orgID, subjectID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return apikey.Key{}, false, nil
		}
		return apikey.Key{}, false, fmt.Errorf("bind auth api key: %w", err)
	}
	return key, true, nil
}

func (s *Store) RevokeAPIKeysForOrganization(ctx context.Context, orgID int64) (int64, error) {
	if s == nil {
		return 0, ErrNoCredential
	}
	if orgID <= 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin revoke auth api keys for organization: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	rows, err := tx.QueryContext(ctx, `
UPDATE api_keys
SET revoked_at = now(), updated_at = now()
WHERE organization_id = $1 AND revoked_at IS NULL
RETURNING id::text, COALESCE(billing_subject_id, ''), COALESCE(user_id, 0)`, orgID)
	if err != nil {
		return 0, fmt.Errorf("revoke auth api keys for organization: %w", err)
	}
	revoked, err := func() ([]revokedKeyRecord, error) {
		defer rows.Close()
		var out []revokedKeyRecord
		for rows.Next() {
			var rec revokedKeyRecord
			if err := rows.Scan(&rec.KeyID, &rec.BillingSubjectID, &rec.UserID); err != nil {
				return nil, fmt.Errorf("scan revoked auth api key: %w", err)
			}
			out = append(out, rec)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate revoked auth api keys: %w", err)
		}
		return out, nil
	}()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit revoke auth api keys for organization: %w", err)
	}
	tx = nil
	s.recordAPIKeyRevocations(ctx, orgID, "organization_deleted", revoked)
	return int64(len(revoked)), nil
}

type revokedKeyRecord struct {
	KeyID            string
	BillingSubjectID string
	UserID           int64
}

func (s *Store) recordAPIKeyRevocations(ctx context.Context, orgID int64, reason string, keys []revokedKeyRecord) {
	if s == nil || len(keys) == 0 {
		return
	}
	afters := make([]string, 0, len(keys))
	for _, key := range keys {
		afters = append(afters, string(jsonObject(map[string]any{
			"api_key_id":         key.KeyID,
			"user_id":            key.UserID,
			"billing_subject_id": key.BillingSubjectID,
			"organization_id":    orgID,
			"reason":             reason,
		})))
	}
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO rbac_audit_log (actor_kind, action, target_kind, target_id, after, reason)
SELECT 'system', 'api_keys.revoked', 'org', $1, a::jsonb, $2
FROM unnest($3::text[]) AS a`, orgID, reason, afters); err != nil {
		log.Warn().Err(err).Int64("organization_id", orgID).Str("reason", reason).
			Int("keys", len(keys)).Msg("per-key revocation audit write failed — revocation committed without audit")
	}
	s.recordAudit(ctx, auditEntry{
		Action: "api_keys.org_revoked", TargetKind: "org", TargetID: orgID,
		After: jsonObject(map[string]any{"revoked": len(keys), "reason": reason}),
	})
}

func (s *Store) CountLiveAPIKeysForOrganization(ctx context.Context, orgID int64) (int64, error) {
	if s == nil {
		return 0, ErrNoCredential
	}
	if orgID <= 0 {
		return 0, nil
	}
	var count int64
	if err := s.db.QueryRowContext(ctx, `
SELECT count(*) FROM api_keys WHERE organization_id = $1 AND revoked_at IS NULL`, orgID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count live auth api keys for organization: %w", err)
	}
	return count, nil
}

const provisioningIntentColumns = `id::text, owner_user_id, state, COALESCE(failure_reason, ''),
       COALESCE(organization_id, 0), COALESCE(billing_subject_id, ''), deadline_at,
       state_version, activated_at, created_at, updated_at`

func scanIntent(scanner apiKeyScanner) (orgprovisioning.Intent, error) {
	var out orgprovisioning.Intent
	var state, reason string
	if err := scanner.Scan(
		&out.ID, &out.OwnerUserID, &state, &reason,
		&out.OrganizationID, &out.BillingSubjectID, &out.DeadlineAt,
		&out.StateVersion, &out.ActivatedAt, &out.CreatedAt, &out.UpdatedAt,
	); err != nil {
		return orgprovisioning.Intent{}, err
	}
	out.State = billingcontract.ProvisioningState(state)
	out.FailureReason = billingcontract.ProvisioningFailureReason(reason)
	return out, nil
}

func (s *Store) EnsureLiveProvisioningIntent(ctx context.Context, userID int64, deadline time.Time) (orgprovisioning.Intent, error) {
	if s == nil {
		return orgprovisioning.Intent{}, ErrNoCredential
	}
	if userID <= 0 {
		return orgprovisioning.Intent{}, ErrUnknownPrincipal
	}
	if err := s.PreserveOnboardingActiveOrganization(ctx, userID); err != nil {
		return orgprovisioning.Intent{}, err
	}
	if existing, ok, err := s.findLiveProvisioningIntent(ctx, userID); err != nil {
		return orgprovisioning.Intent{}, err
	} else if ok {
		return existing, nil
	}
	if revived, ok, err := s.reviveOrgBearingIntent(ctx, userID, deadline); err != nil {
		return orgprovisioning.Intent{}, err
	} else if ok {
		return revived, nil
	}

	if existing, ok, err := s.convergeOnAnchoredIntent(ctx, userID); err != nil {
		return orgprovisioning.Intent{}, err
	} else if ok {
		return existing, nil
	}

	intent, err := scanIntent(s.db.QueryRowContext(ctx, `
INSERT INTO org_provisioning_intents (owner_user_id, state, deadline_at)
VALUES ($1, 'REQUESTED', $2)
RETURNING `+provisioningIntentColumns, userID, deadline.UTC()))
	if err == nil {
		return intent, nil
	}
	if !isUniqueViolation(err) {
		return orgprovisioning.Intent{}, fmt.Errorf("create org provisioning intent: %w", err)
	}
	existing, ok, ferr := s.convergeOnAnchoredIntent(ctx, userID)
	if ferr != nil {
		return orgprovisioning.Intent{}, ferr
	}
	if !ok {
		return orgprovisioning.Intent{}, orgprovisioning.ErrVersionConflict
	}
	return existing, nil
}

func (s *Store) convergeOnAnchoredIntent(ctx context.Context, userID int64) (orgprovisioning.Intent, bool, error) {
	if live, ok, err := s.findLiveProvisioningIntent(ctx, userID); err != nil {
		return orgprovisioning.Intent{}, false, err
	} else if ok {
		return live, true, nil
	}
	existing, ok, err := s.findOrgBearingIntent(ctx, userID)
	if err != nil {
		return orgprovisioning.Intent{}, false, err
	}
	if !ok {
		return orgprovisioning.Intent{}, false, nil
	}
	switch {
	case existing.Live():
		return existing, true, nil
	case billingcontract.ProvisioningUsableForInference(existing.State):
		return existing, true, nil
	default:
		return orgprovisioning.Intent{}, false, orgprovisioning.ErrVersionConflict
	}
}

func (s *Store) anchorConflict(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return orgprovisioning.ErrVersionConflict
	}
	winner, ok, err := s.convergeOnAnchoredIntent(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		return orgprovisioning.ErrVersionConflict
	}
	return fmt.Errorf("%w: user %d already holds provisioning intent %s (%s), which the PP-4 anchor reserves",
		orgprovisioning.ErrVersionConflict, userID, winner.ID, winner.State)
}

func (s *Store) reviveOrgBearingIntent(ctx context.Context, userID int64, deadline time.Time) (orgprovisioning.Intent, bool, error) {
	intent, err := scanIntent(s.db.QueryRowContext(ctx, `
UPDATE org_provisioning_intents
SET state = 'REQUESTED',
    failure_reason = NULL,
    deadline_at = $2,
    state_version = state_version + 1,
    updated_at = now()
WHERE id = (
  SELECT id FROM org_provisioning_intents
  WHERE owner_user_id = $1
    AND organization_id IS NOT NULL
    AND state NOT IN ('REQUESTED', 'PROVISIONED_CORE', 'PROVISIONED_BOTH', 'ACTIVE')
  ORDER BY id
  LIMIT 1
  FOR UPDATE
)
  AND state NOT IN ('REQUESTED', 'PROVISIONED_CORE', 'PROVISIONED_BOTH', 'ACTIVE')
RETURNING `+provisioningIntentColumns, userID, deadline.UTC()))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return orgprovisioning.Intent{}, false, nil
		}
		if isUniqueViolation(err) {
			return orgprovisioning.Intent{}, false, nil
		}
		return orgprovisioning.Intent{}, false, fmt.Errorf("revive org provisioning intent: %w", err)
	}
	return intent, true, nil
}

func (s *Store) findOrgBearingIntent(ctx context.Context, userID int64) (orgprovisioning.Intent, bool, error) {
	intent, err := scanIntent(s.db.QueryRowContext(ctx, `
SELECT `+provisioningIntentColumns+`
FROM org_provisioning_intents
WHERE owner_user_id = $1 AND organization_id IS NOT NULL
LIMIT 1`, userID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return orgprovisioning.Intent{}, false, nil
		}
		return orgprovisioning.Intent{}, false, fmt.Errorf("find org-bearing provisioning intent: %w", err)
	}
	return intent, true, nil
}

func (s *Store) findLiveProvisioningIntent(ctx context.Context, userID int64) (orgprovisioning.Intent, bool, error) {
	intent, err := scanIntent(s.db.QueryRowContext(ctx, `
SELECT `+provisioningIntentColumns+`
FROM org_provisioning_intents
WHERE owner_user_id = $1
  AND state IN ('REQUESTED', 'PROVISIONED_CORE', 'PROVISIONED_BOTH')
LIMIT 1`, userID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return orgprovisioning.Intent{}, false, nil
		}
		return orgprovisioning.Intent{}, false, fmt.Errorf("find live org provisioning intent: %w", err)
	}
	return intent, true, nil
}

func (s *Store) FindProvisioningIntent(ctx context.Context, id string) (orgprovisioning.Intent, bool, error) {
	if s == nil {
		return orgprovisioning.Intent{}, false, ErrNoCredential
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return orgprovisioning.Intent{}, false, nil
	}
	if _, err := uuid.Parse(id); err != nil {
		return orgprovisioning.Intent{}, false, nil
	}
	intent, err := scanIntent(s.db.QueryRowContext(ctx, `
SELECT `+provisioningIntentColumns+`
FROM org_provisioning_intents WHERE id = $1::uuid`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return orgprovisioning.Intent{}, false, nil
		}
		return orgprovisioning.Intent{}, false, fmt.Errorf("find org provisioning intent: %w", err)
	}
	return intent, true, nil
}

func (s *Store) ListProvisioningIntentsByState(ctx context.Context, state billingcontract.ProvisioningState, limit int) ([]orgprovisioning.Intent, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	if !billingcontract.ValidProvisioningState(state) {
		return nil, billingcontract.ErrProvisioningUnknownState
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT `+provisioningIntentColumns+`
FROM org_provisioning_intents
WHERE state = $1
ORDER BY deadline_at ASC, id ASC
LIMIT $2`, string(state), limit)
	if err != nil {
		return nil, fmt.Errorf("list org provisioning intents: %w", err)
	}
	defer rows.Close()
	var out []orgprovisioning.Intent
	for rows.Next() {
		intent, err := scanIntent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, intent)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate org provisioning intents: %w", err)
	}
	return out, nil
}

func (s *Store) TransitionProvisioningIntent(ctx context.Context, id string, next orgprovisioning.Intent, fromVersion int64) (orgprovisioning.Intent, bool, error) {
	if s == nil {
		return orgprovisioning.Intent{}, false, ErrNoCredential
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return orgprovisioning.Intent{}, false, fmt.Errorf("begin org provisioning transition: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	if next.State == billingcontract.ProvisioningRequested {
		if err := preserveOnboardingActiveOrganization(ctx, tx, next.OwnerUserID); err != nil {
			return orgprovisioning.Intent{}, false, err
		}
	}

	reason := any(nil)
	if next.FailureReason != billingcontract.ReasonNone {
		reason = string(next.FailureReason)
	}
	orgID := any(nil)
	if next.OrganizationID != 0 {
		orgID = next.OrganizationID
	}
	subject := any(nil)
	if strings.TrimSpace(next.BillingSubjectID) != "" {
		subject = strings.TrimSpace(next.BillingSubjectID)
	}
	updated, err := scanIntent(tx.QueryRowContext(ctx, `
UPDATE org_provisioning_intents
SET state = $2,
    failure_reason = $3,
    organization_id = COALESCE($4, organization_id),
    billing_subject_id = COALESCE($5, billing_subject_id),
    deadline_at = $7,
    activated_at = CASE WHEN $2 = 'ACTIVE' THEN COALESCE(activated_at, now()) ELSE activated_at END,
    state_version = state_version + 1,
    updated_at = now()
WHERE id = $1::uuid AND state_version = $6
RETURNING `+provisioningIntentColumns,
		id, string(next.State), reason, orgID, subject, fromVersion, next.DeadlineAt.UTC()))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return orgprovisioning.Intent{}, false, nil
		}
		if isUniqueViolation(err) {
			_ = tx.Rollback()
			tx = nil
			return orgprovisioning.Intent{}, false, s.anchorConflict(ctx, next.OwnerUserID)
		}
		return orgprovisioning.Intent{}, false, fmt.Errorf("transition org provisioning intent: %w", err)
	}

	var revokedByIntent []revokedKeyRecord

	switch {
	case billingcontract.ProvisioningUsableForInference(updated.State):
		if err := verifyActivationReadBack(ctx, tx, updated); err != nil {
			return orgprovisioning.Intent{}, false, err
		}

		if _, err := tx.ExecContext(ctx, `
UPDATE api_keys
SET organization_id = $2, billing_subject_id = $3, updated_at = now()
WHERE provisioning_intent_id = $1::uuid
  AND revoked_at IS NULL
  AND organization_id IS NULL
  AND billing_subject_id IS NULL`, id, updated.OrganizationID, updated.BillingSubjectID); err != nil {
			return orgprovisioning.Intent{}, false, fmt.Errorf("bind keys of activated intent: %w", err)
		}

		var mismatched int64
		if err := tx.QueryRowContext(ctx, `
SELECT count(*) FROM api_keys
WHERE provisioning_intent_id = $1::uuid
  AND revoked_at IS NULL
  AND (organization_id IS DISTINCT FROM $2 OR billing_subject_id IS DISTINCT FROM $3)`,
			id, updated.OrganizationID, updated.BillingSubjectID).Scan(&mismatched); err != nil {
			return orgprovisioning.Intent{}, false, fmt.Errorf("verify bound keys of intent: %w", err)
		}
		if mismatched != 0 {
			return orgprovisioning.Intent{}, false, fmt.Errorf(
				"%w: %d live key(s) of intent %s do not carry org %d / subject %q after activation",
				orgprovisioning.ErrKeyBindingInconsistent, mismatched, id,
				updated.OrganizationID, updated.BillingSubjectID)
		}
	case billingcontract.ProvisioningRevokesKey(updated.State, updated.FailureReason):
		rows, err := tx.QueryContext(ctx, `
UPDATE api_keys
SET revoked_at = now(), updated_at = now()
WHERE provisioning_intent_id = $1::uuid AND revoked_at IS NULL
RETURNING id::text, COALESCE(billing_subject_id, ''), user_id`, id)
		if err != nil {
			return orgprovisioning.Intent{}, false, fmt.Errorf("revoke keys of closed intent: %w", err)
		}
		revokedByIntent, err = func() ([]revokedKeyRecord, error) {
			defer rows.Close()
			out := revokedByIntent
			for rows.Next() {
				var rec revokedKeyRecord
				if err := rows.Scan(&rec.KeyID, &rec.BillingSubjectID, &rec.UserID); err != nil {
					return nil, fmt.Errorf("scan revoked key of closed intent: %w", err)
				}
				out = append(out, rec)
			}
			if err := rows.Err(); err != nil {
				return nil, fmt.Errorf("iterate revoked keys of closed intent: %w", err)
			}
			return out, nil
		}()
		if err != nil {
			return orgprovisioning.Intent{}, false, err
		}
	}

	if err := tx.Commit(); err != nil {
		return orgprovisioning.Intent{}, false, fmt.Errorf("commit org provisioning transition: %w", err)
	}
	tx = nil
	s.recordAudit(ctx, auditEntry{
		Action: "org_provisioning.transition", TargetKind: "org", TargetID: updated.OrganizationID,
		After: jsonObject(map[string]any{
			"intent_id": updated.ID, "state": string(updated.State),
			"reason": string(updated.FailureReason), "state_version": updated.StateVersion,
		}),
	})
	s.recordAPIKeyRevocations(ctx, updated.OrganizationID,
		"provisioning_"+string(updated.FailureReason), revokedByIntent)
	return updated, true, nil
}

func verifyActivationReadBack(ctx context.Context, tx *sql.Tx, intent orgprovisioning.Intent) error {
	return readBackOwnerView(ctx, tx, intent.OrganizationID, intent.OwnerUserID, intent.BillingSubjectID)
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func readBackOwnerView(ctx context.Context, tx *sql.Tx, orgID, ownerUserID int64, wantSubject string) error {
	var mirrored string
	err := tx.QueryRowContext(ctx, `
SELECT COALESCE(public_id, '') FROM organizations
WHERE id = $1 AND deleted_at IS NULL AND archived_at IS NULL
FOR SHARE`, orgID).Scan(&mirrored)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: no admissible organizations mirror row for org %d",
				orgprovisioning.ErrReadBackIncomplete, orgID)
		}
		return fmt.Errorf("read back org mirror: %w", err)
	}
	if wantSubject != "" && mirrored != wantSubject {
		return fmt.Errorf("%w: org %d mirrors %q, expected %q",
			orgprovisioning.ErrSubjectMismatch, orgID, mirrored, wantSubject)
	}

	var membershipID int64
	err = tx.QueryRowContext(ctx, `
SELECT id FROM memberships
WHERE organization_id = $1 AND user_id = $2
  AND status = 'active' AND deleted_at IS NULL AND role_name = 'owner'
FOR SHARE`,
		orgID, ownerUserID).Scan(&membershipID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: user %d holds no active owner membership of org %d",
				orgprovisioning.ErrReadBackIncomplete, ownerUserID, orgID)
		}
		return fmt.Errorf("read back owner membership: %w", err)
	}

	definitionIDs, err := lockOrgOwnerRoleDefinitions(ctx, tx)
	if err != nil {
		return err
	}
	if len(definitionIDs) == 0 {
		return fmt.Errorf("%w: no org/owner role definition exists to grant ownership of org %d",
			orgprovisioning.ErrReadBackIncomplete, orgID)
	}

	var assignmentID int64
	err = tx.QueryRowContext(ctx, `
SELECT a.id
FROM rbac_assignments a
WHERE a.principal_kind = 'user'
  AND a.principal_id = $2
  AND a.scope_kind = 'org'
  AND a.scope_id = $1
  AND a.role_id = ANY($3)
  AND (a.expires_at IS NULL OR a.expires_at > now())
FOR SHARE`,
		orgID, strconv.FormatInt(ownerUserID, 10), definitionIDs).Scan(&assignmentID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: user %d has no org/owner RBAC assignment at org %d",
				orgprovisioning.ErrReadBackIncomplete, ownerUserID, orgID)
		}
		return fmt.Errorf("read back owner rbac assignment: %w", err)
	}
	return nil
}

func lockOrgOwnerRoleDefinitions(ctx context.Context, tx *sql.Tx) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT id FROM rbac_role_definitions
WHERE scope_kind = 'org' AND name = 'owner'
ORDER BY id
FOR SHARE`)
	if err != nil {
		return nil, fmt.Errorf("lock org/owner role definitions: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan org/owner role definition: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate org/owner role definitions: %w", err)
	}
	return ids, nil
}

func (s *Store) CreateAPIKeyVerifyingOwnerView(ctx context.Context, key apikey.Key) (apikey.Key, error) {
	if s == nil {
		return apikey.Key{}, ErrNoCredential
	}
	subject := strings.TrimSpace(key.BillingSubjectID)
	if key.OrganizationID <= 0 || key.UserID <= 0 || subject == "" {
		return apikey.Key{}, fmt.Errorf("%w: org %d / user %d / subject %q",
			orgprovisioning.ErrReadBackIncomplete, key.OrganizationID, key.UserID, subject)
	}
	if strings.TrimSpace(key.ProvisioningIntentID) != "" {
		return apikey.Key{}, fmt.Errorf("%w: a key bound at mint may not also carry provisioning intent %s",
			apikey.ErrInvalidRequest, key.ProvisioningIntentID)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return apikey.Key{}, fmt.Errorf("begin verified api key mint: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if err := readBackOwnerView(ctx, tx, key.OrganizationID, key.UserID, subject); err != nil {
		return apikey.Key{}, err
	}
	created, err := insertAPIKey(ctx, tx, key)
	if err != nil {
		return apikey.Key{}, err
	}
	if err := tx.Commit(); err != nil {
		return apikey.Key{}, fmt.Errorf("commit verified api key mint: %w", err)
	}
	tx = nil
	return created, nil
}

func (s *Store) ExpireProvisioningIntents(ctx context.Context, now time.Time, limit int) ([]orgprovisioning.Intent, error) {
	if s == nil {
		return nil, ErrNoCredential
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT `+provisioningIntentColumns+`
FROM org_provisioning_intents
WHERE state IN ('REQUESTED', 'PROVISIONED_CORE', 'PROVISIONED_BOTH')
  AND deadline_at < $1
ORDER BY deadline_at ASC
LIMIT $2`, now.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("scan expired org provisioning intents: %w", err)
	}
	expired, err := func() ([]orgprovisioning.Intent, error) {
		defer rows.Close()
		var out []orgprovisioning.Intent
		for rows.Next() {
			intent, scanErr := scanIntent(rows)
			if scanErr != nil {
				return nil, scanErr
			}
			out = append(out, intent)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate expired org provisioning intents: %w", err)
		}
		return out, nil
	}()
	if err != nil {
		return nil, err
	}

	closed := make([]orgprovisioning.Intent, 0, len(expired))
	for _, intent := range expired {
		req := orgprovisioning.Transition{
			ExpectedVersion: intent.StateVersion,
			State:           billingcontract.ProvisioningFailed,
			Reason:          billingcontract.ReasonTimeout,
		}
		if err := orgprovisioning.Validate(intent, req); err != nil {
			continue
		}
		next := orgprovisioning.Merge(intent, req, now.UTC(), time.Time{})
		updated, ok, err := s.TransitionProvisioningIntent(ctx, intent.ID, next, intent.StateVersion)
		if err != nil {
			return closed, err
		}
		if !ok {
			continue
		}
		closed = append(closed, updated)
	}
	return closed, nil
}

func (s *Store) UnboundAPIKeyCounts(ctx context.Context) (legacy, postCutover int64, err error) {
	if s == nil {
		return 0, 0, ErrNoCredential
	}
	err = s.db.QueryRowContext(ctx, `
SELECT
  count(*) FILTER (WHERE k.created_at < p.legacy_cutover_at),
  count(*) FILTER (WHERE k.created_at >= p.legacy_cutover_at)
FROM api_keys k
CROSS JOIN api_key_binding_policy p
WHERE p.id = 1
  AND k.revoked_at IS NULL
  AND k.billing_subject_id IS NULL
  AND k.provisioning_intent_id IS NULL`).Scan(&legacy, &postCutover)
	if err != nil {
		return 0, 0, fmt.Errorf("count unbound auth api keys: %w", err)
	}
	return legacy, postCutover, nil
}
