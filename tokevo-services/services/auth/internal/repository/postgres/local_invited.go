package postgres

import (
	"context"
	"fmt"
	"strconv"

	"tokevo/auth/internal/domain/localpassword"
)

func (s *Store) InvitedAccountAllowed(ctx context.Context, inviterID int64, email string) error {
	if s == nil {
		return ErrNoCredential
	}
	operator, err := s.hasPlatformOwnerOrAdmin(ctx, strconv.FormatInt(inviterID, 10))
	if err != nil {
		return err
	}
	if operator {
		err = s.db.QueryRowContext(ctx, `
SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND disabled_at IS NULL AND deleted_at IS NULL)`, inviterID).Scan(&operator)
		if err != nil {
			return fmt.Errorf("read the inviter: %w", err)
		}
	}
	ids, err := localAccountIDs(ctx, s.db, email, noRowLock)
	switch {
	case err != nil:
		return err
	case len(ids) > 0:
		return localpassword.ErrAccountExists
	case !operator:
		return localpassword.ErrInviterNotOperator
	default:
		return nil
	}
}

func (s *Store) CreateInvitedAccount(ctx context.Context, inviterID int64, email, name, hash string) error {
	if err := s.InvitedAccountAllowed(ctx, inviterID, email); err != nil {
		return err
	}
	_, _, err := s.SetLocalPassword(ctx, LocalPasswordInput{Email: email, Name: name, Hash: hash, CreateIfMissing: true, onlyNew: true})
	return err
}
