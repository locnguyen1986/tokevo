package application

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"time"

	"tokevo/auth/internal/domain/apikey"
	"tokevo/auth/internal/domain/clisession"
	"tokevo/auth/internal/domain/identity"
)

type CLISessionRepository interface {
	CreateCLILoginSession(ctx context.Context, in clisession.Session) (clisession.Session, error)
	FindCLILoginSessionByID(ctx context.Context, id string) (clisession.Session, bool, error)
	FindCLILoginSessionByUserCode(ctx context.Context, userCode string) (clisession.Session, bool, error)
	DecideCLILoginSession(ctx context.Context, id string, approved bool, userID int64, at time.Time, approval ...clisession.Approval) (bool, error)
	ClaimCLILoginSession(ctx context.Context, id string, at time.Time) (clisession.Session, bool, error)
	DeleteExpiredCLILoginSessions(ctx context.Context, before time.Time) (int64, error)
}

type CLIUserResolver interface {
	FindUserByID(ctx context.Context, id int64) (identity.User, bool, error)
}

type CLILoginConfig struct {
	TTL          time.Duration
	PollInterval int
}

type CLILoginService struct {
	repo         CLISessionRepository
	users        CLIUserResolver
	apiKeys      *APIKeyService
	ttl          time.Duration
	pollInterval int
}

type CLILoginClaim struct {
	Status string
	Key    *CreatedAPIKey
	User   *identity.User
}

var (
	ErrCLILoginExpired = errors.New("cli login session expired")
)

const userCodeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

const userCodeLength = 8

var codeChallengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)

func NewCLILoginService(repo CLISessionRepository, users CLIUserResolver, apiKeys *APIKeyService, cfg CLILoginConfig) *CLILoginService {
	ttl := cfg.TTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	interval := cfg.PollInterval
	if interval <= 0 {
		interval = 5
	}
	return &CLILoginService{repo: repo, users: users, apiKeys: apiKeys, ttl: ttl, pollInterval: interval}
}

func (s *CLILoginService) PollInterval() int {
	if s == nil {
		return 5
	}
	return s.pollInterval
}

func ValidCodeChallenge(raw string) bool {
	return codeChallengePattern.MatchString(raw)
}

func (s *CLILoginService) Create(ctx context.Context, codeChallenge, clientName string, options ...CLICreateOptions) (clisession.Session, error) {
	opt := CLICreateOptions{}
	if len(options) > 0 {
		opt = options[0]
	}
	if opt.OrganizationID < 0 || opt.DefaultTeamID < 0 || (opt.InstallationID != "" && !apikey.ValidInstallationID(opt.InstallationID)) {
		return clisession.Session{}, apikey.ErrInvalidRequest
	}
	if s == nil || s.repo == nil {
		return clisession.Session{}, ErrAuthDisabled
	}
	if !ValidCodeChallenge(codeChallenge) {
		return clisession.Session{}, errors.New("invalid code_challenge")
	}
	now := time.Now().UTC()
	_, _ = s.repo.DeleteExpiredCLILoginSessions(ctx, now)

	for attempt := 0; attempt < 5; attempt++ {
		code, err := generateUserCode()
		if err != nil {
			return clisession.Session{}, err
		}
		created, err := s.repo.CreateCLILoginSession(ctx, clisession.Session{
			UserCode:       code,
			CodeChallenge:  codeChallenge,
			ClientName:     clientName,
			InstallationID: opt.InstallationID,
			OrganizationID: opt.OrganizationID,
			DefaultTeamID:  opt.DefaultTeamID,
			Status:         clisession.StatusPending,
			ExpiresAt:      now.Add(s.ttl),
		})
		if errors.Is(err, clisession.ErrUserCodeTaken) {
			continue
		}
		if err != nil {
			return clisession.Session{}, err
		}
		return created, nil
	}
	return clisession.Session{}, errors.New("could not allocate a unique user code")
}

func (s *CLILoginService) Lookup(ctx context.Context, userCode string) (clisession.Session, bool, error) {
	if s == nil || s.repo == nil {
		return clisession.Session{}, false, ErrAuthDisabled
	}
	sess, ok, err := s.repo.FindCLILoginSessionByUserCode(ctx, clisession.NormalizeUserCode(userCode))
	if err != nil || !ok {
		return clisession.Session{}, false, err
	}
	if sess.Status != clisession.StatusPending || sess.Expired(time.Now().UTC()) {
		return clisession.Session{}, false, nil
	}
	return sess, true, nil
}

func (s *CLILoginService) Decide(ctx context.Context, approver identity.User, userCode string, approve bool, choices ...clisession.Approval) error {
	if s == nil || s.repo == nil {
		return ErrAuthDisabled
	}
	if approver.ID == 0 {
		return errors.New("approver is required")
	}
	sess, ok, err := s.repo.FindCLILoginSessionByUserCode(ctx, clisession.NormalizeUserCode(userCode))
	if err != nil {
		return err
	}
	if !ok || sess.Expired(time.Now().UTC()) {
		return clisession.ErrNotFound
	}
	selected := clisession.Approval{}
	if len(choices) > 0 {
		selected = choices[0]
	}
	if approve {
		if sess.OrganizationID > 0 && selected.OrganizationID > 0 && sess.OrganizationID != selected.OrganizationID {
			return apikey.ErrInvalidRequest
		}
		if selected.OrganizationID == 0 {
			selected.OrganizationID = sess.OrganizationID
		}
		org, err := s.apiKeys.ResolveCLIOrganization(ctx, approver, selected.OrganizationID)
		if err != nil {
			return err
		}
		selected.OrganizationID = org
		if sess.DefaultTeamID > 0 && selected.DefaultTeamID > 0 && sess.DefaultTeamID != selected.DefaultTeamID {
			return apikey.ErrInvalidRequest
		}
		if selected.DefaultTeamID == 0 {
			selected.DefaultTeamID = sess.DefaultTeamID
		}
		if selected.DefaultTeamID < 0 {
			return apikey.ErrInvalidRequest
		}
		if selected.DefaultTeamID > 0 {
			allowed, teamErr := s.apiKeys.IsDefaultTeamMember(ctx, approver.ID, selected.OrganizationID, selected.DefaultTeamID)
			if teamErr != nil {
				return teamErr
			}
			if !allowed {
				return apikey.ErrDefaultTeamUnavailable
			}
		}
		if selected.ReplaceKeyID != "" && !apikey.ValidInstallationID(selected.ReplaceKeyID) {
			return apikey.ErrInvalidRequest
		}
	}
	decided, err := s.repo.DecideCLILoginSession(ctx, sess.ID, approve, approver.ID, time.Now().UTC(), selected)
	if err != nil {
		return err
	}
	if !decided {
		return clisession.ErrNotPending
	}
	return nil
}

func (s *CLILoginService) Claim(ctx context.Context, sessionID, codeVerifier string) (CLILoginClaim, error) {
	if s == nil || s.repo == nil || s.apiKeys == nil || s.users == nil {
		return CLILoginClaim{}, ErrAuthDisabled
	}
	sess, ok, err := s.repo.FindCLILoginSessionByID(ctx, sessionID)
	if err != nil {
		return CLILoginClaim{}, err
	}
	if !ok {
		return CLILoginClaim{}, ErrCLILoginExpired
	}
	if !clisession.VerifierMatches(sess.CodeChallenge, codeVerifier) {
		return CLILoginClaim{}, clisession.ErrVerifierMismatch
	}
	now := time.Now().UTC()
	if sess.Expired(now) || sess.Status == clisession.StatusClaimed {
		return CLILoginClaim{}, ErrCLILoginExpired
	}
	switch sess.Status {
	case clisession.StatusPending:
		return CLILoginClaim{Status: clisession.StatusPending}, nil
	case clisession.StatusDenied:
		return CLILoginClaim{Status: clisession.StatusDenied}, nil
	}

	claimed, ok, err := s.repo.ClaimCLILoginSession(ctx, sess.ID, now)
	if err != nil {
		return CLILoginClaim{}, err
	}
	if !ok {
		return CLILoginClaim{}, ErrCLILoginExpired
	}
	user, ok, err := s.users.FindUserByID(ctx, claimed.UserID)
	if err != nil {
		return CLILoginClaim{}, fmt.Errorf("resolve approving user: %w", err)
	}
	if !ok {
		return CLILoginClaim{}, ErrCLILoginExpired
	}
	user.ActiveOrganizationID = 0
	if claimed.OrganizationID == 0 {
		org, resolveErr := s.apiKeys.ResolveCLIOrganization(ctx, user, 0)
		if resolveErr != nil {
			return CLILoginClaim{}, resolveErr
		}
		if org != 0 {
			return CLILoginClaim{}, apikey.ErrOrganizationRequired
		}
	}
	name := fmt.Sprintf("tokevo-cli-%d", now.UnixMilli())
	created, err := s.apiKeys.Create(ctx, CreateAPIKeyInput{
		User:           user,
		OrganizationID: claimed.OrganizationID,
		DefaultTeamID:  claimed.DefaultTeamID,
		InstallationID: claimed.InstallationID,
		ClientName:     claimed.ClientName,
		ReplaceKeyID:   claimed.ReplaceKeyID,
		Name:           name,
		Source:         apikey.SourceCLI,
		Kind:           apikey.KindInference,
	})
	if err != nil {
		return CLILoginClaim{}, fmt.Errorf("mint cli api key: %w", err)
	}
	return CLILoginClaim{Status: clisession.StatusApproved, Key: &created, User: &user}, nil
}

func generateUserCode() (string, error) {
	buf := make([]byte, userCodeLength)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate user code: %w", err)
	}
	out := make([]byte, userCodeLength)
	for i, b := range buf {
		out[i] = userCodeAlphabet[int(b)%len(userCodeAlphabet)]
	}
	return string(out), nil
}
