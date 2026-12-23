package insightlink

import (
	"context"
	"time"

	"tokevo/core/internal/domain/insights/clientsessions"
)

type Tier string

const (
	TierRequest Tier = clientsessions.LinkRequest
	TierSession Tier = clientsessions.LinkSession
	TierLaunch  Tier = clientsessions.LinkLaunch
	TierWindow  Tier = clientsessions.LinkWindow
	TierNone    Tier = clientsessions.LinkNone
)

func (t Tier) Rank() int {
	switch t {
	case TierRequest:
		return 1
	case TierSession:
		return 2
	case TierLaunch:
		return 3
	case TierWindow:
		return 4
	default:
	}
	return 5
}

type Config struct {
	Interval    time.Duration
	Lookback    time.Duration
	SessionGap  time.Duration
	Batch       int
	MaxPasses   int
	FullRescan  time.Duration
	CommitSlack time.Duration
}

const (
	DefaultInterval    = 2 * time.Minute
	DefaultLookback    = 48 * time.Hour
	DefaultSessionGap  = 30 * time.Minute
	DefaultBatch       = 5000
	DefaultMaxPasses   = 20
	DefaultRetention   = 93 * 24 * time.Hour
	DefaultFullRescan  = 30 * time.Minute
	DefaultCommitSlack = 10 * time.Minute
	RequestRefWindow   = 2 * time.Hour
)

func (c Config) withDefaults() Config {
	if c.Interval < 30*time.Second {
		c.Interval = DefaultInterval
	}
	if c.Lookback <= 0 {
		c.Lookback = DefaultLookback
	}
	if c.SessionGap <= 0 {
		c.SessionGap = DefaultSessionGap
	}
	if c.Batch <= 0 || c.Batch > 10000 {
		c.Batch = DefaultBatch
	}
	if c.MaxPasses <= 0 {
		c.MaxPasses = DefaultMaxPasses
	}
	if c.FullRescan <= 0 {
		c.FullRescan = DefaultFullRescan
	}
	if c.CommitSlack <= 0 {
		c.CommitSlack = DefaultCommitSlack
	}
	return c
}

type Request struct {
	ID                int64
	CreatedAt         time.Time
	OrganizationID    uint
	UserID            uint
	TeamID            *uint
	APIKeyID          string
	ClientName        string
	UserAgent         string
	Model             string
	LaunchID          string
	ClientSessionID   string
	UpstreamRequestID string
	RequestID         string
	PriorSession      string
	PriorTier         Tier
}

type Owner struct {
	OrganizationID uint
	UserID         uint
	APIKeyID       string
}

func (r Request) owner() Owner {
	return Owner{OrganizationID: r.OrganizationID, UserID: r.UserID, APIKeyID: r.APIKeyID}
}

type Link struct {
	RequestID      int64
	CreatedAt      time.Time
	OrganizationID uint
	SessionRowID   string
	Tier           Tier
	Unchanged      bool
}

type APISession struct {
	RowID          string
	OrganizationID uint
	UserID         uint
	TeamID         *uint
	APIKeyID       string
	SessionID      string
	ClientName     string
	LaunchID       string
	StartedAt      time.Time
	LastSeenAt     time.Time
	Models         []string
}

type Resolution struct {
	Links    []Link
	Sessions []APISession
	Touched  []string
}

type Stats struct {
	Linked      int
	Reevaluated int
	Unchanged   int
	ByTier      map[Tier]int
	Swept       int64
	Skipped     bool
	FullScan    bool
}

type ScanCursor struct {
	Stored       bool
	Floor        int64
	PendingFloor int64
	PendingAt    time.Time
	OptIn        string
	FullScanAt   time.Time
}

type ScanFrontier struct {
	Now   time.Time
	Top   int64
	OptIn string
}

type Repository interface {
	Exclusive(ctx context.Context, fn func(Repository) error) (bool, error)
	Unlinked(ctx context.Context, since time.Time, afterID int64, limit int) ([]Request, error)
	ScanState(ctx context.Context) (ScanCursor, ScanFrontier, error)
	SaveScanCursor(ctx context.Context, c ScanCursor) error
	Stale(ctx context.Context, since, decidedBefore time.Time, limit int) ([]Request, error)
	RequestMatches(ctx context.Context, reqs []Request) (map[int64]string, error)
	SessionSources(ctx context.Context, rowIDs []string) (map[string]string, error)
	LaunchMatches(ctx context.Context, reqs []Request) (map[int64]string, error)
	WindowMatches(ctx context.Context, reqs []Request, slack time.Duration) (map[int64]string, error)
	APISessions(ctx context.Context, owners []Owner, since time.Time) ([]APISession, error)
	Apply(ctx context.Context, res Resolution) error
	Sweep(ctx context.Context, before time.Time) (int64, error)
}

const (
	GapSessionPrefix    = "api:"
	LaunchSessionPrefix = "launch:"
)
