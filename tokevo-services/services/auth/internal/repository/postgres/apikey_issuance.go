package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/serviceaccount"
)

func prepareKeyIssuance(ctx context.Context, tx *sql.Tx, key apikey.Key) error {
	if key.Kind == "" {
		key.Kind = apikey.KindInference
	}
	if key.ServiceAccountID > 0 {
		return prepareServiceKeyIssuance(ctx, tx, key)
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, fmt.Sprintf("key-issuance:%d:%d", key.UserID, key.OrganizationID)); err != nil {
		return err
	}
	limits := key.IssuanceLimits.Defaults()
	var recent int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM api_key_issuance_events WHERE user_id=$1 AND organization_id=$2 AND created_at > now()-interval '1 minute'`, key.UserID, key.OrganizationID).Scan(&recent); err != nil {
		return err
	}
	if recent >= limits.PerMinute {
		return apikey.ErrIssuanceRate
	}
	if key.InstallationID != "" {
		var id string
		var live bool
		err := tx.QueryRowContext(ctx, `SELECT id::text, expires_at > now() FROM api_keys WHERE user_id=$1 AND COALESCE(organization_id,0)=$2 AND installation_id=$3::uuid AND kind=$4 AND source='cli' AND revoked_at IS NULL FOR UPDATE`, key.UserID, key.OrganizationID, key.InstallationID, string(key.Kind)).Scan(&id, &live)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			if live && key.ReplaceKeyID != id {
				return apikey.ErrInstallationExists
			}
			if key.ReplaceKeyID != "" && key.ReplaceKeyID != id {
				return apikey.ErrConflict
			}
			if _, err := tx.ExecContext(ctx, `UPDATE api_keys SET revoked_at=now(),updated_at=now() WHERE id=$1::uuid`, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO rbac_audit_log(actor_kind,actor_id,action,target_kind,target_id,after,reason) VALUES ('user',$1,'api_keys.cli_rotated','org',$2,$3::jsonb,'explicit CLI credential replacement')`, fmt.Sprint(key.UserID), key.OrganizationID, fmt.Sprintf(`{"key_id":%q,"installation_id":%q}`, id, key.InstallationID)); err != nil {
				return err
			}
		} else if key.ReplaceKeyID != "" {
			return apikey.ErrConflict
		}
	}
	source := key.Source
	var active int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE user_id=$1 AND COALESCE(organization_id,0)=$2 AND source=$3 AND revoked_at IS NULL AND expires_at>now()`, key.UserID, key.OrganizationID, source).Scan(&active); err != nil {
		return err
	}
	maximum := limits.Manual
	if source == apikey.SourceCLI {
		maximum = limits.CLI
	}
	if active >= maximum {
		return apikey.ErrKeyLimit
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM api_key_issuance_events WHERE user_id=$1 AND organization_id=$2 AND created_at < now()-interval '1 day'`, key.UserID, key.OrganizationID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO api_key_issuance_events(user_id,organization_id) VALUES($1,$2)`, key.UserID, key.OrganizationID); err != nil {
		return err
	}
	return nil
}

func prepareServiceKeyIssuance(ctx context.Context, tx *sql.Tx, key apikey.Key) error {
	if key.Kind != apikey.KindInference {
		return apikey.ErrInvalidRequest
	}
	var live bool
	err := tx.QueryRowContext(ctx, `
SELECT disabled_at IS NULL AND deleted_at IS NULL FROM service_accounts WHERE id = $1 FOR UPDATE`, key.ServiceAccountID).Scan(&live)
	if errors.Is(err, sql.ErrNoRows) {
		return serviceaccount.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !live {
		return serviceaccount.ErrUnavailable
	}
	limits := key.IssuanceLimits.Defaults()
	if key.PrincipalUserID > 0 {
		var recent int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM api_key_issuance_events WHERE user_id=$1 AND organization_id=$2 AND created_at > now()-interval '1 minute'`, key.PrincipalUserID, key.OrganizationID).Scan(&recent); err != nil {
			return err
		}
		if recent >= limits.PerMinute {
			return apikey.ErrIssuanceRate
		}
	}
	var active int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE service_account_id=$1 AND revoked_at IS NULL AND expires_at>now()`, key.ServiceAccountID).Scan(&active); err != nil {
		return err
	}
	if active >= serviceaccount.MaxActiveKeys {
		return serviceaccount.ErrKeyLimit
	}
	if key.PrincipalUserID > 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO api_key_issuance_events(user_id,organization_id) VALUES($1,$2)`, key.PrincipalUserID, key.OrganizationID); err != nil {
			return err
		}
	}
	return nil
}
