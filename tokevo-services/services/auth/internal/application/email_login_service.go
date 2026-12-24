package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"tokevo/auth/internal/domain/emaillogin"
	"tokevo/auth/internal/domain/identity"
	"tokevo/auth/internal/domain/passwordauth"
)

type EmailChallengeRepository interface {
	CreateEmailLoginChallenge(ctx context.Context, c emaillogin.Challenge) error
	RedeemEmailLoginChallenge(ctx context.Context, id string,
		usable func(emaillogin.Challenge) bool,
		matches func(emaillogin.Challenge) bool) (emaillogin.Challenge, error)
}

type EmailCodeMailer interface {
	SendLoginCode(ctx context.Context, to, code, challengeID, linkSecret string) error
}

type SessionIssuer interface {
	IssueSession(ctx context.Context, user identity.User) (*AccessTokenResponse, error)
}

type UserUpserter interface {
	UpsertUser(ctx context.Context, in identity.ExternalIdentity) (identity.User, error)
}

type EmailLoginConfig struct {
	Enabled       bool
	SignupEnabled bool
	Issuer        string
	TTL           time.Duration
	MaxAttempts   int
}

type EmailLoginService struct {
	repo     EmailChallengeRepository
	dir      CredentialDirectory
	mailer   EmailCodeMailer
	users    UserUpserter
	sessions SessionIssuer
	hasher   *emaillogin.Hasher
	cfg      EmailLoginConfig
	switches SignInSwitchReader
}

func (s *EmailLoginService) SetSwitches(r SignInSwitchReader) {
	if s != nil {
		s.switches = r
	}
}

func (s *EmailLoginService) signupEnabled(ctx context.Context) bool {
	if s.switches != nil {
		return s.switches.Effective(ctx).SelfSignup
	}
	return s.cfg.SignupEnabled
}

func NewEmailLoginService(repo EmailChallengeRepository, dir CredentialDirectory, mailer EmailCodeMailer,
	users UserUpserter, sessions SessionIssuer, hasher *emaillogin.Hasher, cfg EmailLoginConfig) *EmailLoginService {
	if cfg.TTL <= 0 {
		cfg.TTL = emaillogin.DefaultTTL
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = emaillogin.DefaultMaxAttempts
	}
	return &EmailLoginService{repo: repo, dir: dir, mailer: mailer, users: users, sessions: sessions, hasher: hasher, cfg: cfg}
}

func (s *EmailLoginService) ready(ctx context.Context) bool {
	if s == nil || s.repo == nil || s.dir == nil || s.mailer == nil || s.users == nil ||
		s.sessions == nil || s.hasher == nil || strings.TrimSpace(s.cfg.Issuer) == "" {
		return false
	}
	if s.switches != nil {
		return s.switches.Effective(ctx).EmailCode
	}
	return s.cfg.Enabled
}

func (s *EmailLoginService) Enabled(ctx context.Context) bool { return s.ready(ctx) }

type StartResult struct {
	ChallengeID string
	ExpiresIn   time.Duration
}

func (s *EmailLoginService) Start(ctx context.Context, rawEmail string) (StartResult, error) {
	if !s.ready(ctx) {
		return StartResult{}, emaillogin.ErrDisabled
	}
	email, err := passwordauth.NormalizeEmail(rawEmail)
	if err != nil {
		return StartResult{}, err
	}
	decoy := StartResult{ChallengeID: emaillogin.DecoyID(), ExpiresIn: s.cfg.TTL}
	user, found, err := s.dir.FindUserByEmail(ctx, email)
	if err != nil {
		return StartResult{}, passwordauth.ErrProviderUnavailable
	}
	if (found && !user.Enabled) || (!found && !s.signupEnabled(ctx)) {
		return decoy, nil
	}
	issued, err := s.hasher.Issue(email, s.cfg.TTL)
	if err != nil {
		return StartResult{}, err
	}
	if err := s.repo.CreateEmailLoginChallenge(ctx, issued.Challenge); err != nil {
		return StartResult{}, err
	}
	if err := s.mailer.SendLoginCode(ctx, email, issued.Code, issued.Challenge.ID, issued.LinkSecret); err != nil {
		log.Warn().Err(err).Msg("email sign-in: sending the code failed")
		return StartResult{}, passwordauth.ErrMailUnavailable
	}
	return StartResult{ChallengeID: issued.Challenge.ID, ExpiresIn: s.cfg.TTL}, nil
}

func (s *EmailLoginService) Verify(ctx context.Context, challengeID string, guess emaillogin.Guess) (*AccessTokenResponse, error) {
	if !s.ready(ctx) {
		return nil, emaillogin.ErrDisabled
	}
	guess = guess.Normalize()
	challengeID = strings.TrimSpace(challengeID)
	if challengeID == "" || len(challengeID) > 64 || !guess.WellFormed() {
		return nil, emaillogin.ErrInvalidCode
	}
	challenge, err := s.repo.RedeemEmailLoginChallenge(ctx, challengeID,
		func(c emaillogin.Challenge) bool { return s.hasher.Usable(c, s.cfg.MaxAttempts) },
		func(c emaillogin.Challenge) bool { return s.hasher.Matches(c, guess) })
	if err != nil {
		return nil, err
	}
	account, err := s.resolveAccount(ctx, challenge.Email)
	if err != nil {
		return nil, err
	}
	user, err := s.users.UpsertUser(ctx, identity.ExternalIdentity{
		Provider:      "email_code",
		Issuer:        s.cfg.Issuer,
		Subject:       account.ID,
		Username:      challenge.Email,
		Email:         challenge.Email,
		EmailVerified: true,
		Name:          account.DisplayName(),
	})
	if err != nil {
		return nil, err
	}
	return s.sessions.IssueSession(ctx, user)
}

func (s *EmailLoginService) resolveAccount(ctx context.Context, email string) (passwordauth.DirectoryUser, error) {
	user, found, err := s.dir.FindUserByEmail(ctx, email)
	if err != nil {
		return passwordauth.DirectoryUser{}, passwordauth.ErrProviderUnavailable
	}
	if !found {
		if !s.signupEnabled(ctx) {
			return passwordauth.DirectoryUser{}, emaillogin.ErrInvalidCode
		}
		id, err := s.dir.CreateUser(ctx, passwordauth.NewUser{Email: email, EmailVerified: true})
		if errors.Is(err, passwordauth.ErrUserExists) {
			return s.resolveExisting(ctx, email)
		}
		if err != nil {
			return passwordauth.DirectoryUser{}, err
		}
		return passwordauth.DirectoryUser{ID: id, Email: email, EmailVerified: true, Enabled: true}, nil
	}
	if !user.Enabled {
		return passwordauth.DirectoryUser{}, emaillogin.ErrInvalidCode
	}
	if len(user.PendingActions()) > 0 {
		return passwordauth.DirectoryUser{}, passwordauth.ErrAccountSetupRequired
	}
	hasFactor, err := s.dir.HasSecondFactor(ctx, user.ID)
	if err != nil {
		return passwordauth.DirectoryUser{}, passwordauth.ErrProviderUnavailable
	}
	if hasFactor {
		return passwordauth.DirectoryUser{}, passwordauth.ErrSecondFactorRequired
	}
	if !user.EmailVerified {
		if err := s.dir.ClearPassword(ctx, user.ID); err != nil {
			return passwordauth.DirectoryUser{}, passwordauth.ErrProviderUnavailable
		}
		if err := s.dir.MarkEmailVerified(ctx, user.ID); err != nil {
			return passwordauth.DirectoryUser{}, passwordauth.ErrProviderUnavailable
		}
		user.EmailVerified = true
	}
	return user, nil
}

func (s *EmailLoginService) resolveExisting(ctx context.Context, email string) (passwordauth.DirectoryUser, error) {
	user, found, err := s.dir.FindUserByEmail(ctx, email)
	if err != nil || !found || !user.Enabled {
		return passwordauth.DirectoryUser{}, passwordauth.ErrProviderUnavailable
	}
	return user, nil
}
