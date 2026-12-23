package clientsessions

import (
	"errors"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/usage/tokenusage"
)

const LiveWindow = 5 * time.Minute

const AttributionSlack = 2 * time.Minute

const MaxWindow = 92 * 24 * time.Hour

const MaxListLimit = 200

const DefaultListLimit = 50

var (
	ErrWindow   = errors.New("session activity is available for windows up to 92 days")
	ErrGrain    = errors.New("grain must be hour_weekday, member_hour or day")
	ErrNotFound = errors.New("session not found")
	ErrFilter   = errors.New("filter is not available for sessions")
)

type Grain string

const (
	GrainHourWeekday Grain = "hour_weekday"
	GrainMemberHour  Grain = "member_hour"
	GrainDay         Grain = "day"
)

// Session is one client session as the API returns it.
type Session struct {
	ID        string `json:"id"`
	UserID    uint   `json:"user_id"`
	UserName  string `json:"user_name"`
	UserEmail string `json:"user_email"`
	TeamID    *uint  `json:"team_id"`
	TeamName  string `json:"team_name,omitempty"`
	APIKeyID  string `json:"api_key_id,omitempty"`
	Client    string `json:"client"`
	// SessionRef is a short, display-safe prefix of the client's session id.
	SessionRef      string    `json:"session_ref"`
	StartedAt       time.Time `json:"started_at"`
	LastSeenAt      time.Time `json:"last_seen_at"`
	Live            bool      `json:"live"`
	DurationSeconds float64   `json:"duration_seconds"`
	StartType       string    `json:"start_type,omitempty"`
	TerminalType    string    `json:"terminal_type,omitempty"`
	Entrypoint      string    `json:"entrypoint,omitempty"`
	AppVersion      string    `json:"app_version,omitempty"`
	Repository      string    `json:"repository,omitempty"`
	Models          []string  `json:"models"`
	Prompts         int64     `json:"prompts"`
	APIRequests     int64     `json:"api_requests"`
	APIErrors       int64     `json:"api_errors"`
	ToolResults     int64     `json:"tool_results"`
	ToolDecisions   int64     `json:"tool_decisions"`
	LinesAdded      int64     `json:"lines_added"`
	LinesRemoved    int64     `json:"lines_removed"`
	Commits         int64     `json:"commits"`
	PullRequests    int64     `json:"pull_requests"`
	// Reported* are the CLIENT's own figures (claude_code.token.usage,
	// claude_code.cost.usage). They are activity, not billing evidence.
	ReportedInputTokens         int64           `json:"reported_input_tokens"`
	ReportedOutputTokens        int64           `json:"reported_output_tokens"`
	ReportedCacheReadTokens     int64           `json:"reported_cache_read_tokens"`
	ReportedCacheCreationTokens int64           `json:"reported_cache_creation_tokens"`
	ReportedCostUSD             decimal.Decimal `json:"reported_cost_usd"`
	ActiveSeconds               float64         `json:"active_seconds"`
	Events                      int64           `json:"events"`
	// Source says where the row came from: SourceOTel (client telemetry
	// only), SourceAPI (built by the reconciler from metered requests alone —
	// no telemetry was received) or SourceMixed (telemetry with metered
	// requests linked to it). LinkQuality is the best evidence tier among the
	// session's links; LaunchID the `tokevo launch` process id when known.
	Source      string `json:"source"`
	LinkQuality string `json:"link_quality"`
	LaunchID    string `json:"launch_id,omitempty"`
	// Metered* are the GATEWAY's figures for the requests linked to this
	// session: sums over token_usage through session_usage_links, maintained
	// by the reconciler. This is the money and request-volume truth;
	// Reported* beside it is what the client said about itself.
	MeteredRequests            int64           `json:"metered_requests"`
	MeteredInputTokens         int64           `json:"metered_input_tokens"`
	MeteredOutputTokens        int64           `json:"metered_output_tokens"`
	MeteredCacheReadTokens     int64           `json:"metered_cache_read_tokens"`
	MeteredCacheCreationTokens int64           `json:"metered_cache_creation_tokens"`
	MeteredTotalTokens         int64           `json:"metered_total_tokens"`
	MeteredCostUSD             decimal.Decimal `json:"metered_cost_usd"`
	// Attribution is the same metered figures in the shape older readers
	// expect: Method is LinkQuality, UsageCost is MeteredCostUSD.
	Attribution Attribution `json:"attribution"`
}

const (
	SourceOTel  = "otel"
	SourceAPI   = "api"
	SourceMixed = "mixed"

	LinkRequest = "request"
	LinkSession = "session"
	LinkLaunch  = "launch"
	LinkWindow  = "window"
	LinkNone    = "none"
)

const ConversationSessionPrefix = "conv:"

// Attribution is the link from a session to routed usage, as the reconciler
// recorded it. Method is the link tier (LinkRequest … LinkNone). Overlapping
// is meaningful for LinkWindow only: another session of the same owner and
// key ran concurrently, so the window split is ambiguous and the figures are
// an upper bound.
type Attribution struct {
	Method      string          `json:"method"`
	Requests    int64           `json:"requests"`
	Tokens      int64           `json:"tokens"`
	UsageCost   decimal.Decimal `json:"usage_cost_usd"`
	Overlapping bool            `json:"overlapping"`
}

type ListOptions struct {
	Live   bool
	Limit  int
	Offset int
	Sort   string
}

// Page is a bounded sessions listing.
type Page struct {
	Period     tokenusage.Period `json:"period"`
	Sessions   []Session         `json:"sessions"`
	Total      int64             `json:"total"`
	NextOffset *int              `json:"next_offset"`
	Warnings   []string          `json:"warnings"`
}

// ClientCount is sessions per client label.
type ClientCount struct {
	Client   string `json:"client"`
	Sessions int64  `json:"sessions"`
}

// Summary is the KPI row of a scope over a window.
type Summary struct {
	Reconciliation        Reconciliation    `json:"reconciliation"`
	Period                tokenusage.Period `json:"period"`
	GeneratedAt           time.Time         `json:"generated_at"`
	Sessions              int64             `json:"sessions"`
	LiveNow               int64             `json:"live_now"`
	Prompts               int64             `json:"prompts"`
	APIRequests           int64             `json:"api_requests"`
	ActiveSeconds         float64           `json:"active_seconds"`
	LinesAdded            int64             `json:"lines_added"`
	LinesRemoved          int64             `json:"lines_removed"`
	Commits               int64             `json:"commits"`
	PullRequests          int64             `json:"pull_requests"`
	MembersWithTelemetry  int64             `json:"members_with_telemetry"`
	MembersInScope        *int64            `json:"members_in_scope"`
	TelemetryCoverage     *float64          `json:"telemetry_coverage"`
	ByClient              []ClientCount     `json:"by_client"`
	MembersWithoutSession []Member          `json:"members_without_telemetry"`
	// APIErrors and the cost figures complete the KPI row; Previous is the
	// same totals over the window of equal length immediately before this one,
	// so each tile can show its change. Nil when the previous window would
	// start before the retained telemetry.
	APIErrors         int64           `json:"api_errors"`
	ReportedCostUSD   decimal.Decimal `json:"reported_cost_usd"`
	AttributedCostUSD decimal.Decimal `json:"attributed_cost_usd"`
	Tokens            ReportedTokens  `json:"reported_tokens"`
	Previous          *SummaryTotals  `json:"previous"`
	Warnings          []string        `json:"warnings"`
}

type Reconciliation struct {
	UsageSessions         int64 `json:"usage_sessions"`
	UsageWithoutTelemetry int64 `json:"usage_without_telemetry"`
	TelemetrySessions     int64 `json:"telemetry_sessions"`
	TelemetryWithoutUsage int64 `json:"telemetry_without_usage"`
}

// Member is a roster identity a heat map row or a coverage list names.
type Member struct {
	UserID uint   `json:"user_id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
}

// Cell is one heat-map cell. Weekday is 0 = Monday … 6 = Sunday; Hour is the
// local hour after the caller's UTC offset is applied; Date is YYYY-MM-DD.
type Cell struct {
	Weekday       int     `json:"weekday,omitempty"`
	Hour          int     `json:"hour"`
	Date          string  `json:"date,omitempty"`
	Sessions      int64   `json:"sessions"`
	ActiveMinutes int64   `json:"active_minutes"`
	Share         float64 `json:"share"`
}

// MemberRow is one member's 24-hour profile.
type MemberRow struct {
	Member
	Cells              []Cell `json:"cells"`
	TotalActiveMinutes int64  `json:"total_active_minutes"`
	Sessions           int64  `json:"sessions"`
	// HasTelemetry is false for a roster member with no session in the window,
	// so the UI can say "no telemetry" instead of drawing zero activity.
	HasTelemetry bool `json:"has_telemetry"`
}

// Heatmap is one grain of the activity picture.
type Heatmap struct {
	Period          tokenusage.Period `json:"period"`
	Grain           Grain             `json:"grain"`
	TZOffsetMinutes int               `json:"tz_offset_minutes"`
	// Cells is populated for hour_weekday and day; Members for member_hour.
	Cells         []Cell      `json:"cells,omitempty"`
	Members       []MemberRow `json:"members,omitempty"`
	MaxActive     int64       `json:"max_active_minutes"`
	TotalSessions int64       `json:"total_sessions"`
	Warnings      []string    `json:"warnings"`
}

// TimelineBucket is one minute of one session.
type TimelineBucket struct {
	Minute      time.Time `json:"minute"`
	Prompts     int64     `json:"prompts"`
	APIRequests int64     `json:"api_requests"`
	APIErrors   int64     `json:"api_errors"`
	ToolResults int64     `json:"tool_results"`
	Events      int64     `json:"events"`
}

// Timeline is one session with its per-minute activity.
type Timeline struct {
	Session  Session          `json:"session"`
	Buckets  []TimelineBucket `json:"buckets"`
	Warnings []string         `json:"warnings"`
}

type Roster []Member

var Warnings = []string{
	"Sessions are reconstructed from client telemetry. A member whose tool is not launched through Tokevo, or who opted out, sends nothing: missing telemetry is missing coverage, never zero activity.",
	"Reported tokens and cost are the client's own figures. Metered figures are the gateway's own rows for the requests linked to the session — by request id, by the session id the agent sent (or, when it sent none and no launch id, by the conversation the request continued), by launch id, or (upper bound where sessions overlap) by owner, key and time window. A request-derived session (source api) is built from metered requests alone because no telemetry was received.",
	"No prompt text, tool arguments or file contents are stored; counts and timing only.",
}

// MemberStats is one member's row in the People table: their sessions over the
// window, what those sessions produced, what they cost, and a per-day active
// profile for the sparkline. Cost is the same read-time attribution a session
// row carries, summed over the member's sessions (an upper bound where their
// sessions overlapped on one key).
type MemberStats struct {
	Member
	TeamID     *uint     `json:"team_id"`
	TeamName   string    `json:"team_name,omitempty"`
	Live       bool      `json:"live"`
	LastSeenAt time.Time `json:"last_seen_at"`
	Sessions   int64     `json:"sessions"`
	Prompts    int64     `json:"prompts"`
	// APIRequests and APIErrors are the client's own event counts.
	APIRequests int64 `json:"api_requests"`
	APIErrors   int64 `json:"api_errors"`
	// ActiveSeconds is the client-reported active time; WallSeconds is the sum
	// of session spans clipped to the window. A long idle session shows the
	// gap between the two.
	ActiveSeconds   float64         `json:"active_seconds"`
	WallSeconds     float64         `json:"wall_seconds"`
	LinesAdded      int64           `json:"lines_added"`
	LinesRemoved    int64           `json:"lines_removed"`
	Commits         int64           `json:"commits"`
	PullRequests    int64           `json:"pull_requests"`
	ReportedCostUSD decimal.Decimal `json:"reported_cost_usd"`
	// AttributedCostUSD is the metered cost of the requests linked to the
	// member's sessions (SUM of metered_cost_usd); AttributionOverlapping
	// reports that at least one of those sessions was window-matched and
	// overlapped another on the same key, so its share is an upper bound.
	AttributedCostUSD      decimal.Decimal `json:"attributed_cost_usd"`
	AttributionOverlapping bool            `json:"attribution_overlapping"`
	Models                 []string        `json:"models"`
	// WorkingOn is the generated summary of the member's most recent
	// summarised session in the window, clipped for a table cell; Themes are
	// the distinct theme labels across their summarised sessions, most
	// frequent first. Both are empty when the organization has not opted
	// into prompt summaries or nothing has been summarised yet.
	WorkingOn string   `json:"working_on,omitempty"`
	Themes    []string `json:"themes,omitempty"`
	// Daily is active seconds per local calendar day across the window, oldest
	// first — the sparkline. PreviousActiveSeconds is the same member's active
	// time in the window of equal length immediately before this one.
	Daily                 []float64 `json:"daily_active_seconds"`
	PreviousActiveSeconds float64   `json:"previous_active_seconds"`
}

func ValidClientFilter(raw string) bool {
	if raw == "" || len(raw) > 64 {
		return false
	}
	for _, r := range strings.ToLower(raw) {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return true
}

// MembersPage is the People table.
type MembersPage struct {
	Period          tokenusage.Period `json:"period"`
	TZOffsetMinutes int               `json:"tz_offset_minutes"`
	Members         []MemberStats     `json:"members"`
	Sort            string            `json:"sort"`
	Warnings        []string          `json:"warnings"`
}

// SeriesPoint is one local day of a scope's activity.
type SeriesPoint struct {
	Date          string  `json:"date"`
	ActiveSeconds float64 `json:"active_seconds"`
	Sessions      int64   `json:"sessions"`
	Prompts       int64   `json:"prompts"`
}

// ActivitySeries is the daily trend of the window against the window of the
// same length before it, both zero-filled, so the two lines are comparable
// point for point.
type ActivitySeries struct {
	Period          tokenusage.Period `json:"period"`
	PreviousPeriod  tokenusage.Period `json:"previous_period"`
	TZOffsetMinutes int               `json:"tz_offset_minutes"`
	Current         []SeriesPoint     `json:"current"`
	Previous        []SeriesPoint     `json:"previous"`
	Warnings        []string          `json:"warnings"`
}

// SummaryTotals is the comparable subset of a Summary, used for the previous
// period so every KPI tile can carry a delta.
type SummaryTotals struct {
	Sessions             int64           `json:"sessions"`
	Prompts              int64           `json:"prompts"`
	APIRequests          int64           `json:"api_requests"`
	APIErrors            int64           `json:"api_errors"`
	ActiveSeconds        float64         `json:"active_seconds"`
	LinesAdded           int64           `json:"lines_added"`
	LinesRemoved         int64           `json:"lines_removed"`
	Commits              int64           `json:"commits"`
	PullRequests         int64           `json:"pull_requests"`
	MembersWithTelemetry int64           `json:"members_with_telemetry"`
	ReportedCostUSD      decimal.Decimal `json:"reported_cost_usd"`
	AttributedCostUSD    decimal.Decimal `json:"attributed_cost_usd"`
}

// ReportedTokens are the client's own token figures summed over the scope.
type ReportedTokens struct {
	Input         int64 `json:"input"`
	Output        int64 `json:"output"`
	CacheRead     int64 `json:"cache_read"`
	CacheCreation int64 `json:"cache_creation"`
}

// TeamStat is one team's share of the scope's activity.
type TeamStat struct {
	TeamID            *uint           `json:"team_id"`
	TeamName          string          `json:"team_name"`
	Members           int64           `json:"members_with_telemetry"`
	Sessions          int64           `json:"sessions"`
	ActiveSeconds     float64         `json:"active_seconds"`
	Prompts           int64           `json:"prompts"`
	AttributedCostUSD decimal.Decimal `json:"attributed_cost_usd"`
}

// KeyCount is one label with a count (a model's API calls, a tool's calls).
type KeyCount struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

// Bucket is one bar of a distribution.
type Bucket struct {
	Label    string `json:"label"`
	Sessions int64  `json:"sessions"`
}

// Reliability counts the client-reported failure and long-context events over
// the scope. They are the client's own reports, not routed request outcomes.
type Reliability struct {
	APIErrors          int64 `json:"api_errors"`
	RetriesExhausted   int64 `json:"retries_exhausted"`
	Refusals           int64 `json:"refusals"`
	Compactions        int64 `json:"compactions"`
	SubagentsCompleted int64 `json:"subagents_completed"`
	SkillActivations   int64 `json:"skill_activations"`
}

// Insights is the Advanced-depth picture of a scope: who by team, which
// models and tools, how long sessions run and how much they ask, and the
// client's reliability events.
type Insights struct {
	Period              tokenusage.Period `json:"period"`
	Tokens              ReportedTokens    `json:"reported_tokens"`
	ByTeam              []TeamStat        `json:"by_team"`
	ByModel             []KeyCount        `json:"by_model"`
	ByTool              []KeyCount        `json:"by_tool"`
	Reliability         Reliability       `json:"reliability"`
	LengthDistribution  []Bucket          `json:"length_distribution"`
	PromptsDistribution []Bucket          `json:"prompts_distribution"`
	Warnings            []string          `json:"warnings"`
}

var LengthBuckets = []struct {
	Label      string
	MaxSeconds float64
}{
	{"<1m", 60}, {"1–5m", 300}, {"5–30m", 1800}, {"30m–2h", 7200}, {"2–8h", 28800}, {">8h", 0},
}

var PromptBuckets = []struct {
	Label string
	Max   int64
}{
	{"0", 1}, {"1–2", 3}, {"3–5", 6}, {"6–10", 11}, {"11–30", 31}, {">30", 0},
}

var MembersSort = map[string]bool{"active": true, "cost": true, "prompts": true, "last_seen": true, "errors": true, "sessions": true}
