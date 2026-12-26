package postgres

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"

	"tokevo/auth/internal/domain/localpassword"
	"tokevo/auth/internal/domain/secondfactor"
	"tokevo/contract/utils/crypto"
)

const (
	AdminSecondFactorKey   = "admin_second_factor"
	recoveryCodeLabel      = "tokevo-auth/recovery-codes/v1"
	auditSecondFactorOn    = "second_factor.enabled"
	auditSecondFactorOff   = "second_factor.disabled"
	auditSecondFactorReset = "second_factor.reset"
	auditRecoveryCodes     = "second_factor.recovery_codes_replaced"
	auditRecoveryUsed      = "second_factor.recovery_code_used"
)

func (s *Store) LocalCredentialByUserID(ctx context.Context, userID int64) (localpassword.Credential, bool, error) {
	if s == nil {
		return localpassword.Credential{}, false, ErrNoCredential
	}
	cred := localpassword.Credential{UserID: userID}
	var locked sql.NullTime
	err := s.db.QueryRowContext(ctx, `
SELECT c.password_hash, c.failed_attempts, c.locked_until, u.disabled_at IS NOT NULL
FROM local_credentials c JOIN users u ON u.id = c.user_id
WHERE c.user_id = $1 AND u.deleted_at IS NULL AND u.principal_kind = 'human'`, userID).
		Scan(&cred.Hash, &cred.FailedAttempts, &locked, &cred.Disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return localpassword.Credential{}, false, nil
	}
	if err != nil {
		return localpassword.Credential{}, false, fmt.Errorf("read local credential: %w", err)
	}
	if locked.Valid {
		cred.LockedUntil = &locked.Time
	}
	return cred, true, nil
}

func (s *Store) SecondFactor(ctx context.Context, userID int64) (secondfactor.Factor, bool, error) {
	if s == nil {
		return secondfactor.Factor{}, false, ErrNoCredential
	}
	var f secondfactor.Factor
	var confirmed sql.NullTime
	err := s.db.QueryRowContext(ctx, `
SELECT f.secret, f.confirmed_at,
       (SELECT count(*) FROM second_factor_recovery_codes r WHERE r.user_id = f.user_id AND r.used_at IS NULL)
FROM second_factors f WHERE f.user_id = $1`, userID).Scan(&f.Sealed, &confirmed, &f.RecoveryCodes)
	if errors.Is(err, sql.ErrNoRows) {
		return secondfactor.Factor{}, false, nil
	}
	if err != nil {
		return secondfactor.Factor{}, false, fmt.Errorf("read second factor: %w", err)
	}
	if confirmed.Valid {
		f.ConfirmedAt = &confirmed.Time
	}
	if f.Secret, err = crypto.DecryptString(s.encryptionSecret, f.Sealed); err != nil {
		return secondfactor.Factor{}, false, fmt.Errorf("open second factor: %w", err)
	}
	return f, true, nil
}

func (s *Store) SecondFactorEnabled(ctx context.Context, userID int64) (bool, error) {
	if s == nil {
		return false, ErrNoCredential
	}
	var enabled bool
	if err := s.db.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM second_factors WHERE user_id = $1 AND confirmed_at IS NOT NULL)`, userID).Scan(&enabled); err != nil {
		return false, fmt.Errorf("read second factor state: %w", err)
	}
	return enabled, nil
}

func (s *Store) StartSecondFactor(ctx context.Context, userID int64, secret string) error {
	if s == nil {
		return ErrNoCredential
	}
	sealed, err := crypto.EncryptString(s.encryptionSecret, secret)
	if err != nil {
		return fmt.Errorf("seal second factor: %w", err)
	}
	n, err := affected(s.db.ExecContext(ctx, `
INSERT INTO second_factors (user_id, secret) VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET secret = EXCLUDED.secret, last_step = 0, created_at = now()
WHERE second_factors.confirmed_at IS NULL`, userID, sealed))
	if err != nil {
		return fmt.Errorf("start second factor: %w", err)
	}
	if n == 0 {
		return secondfactor.ErrAlreadyEnabled
	}
	return nil
}

func (s *Store) ConfirmSecondFactor(ctx context.Context, userID int64, sealed string, step int64, recoveryCodes []string) error {
	return s.secondFactorTx(ctx, func(tx *sql.Tx) error {
		n, err := affected(tx.ExecContext(ctx, `
UPDATE second_factors SET confirmed_at = now(), last_step = $3
WHERE user_id = $1 AND secret = $2 AND confirmed_at IS NULL`, userID, sealed, step))
		if err != nil {
			return fmt.Errorf("confirm second factor: %w", err)
		}
		if n == 0 {
			return secondfactor.ErrStateSuperseded
		}
		if err := s.insertRecoveryCodes(ctx, tx, userID, recoveryCodes); err != nil {
			return err
		}
		return auditSecondFactor(ctx, tx, userID, userID, auditSecondFactorOn)
	})
}

func (s *Store) UseSecondFactorStep(ctx context.Context, userID int64, sealed string, step int64) (bool, error) {
	if s == nil {
		return false, ErrNoCredential
	}
	n, err := affected(s.db.ExecContext(ctx, `
UPDATE second_factors SET last_step = $3
WHERE user_id = $1 AND secret = $2 AND confirmed_at IS NOT NULL AND last_step < $3`, userID, sealed, step))
	if err != nil {
		return false, fmt.Errorf("use second factor code: %w", err)
	}
	return n == 1, nil
}

func (s *Store) UseRecoveryCode(ctx context.Context, userID int64, code string) (bool, error) {
	used := false
	err := s.secondFactorTx(ctx, func(tx *sql.Tx) error {
		n, err := affected(tx.ExecContext(ctx, `
UPDATE second_factor_recovery_codes r SET used_at = now()
FROM second_factors f
WHERE r.user_id = $1 AND r.code_hash = $2 AND r.used_at IS NULL
  AND f.user_id = r.user_id AND f.confirmed_at IS NOT NULL`, userID, s.recoveryCodeHash(userID, code)))
		if err != nil {
			return fmt.Errorf("use recovery code: %w", err)
		}
		if used = n == 1; !used {
			return nil
		}
		return auditSecondFactor(ctx, tx, userID, userID, auditRecoveryUsed)
	})
	return used && err == nil, err
}

func (s *Store) ReplaceRecoveryCodes(ctx context.Context, userID int64, sealed string, codes []string) error {
	return s.secondFactorTx(ctx, func(tx *sql.Tx) error {
		var id int64
		err := tx.QueryRowContext(ctx, `
SELECT user_id FROM second_factors
WHERE user_id = $1 AND secret = $2 AND confirmed_at IS NOT NULL FOR UPDATE`, userID, sealed).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return secondfactor.ErrStateSuperseded
		}
		if err != nil {
			return fmt.Errorf("lock second factor: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM second_factor_recovery_codes WHERE user_id = $1`, userID); err != nil {
			return fmt.Errorf("replace recovery codes: %w", err)
		}
		if err := s.insertRecoveryCodes(ctx, tx, userID, codes); err != nil {
			return err
		}
		return auditSecondFactor(ctx, tx, userID, userID, auditRecoveryCodes)
	})
}

func (s *Store) RemoveSecondFactor(ctx context.Context, userID, actorID int64) (bool, error) {
	removed := false
	err := s.secondFactorTx(ctx, func(tx *sql.Tx) error {
		var confirmed bool
		err := tx.QueryRowContext(ctx, `
DELETE FROM second_factors WHERE user_id = $1 RETURNING confirmed_at IS NOT NULL`, userID).Scan(&confirmed)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("remove second factor: %w", err)
		}
		if removed = confirmed; !confirmed {
			return nil
		}
		action := auditSecondFactorReset
		if actorID == userID {
			action = auditSecondFactorOff
		}
		return auditSecondFactor(ctx, tx, userID, actorID, action)
	})
	return removed && err == nil, err
}

func (s *Store) AdminSecondFactorRequired(ctx context.Context) (bool, error) {
	overrides, err := s.ListSignInOverrides(ctx)
	return overrides[AdminSecondFactorKey], err
}

func (s *Store) secondFactorTx(ctx context.Context, fn func(*sql.Tx) error) error {
	if s == nil {
		return ErrNoCredential
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin second factor write: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit second factor write: %w", err)
	}
	return nil
}

func (s *Store) insertRecoveryCodes(ctx context.Context, tx *sql.Tx, userID int64, codes []string) error {
	for _, code := range codes {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO second_factor_recovery_codes (user_id, code_hash) VALUES ($1, $2)`, userID, s.recoveryCodeHash(userID, code)); err != nil {
			return fmt.Errorf("store recovery code: %w", err)
		}
	}
	return nil
}

func (s *Store) recoveryCodeHash(userID int64, code string) string {
	plain, _, _ := secondfactor.NormalizeCode(code)
	mac := hmac.New(sha256.New, []byte(s.encryptionSecret))
	mac.Write([]byte(recoveryCodeLabel + "|" + strconv.FormatInt(userID, 10) + "|" + plain))
	return hex.EncodeToString(mac.Sum(nil))
}

func auditSecondFactor(ctx context.Context, tx *sql.Tx, userID, actorID int64, action string) error {
	if err := insertAudit(ctx, tx, auditEntry{ActorID: &actorID, Action: action, TargetKind: "user", TargetID: userID}); err != nil {
		return fmt.Errorf("record %s: %w", action, err)
	}
	return nil
}

func affected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
