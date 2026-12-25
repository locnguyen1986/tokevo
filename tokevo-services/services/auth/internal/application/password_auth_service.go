package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/domain/passwordauth"
)

type CredentialDirectory interface {
	PasswordGrant(ctx context.Context, email, password, clientIP string) (passwordauth.TokenSet, error)
	EndSession(ctx context.Context, refreshToken string) error
	FindUserByEmail(ctx context.Context, email string) (passwordauth.DirectoryUser, bool, error)
	GetUser(ctx context.Context, id string) (passwordauth.DirectoryUser, bool, error)
	CreateUser(ctx context.Context, in passwordauth.NewUser) (string, error)
	MarkEmailVerified(ctx context.Context, id string) error
	SetPassword(ctx context.Context, id, password string) error
	PasswordFingerprint(ctx context.Context, id string) (string, error)
	LogoutAllSessions(ctx context.Context, id string) error
	ClearPassword(ctx context.Context, id string) error
	HasSecondFactor(ctx context.Context, id string) (bool, error)
}

type SessionRevoker interface {
	RevokeUserSessions(ctx context.Context, issuer, subject string) error
}

type AccountMailer interface {
	SendEmailVerification(ctx context.Context, to, name, token string) error
	SendPasswordReset(ctx context.Context, to, name, token string) error
	SendAccountExists(ctx context.Context, to, name string) error
}

type PasswordAuthConfig struct {
	LoginEnabled  bool
	SignupEnabled bool
	VerifyLinkTTL time.Duration
	ResetLinkTTL  time.Duration
	Issuer        string
}

type PasswordAuthService struct {
	dir      CredentialDirectory
	mailer   AccountMailer
	signer   *passwordauth.LinkSigner
	cfg      PasswordAuthConfig
	switches SignInSwitchReader
	revoker  SessionRevoker
	local    *LocalPasswordVerifier
	invites  InvitationReader
	invited  InvitedAccountStore
}

func (s *PasswordAuthService) SetSwitches(r SignInSwitchReader) {
	if s != nil {
		s.switches = r
	}
}

func (s *PasswordAuthService) SetSessionRevoker(r SessionRevoker) {
	if s != nil {
		s.revoker = r
	}
}

func (s *PasswordAuthService) loginEnabled(ctx context.Context) bool {
	if s == nil {
		return false
	}
	if s.switches != nil {
		return s.switches.Effective(ctx).Password
	}
	return s.cfg.LoginEnabled
}

func (s *PasswordAuthService) signupEnabled(ctx context.Context) bool {
	if s.switches != nil {
		return s.switches.Effective(ctx).SelfSignup
	}
	return s.cfg.SignupEnabled
}

func NewPasswordAuthService(dir CredentialDirectory, mailer AccountMailer, signer *passwordauth.LinkSigner, cfg PasswordAuthConfig) *PasswordAuthService {
	if cfg.VerifyLinkTTL <= 0 {
		cfg.VerifyLinkTTL = 24 * time.Hour
	}
	if cfg.ResetLinkTTL <= 0 {
		cfg.ResetLinkTTL = time.Hour
	}
	return &PasswordAuthService{dir: dir, mailer: mailer, signer: signer, cfg: cfg}
}

func NewLocalPasswordAuthService(local *LocalPasswordVerifier, cfg PasswordAuthConfig) *PasswordAuthService {
	if local == nil {
		return nil
	}
	svc := NewPasswordAuthService(nil, nil, nil, cfg)
	svc.local = local
	return svc
}

type PasswordAuthCapabilities struct {
	Login  bool `json:"login"`
	Signup bool `json:"signup"`
	Email  bool `json:"email"`

	Invitation bool `json:"invitation"`
}

func (s *PasswordAuthService) Capabilities(ctx context.Context) PasswordAuthCapabilities {
	if s == nil || (s.dir == nil && s.local == nil) || !s.loginEnabled(ctx) {
		return PasswordAuthCapabilities{}
	}
	email := s.mailer != nil && s.signer != nil && s.local == nil
	return PasswordAuthCapabilities{Login: true, Signup: s.signupEnabled(ctx) && email, Email: email,
		Invitation: s.invitedAccountsReady(ctx) == nil}
}

func (s *PasswordAuthService) loginReady(ctx context.Context) error {
	if s == nil || (s.dir == nil && s.local == nil) || !s.loginEnabled(ctx) {
		return passwordauth.ErrDisabled
	}
	return nil
}

func (s *PasswordAuthService) emailReady(ctx context.Context) error {
	if err := s.loginReady(ctx); err != nil {
		return err
	}
	if s.local != nil || s.mailer == nil || s.signer == nil {
		return passwordauth.ErrMailUnavailable
	}
	return nil
}

func (s *PasswordAuthService) Login(ctx context.Context, rawEmail, password, clientIP string) (passwordauth.TokenSet, error) {
	if err := s.loginReady(ctx); err != nil {
		return passwordauth.TokenSet{}, err
	}
	email, err := passwordauth.NormalizeEmail(rawEmail)
	if err != nil || password == "" || len(password) > passwordauth.MaxPasswordLength {
		return passwordauth.TokenSet{}, passwordauth.ErrInvalidCredentials
	}
	if s.local != nil {
		return s.local.Login(ctx, email, password)
	}
	tokens, err := s.dir.PasswordGrant(ctx, email, password, clientIP)
	if errors.Is(err, passwordauth.ErrAccountSetupRequired) {
		return passwordauth.TokenSet{}, s.classifySetupRequired(ctx, email)
	}
	if err != nil {
		return passwordauth.TokenSet{}, err
	}
	if !tokens.EmailVerified {
		s.endSessionQuietly(ctx, tokens.RefreshToken)
		return passwordauth.TokenSet{}, passwordauth.ErrEmailNotVerified
	}
	return tokens, nil
}

func (s *PasswordAuthService) classifySetupRequired(ctx context.Context, email string) error {
	user, ok, err := s.dir.FindUserByEmail(ctx, email)
	if err != nil {
		return passwordauth.ErrProviderUnavailable
	}
	if ok && !user.EmailVerified {
		return passwordauth.ErrEmailNotVerified
	}
	return passwordauth.ErrAccountSetupRequired
}

func (s *PasswordAuthService) Register(ctx context.Context, rawEmail, password, rawName string) error {
	if err := s.loginReady(ctx); err != nil {
		return err
	}
	if s.local != nil || !s.signupEnabled(ctx) {
		return passwordauth.ErrSignupDisabled
	}
	if err := s.emailReady(ctx); err != nil {
		return err
	}
	email, err := passwordauth.NormalizeEmail(rawEmail)
	if err != nil {
		return err
	}
	if err := passwordauth.ValidatePassword(password); err != nil {
		return err
	}
	name, err := passwordauth.NormalizeName(rawName)
	if err != nil {
		return err
	}
	first, last := passwordauth.SplitName(name)
	emailName, _, _ := strings.Cut(email, "@")
	if first == "" {
		first = emailName
	}
	if last == "" {
		last = emailName
	}
	id, err := s.dir.CreateUser(ctx, passwordauth.NewUser{Email: email, Password: password, FirstName: first, LastName: last})
	if errors.Is(err, passwordauth.ErrUserExists) {
		if mailErr := s.mailer.SendAccountExists(ctx, email, name); mailErr != nil {
			log.Warn().Err(mailErr).Msg("password signup: account-exists email failed")
		}
		return nil
	}
	if err != nil {
		return err
	}
	s.sendVerification(ctx, passwordauth.DirectoryUser{ID: id, Email: email, FirstName: first, LastName: last})
	return nil
}

func (s *PasswordAuthService) ResendVerification(ctx context.Context, rawEmail string) error {
	if err := s.emailReady(ctx); err != nil {
		return err
	}
	email, err := passwordauth.NormalizeEmail(rawEmail)
	if err != nil {
		return err
	}
	user, ok, err := s.dir.FindUserByEmail(ctx, email)
	if err != nil {
		return passwordauth.ErrProviderUnavailable
	}
	if ok && user.Enabled && !user.EmailVerified {
		s.sendVerification(ctx, user)
	}
	return nil
}

func (s *PasswordAuthService) sendVerification(ctx context.Context, user passwordauth.DirectoryUser) {
	token, err := s.signer.Issue(passwordauth.PurposeVerifyEmail, user.ID, user.Email, "", s.cfg.VerifyLinkTTL)
	if err != nil {
		log.Warn().Err(err).Msg("password auth: issue verification link failed")
		return
	}
	if err := s.mailer.SendEmailVerification(ctx, user.Email, user.DisplayName(), token); err != nil {
		log.Warn().Err(err).Msg("password auth: verification email failed")
	}
}

func (s *PasswordAuthService) VerifyEmail(ctx context.Context, rawToken, password, clientIP string) (passwordauth.TokenSet, error) {
	if err := s.emailReady(ctx); err != nil {
		return passwordauth.TokenSet{}, err
	}
	claims, err := s.signer.Verify(rawToken, passwordauth.PurposeVerifyEmail)
	if err != nil {
		return passwordauth.TokenSet{}, err
	}
	user, err := s.linkedUser(ctx, claims)
	if err != nil {
		return passwordauth.TokenSet{}, err
	}
	if password == "" || len(password) > passwordauth.MaxPasswordLength {
		return passwordauth.TokenSet{}, passwordauth.ErrInvalidCredentials
	}
	if !user.EmailVerified {
		proof, err := s.dir.PasswordGrant(ctx, claims.Email, password, clientIP)
		switch {
		case errors.Is(err, passwordauth.ErrAccountSetupRequired):
		case err != nil:
			return passwordauth.TokenSet{}, err
		default:
			s.endSessionQuietly(ctx, proof.RefreshToken)
		}
		if err := s.dir.MarkEmailVerified(ctx, user.ID); err != nil {
			return passwordauth.TokenSet{}, passwordauth.ErrProviderUnavailable
		}
	}
	return s.Login(ctx, claims.Email, password, clientIP)
}

func (s *PasswordAuthService) ForgotPassword(ctx context.Context, rawEmail string) error {
	if err := s.emailReady(ctx); err != nil {
		return err
	}
	email, err := passwordauth.NormalizeEmail(rawEmail)
	if err != nil {
		return err
	}
	user, ok, err := s.dir.FindUserByEmail(ctx, email)
	if err != nil {
		return passwordauth.ErrProviderUnavailable
	}
	if !ok || !user.Enabled {
		return nil
	}
	fingerprint, err := s.dir.PasswordFingerprint(ctx, user.ID)
	if err != nil {
		return passwordauth.ErrProviderUnavailable
	}
	token, err := s.signer.Issue(passwordauth.PurposePasswordReset, user.ID, user.Email, fingerprint, s.cfg.ResetLinkTTL)
	if err != nil {
		return err
	}
	if err := s.mailer.SendPasswordReset(ctx, user.Email, user.DisplayName(), token); err != nil {
		log.Warn().Err(err).Msg("password auth: reset email failed")
	}
	return nil
}

type ResetResult struct {
	Tokens        *passwordauth.TokenSet
	SessionsEnded bool
}

func (s *PasswordAuthService) ResetPassword(ctx context.Context, rawToken, password, clientIP string) (ResetResult, error) {
	if err := s.emailReady(ctx); err != nil {
		return ResetResult{}, err
	}
	claims, err := s.signer.Verify(rawToken, passwordauth.PurposePasswordReset)
	if err != nil {
		return ResetResult{}, err
	}
	if err := passwordauth.ValidatePassword(password); err != nil {
		return ResetResult{}, err
	}
	user, err := s.linkedUser(ctx, claims)
	if err != nil {
		return ResetResult{}, err
	}
	current, err := s.dir.PasswordFingerprint(ctx, user.ID)
	if err != nil {
		return ResetResult{}, passwordauth.ErrProviderUnavailable
	}
	if current != claims.Fingerprint {
		return ResetResult{}, passwordauth.ErrInvalidLink
	}
	if err := s.dir.SetPassword(ctx, user.ID, password); err != nil {
		return ResetResult{}, err
	}
	if !user.EmailVerified {
		if err := s.dir.MarkEmailVerified(ctx, user.ID); err != nil {
			return ResetResult{}, passwordauth.ErrProviderUnavailable
		}
	}
	result := ResetResult{SessionsEnded: true}
	if err := s.dir.LogoutAllSessions(ctx, user.ID); err != nil {
		log.Warn().Err(err).Msg("password reset: ending identity-provider sessions failed")
		result.SessionsEnded = false
	}
	if s.revoker != nil {
		if err := s.revoker.RevokeUserSessions(ctx, s.cfg.Issuer, user.ID); err != nil {
			log.Warn().Err(err).Msg("password reset: ending Tokevo sessions failed")
			result.SessionsEnded = false
		}
	}
	tokens, err := s.Login(ctx, claims.Email, password, clientIP)
	if err != nil {
		if errors.Is(err, passwordauth.ErrAccountSetupRequired) {
			return result, nil
		}
		return ResetResult{}, err
	}
	result.Tokens = &tokens
	return result, nil
}

func (s *PasswordAuthService) linkedUser(ctx context.Context, claims passwordauth.LinkClaims) (passwordauth.DirectoryUser, error) {
	user, ok, err := s.dir.GetUser(ctx, claims.UserID)
	if err != nil {
		return passwordauth.DirectoryUser{}, passwordauth.ErrProviderUnavailable
	}
	if !ok || !user.Enabled || !strings.EqualFold(strings.TrimSpace(user.Email), claims.Email) {
		return passwordauth.DirectoryUser{}, passwordauth.ErrInvalidLink
	}
	return user, nil
}

func (s *PasswordAuthService) endSessionQuietly(ctx context.Context, refreshToken string) {
	if strings.TrimSpace(refreshToken) == "" {
		return
	}
	if err := s.dir.EndSession(ctx, refreshToken); err != nil {
		log.Debug().Err(err).Msg("password auth: ending refused session failed")
	}
}
