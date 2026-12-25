package application

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/localpassword"
	"tokevo/auth/internal/domain/passwordauth"
	"tokevo/auth/internal/domain/secondfactor"
)

const (
	secondFactorChallengeTTL = 5 * time.Minute
	secondFactorSetupTTL     = 15 * time.Minute
)

type SecondFactorStore interface {
	LocalCredentialByUserID(ctx context.Context, userID int64) (localpassword.Credential, bool, error)
	SecondFactor(ctx context.Context, userID int64) (secondfactor.Factor, bool, error)
	StartSecondFactor(ctx context.Context, userID int64, secret string) error
	ConfirmSecondFactor(ctx context.Context, userID int64, sealed string, step int64, recoveryCodes []string) error
	UseSecondFactorStep(ctx context.Context, userID int64, sealed string, step int64) (bool, error)
	UseRecoveryCode(ctx context.Context, userID int64, code string) (bool, error)
	ReplaceRecoveryCodes(ctx context.Context, userID int64, sealed string, codes []string) error
	RemoveSecondFactor(ctx context.Context, userID, actorID int64) (bool, error)
	AdminSecondFactorRequired(ctx context.Context) (bool, error)
}

type SecondFactorSetup struct {
	Secret string
	URI    string
}

type SecondFactorStatus struct {
	Available     bool
	Enabled       bool
	Required      bool
	RecoveryCodes int
	ConfirmedAt   *time.Time
}

func (v *LocalPasswordVerifier) SetSecondFactors(store SecondFactorStore, signer *passwordauth.LinkSigner, isAdmin func(context.Context, identity.User) (bool, error)) {
	if v != nil {
		v.factors, v.challenges, v.isAdmin = store, signer, isAdmin
	}
}

func (s *PasswordAuthService) SecondFactors(ctx context.Context) *LocalPasswordVerifier {
	if s.loginReady(ctx) != nil {
		return nil
	}
	return s.local
}

func (v *LocalPasswordVerifier) holdForSecondFactor(ctx context.Context, cred localpassword.Credential, email string) error {
	if v.factors == nil {
		return nil
	}
	factor, found, err := v.factors.SecondFactor(ctx, cred.UserID)
	if err != nil {
		return secondFactorUnavailable(err, cred.UserID)
	}
	if found && factor.Confirmed() {
		return v.pending(cred, email, false)
	}
	required, err := v.secondFactorRequired(ctx, cred.UserID)
	if err != nil {
		return secondFactorUnavailable(err, cred.UserID)
	}
	if required {
		return v.pending(cred, email, true)
	}
	return nil
}

func (v *LocalPasswordVerifier) secondFactorRequired(ctx context.Context, userID int64) (bool, error) {
	required, err := v.factors.AdminSecondFactorRequired(ctx)
	if err != nil || !required {
		return false, err
	}
	user, found, err := v.store.FindUserByID(ctx, userID)
	if err != nil || !found {
		return false, err
	}
	return v.isAdmin(ctx, user)
}

func (v *LocalPasswordVerifier) pending(cred localpassword.Credential, email string, setup bool) error {
	if v.challenges == nil {
		return secondFactorUnavailable(secondfactor.ErrNotSupported, cred.UserID)
	}
	purpose, ttl := passwordauth.PurposeSecondFactor, secondFactorChallengeTTL
	if setup {
		purpose, ttl = passwordauth.PurposeSecondFactorSetup, secondFactorSetupTTL
	}
	raw, err := v.challenges.Issue(purpose, strconv.FormatInt(cred.UserID, 10), email, passwordFingerprint(cred), ttl)
	if err != nil {
		return secondFactorUnavailable(err, cred.UserID)
	}
	return &secondfactor.Pending{Setup: setup, Token: raw, ExpiresIn: ttl}
}

func passwordFingerprint(cred localpassword.Credential) string {
	return passwordauth.CredentialFingerprint(cred.Hash, 0)
}

func secondFactorUnavailable(err error, userID int64) error {
	log.Error().Err(err).Int64("user_id", userID).Msg("second factor could not be checked")
	return passwordauth.ErrProviderUnavailable
}

func (v *LocalPasswordVerifier) openPending(ctx context.Context, raw string, purpose passwordauth.LinkPurpose) (localpassword.Credential, string, error) {
	if v == nil || v.factors == nil || v.challenges == nil {
		return localpassword.Credential{}, "", secondfactor.ErrNotSupported
	}
	claims, err := v.challenges.Verify(raw, purpose)
	if err != nil {
		return localpassword.Credential{}, "", secondfactor.ErrExpired
	}
	userID, err := strconv.ParseInt(claims.UserID, 10, 64)
	if err != nil {
		return localpassword.Credential{}, "", secondfactor.ErrExpired
	}
	cred, err := v.usableCredential(ctx, userID)
	if errors.Is(err, secondfactor.ErrNotAvailable) {
		return localpassword.Credential{}, "", secondfactor.ErrExpired
	}
	if err != nil {
		return localpassword.Credential{}, "", err
	}
	if passwordFingerprint(cred) != claims.Fingerprint {
		return localpassword.Credential{}, "", secondfactor.ErrExpired
	}
	return cred, claims.Email, nil
}

func (v *LocalPasswordVerifier) usableCredential(ctx context.Context, userID int64) (localpassword.Credential, error) {
	cred, found, err := v.factors.LocalCredentialByUserID(ctx, userID)
	switch {
	case err != nil:
		return localpassword.Credential{}, secondFactorUnavailable(err, userID)
	case !found || cred.Disabled:
		return localpassword.Credential{}, secondfactor.ErrNotAvailable
	case cred.Locked(v.now()):
		return localpassword.Credential{}, secondfactor.ErrLocked
	}
	return cred, nil
}

func (v *LocalPasswordVerifier) PendingAccount(raw string) string {
	if v == nil || v.challenges == nil {
		return ""
	}
	for _, purpose := range []passwordauth.LinkPurpose{passwordauth.PurposeSecondFactor, passwordauth.PurposeSecondFactorSetup} {
		if claims, err := v.challenges.Verify(raw, purpose); err == nil {
			return claims.Email
		}
	}
	return ""
}

func (v *LocalPasswordVerifier) CompleteSecondFactor(ctx context.Context, challenge, code string) (passwordauth.TokenSet, error) {
	cred, _, err := v.openPending(ctx, challenge, passwordauth.PurposeSecondFactor)
	if err != nil {
		return passwordauth.TokenSet{}, err
	}
	if _, err := v.redeem(ctx, cred, code); err != nil {
		if errors.Is(err, secondfactor.ErrNotEnabled) {
			return passwordauth.TokenSet{}, secondfactor.ErrExpired
		}
		return passwordauth.TokenSet{}, err
	}
	if err := v.finalize(ctx, cred); err != nil {
		return passwordauth.TokenSet{}, pendingRefused(err)
	}
	tokens, err := v.issue(ctx, cred)
	return tokens, pendingRefused(err)
}

func (v *LocalPasswordVerifier) redeem(ctx context.Context, cred localpassword.Credential, raw string) (secondfactor.Factor, error) {
	factor, found, err := v.factors.SecondFactor(ctx, cred.UserID)
	if err != nil {
		return factor, secondFactorUnavailable(err, cred.UserID)
	}
	if !found || !factor.Confirmed() {
		return factor, secondfactor.ErrNotEnabled
	}
	code, recovery, ok := secondfactor.NormalizeCode(raw)
	if ok && recovery {
		ok, err = v.factors.UseRecoveryCode(ctx, cred.UserID, code)
	} else if ok {
		var step int64
		if step, ok, err = secondfactor.MatchStep(factor.Secret, code, v.now()); ok && err == nil {
			ok, err = v.factors.UseSecondFactorStep(ctx, cred.UserID, factor.Sealed, step)
		}
	}
	if err != nil {
		return factor, secondFactorUnavailable(err, cred.UserID)
	}
	if !ok {
		v.recordFailure(ctx, cred)
		return factor, secondfactor.ErrInvalidCode
	}
	return factor, nil
}

func (v *LocalPasswordVerifier) StartRequiredSetup(ctx context.Context, pending string) (SecondFactorSetup, error) {
	cred, email, err := v.openPending(ctx, pending, passwordauth.PurposeSecondFactorSetup)
	if err != nil {
		return SecondFactorSetup{}, err
	}
	return v.startSetup(ctx, cred.UserID, email)
}

func (v *LocalPasswordVerifier) startSetup(ctx context.Context, userID int64, account string) (SecondFactorSetup, error) {
	secret, err := secondfactor.NewSecret()
	if err != nil {
		return SecondFactorSetup{}, err
	}
	if err := v.factors.StartSecondFactor(ctx, userID, secret); err != nil {
		if errors.Is(err, secondfactor.ErrAlreadyEnabled) {
			return SecondFactorSetup{}, err
		}
		return SecondFactorSetup{}, secondFactorUnavailable(err, userID)
	}
	return SecondFactorSetup{Secret: secret, URI: secondfactor.URI(secret, account)}, nil
}

func (v *LocalPasswordVerifier) CompleteRequiredSetup(ctx context.Context, pending, code string) (passwordauth.TokenSet, []string, error) {
	cred, _, err := v.openPending(ctx, pending, passwordauth.PurposeSecondFactorSetup)
	if err != nil {
		return passwordauth.TokenSet{}, nil, err
	}
	codes, err := v.confirmSetup(ctx, cred, code)
	if err != nil {
		return passwordauth.TokenSet{}, nil, pendingRefused(err)
	}
	tokens, err := v.issue(ctx, cred)
	return tokens, codes, pendingRefused(err)
}

func pendingRefused(err error) error {
	if errors.Is(err, passwordauth.ErrInvalidCredentials) {
		return secondfactor.ErrExpired
	}
	return err
}

func (v *LocalPasswordVerifier) confirmSetup(ctx context.Context, cred localpassword.Credential, raw string) ([]string, error) {
	factor, found, err := v.factors.SecondFactor(ctx, cred.UserID)
	switch {
	case err != nil:
		return nil, secondFactorUnavailable(err, cred.UserID)
	case !found:
		return nil, secondfactor.ErrNotStarted
	case factor.Confirmed():
		return nil, secondfactor.ErrAlreadyEnabled
	}
	code, recovery, ok := secondfactor.NormalizeCode(raw)
	var step int64
	if ok && !recovery {
		if step, ok, err = secondfactor.MatchStep(factor.Secret, code, v.now()); err != nil {
			return nil, secondFactorUnavailable(err, cred.UserID)
		}
	}
	if !ok || recovery {
		v.recordFailure(ctx, cred)
		return nil, secondfactor.ErrInvalidCode
	}
	if err := v.finalize(ctx, cred); err != nil {
		return nil, err
	}
	codes, err := secondfactor.NewRecoveryCodes()
	if err != nil {
		return nil, err
	}
	if err := v.factors.ConfirmSecondFactor(ctx, cred.UserID, factor.Sealed, step, codes); err != nil {
		if errors.Is(err, secondfactor.ErrStateSuperseded) {
			return nil, err
		}
		return nil, secondFactorUnavailable(err, cred.UserID)
	}
	return codes, nil
}

func (v *LocalPasswordVerifier) SecondFactorStatus(ctx context.Context, userID int64) (SecondFactorStatus, error) {
	if v == nil || v.factors == nil || v.challenges == nil {
		return SecondFactorStatus{}, nil
	}
	_, found, err := v.factors.LocalCredentialByUserID(ctx, userID)
	if err != nil {
		return SecondFactorStatus{}, secondFactorUnavailable(err, userID)
	}
	if !found {
		return SecondFactorStatus{}, nil
	}
	required, err := v.secondFactorRequired(ctx, userID)
	if err != nil {
		return SecondFactorStatus{}, secondFactorUnavailable(err, userID)
	}
	factor, _, err := v.factors.SecondFactor(ctx, userID)
	if err != nil {
		return SecondFactorStatus{}, secondFactorUnavailable(err, userID)
	}
	return SecondFactorStatus{Available: true, Enabled: factor.Confirmed(), Required: required,
		RecoveryCodes: factor.RecoveryCodes, ConfirmedAt: factor.ConfirmedAt}, nil
}

func (v *LocalPasswordVerifier) provePassword(ctx context.Context, userID int64, password string) (localpassword.Credential, error) {
	if v == nil || v.factors == nil || v.challenges == nil {
		return localpassword.Credential{}, secondfactor.ErrNotSupported
	}
	cred, err := v.usableCredential(ctx, userID)
	if err != nil {
		return localpassword.Credential{}, err
	}
	if password == "" || len(password) > passwordauth.MaxPasswordLength {
		return localpassword.Credential{}, passwordauth.ErrInvalidCredentials
	}
	release, ok := v.acquireSlot(ctx)
	if !ok {
		return localpassword.Credential{}, passwordauth.ErrProviderUnavailable
	}
	defer release()
	return cred, v.checkPassword(ctx, cred, password)
}

func (v *LocalPasswordVerifier) StartSecondFactor(ctx context.Context, userID int64, password string) (SecondFactorSetup, error) {
	if _, err := v.provePassword(ctx, userID, password); err != nil {
		return SecondFactorSetup{}, err
	}
	user, found, err := v.store.FindUserByID(ctx, userID)
	if err != nil || !found {
		return SecondFactorSetup{}, passwordauth.ErrProviderUnavailable
	}
	return v.startSetup(ctx, userID, user.Email)
}

func (v *LocalPasswordVerifier) ConfirmSecondFactor(ctx context.Context, userID int64, code string) ([]string, error) {
	if v == nil || v.factors == nil || v.challenges == nil {
		return nil, secondfactor.ErrNotSupported
	}
	cred, err := v.usableCredential(ctx, userID)
	if err != nil {
		return nil, err
	}
	return v.confirmSetup(ctx, cred, code)
}

func (v *LocalPasswordVerifier) proveBoth(ctx context.Context, userID int64, password, code string) (secondfactor.Factor, error) {
	cred, err := v.provePassword(ctx, userID, password)
	if err != nil {
		return secondfactor.Factor{}, err
	}
	factor, err := v.redeem(ctx, cred, code)
	if err != nil {
		return factor, err
	}
	return factor, v.finalize(ctx, cred)
}

func (v *LocalPasswordVerifier) NewRecoveryCodes(ctx context.Context, userID int64, password, code string) ([]string, error) {
	factor, err := v.proveBoth(ctx, userID, password, code)
	if err != nil {
		return nil, err
	}
	codes, err := secondfactor.NewRecoveryCodes()
	if err != nil {
		return nil, err
	}
	if err := v.factors.ReplaceRecoveryCodes(ctx, userID, factor.Sealed, codes); err != nil {
		if errors.Is(err, secondfactor.ErrStateSuperseded) {
			return nil, err
		}
		return nil, secondFactorUnavailable(err, userID)
	}
	return codes, nil
}

func (v *LocalPasswordVerifier) DisableSecondFactor(ctx context.Context, userID int64, password, code string) error {
	if v == nil || v.factors == nil {
		return secondfactor.ErrNotSupported
	}
	required, err := v.secondFactorRequired(ctx, userID)
	if err != nil {
		return secondFactorUnavailable(err, userID)
	}
	if required {
		return secondfactor.ErrRequired
	}
	if _, err := v.proveBoth(ctx, userID, password, code); err != nil {
		return err
	}
	if _, err := v.factors.RemoveSecondFactor(ctx, userID, userID); err != nil {
		return secondFactorUnavailable(err, userID)
	}
	return nil
}
