package claudepool

import (
	"strings"
	"time"
)

const ClaudeCodeIdentity = "You are Claude Code, Anthropic's official CLI for Claude."

const ClaudeAgentSDKIdentity = "You are a Claude agent, built on Anthropic's Claude Agent SDK."

const (
	TokenTypeSetupToken = "setup_token"
	TokenTypeAPIKey     = "api_key"
)

const (
	StatusActive  = "active"
	StatusPaused  = "paused"
	StatusRevoked = "revoked"
	StatusInvalid = "invalid"
)

type CredentialOrder string

const (
	OrderPoolFirst     CredentialOrder = "pool_first"
	OrderProviderFirst CredentialOrder = "provider_first"
)

type OrgSettings struct {
	OrganizationID  uint
	Enabled         bool
	CredentialOrder CredentialOrder
	UpdatedBy       *uint
	UpdatedAt       time.Time
}

func DefaultSettings(orgID uint) *OrgSettings {
	return &OrgSettings{
		OrganizationID:  orgID,
		Enabled:         false,
		CredentialOrder: OrderPoolFirst,
	}
}

type Credential struct {
	ID             int64
	OrganizationID uint
	Shared         bool
	UserID         *uint
	CreatedBy      uint

	ProviderKind       string
	TokenType          string
	Ciphertext         string
	KeyID              string
	TokenHint          string
	AccountFingerprint string
	Alias              string
	Status             string

	RateLimitedUntil *time.Time
	Util5h           *float64
	Util7d           *float64
	UtilResetAt      *time.Time
	LastUsedAt       *time.Time

	CreatedAt time.Time
	UpdatedAt time.Time
	RevokedAt *time.Time

	Secret string `json:"-"`
}

func (c *Credential) Selectable(now time.Time, utilCeiling float64) bool {
	if c == nil || c.Status != StatusActive {
		return false
	}
	if c.RateLimitedUntil != nil && c.RateLimitedUntil.After(now) {
		return false
	}
	if utilCeiling > 0 && c.Util5h != nil && *c.Util5h >= utilCeiling &&
		c.UtilResetAt != nil && c.UtilResetAt.After(now) {
		return false
	}
	return true
}

type RequestShape struct {
	Model            string
	UpstreamModel    string
	FirstSystemBlock string
}

func (s RequestShape) HasIdentityBlock() bool {
	return s.FirstSystemBlock == ClaudeCodeIdentity || s.FirstSystemBlock == ClaudeAgentSDKIdentity
}

func (s RequestShape) haikuModel() string {
	if s.UpstreamModel != "" {
		return s.UpstreamModel
	}
	return s.Model
}

func IsHaikuModel(model string) bool {
	return strings.Contains(strings.ToLower(model), "haiku")
}

func IsClaudeModel(model string) bool {
	id := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	return strings.HasPrefix(id, "claude")
}

func (s RequestShape) modelID() string {
	if s.UpstreamModel != "" {
		return s.UpstreamModel
	}
	return s.Model
}

type Observation struct {
	Status        int
	RetryAfter    time.Duration
	HasRetryAfter bool
	Util5h        *float64
	Util7d        *float64
	UtilResetAt   *time.Time
	Body          string
}

func (o Observation) IsShapeRejection() bool {
	if o.Status != 429 || o.HasRetryAfter {
		return false
	}
	return strings.Contains(o.Body, `"message":"Error"`) || strings.Contains(o.Body, `"message": "Error"`)
}

func (o Observation) IsCredentialRejection() bool {
	switch o.Status {
	case 401, 403:
		return true
	case 429:
		return !o.IsShapeRejection()
	}
	return false
}

type UsageSummary struct {
	Requests int64
	CostUSD  string
	Tokens   int64
}

type Summary struct {
	Settings           OrgSettings
	ActiveCredentials  int
	TotalCredentials   int
	Today              UsageSummary
	PerCredentialToday map[int64]UsageSummary
}
