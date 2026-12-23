package clisession

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

const (
	StatusPending  = "pending"
	StatusApproved = "approved"
	StatusDenied   = "denied"
	StatusClaimed  = "claimed"
)

var (
	ErrNotFound         = errors.New("cli login session not found")
	ErrNotPending       = errors.New("cli login session is not pending")
	ErrUserCodeTaken    = errors.New("cli login user code already in use")
	ErrVerifierMismatch = errors.New("code verifier does not match challenge")
)

type Approval struct {
	OrganizationID int64
	DefaultTeamID  int64
	ReplaceKeyID   string
}

type Session struct {
	InstallationID string
	OrganizationID int64
	DefaultTeamID  int64
	ReplaceKeyID   string
	ID             string
	UserCode       string
	CodeChallenge  string
	ClientName     string
	Status         string
	UserID         int64
	ApprovedAt     *time.Time
	ClaimedAt      *time.Time
	ExpiresAt      time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (s Session) Expired(now time.Time) bool {
	return now.After(s.ExpiresAt)
}

func VerifierMatches(challenge, verifier string) bool {
	if challenge == "" || verifier == "" {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	computed := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(computed), []byte(challenge)) == 1
}

func NormalizeUserCode(raw string) string {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	return cleaned
}

func FormatUserCode(code string) string {
	if len(code) != 8 {
		return code
	}
	return code[:4] + "-" + code[4:]
}
