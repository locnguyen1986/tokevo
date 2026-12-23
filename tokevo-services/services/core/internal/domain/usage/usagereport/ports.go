package usagereport

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/insights/routinginsights"
	"tokevo/core/internal/domain/usage/tokenusage"
)

type Totals struct {
	Requests         int64
	InputTokens      int64
	OutputTokens     int64
	TotalTokens      int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	CostUSD          decimal.Decimal
	ActiveMembers    int64
	ActiveAgents     int64
	ActiveKeys       int64
	ModelIDs         int64
	KeyRows          int64
	TeamRows         int64
	LatencyRows      int64
}

type DayRow struct {
	Day      time.Time
	Requests int64
	CostUSD  decimal.Decimal
}

type TeamUsage struct {
	TeamID       uint
	Name         string
	Requests     int64
	Tokens       int64
	CostUSD      decimal.Decimal
	MembersUsing int64
}

type TeamRoster struct {
	TeamID  uint
	Name    string
	Members int64
}

type ModelUsage struct {
	Model            string
	Providers        []string
	Requests         int64
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	CostUSD          decimal.Decimal
}

type MemberUsage struct {
	UserID          string
	Name            string
	Email           string
	Team            string
	Requests        int64
	TotalTokens     int64
	CacheReadTokens int64
	CostUSD         decimal.Decimal
	Agent           bool
}

type ClientUsage struct {
	Client      string
	Sessions    int64
	Members     int64
	MeteredCost decimal.Decimal
}

type SessionTotals struct {
	Sessions       int64
	Members        int64
	Commits        int64
	PullRequests   int64
	LinesAdded     int64
	ActiveSeconds  float64
	RebuiltFromAPI int64
	MeteredCostUSD decimal.Decimal
	Clients        []ClientUsage
}

type OrgInfo struct {
	ID        uint
	PublicID  string
	Name      string
	CreatedAt time.Time
	Members   int64
}

type DataReader interface {
	Organization(ctx context.Context, orgID uint) (OrgInfo, error)
	Totals(ctx context.Context, orgID uint, start, end time.Time) (Totals, error)
	Daily(ctx context.Context, orgID uint, start, end time.Time) ([]DayRow, error)
	Teams(ctx context.Context, orgID uint, start, end time.Time) ([]TeamUsage, error)
	TeamRoster(ctx context.Context, orgID uint) ([]TeamRoster, error)
	Models(ctx context.Context, orgID uint, start, end time.Time) ([]ModelUsage, error)
	Members(ctx context.Context, orgID uint, start, end time.Time) ([]MemberUsage, error)
	Sessions(ctx context.Context, orgID uint, start, end time.Time) (SessionTotals, error)
}

type Store interface {
	Create(ctx context.Context, r Report) error
	LatestComplete(ctx context.Context, orgID uint, m Month) (*Report, error)
	List(ctx context.Context, orgID uint, limit int) ([]Report, error)
	Get(ctx context.Context, orgID uint, id string) (*Report, error)
	Claim(ctx context.Context, now, leaseUntil time.Time, maxAttempts int) (*Report, error)
	Finish(ctx context.Context, id string, held time.Time, snapshot []byte, partial bool, at time.Time) (bool, error)
	Fail(ctx context.Context, id string, held time.Time, msg string, at time.Time) error

	Settings(ctx context.Context, orgID uint) (Settings, error)
	SaveSettings(ctx context.Context, s Settings) error

	ScheduleCandidates(ctx context.Context, m Month, limit int) ([]uint, error)
	PendingNotifications(ctx context.Context, since time.Time, maxAttempts, limit int) ([]Report, error)
	ClaimNotification(ctx context.Context, id string, since, now, leaseUntil time.Time, maxAttempts int) (*NotificationClaim, error)
	MarkNotified(ctx context.Context, id string, held time.Time, at *time.Time, errMsg string, delivered []string) (bool, error)
	Recipients(ctx context.Context, orgID uint) ([]string, error)
}

type ReliabilityReader interface {
	GetAnalyticsReliability(ctx context.Context, q tokenusage.AnalyticsQuery) (*tokenusage.AnalyticsReliability, error)
}

type RoutingReader interface {
	Report(ctx context.Context, q tokenusage.AnalyticsQuery, g routinginsights.Granularity, opts routinginsights.Options) (*routinginsights.Report, error)
}

type FeatureSource interface {
	FeatureEnabled(ctx context.Context, orgID uint, key string) (bool, error)
}

type Notifier interface {
	Notify(ctx context.Context, to, subject, body string) error
}
