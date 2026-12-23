package insightsummary

import (
	"context"
	"errors"
	"time"

	"tokevo/core/internal/domain/usage/tokenusage"
)

var (
	ErrUnavailable  = errors.New("prompt summaries are not configured")
	ErrNoModel      = errors.New("no summary model is selected for this organization")
	ErrNotFound     = errors.New("no summary for this session")
	ErrNoPrompts    = errors.New("no prompts were received for this session, so it cannot be summarised")
	ErrScope        = errors.New("digest scope must be org, member or team")
	ErrWindow       = errors.New("digests are available for windows up to 92 days")
	ErrClaimLost    = errors.New("session summary claim is no longer owned")
	ErrInvalidClaim = errors.New("invalid session summary claim")
)

const (
	MaxWindow                    = 92 * 24 * time.Hour
	MaxPromptChars               = 1500
	MaxSessionPromptChars        = 60000
	MaxDigestSessions            = 400
	DigestMinAge                 = time.Minute
	DigestStaleAfter             = 30 * time.Minute
	QuietBefore                  = 3 * time.Minute
	DefaultCaptureRetention      = 72 * time.Hour
	DaySettle                    = 2 * time.Hour
	MaxDaySessions               = 120
	MaxDayGenerations            = 14
	DayMinAge                    = 10 * time.Minute
	DayGenerationConcurrency     = 3
	MaxTZOffsetMinutes           = 14 * 60
	SessionClaimLease            = time.Minute
	MaxSessionClaimLifetime      = 5 * time.Minute
	SessionGenerationConcurrency = 3
	MaxPendingBatch              = 25
	SummaryRetryMin              = time.Minute
	SummaryRetryMax              = 30 * time.Minute
	NoModelRetry                 = 5 * time.Minute
)

type ScopeKind string

const (
	ScopeOrg    ScopeKind = "org"
	ScopeMember ScopeKind = "member"
	ScopeTeam   ScopeKind = "team"
)

type Capture struct {
	ID         int64
	OccurredAt time.Time
	Prompt     string
}

type ToolEvent struct {
	At   time.Time
	Tool string
}

type SessionFacts struct {
	SessionID      string
	OrganizationID uint
	UserID         uint
	Client         string
	Models         []string
	Repository     string
	StartedAt      time.Time
	LastSeenAt     time.Time
	Prompts        int64
	APIRequests    int64
	APIErrors      int64
	LinesAdded     int64
	LinesRemoved   int64
	Commits        int64
	PullRequests   int64
	ActiveSeconds  float64
}

type PendingSession struct {
	SessionID      string
	OrganizationID uint
	UserID         uint
	LastSeenAt     time.Time
	Captures       int64
}

// RequestSummary is one sentence about one prompt, plus the tools the client
// ran after it and what came out. It never quotes the prompt.
type RequestSummary struct {
	At      time.Time        `json:"at"`
	Summary string           `json:"summary"`
	Tools   map[string]int64 `json:"tools,omitempty"`
	Outcome string           `json:"outcome,omitempty"`
}

// SessionSummary is the generated text for one session.
type SessionSummary struct {
	SessionID      string           `json:"session_id"`
	OrganizationID uint             `json:"organization_id"`
	UserID         uint             `json:"user_id"`
	Summary        string           `json:"summary"`
	Themes         []string         `json:"themes"`
	Requests       []RequestSummary `json:"requests"`
	PromptsCovered int64            `json:"prompts_covered"`
	PromptsPending int64            `json:"prompts_pending"`
	Model          string           `json:"model"`
	GeneratedAt    time.Time        `json:"generated_at"`
	Warnings       []string         `json:"warnings"`
}

// Theme is one recurring topic with how many sessions carried it.
type Theme struct {
	Label    string `json:"label"`
	Sessions int64  `json:"sessions"`
}

type DayStatus string

const (
	DayFinal        DayStatus = "final"
	DayLive         DayStatus = "live"
	DayUnsummarised DayStatus = "unsummarised"
	DayPending      DayStatus = "pending"
	DayFailed       DayStatus = "failed"
)

// DayPerson is one of the most active people of a day.
type DayPerson struct {
	Name          string  `json:"name"`
	Team          string  `json:"team,omitempty"`
	Sessions      int64   `json:"sessions"`
	ActiveSeconds float64 `json:"active_seconds"`
}

// DayLine is one calendar day of a digest: live counters from the sessions,
// and the cached generated text for that day.
type DayLine struct {
	Date string `json:"date"`
	// Headline is the day's main thread in one sentence; Summary repeats it
	// for readers built before bullets existed.
	Headline string    `json:"headline"`
	Summary  string    `json:"summary"`
	Bullets  []string  `json:"bullets"`
	Themes   []string  `json:"themes"`
	Status   DayStatus `json:"status"`
	// Counters for every session that started that day, summarised or not.
	Sessions           int64       `json:"sessions"`
	SummarisedSessions int64       `json:"summarised_sessions"`
	People             int64       `json:"people"`
	Prompts            int64       `json:"prompts"`
	Commits            int64       `json:"commits"`
	PullRequests       int64       `json:"pull_requests"`
	LinesAdded         int64       `json:"lines_added"`
	LinesRemoved       int64       `json:"lines_removed"`
	ActiveSeconds      float64     `json:"active_seconds"`
	TopPeople          []DayPerson `json:"top_people"`
	Teams              []string    `json:"teams"`
	Model              string      `json:"model,omitempty"`
	GeneratedAt        *time.Time  `json:"generated_at,omitempty"`
}

type DayDigest struct {
	OrganizationID     uint
	ScopeKind          ScopeKind
	ScopeID            uint
	TZOffsetMinutes    int
	Day                string
	Headline           string
	Bullets            []string
	Themes             []string
	Sessions           int64
	SummarisedSessions int64
	Model              string
	GeneratedAt        time.Time
}

// Highlight is one thread of work across the period.
type Highlight struct {
	Title  string   `json:"title"`
	Detail string   `json:"detail"`
	Who    []string `json:"who"`
	Days   []string `json:"days"`
}

// Digest is the generated narrative for one scope over one window.
type Digest struct {
	OrganizationID uint              `json:"organization_id"`
	ScopeKind      ScopeKind         `json:"scope_kind"`
	ScopeID        uint              `json:"scope_id"`
	Period         tokenusage.Period `json:"period"`
	// TZOffsetMinutes is the calendar the day lines and the window follow.
	TZOffsetMinutes int `json:"tz_offset_minutes"`
	// Headline is the period in one sentence and Highlights its main threads.
	// Summary repeats the headline for readers built before highlights.
	Headline   string      `json:"headline"`
	Highlights []Highlight `json:"highlights"`
	Summary    string      `json:"summary"`
	Themes     []Theme     `json:"themes"`
	ByDay      []DayLine   `json:"by_day"`
	Sessions   int64       `json:"sessions"`
	Prompts    int64       `json:"prompts"`
	// SummarisedSessions is how many of Sessions had a generated summary to
	// draw on; the gap is sessions whose prompts were never captured.
	SummarisedSessions int64     `json:"summarised_sessions"`
	Model              string    `json:"model"`
	GeneratedAt        time.Time `json:"generated_at"`
	// Fresh reports that this call generated the period text (regenerate, or
	// first read); false means a cached one was served.
	Fresh bool `json:"fresh"`
	// Stale reports that some text could not be refreshed and an earlier
	// cached version is shown; Error names the failure when there was nothing
	// cached to fall back on.
	Stale bool   `json:"stale"`
	Error string `json:"error,omitempty"`
	// SourceFingerprint identifies the day texts the period text was written
	// from; it is the period cache rule and is not part of the response.
	SourceFingerprint string   `json:"-"`
	Warnings          []string `json:"warnings"`
}

type DigestRequest struct {
	OrganizationID  uint
	ScopeKind       ScopeKind
	ScopeID         uint
	Start, End      time.Time
	Regenerate      bool
	TZOffsetMinutes int
}

type SessionForDigest struct {
	SessionSummary
	UserName      string
	TeamName      string
	Repository    string
	StartedAt     time.Time
	LastSeenAt    time.Time
	Commits       int64
	Prompts       int64
	PullRequests  int64
	LinesAdded    int64
	LinesRemoved  int64
	ActiveSeconds float64
}

type PendingFilter struct {
	RequireOrganizationModel bool
}

type ClaimRequest struct {
	SessionID   string
	QuietBefore time.Time
	Filter      PendingFilter
	Token       string
	Lease       time.Duration
}

type SessionClaim struct {
	SessionID      string
	OrganizationID uint
	UserID         uint
	Token          string
	Fence          int64
	Attempt        int
	LeaseUntil     time.Time
}

type Store interface {
	ClaimSession(ctx context.Context, req ClaimRequest) (*SessionClaim, error)
	RenewSessionClaim(ctx context.Context, claim SessionClaim, lease time.Duration) (bool, error)
	ReleaseSessionClaim(ctx context.Context, claim SessionClaim, retryAfter time.Duration) (bool, error)
	SessionFacts(ctx context.Context, sessionID string) (*SessionFacts, error)
	Captures(ctx context.Context, sessionID string) ([]Capture, error)
	ToolEvents(ctx context.Context, facts *SessionFacts) ([]ToolEvent, error)
	PutSessionSummary(ctx context.Context, claim SessionClaim, s *SessionSummary, consumedCaptureIDs []int64) error
	GetSessionSummary(ctx context.Context, organizationID uint, sessionID string) (*SessionSummary, error)
	SessionsForDigest(ctx context.Context, req DigestRequest) ([]SessionForDigest, error)
	GetDigest(ctx context.Context, req DigestRequest) (*Digest, error)
	PutDigest(ctx context.Context, d *Digest) error
	GetDayDigests(ctx context.Context, req DigestRequest, days []string) (map[string]*DayDigest, error)
	PutDayDigest(ctx context.Context, d *DayDigest) error
	SweepCaptures(ctx context.Context, before time.Time) (int64, error)
	AdoptRequestPrompts(ctx context.Context) (int, error)
	PromptsWaiting(ctx context.Context, organizationID uint, sessionID string) (bool, error)
}

type Generator interface {
	Complete(ctx context.Context, organizationID uint, system, user string) (text, model string, err error)
	Available(ctx context.Context, organizationID uint) bool
	RequiresOrganizationModel() bool
}

var Warnings = []string{
	"Summaries are generated text: they describe what was asked and what the client reported, and can be wrong. They never quote a prompt.",
	"Prompt text is kept only until a summary exists, and is dropped after the retention bound regardless.",
}
