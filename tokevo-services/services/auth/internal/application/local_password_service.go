package application

import (
	"context"
	"errors"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/localpassword"
	"tokevo/auth/internal/domain/passwordauth"
	"tokevo/auth/internal/domain/token"
)

type LocalCredentialStore interface {
	LocalCredentialByEmail(ctx context.Context, email string) (localpassword.Credential, bool, error)
	RecordLocalLoginFailure(ctx context.Context, userID int64, checkedHash string, maxAttempts int, lockFor time.Duration) (bool, error)
	FinalizeLocalLogin(ctx context.Context, userID int64, verifiedHash string) (bool, error)
	LocalCredentialStillCurrent(ctx context.Context, userID int64, verifiedHash string) (bool, error)
	RevokeRefreshToken(ctx context.Context, tokenHash string) error
	FindUserByID(ctx context.Context, id int64) (identity.User, bool, error)
}

const (
	localPasswordMaxConcurrent     = 4
	localPasswordSlotWait          = 2 * time.Second
	localPasswordAccountingTimeout = 5 * time.Second
)

var localPasswordSlots = make(chan struct{}, localPasswordMaxConcurrent)

type LocalPasswordVerifier struct {
	store             LocalCredentialStore
	sessions          SessionIssuer
	now               func() time.Time
	slots             chan struct{}
	slotWait          time.Duration
	accountingTimeout time.Duration
	factors           SecondFactorStore
	challenges        *passwordauth.LinkSigner
	isAdmin           func(ctx context.Context, user identity.User) (bool, error)
}

func NewLocalPasswordVerifier(store LocalCredentialStore, sessions SessionIssuer) *LocalPasswordVerifier {
	if store == nil || sessions == nil {
		return nil
	}
	return &LocalPasswordVerifier{store: store, sessions: sessions, now: time.Now,
		slots: localPasswordSlots, slotWait: localPasswordSlotWait, accountingTimeout: localPasswordAccountingTimeout}
}

func (v *LocalPasswordVerifier) acquireSlot(ctx context.Context) (func(), bool) {
	timer := time.NewTimer(v.slotWait)
	defer timer.Stop()
	select {
	case v.slots <- struct{}{}:
		return func() { <-v.slots }, true
	case <-ctx.Done():
		return nil, false
	case <-timer.C:
		return nil, false
	}
}

func (v *LocalPasswordVerifier) accountingContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), v.accountingTimeout)
}

func (v *LocalPasswordVerifier) Login(ctx context.Context, email, password string) (passwordauth.TokenSet, error) {
	cred, err := v.verify(ctx, email, password)
	if err != nil {
		return passwordauth.TokenSet{}, err
	}
	if err := v.holdForSecondFactor(ctx, cred, email); err != nil {
		return passwordauth.TokenSet{}, err
	}
	if err := v.finalize(ctx, cred); err != nil {
		return passwordauth.TokenSet{}, err
	}
	return v.issue(ctx, cred)
}

func (v *LocalPasswordVerifier) finalize(ctx context.Context, cred localpassword.Credential) error {
	actx, cancel := v.accountingContext(ctx)
	defer cancel()
	ok, err := v.store.FinalizeLocalLogin(actx, cred.UserID, cred.Hash)
	if err != nil {
		log.Warn().Err(err).Int64("user_id", cred.UserID).Msg("local password sign-in: finalization failed")
		return passwordauth.ErrProviderUnavailable
	}
	if !ok {
		return passwordauth.ErrInvalidCredentials
	}
	return nil
}

func (v *LocalPasswordVerifier) issue(ctx context.Context, cred localpassword.Credential) (passwordauth.TokenSet, error) {
	user, found, err := v.store.FindUserByID(ctx, cred.UserID)
	if err != nil {
		return passwordauth.TokenSet{}, passwordauth.ErrProviderUnavailable
	}
	if !found {
		return passwordauth.TokenSet{}, passwordauth.ErrInvalidCredentials
	}
	resp, err := v.sessions.IssueSession(ctx, user)
	if err != nil {
		return passwordauth.TokenSet{}, err
	}
	if err := v.confirmStillCurrent(ctx, cred, resp); err != nil {
		return passwordauth.TokenSet{}, err
	}
	return tokenSetFromSession(resp, user, v.now()), nil
}

func (v *LocalPasswordVerifier) verify(ctx context.Context, email, password string) (localpassword.Credential, error) {
	release, ok := v.acquireSlot(ctx)
	if !ok {
		log.Warn().Msg("local password sign-in: verification capacity exhausted")
		return localpassword.Credential{}, passwordauth.ErrProviderUnavailable
	}
	defer release()

	cred, found, err := v.store.LocalCredentialByEmail(ctx, email)
	if errors.Is(err, localpassword.ErrAmbiguousEmail) {
		localpassword.BurnTime(password)
		log.Warn().Msg("local password sign-in: address is shared by several accounts; refused")
		return localpassword.Credential{}, passwordauth.ErrInvalidCredentials
	}
	if err != nil {
		localpassword.BurnTime(password)
		log.Warn().Err(err).Msg("local password sign-in: credential lookup failed")
		return localpassword.Credential{}, passwordauth.ErrProviderUnavailable
	}
	if !found {
		localpassword.BurnTime(password)
		return localpassword.Credential{}, passwordauth.ErrInvalidCredentials
	}
	if err := v.checkPassword(ctx, cred, password); err != nil {
		return localpassword.Credential{}, err
	}
	return cred, nil
}

func (v *LocalPasswordVerifier) checkPassword(ctx context.Context, cred localpassword.Credential, password string) error {
	if cred.Disabled || cred.Locked(v.now()) {
		localpassword.BurnTime(password)
		return passwordauth.ErrInvalidCredentials
	}
	match, err := localpassword.Verify(cred.Hash, password)
	if err != nil {
		log.Error().Err(err).Int64("user_id", cred.UserID).Msg("local password sign-in: stored hash is unusable")
		return passwordauth.ErrInvalidCredentials
	}
	if !match {
		v.recordFailure(ctx, cred)
		return passwordauth.ErrInvalidCredentials
	}
	return nil
}

func (v *LocalPasswordVerifier) recordFailure(ctx context.Context, cred localpassword.Credential) {
	actx, cancel := v.accountingContext(ctx)
	defer cancel()
	counted, err := v.store.RecordLocalLoginFailure(actx, cred.UserID, cred.Hash, localpassword.MaxFailedAttempts, localpassword.LockDuration)
	switch {
	case err != nil:
		log.Warn().Err(err).Int64("user_id", cred.UserID).Msg("local password sign-in: failure not recorded")
	case !counted:
		log.Debug().Int64("user_id", cred.UserID).Msg("local password sign-in: stale attempt (password replaced or account locked meanwhile) not charged")
	}
}

func (v *LocalPasswordVerifier) confirmStillCurrent(ctx context.Context, cred localpassword.Credential, resp *AccessTokenResponse) error {
	actx, cancel := v.accountingContext(ctx)
	current, err := v.store.LocalCredentialStillCurrent(actx, cred.UserID, cred.Hash)
	cancel()
	if err == nil && current {
		return nil
	}
	if resp != nil && resp.RefreshToken != "" {
		rctx, rcancel := v.accountingContext(ctx)
		defer rcancel()
		if rerr := v.store.RevokeRefreshToken(rctx, token.Hash(resp.RefreshToken)); rerr != nil {
			log.Error().Err(rerr).Int64("user_id", cred.UserID).Msg("local password sign-in: could not revoke a session issued for a replaced password")
		}
	}
	if err != nil {
		log.Warn().Err(err).Int64("user_id", cred.UserID).Msg("local password sign-in: credential recheck failed")
		return passwordauth.ErrProviderUnavailable
	}
	return passwordauth.ErrInvalidCredentials
}

func tokenSetFromSession(resp *AccessTokenResponse, user identity.User, now time.Time) passwordauth.TokenSet {
	if resp == nil {
		return passwordauth.TokenSet{}
	}
	refreshIn := 0
	if !resp.RefreshExpiresAt.IsZero() {
		refreshIn = int(resp.RefreshExpiresAt.Sub(now).Seconds())
	}
	tokenType := resp.TokenType
	if tokenType == "" {
		tokenType = "Bearer"
	}
	return passwordauth.TokenSet{
		AccessToken:      resp.AccessToken,
		RefreshToken:     resp.RefreshToken,
		TokenType:        tokenType,
		ExpiresIn:        resp.ExpiresIn,
		RefreshExpiresIn: refreshIn,
		EmailVerified:    user.EmailVerified,
	}
}
