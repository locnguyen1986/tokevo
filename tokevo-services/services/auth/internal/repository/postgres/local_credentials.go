package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/localpassword"
	"tokevo/auth/internal/domain/passwordauth"
)

var ErrAmbiguousLocalEmail = localpassword.ErrAmbiguousEmail

func (s *Store) LocalCredentialByEmail(ctx context.Context, email string) (localpassword.Credential, bool, error) {
	if s == nil {
		return localpassword.Credential{}, false, ErrNoCredential
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT u.id, c.user_id IS NOT NULL, COALESCE(c.password_hash, ''), COALESCE(c.failed_attempts, 0),
       c.locked_until, u.disabled_at IS NOT NULL
FROM users u
LEFT JOIN local_credentials c ON c.user_id = u.id
WHERE lower(u.email) = lower($1) AND u.deleted_at IS NULL AND u.principal_kind = 'human'
ORDER BY u.id
LIMIT 2`, strings.TrimSpace(email))
	if err != nil {
		return localpassword.Credential{}, false, fmt.Errorf("read local credential: %w", err)
	}
	defer rows.Close()
	var found []localpassword.Credential
	var hasCredential []bool
	for rows.Next() {
		var c localpassword.Credential
		var has bool
		var locked sql.NullTime
		if err := rows.Scan(&c.UserID, &has, &c.Hash, &c.FailedAttempts, &locked, &c.Disabled); err != nil {
			return localpassword.Credential{}, false, fmt.Errorf("scan local credential: %w", err)
		}
		if locked.Valid {
			t := locked.Time
			c.LockedUntil = &t
		}
		found = append(found, c)
		hasCredential = append(hasCredential, has)
	}
	if err := rows.Err(); err != nil {
		return localpassword.Credential{}, false, fmt.Errorf("read local credential: %w", err)
	}
	switch {
	case len(found) == 0:
		return localpassword.Credential{}, false, nil
	case len(found) > 1:
		return localpassword.Credential{}, false, ErrAmbiguousLocalEmail
	case !hasCredential[0]:
		return localpassword.Credential{}, false, nil
	default:
		return found[0], true, nil
	}
}

func (s *Store) RecordLocalLoginFailure(ctx context.Context, userID int64, checkedHash string, maxAttempts int, lockFor time.Duration) (bool, error) {
	if s == nil {
		return false, ErrNoCredential
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE local_credentials SET
  locked_until = CASE WHEN failed_attempts + 1 >= $3 THEN now() + make_interval(secs => $4) ELSE locked_until END,
  failed_attempts = CASE WHEN failed_attempts + 1 >= $3 THEN 0 ELSE failed_attempts + 1 END,
  updated_at = now()
WHERE user_id = $1 AND password_hash = $2
  AND (locked_until IS NULL OR locked_until <= now())`, userID, checkedHash, maxAttempts, lockFor.Seconds())
	if err != nil {
		return false, fmt.Errorf("record local login failure: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("record local login failure: %w", err)
	}
	return n > 0, nil
}

func (s *Store) FinalizeLocalLogin(ctx context.Context, userID int64, verifiedHash string) (bool, error) {
	if s == nil {
		return false, ErrNoCredential
	}
	var id int64
	err := s.db.QueryRowContext(ctx, `
UPDATE local_credentials c SET failed_attempts = 0, locked_until = NULL, updated_at = now()
FROM users u
WHERE c.user_id = $1 AND c.password_hash = $2
  AND (c.locked_until IS NULL OR c.locked_until <= now())
  AND u.id = c.user_id AND u.deleted_at IS NULL AND u.disabled_at IS NULL
RETURNING c.user_id`, userID, verifiedHash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("finalize local login: %w", err)
	}
	return true, nil
}

func (s *Store) LocalCredentialStillCurrent(ctx context.Context, userID int64, verifiedHash string) (bool, error) {
	if s == nil {
		return false, ErrNoCredential
	}
	var current string
	err := s.db.QueryRowContext(ctx, `
SELECT password_hash FROM local_credentials WHERE user_id = $1 FOR SHARE`, userID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("recheck local credential: %w", err)
	}
	return current == verifiedHash, nil
}

type LocalPasswordInput struct {
	Email           string
	Name            string
	Hash            string
	CreateIfMissing bool
	OnlyIfMissing   bool
	bootstrap       bool
	onlyNew         bool
}

var (
	ErrLocalPasswordExists    = errors.New("this address already has a local password that bootstrap did not set")
	ErrLocalAccountUnverified = errors.New("the account with this address is an external identity whose email address is not verified")
	ErrLocalAccountDisabled   = errors.New("the account with this address is disabled")
	ErrLocalAccountChanged    = errors.New("the account changed while its password was being set; retry")
)

type LocalPasswordOutcome int

const (
	LocalPasswordUpdated LocalPasswordOutcome = iota
	LocalPasswordCreated
	LocalPasswordUnchanged
)

const localPasswordLockKey = `hashtextextended(current_schema() || ':tokevo-auth:local-password:' || $1, 0)`

const localDeploymentLock = "*"

func (s *Store) SetLocalPassword(ctx context.Context, in LocalPasswordInput) (identity.User, LocalPasswordOutcome, error) {
	if s == nil {
		return identity.User{}, 0, ErrNoCredential
	}
	email, err := validLocalPasswordInput(in)
	if err != nil {
		return identity.User{}, 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return identity.User{}, 0, fmt.Errorf("begin local password write: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock_shared(`+localPasswordLockKey+`)`, localDeploymentLock); err != nil {
		return identity.User{}, 0, fmt.Errorf("lock local accounts: %w", err)
	}
	user, outcome, err := setLocalPasswordTx(ctx, tx, email, in)
	if err != nil || outcome == LocalPasswordUnchanged {
		return user, outcome, err
	}
	if outcome == LocalPasswordCreated {
		if err := s.grantNewLocalAccountBaseline(ctx, tx, user.ID); err != nil {
			return identity.User{}, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return identity.User{}, 0, fmt.Errorf("commit local password: %w", err)
	}
	return user, outcome, nil
}

func validLocalPasswordInput(in LocalPasswordInput) (string, error) {
	email, err := passwordauth.NormalizeEmail(in.Email)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidCredential, err)
	}
	if _, err := localpassword.ParseHash(in.Hash); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidCredential, err)
	}
	return email, nil
}

func (s *Store) grantNewLocalAccountBaseline(ctx context.Context, tx *sql.Tx, userID int64) error {
	if err := s.ensurePlatformMemberTx(ctx, tx, userID); err != nil {
		return fmt.Errorf("grant platform member baseline to new local account: %w", err)
	}
	return nil
}

type localAccountQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

const (
	noRowLock     = ""
	rowLockUpdate = " FOR UPDATE"
	rowLockShare  = " FOR SHARE"
)

func localAccountIDs(ctx context.Context, q localAccountQuerier, email, lock string) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `
SELECT id FROM users
WHERE lower(email) = $1 AND deleted_at IS NULL AND principal_kind = 'human'
ORDER BY id LIMIT 2`+lock, email)
	if err != nil {
		return nil, fmt.Errorf("find account for local password: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan account for local password: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find account for local password: %w", err)
	}
	return ids, nil
}

func (s *Store) ResolveLocalAccount(ctx context.Context, email string) (identity.User, error) {
	if s == nil {
		return identity.User{}, ErrNoCredential
	}
	email = strings.ToLower(strings.TrimSpace(email))
	ids, err := localAccountIDs(ctx, s.db, email, noRowLock)
	if err != nil {
		return identity.User{}, err
	}
	switch len(ids) {
	case 0:
		return identity.User{}, sql.ErrNoRows
	case 1:
		user, found, err := s.FindUserByID(ctx, ids[0])
		if err != nil {
			return identity.User{}, err
		}
		if !found {
			return identity.User{}, sql.ErrNoRows
		}
		return user, nil
	default:
		return identity.User{}, ErrAmbiguousLocalEmail
	}
}

func unverifiedExternal(u identity.User) bool {
	return u.Issuer != localpassword.Issuer && !u.EmailVerified
}

var ErrLocalAccountRebound = errors.New("the address no longer resolves to exactly the account that was granted")

func (s *Store) WithLockedLocalAccount(ctx context.Context, email string, userID int64, fn func(context.Context, *sql.Tx) error) error {
	if s == nil {
		return ErrNoCredential
	}
	email = strings.ToLower(strings.TrimSpace(email))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("lock local account: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
		return fmt.Errorf("lock local account: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return fmt.Errorf("lock users (retry when user writes are idle): %w", err)
	}
	check := func() error {
		ids, err := localAccountIDs(ctx, tx, email, rowLockShare)
		if err != nil {
			return err
		}
		switch {
		case len(ids) > 1:
			return fmt.Errorf("%s: %w", email, ErrAmbiguousLocalEmail)
		case len(ids) == 0 || ids[0] != userID:
			return fmt.Errorf("%w: %s, user %d", ErrLocalAccountChanged, email, userID)
		}
		user, _, err := lockedLocalAccountTx(ctx, tx, userID, email)
		if err != nil {
			return err
		}
		if unverifiedExternal(user) {
			return fmt.Errorf("%s (user %d): %w", email, userID, ErrLocalAccountUnverified)
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	if err := fn(ctx, tx); err != nil {
		return err
	}
	if err := check(); err != nil {
		return fmt.Errorf("%w (%w); review the approval and the role granted to user %d", ErrLocalAccountRebound, err, userID)
	}
	return tx.Commit()
}

func setLocalPasswordTx(ctx context.Context, tx *sql.Tx, email string, in LocalPasswordInput) (identity.User, LocalPasswordOutcome, error) {
	if _, err := tx.ExecContext(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
		return identity.User{}, 0, fmt.Errorf("lock local account: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return identity.User{}, 0, fmt.Errorf("lock users (retry when user writes are idle): %w", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(`+localPasswordLockKey+`)`, "email:"+email); err != nil {
		return identity.User{}, 0, fmt.Errorf("lock local account address: %w", err)
	}

	ids, err := localAccountIDs(ctx, tx, email, rowLockUpdate)
	if err != nil {
		return identity.User{}, 0, err
	}

	if in.onlyNew && len(ids) > 0 {
		return identity.User{}, 0, localpassword.ErrAccountExists
	}

	var user identity.User
	created := false
	switch len(ids) {
	case 0:
		if !in.CreateIfMissing {
			return identity.User{}, 0, sql.ErrNoRows
		}
		user, err = insertLocalUser(ctx, tx, email, in.Name)
		if err != nil {
			return identity.User{}, 0, err
		}
		created = true
	case 1:
		var disabled bool
		user, disabled, err = lockedLocalAccountTx(ctx, tx, ids[0], email)
		if err != nil {
			return identity.User{}, 0, err
		}
		if in.bootstrap && disabled {
			return identity.User{}, 0, ErrLocalAccountDisabled
		}
		if unverifiedExternal(user) {
			return identity.User{}, 0, ErrLocalAccountUnverified
		}
	default:
		return identity.User{}, 0, ErrAmbiguousLocalEmail
	}

	if localPasswordWriteHook != nil {
		localPasswordWriteHook()
	}

	hasCredential := false
	var oldHash string
	switch err := tx.QueryRowContext(ctx, `
SELECT password_hash FROM local_credentials WHERE user_id = $1 FOR UPDATE`, user.ID).Scan(&oldHash); {
	case err == nil:
		hasCredential = true
	case errors.Is(err, sql.ErrNoRows):
	default:
		return identity.User{}, 0, fmt.Errorf("lock local credential: %w", err)
	}
	if in.bootstrap && hasCredential {
		return identity.User{}, 0, ErrLocalPasswordExists
	}
	if in.OnlyIfMissing && hasCredential {
		return user, LocalPasswordUnchanged, nil
	}

	if !in.bootstrap && hasCredential {
		var pendingEmail string
		switch err := tx.QueryRowContext(ctx, `
SELECT email FROM local_bootstrap WHERE id = 1 AND state = 'pending' AND user_id = $1`, user.ID).Scan(&pendingEmail); {
		case err == nil:
			return identity.User{}, 0, fmt.Errorf("%w (%s); finish it first with `bootstrap-admin --email %s`, "+
				"then reset the password", ErrBootstrapPendingForAccount, pendingEmail, pendingEmail)
		case !errors.Is(err, sql.ErrNoRows):
			return identity.User{}, 0, fmt.Errorf("check pending bootstrap: %w", err)
		}
	}

	if !created && !user.EmailVerified {
		if _, err := tx.ExecContext(ctx, `
UPDATE users SET email_verified = true, updated_at = now() WHERE id = $1`, user.ID); err != nil {
			return identity.User{}, 0, fmt.Errorf("mark address verified: %w", err)
		}
		user.EmailVerified = true
	}

	if _, err := tx.ExecContext(ctx, `
INSERT INTO local_credentials (user_id, password_hash)
VALUES ($1, $2)
ON CONFLICT (user_id) DO UPDATE SET
  password_hash = EXCLUDED.password_hash,
  failed_attempts = 0,
  locked_until = NULL,
  password_changed_at = now(),
  updated_at = now()`, user.ID, in.Hash); err != nil {
		return identity.User{}, 0, fmt.Errorf("write local password: %w", err)
	}
	if !created {
		if _, err := tx.ExecContext(ctx, `
UPDATE refresh_tokens SET revoked_at = now()
WHERE revoked_at IS NULL AND user_id = $1`, user.ID); err != nil {
			return identity.User{}, 0, fmt.Errorf("revoke sessions after password change: %w", err)
		}
		return user, LocalPasswordUpdated, nil
	}
	return user, LocalPasswordCreated, nil
}

type BootstrapAdminInput struct {
	Email    string
	Name     string
	Hash     string
	InviteID string
}

type BootstrapAdminResult struct {
	AlreadyCompleted bool
	CompletedEmail   string
	User             identity.User
	Created          bool
	Resumed          bool
	OwnerNewlyGiven  bool
}

var ErrBootstrapNeedsPassword = errors.New("no bootstrap is pending: a password is required to start one")

var ErrBootstrapPendingForAccount = errors.New("a pending first-administrator bootstrap is bound to this account's password")

var ErrBootstrapPendingOther = errors.New("an interrupted bootstrap for another address is pending")

const (
	BootstrapStateNone     = "none"
	BootstrapStatePending  = "pending"
	BootstrapStateComplete = "complete"
)

func (s *Store) LocalBootstrapStatus(ctx context.Context) (state, email string, err error) {
	if s == nil {
		return "", "", ErrNoCredential
	}
	err = s.db.QueryRowContext(ctx, `SELECT state, email FROM local_bootstrap WHERE id = 1`).Scan(&state, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return BootstrapStateNone, "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("read local bootstrap record: %w", err)
	}
	return state, email, nil
}

var localPasswordWriteHook func()

var errBootstrapInterrupted = errors.New("bootstrap interrupted")

var bootstrapFailpoint func(step string) error

var bootstrapTxFailpoint func(step string, tx *sql.Tx) error

func (s *Store) BootstrapLocalAdmin(ctx context.Context, in BootstrapAdminInput) (out BootstrapAdminResult, err error) {
	if s == nil {
		return BootstrapAdminResult{}, ErrNoCredential
	}
	email, err := passwordauth.NormalizeEmail(in.Email)
	if err != nil {
		return BootstrapAdminResult{}, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
	}
	if in.Hash != "" {
		if _, err := localpassword.ParseHash(in.Hash); err != nil {
			return BootstrapAdminResult{}, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
		}
	}
	if strings.TrimSpace(in.InviteID) == "" {
		return BootstrapAdminResult{}, errors.New("bootstrap admin: an invite id is required")
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return BootstrapAdminResult{}, fmt.Errorf("bootstrap admin: connection: %w", err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(`+localPasswordLockKey+`)`, localDeploymentLock); err != nil {
		return BootstrapAdminResult{}, fmt.Errorf("bootstrap admin: lock local accounts: %w", err)
	}
	defer func() {
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, uerr := conn.ExecContext(uctx, `SELECT pg_advisory_unlock(`+localPasswordLockKey+`)`, localDeploymentLock); uerr != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()

	var recEmail, recState, recFingerprint string
	var recUserID int64
	switch err := conn.QueryRowContext(ctx, `
SELECT email, user_id, credential_fingerprint, state FROM local_bootstrap WHERE id = 1`).Scan(&recEmail, &recUserID, &recFingerprint, &recState); {
	case errors.Is(err, sql.ErrNoRows):
		if in.Hash == "" {
			return BootstrapAdminResult{}, ErrBootstrapNeedsPassword
		}
		user, outcome, fingerprint, err := s.provisionBootstrapAccount(ctx, conn, email, in)
		if err != nil {
			return BootstrapAdminResult{}, err
		}
		out = BootstrapAdminResult{User: user, Created: outcome == LocalPasswordCreated}
		recUserID, recFingerprint = user.ID, fingerprint
	case err != nil:
		return BootstrapAdminResult{}, fmt.Errorf("bootstrap admin: read state: %w", err)
	case recState == "complete":
		return BootstrapAdminResult{AlreadyCompleted: true, CompletedEmail: recEmail}, nil
	case recEmail != email:
		return BootstrapAdminResult{}, fmt.Errorf("%w: %s (bootstrap only resumes that address)", ErrBootstrapPendingOther, recEmail)
	default:
		out = BootstrapAdminResult{Resumed: true}
	}
	if err := runBootstrapFailpoint("after-account"); err != nil {
		return out, err
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return out, fmt.Errorf("bootstrap admin: begin verification: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
		return out, fmt.Errorf("bootstrap admin: lock timeout: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return out, fmt.Errorf("bootstrap admin: lock users (retry when user writes are idle): %w", err)
	}
	user, err := verifyBootstrapTarget(ctx, tx, email, recUserID, recFingerprint)
	if err != nil {
		return out, err
	}
	out.User = user
	if err := runBootstrapFailpointTx("after-verify", tx); err != nil {
		return out, err
	}

	if _, err := s.EnsureApprovedInviteTx(ctx, tx, in.InviteID, email, 0); err != nil {
		return out, fmt.Errorf("bootstrap admin: approve %s: %w", email, err)
	}
	if err := runBootstrapFailpointTx("after-approval", tx); err != nil {
		return out, err
	}

	if out.OwnerNewlyGiven, err = s.EnsurePlatformOwnerTx(ctx, tx, user.ID); err != nil {
		return out, fmt.Errorf("bootstrap admin: grant platform owner: %w", err)
	}
	if err := runBootstrapFailpointTx("after-owner", tx); err != nil {
		return out, err
	}

	res, err := tx.ExecContext(ctx, `
UPDATE local_bootstrap SET state = 'complete', completed_at = now()
WHERE id = 1 AND state = 'pending' AND user_id = $1 AND credential_fingerprint = $2`, user.ID, recFingerprint)
	if err != nil {
		return out, fmt.Errorf("bootstrap admin: record completion: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return out, fmt.Errorf("bootstrap admin: record completion: %w", err)
	}
	if n != 1 {
		return out, fmt.Errorf("bootstrap admin: record completion: pending record changed (%d rows)", n)
	}
	if err := tx.Commit(); err != nil {
		return out, fmt.Errorf("bootstrap admin: commit completion: %w", err)
	}
	return out, nil
}

var ErrBootstrapTargetChanged = errors.New("the pending bootstrap's account changed")

const credentialFingerprintSQL = `encode(sha256(convert_to(password_hash, 'UTF8')), 'hex')` //nolint:gosec // G101: a SQL expression over the stored hash column, not a credential

func verifyBootstrapTarget(ctx context.Context, tx *sql.Tx, email string, userID int64, fingerprint string) (identity.User, error) {
	ids, err := localAccountIDs(ctx, tx, email, rowLockShare)
	if err != nil {
		return identity.User{}, fmt.Errorf("bootstrap admin: verify: %w", err)
	}
	if len(ids) != 1 || ids[0] != userID {
		return identity.User{}, fmt.Errorf("%w: %s no longer resolves to exactly user %d; "+
			"resolve the accounts with this address before retrying", ErrBootstrapTargetChanged, email, userID)
	}
	user, disabled, err := lockedLocalAccountTx(ctx, tx, userID, email)
	if errors.Is(err, ErrLocalAccountChanged) {
		return identity.User{}, fmt.Errorf("%w: user %d no longer carries %s", ErrBootstrapTargetChanged, userID, email)
	}
	if err != nil {
		return identity.User{}, fmt.Errorf("bootstrap admin: verify: %w", err)
	}
	if disabled {
		return identity.User{}, fmt.Errorf("bootstrap admin: the pending bootstrap's account %s (user %d): %w; "+
			"re-enable that account, then rerun bootstrap-admin with --email %s", email, userID, ErrLocalAccountDisabled, email)
	}
	if unverifiedExternal(user) {
		return identity.User{}, fmt.Errorf("bootstrap admin: the pending bootstrap's account %s (user %d): %w; "+
			"verify the address with its identity provider, then rerun bootstrap-admin with --email %s", email, userID, ErrLocalAccountUnverified, email)
	}
	var current string
	switch err := tx.QueryRowContext(ctx, `
SELECT `+credentialFingerprintSQL+` FROM local_credentials WHERE user_id = $1 FOR SHARE`, userID).Scan(&current); {
	case errors.Is(err, sql.ErrNoRows):
		return identity.User{}, fmt.Errorf("%w: user %d no longer has the local password bootstrap set", ErrBootstrapTargetChanged, userID)
	case err != nil:
		return identity.User{}, fmt.Errorf("bootstrap admin: verify credential: %w", err)
	case current != fingerprint:
		return identity.User{}, fmt.Errorf("%w: the local password of %s was replaced after bootstrap set it", ErrBootstrapTargetChanged, email)
	}
	return user, nil
}

func (s *Store) provisionBootstrapAccount(ctx context.Context, conn *sql.Conn, email string, in BootstrapAdminInput) (identity.User, LocalPasswordOutcome, string, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return identity.User{}, 0, "", fmt.Errorf("bootstrap admin: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	user, outcome, err := setLocalPasswordTx(ctx, tx, email, LocalPasswordInput{
		Email: email, Name: in.Name, Hash: in.Hash, CreateIfMissing: true, bootstrap: true,
	})
	switch {
	case errors.Is(err, ErrLocalPasswordExists):
		return identity.User{}, 0, "", fmt.Errorf("bootstrap admin: %s already has a local password that bootstrap did not set; "+
			"refusing to adopt it. To finish installer setup, configure a first-administrator address that has no "+
			"local password and rerun bootstrap-admin. (set-password --platform-owner would make this existing account "+
			"an Owner, but it does not complete bootstrap: the installer would keep refusing this address.)", email)
	case errors.Is(err, ErrLocalAccountDisabled):
		return identity.User{}, 0, "", fmt.Errorf("bootstrap admin: %s: %w; enable that account, or configure a different "+
			"first-administrator address, and rerun bootstrap-admin", email, err)
	case errors.Is(err, ErrLocalAccountUnverified):
		return identity.User{}, 0, "", fmt.Errorf("bootstrap admin: %s: %w; bootstrap will not adopt it, because a password "+
			"does not prove control of that identity. Verify the address with its identity provider or resolve that account, "+
			"or configure a different first-administrator address, and rerun bootstrap-admin", email, err)
	case errors.Is(err, ErrAmbiguousLocalEmail):
		return identity.User{}, 0, "", fmt.Errorf("bootstrap admin: %s: %w", email, err)
	case err != nil:
		return identity.User{}, 0, "", fmt.Errorf("bootstrap admin: account: %w", err)
	}
	var fingerprint string
	if err := tx.QueryRowContext(ctx, `
INSERT INTO local_bootstrap (id, email, user_id, credential_fingerprint, state)
SELECT 1, $1, $2, `+credentialFingerprintSQL+`, 'pending' FROM local_credentials WHERE user_id = $2
RETURNING credential_fingerprint`, email, user.ID).Scan(&fingerprint); err != nil {
		return identity.User{}, 0, "", fmt.Errorf("bootstrap admin: record pending: %w", err)
	}
	if outcome == LocalPasswordCreated {
		if err := s.grantNewLocalAccountBaseline(ctx, tx, user.ID); err != nil {
			return identity.User{}, 0, "", fmt.Errorf("bootstrap admin: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return identity.User{}, 0, "", fmt.Errorf("bootstrap admin: commit account: %w", err)
	}
	return user, outcome, fingerprint, nil
}

func runBootstrapFailpointTx(step string, tx *sql.Tx) error {
	if err := runBootstrapFailpoint(step); err != nil {
		return err
	}
	if bootstrapTxFailpoint == nil {
		return nil
	}
	return bootstrapTxFailpoint(step, tx)
}

func runBootstrapFailpoint(step string) error {
	if bootstrapFailpoint == nil {
		return nil
	}
	return bootstrapFailpoint(step)
}

func insertLocalUser(ctx context.Context, tx *sql.Tx, email, name string) (identity.User, error) {
	username := email
	if local, _, ok := strings.Cut(email, "@"); ok && local != "" {
		username = local
	}
	var u identity.User
	err := tx.QueryRowContext(ctx, `
INSERT INTO users (auth_provider, issuer, subject, username, email, name, picture, updated_at, email_verified)
VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), NULLIF($6, ''), NULL, now(), NULLIF($5, '') IS NOT NULL)
`+upsertUserReturning,
		localpassword.Provider, localpassword.Issuer, uuid.NewString(), username, email, strings.TrimSpace(name)).Scan(
		&u.ID, &u.PublicID, &u.AuthProvider, &u.Issuer, &u.Subject,
		&u.Username, &u.Email, &u.Name, &u.Picture,
		&u.ActiveOrganizationID, &u.CreatedAt, &u.UpdatedAt, &u.EmailVerified,
	)
	if err != nil {
		return identity.User{}, fmt.Errorf("create local account: %w", err)
	}
	return u, nil
}

func lockedLocalAccountTx(ctx context.Context, tx *sql.Tx, id int64, email string) (identity.User, bool, error) {
	var u identity.User
	var disabled bool
	err := tx.QueryRowContext(ctx, `
SELECT id, public_id, auth_provider, issuer, subject,
       COALESCE(username, ''), COALESCE(email, ''), COALESCE(name, ''), COALESCE(picture, ''),
       COALESCE(active_organization_id, 0), created_at, updated_at, email_verified,
       disabled_at IS NOT NULL
FROM users
WHERE id = $1 AND lower(email) = $2 AND deleted_at IS NULL AND principal_kind = 'human'`, id, email).Scan(
		&u.ID, &u.PublicID, &u.AuthProvider, &u.Issuer, &u.Subject,
		&u.Username, &u.Email, &u.Name, &u.Picture,
		&u.ActiveOrganizationID, &u.CreatedAt, &u.UpdatedAt, &u.EmailVerified,
		&disabled,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.User{}, false, ErrLocalAccountChanged
	}
	if err != nil {
		return identity.User{}, false, fmt.Errorf("find account for local password: %w", err)
	}
	return u, disabled, nil
}
