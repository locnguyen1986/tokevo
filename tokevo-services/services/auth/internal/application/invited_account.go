package application

import (
	"context"
	"errors"

	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/domain/invite"
	"tokevo/auth/internal/domain/localpassword"
	"tokevo/auth/internal/domain/passwordauth"
)

type InvitedAccountStore interface {
	InvitedAccountAllowed(ctx context.Context, inviterID int64, email string) error
	CreateInvitedAccount(ctx context.Context, inviterID int64, email, name, hash string) error
}

type InvitationReader interface {
	InspectOrgInviteToken(ctx context.Context, token string) (invite.Invite, error)
}

const (
	InvitedAccountNew      = "new"
	InvitedAccountExists   = "exists"
	InvitedAccountOperator = "ask_administrator"
)

func (s *PasswordAuthService) SetInvitedAccounts(invites InvitationReader, store InvitedAccountStore) {
	if s != nil {
		s.invites, s.invited = invites, store
	}
}

func (s *PasswordAuthService) invitedAccountsReady(ctx context.Context) error {
	if err := s.loginReady(ctx); err != nil {
		return err
	}
	if s.local == nil || s.invites == nil || s.invited == nil {
		return passwordauth.ErrSignupDisabled
	}
	return nil
}

func (s *PasswordAuthService) openInvitation(ctx context.Context, token string) (email string, inviter int64, err error) {
	if err := s.invitedAccountsReady(ctx); err != nil {
		return "", 0, err
	}
	row, err := s.invites.InspectOrgInviteToken(ctx, token)
	switch {
	case errors.Is(err, invite.ErrNotFound), errors.Is(err, invite.ErrInvalidToken), errors.Is(err, invite.ErrExpired), errors.Is(err, invite.ErrNotOrgInvite):
		return "", 0, passwordauth.ErrInvalidLink
	case err != nil:
		return "", 0, err
	case row.InvitedByUserID == nil:
		return "", 0, localpassword.ErrInviterNotOperator
	case row.UsedAt != nil || row.Status == invite.StatusUsed:
		return "", 0, passwordauth.ErrInvalidLink
	}
	email, err = passwordauth.NormalizeEmail(row.Email)
	return email, *row.InvitedByUserID, err
}

func (s *PasswordAuthService) InvitedAccount(ctx context.Context, token string) (email, state string, err error) {
	email, inviter, err := s.openInvitation(ctx, token)
	if err != nil {
		return "", "", err
	}
	err = s.invited.InvitedAccountAllowed(ctx, inviter, email)
	switch {
	case err == nil:
		return email, InvitedAccountNew, nil
	case errors.Is(err, localpassword.ErrAccountExists):
		return email, InvitedAccountExists, nil
	case errors.Is(err, localpassword.ErrInviterNotOperator):
		return email, InvitedAccountOperator, nil
	default:
		return "", "", err
	}
}

func (s *PasswordAuthService) RegisterInvited(ctx context.Context, token, rawName, password string) (passwordauth.TokenSet, error) {
	email, inviter, err := s.openInvitation(ctx, token)
	if err != nil {
		return passwordauth.TokenSet{}, err
	}
	if err := passwordauth.ValidatePassword(password); err != nil {
		return passwordauth.TokenSet{}, err
	}
	name, err := passwordauth.NormalizeName(rawName)
	if err != nil {
		return passwordauth.TokenSet{}, err
	}
	if err := s.invited.InvitedAccountAllowed(ctx, inviter, email); err != nil {
		return passwordauth.TokenSet{}, err
	}
	hash, err := s.local.hash(ctx, password)
	if err != nil {
		return passwordauth.TokenSet{}, err
	}
	if err := s.invited.CreateInvitedAccount(ctx, inviter, email, name, hash); err != nil {
		return passwordauth.TokenSet{}, err
	}
	log.Info().Int64("invited_by_user_id", inviter).Msg("local account created from an invitation")
	return s.local.Login(ctx, email, password)
}

func (v *LocalPasswordVerifier) hash(ctx context.Context, password string) (string, error) {
	release, ok := v.acquireSlot(ctx)
	if !ok {
		return "", passwordauth.ErrProviderUnavailable
	}
	defer release()
	return localpassword.Hash(password)
}
