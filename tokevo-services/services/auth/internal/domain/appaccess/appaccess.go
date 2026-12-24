package appaccess

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"tokevo/contract/insightsaccess"
)

const (
	DirectoryTokenPrefix     = "tkdir_"
	MaxActiveDirectoryTokens = 5
	MaxCredentialDays        = 365
	DefaultCredentialDays    = 90
	MaxDelegationDays        = 365
	DefaultDelegationDays    = 90
	MaxName                  = 64
	MaxPageSize              = 500
	DefaultPageSize          = 100
)

var (
	ErrUnknownApplication = errors.New("unknown application")
	ErrNotEnabled         = errors.New("the application is not enabled for this organization")
	ErrForbidden          = errors.New("permission denied")
	ErrNotFound           = errors.New("not found")
	ErrInvalid            = errors.New("invalid request")
	ErrTokenLimit         = errors.New("the organization already holds the maximum number of active directory tokens for this application")
	ErrCursorExpired      = errors.New("the cursor is older than the retained change history; take a new snapshot")
	ErrNotMember          = errors.New("not a member of this organization")
)

var applicationIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,39}$`)

type Application struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ClientID string `json:"client_id"`
}

type Registry struct {
	apps []Application
}

func ParseRegistry(raw string) (Registry, error) {
	var r Registry
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, "=", 3)
		if len(parts) < 2 {
			return Registry{}, fmt.Errorf("application %q: want id=client_id[=name]", entry)
		}
		app := Application{ID: strings.TrimSpace(parts[0]), ClientID: strings.TrimSpace(parts[1])}
		if len(parts) == 3 {
			app.Name = strings.TrimSpace(parts[2])
		}
		if app.Name == "" {
			app.Name = app.ID
		}
		if !applicationIDPattern.MatchString(app.ID) || app.ClientID == "" {
			return Registry{}, fmt.Errorf("application %q: invalid id or client id", entry)
		}
		for _, other := range r.apps {
			if other.ID == app.ID || other.ClientID == app.ClientID {
				return Registry{}, fmt.Errorf("application %q: duplicate id or client id", entry)
			}
		}
		r.apps = append(r.apps, app)
	}
	return r, nil
}

func (r Registry) All() []Application { return slices.Clone(r.apps) }

func (r Registry) Get(id string) (Application, bool) {
	for _, app := range r.apps {
		if app.ID == id {
			return app, true
		}
	}
	return Application{}, false
}

func (r Registry) ByAudience(audience []string) (Application, bool) {
	var found []Application
	for _, app := range r.apps {
		if slices.Contains(audience, app.ClientID) {
			found = append(found, app)
		}
	}
	if len(found) != 1 {
		return Application{}, false
	}
	return found[0], true
}

func DelegationScopes() []string {
	return []string{insightsaccess.UsageRead, insightsaccess.InsightsRead}
}

func NormalizeScopes(scopes []string) ([]string, error) {
	allowed := DelegationScopes()
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		s = strings.TrimSpace(s)
		if !slices.Contains(allowed, s) {
			return nil, fmt.Errorf("%w: unknown scope %q", ErrInvalid, s)
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: at least one scope", ErrInvalid)
	}
	slices.Sort(out)
	return out, nil
}

func ValidName(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && len([]rune(name)) <= MaxName
}

func Days(requested, fallback, max int) (int, error) {
	if requested == 0 {
		return fallback, nil
	}
	if requested < 1 || requested > max {
		return 0, fmt.Errorf("%w: lifetime must be 1 to %d days", ErrInvalid, max)
	}
	return requested, nil
}

type Cursor struct {
	TxID uint64
	ID   int64
}

func (c Cursor) String() string {
	return strconv.FormatUint(c.TxID, 10) + "." + strconv.FormatInt(c.ID, 10)
}

func ParseCursor(raw string) (Cursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Cursor{}, nil
	}
	tx, id, ok := strings.Cut(raw, ".")
	txid, err1 := strconv.ParseUint(tx, 10, 64)
	n, err2 := strconv.ParseInt(id, 10, 64)
	if !ok || err1 != nil || err2 != nil || n < 0 {
		return Cursor{}, fmt.Errorf("%w: malformed cursor", ErrInvalid)
	}
	return Cursor{TxID: txid, ID: n}, nil
}

type Event struct {
	Cursor       string         `json:"cursor"`
	ID           int64          `json:"id"`
	Kind         string         `json:"kind"`
	Organization string         `json:"organization_id"`
	UserID       string         `json:"user_id,omitempty"`
	Data         map[string]any `json:"data"`
	OccurredAt   time.Time      `json:"occurred_at"`
}

type Member struct {
	MembershipID  int64     `json:"membership_id"`
	UserID        string    `json:"user_id"`
	Email         string    `json:"email,omitempty"`
	EmailVerified bool      `json:"email_verified"`
	Name          string    `json:"name,omitempty"`
	Role          string    `json:"role"`
	Roles         []string  `json:"roles"`
	AccountState  string    `json:"account_state"`
	JoinedAt      time.Time `json:"joined_at"`
}

type DirectoryToken struct {
	ID             string     `json:"id"`
	OrganizationID int64      `json:"-"`
	ApplicationID  string     `json:"application_id"`
	Name           string     `json:"name"`
	CreatedBy      int64      `json:"-"`
	CreatedByName  string     `json:"created_by_name,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	TokenHash      string     `json:"-"`
	Status         string     `json:"status"`
}

type Delegation struct {
	ID             string     `json:"id"`
	OrganizationID int64      `json:"-"`
	Organization   string     `json:"organization_id"`
	UserID         int64      `json:"-"`
	ApplicationID  string     `json:"application_id"`
	Scopes         []string   `json:"scopes"`
	CreatedAt      time.Time  `json:"created_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	Status         string     `json:"status"`
}

func CredentialStatus(revoked *time.Time, expires, now time.Time) string {
	switch {
	case revoked != nil:
		return "revoked"
	case !expires.After(now):
		return "expired"
	default:
		return "active"
	}
}
