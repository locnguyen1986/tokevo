package serviceaccount

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"

	"tokevo/contract/capturecap"
)

const (
	PublicIDPrefix      = "sa_"
	PrincipalIssuer     = "tokevo:service-account"
	MaxDescriptionRunes = 280
	MaxActiveKeys       = 10
	PermManage          = "org.agents.manage"
	PermTeamManage      = "team.admin"
	PermView            = "org.members.view"
)

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`)

var (
	ErrInvalidName           = errors.New("agent name must be 3 to 40 lowercase letters, numbers or dashes, starting and ending with a letter or number")
	ErrInvalidDescription    = errors.New("agent purpose must be at most 280 characters")
	ErrInvalidCaptureMode    = errors.New("capture mode must be inherit, metadata_only or off")
	ErrNameTaken             = errors.New("an agent with this name already exists in the organization")
	ErrNotFound              = errors.New("agent not found")
	ErrUnavailable           = errors.New("agent is disabled or deleted")
	ErrRevisionStale         = errors.New("agent changed since it was read")
	ErrKeyLimit              = errors.New("agent already holds the maximum number of active keys")
	ErrKeyNotFound           = errors.New("agent key not found")
	ErrTeamNotInOrg          = errors.New("team does not belong to the organization")
	ErrForbidden             = errors.New("agent keys cannot use account routes")
	ErrOrgAgentNotPermitted  = errors.New("only organization owners and admins can create or manage organization agents")
	ErrTeamAgentNotPermitted = errors.New("only this team's owners and admins, or organization owners and admins, can create or manage its agents")
)

type Authority struct {
	Organization bool
	Teams        map[int64]bool
}

func (a Authority) CanCreateIn(teamID int64) bool {
	if a.Organization {
		return true
	}
	return teamID > 0 && a.Teams[teamID]
}

func (a Authority) CanManage(acct Account) bool { return a.CanCreateIn(acct.TeamID) }

func (a Authority) Any() bool { return a.Organization || len(a.Teams) > 0 }

func (a Authority) Refusal(teamID int64) error {
	switch {
	case a.CanCreateIn(teamID):
		return nil
	case teamID == 0:
		return ErrOrgAgentNotPermitted
	default:
		return ErrTeamAgentNotPermitted
	}
}

type Account struct {
	ID              int64
	PublicID        string
	Name            string
	Description     string
	OrganizationID  int64
	TeamID          int64
	PrincipalUserID int64
	CreatedBy       int64
	CreatedByName   string
	CreatedByLeft   bool
	Revision        int64
	DisabledAt      *time.Time
	DeletedAt       *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	ActiveKeys      int
	LastUsedAt      *time.Time
	CaptureMode     capturecap.Cap
}

func (a Account) Status() string {
	switch {
	case a.DeletedAt != nil:
		return "deleted"
	case a.DisabledAt != nil:
		return "disabled"
	default:
		return "active"
	}
}

func NormalizeName(raw string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(raw))
	if !namePattern.MatchString(name) || strings.Contains(name, "--") {
		return "", ErrInvalidName
	}
	return name, nil
}

func NormalizeDescription(raw string) (string, error) {
	d := strings.TrimSpace(raw)
	if len([]rune(d)) > MaxDescriptionRunes {
		return "", ErrInvalidDescription
	}
	return d, nil
}

func NormalizeCaptureMode(raw string) (capturecap.Cap, error) {
	c, ok := capturecap.Parse(raw)
	if !ok {
		return "", ErrInvalidCaptureMode
	}
	return c, nil
}

func NewPublicID() (string, error) {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return PublicIDPrefix + hex.EncodeToString(buf), nil
}

func ValidPublicID(s string) bool {
	if !strings.HasPrefix(s, PublicIDPrefix) || len(s) < len(PublicIDPrefix)+8 || len(s) > 64 {
		return false
	}
	for _, r := range s[len(PublicIDPrefix):] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
