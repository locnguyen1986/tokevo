package usagelimits

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/shopspring/decimal"
)

const (
	DefaultWindowSeconds = 5 * 60 * 60
	SharedSubjectKey     = "shared"
)

type ScopeKind string

const (
	ScopePlatform     ScopeKind = "platform"
	ScopeOrganization ScopeKind = "organization"
	ScopeUser         ScopeKind = "user"
	ScopeTeam         ScopeKind = "team"
	ScopeAgent        ScopeKind = "agent"
)

type WindowKind string

const (
	WindowFixed         WindowKind = "fixed"
	WindowCalendarMonth WindowKind = "calendar_month"
)

func NormalizedWindowKind(kind WindowKind) WindowKind {
	if kind == "" {
		return WindowFixed
	}
	return kind
}

type Allocation string

const (
	AllocationShared  Allocation = "shared"
	AllocationPerUser Allocation = "per_user"
	AllocationPerTag  Allocation = "per_tag"
)

type EnforcementMode string

const (
	EnforcementObserve EnforcementMode = "observe"
	EnforcementBlock   EnforcementMode = "block"
)

type ReservationStatus string

const (
	ReservationReserved  ReservationStatus = "reserved"
	ReservationFinalized ReservationStatus = "finalized"
	ReservationCanceled  ReservationStatus = "canceled"
)

type Policy struct {
	ID               int64            `json:"id" gorm:"primaryKey;autoIncrement"`
	ScopeKind        ScopeKind        `json:"scope_kind" gorm:"column:scope_kind;size:32;not null"`
	ScopeID          *uint            `json:"scope_id,omitempty" gorm:"column:scope_id"`
	OrganizationID   *uint            `json:"organization_id,omitempty" gorm:"column:organization_id"`
	Allocation       Allocation       `json:"allocation" gorm:"column:allocation;size:32;not null;default:shared"`
	WindowKind       WindowKind       `json:"window_kind" gorm:"column:window_kind;not null;default:fixed"`
	WindowSeconds    int              `json:"window_seconds" gorm:"column:window_seconds;not null;default:18000"`
	RollingDays      *int             `json:"rolling_days,omitempty" gorm:"column:rolling_days"`
	StartsAt         *time.Time       `json:"starts_at,omitempty" gorm:"column:starts_at"`
	EndsAt           *time.Time       `json:"ends_at,omitempty" gorm:"column:ends_at"`
	TimeZone         string           `json:"time_zone" gorm:"column:time_zone;size:64;not null;default:UTC"`
	LimitUSD         *decimal.Decimal `json:"limit_usd,omitempty" gorm:"column:limit_usd;type:decimal(12,6)"`
	LimitRequests    *int64           `json:"limit_requests,omitempty" gorm:"column:limit_requests"`
	LimitTotalTokens *int64           `json:"limit_total_tokens,omitempty" gorm:"column:limit_total_tokens"`
	Provider         *string          `json:"provider,omitempty" gorm:"column:provider;size:255"`
	Model            *string          `json:"model,omitempty" gorm:"column:model;size:255"`
	ModelIDs         pq.StringArray   `json:"model_ids" gorm:"column:model_ids;type:text[];not null;default:'{}'"`
	ModelPatterns    pq.StringArray   `json:"model_patterns" gorm:"column:model_patterns;type:text[];not null;default:'{}'"`
	Source           *string          `json:"source,omitempty" gorm:"column:source;size:32"`
	ExcludeOrgKey    bool             `json:"exclude_org_key" gorm:"column:exclude_org_key;not null;default:false"`
	TagMatch         pq.StringArray   `json:"tag_match,omitempty" gorm:"column:tag_match;type:text[];not null;default:'{}'"`
	TagKey           *string          `json:"tag_key,omitempty" gorm:"column:tag_key;size:32"`
	Enabled          bool             `json:"enabled" gorm:"column:enabled;not null;default:true"`
	EnforcementMode  EnforcementMode  `json:"enforcement_mode" gorm:"column:enforcement_mode;size:32;not null;default:observe"`
	AlertThresholds  pq.Int64Array    `json:"alert_thresholds" gorm:"column:alert_thresholds;type:smallint[];not null;default:'{50,80,100}'"`
	Name             *string          `json:"name,omitempty" gorm:"column:name;size:120"`
	Description      *string          `json:"description,omitempty" gorm:"column:description"`
	CreatedAt        time.Time        `json:"created_at" gorm:"column:created_at;autoCreateTime"`
	UpdatedAt        time.Time        `json:"updated_at" gorm:"column:updated_at;autoUpdateTime"`
}

func (Policy) TableName() string { return "usage_limit_policies" }

type Window struct {
	ID                  int64           `json:"id" gorm:"primaryKey;autoIncrement"`
	PolicyID            int64           `json:"policy_id" gorm:"column:policy_id;not null;index"`
	SubjectKey          string          `json:"subject_key" gorm:"column:subject_key;size:255;not null;index"`
	WindowStart         time.Time       `json:"window_start" gorm:"column:window_start;not null"`
	WindowEnd           time.Time       `json:"window_end" gorm:"column:window_end;not null"`
	UsedRequests        int64           `json:"used_requests" gorm:"column:used_requests;not null;default:0"`
	UsedTotalTokens     int64           `json:"used_total_tokens" gorm:"column:used_total_tokens;not null;default:0"`
	UsedCostUSD         decimal.Decimal `json:"used_cost_usd" gorm:"column:used_cost_usd;type:decimal(24,12);not null;default:0"`
	ReservedRequests    int64           `json:"reserved_requests" gorm:"column:reserved_requests;not null;default:0"`
	ReservedTotalTokens int64           `json:"reserved_total_tokens" gorm:"column:reserved_total_tokens;not null;default:0"`
	ReservedCostUSD     decimal.Decimal `json:"reserved_cost_usd" gorm:"column:reserved_cost_usd;type:decimal(24,12);not null;default:0"`
	ExtraCostUSD        decimal.Decimal `json:"extra_cost_usd,omitzero" gorm:"column:extra_cost_usd;type:decimal(24,12);not null;default:0"`
	Status              string          `json:"status" gorm:"column:status;size:32;not null;default:active"`
	CreatedAt           time.Time       `json:"created_at" gorm:"column:created_at;autoCreateTime"`
	UpdatedAt           time.Time       `json:"updated_at" gorm:"column:updated_at;autoUpdateTime"`
}

func (Window) TableName() string { return "usage_limit_windows" }

type Reservation struct {
	ID                   string            `json:"id" gorm:"column:id;type:uuid;primaryKey;default:gen_random_uuid()"`
	GroupID              string            `json:"group_id" gorm:"column:group_id;type:uuid;not null;index"`
	PolicyID             int64             `json:"policy_id" gorm:"column:policy_id;not null"`
	WindowID             int64             `json:"window_id" gorm:"column:window_id;not null"`
	Status               ReservationStatus `json:"status" gorm:"column:status;size:32;not null;default:reserved"`
	EstimatedRequests    int64             `json:"estimated_requests" gorm:"column:estimated_requests;not null;default:0"`
	EstimatedTotalTokens int64             `json:"estimated_total_tokens" gorm:"column:estimated_total_tokens;not null;default:0"`
	EstimatedCostUSD     decimal.Decimal   `json:"estimated_cost_usd" gorm:"column:estimated_cost_usd;type:decimal(24,12);not null;default:0"`
	ActualRequests       int64             `json:"actual_requests" gorm:"column:actual_requests;not null;default:0"`
	ActualTotalTokens    int64             `json:"actual_total_tokens" gorm:"column:actual_total_tokens;not null;default:0"`
	ActualCostUSD        decimal.Decimal   `json:"actual_cost_usd" gorm:"column:actual_cost_usd;type:decimal(24,12);not null;default:0"`
	CreatedAt            time.Time         `json:"created_at" gorm:"column:created_at;autoCreateTime"`
	FinalizedAt          *time.Time        `json:"finalized_at,omitempty" gorm:"column:finalized_at"`
	CanceledAt           *time.Time        `json:"canceled_at,omitempty" gorm:"column:canceled_at"`
}

func (Reservation) TableName() string { return "usage_limit_reservations" }

type Subject struct {
	UserID           uint     `json:"user_id"`
	OrganizationID   *uint    `json:"organization_id,omitempty"`
	TeamID           *uint    `json:"team_id,omitempty"`
	Agent            bool     `json:"agent,omitempty"`
	Tags             []string `json:"tags,omitempty"`
	MalformedTagKeys []string `json:"malformed_tag_keys,omitempty"`
}

type Match struct {
	Provider   string `json:"provider,omitempty"`
	Model      string `json:"model,omitempty"`
	Source     string `json:"source,omitempty"`
	OrgKey     bool   `json:"org_key,omitempty"`
	AllTraffic bool   `json:"all_traffic,omitempty"`
}

type Amount struct {
	Requests    int64           `json:"requests"`
	TotalTokens int64           `json:"total_tokens"`
	CostUSD     decimal.Decimal `json:"cost_usd"`
}

func (a Amount) Normalize() Amount {
	if a.Requests <= 0 {
		a.Requests = 1
	}
	if a.TotalTokens < 0 {
		a.TotalTokens = 0
	}
	if a.CostUSD.IsNegative() {
		a.CostUSD = decimal.Zero
	}
	return a
}

type CheckRequest struct {
	Subject Subject `json:"subject"`
	Match   Match   `json:"match"`
	Amount  Amount  `json:"amount"`
	Now     time.Time
}

type PolicyDecision struct {
	Policy         Policy           `json:"policy"`
	Window         Window           `json:"window"`
	SubjectKey     string           `json:"subject_key"`
	WouldExceed    bool             `json:"would_exceed"`
	Remaining      Amount           `json:"remaining"`
	Used           Amount           `json:"used"`
	Reserved       Amount           `json:"reserved"`
	Limit          AmountLimitView  `json:"limit"`
	PeriodStart    time.Time        `json:"period_start"`
	PeriodEnd      time.Time        `json:"period_end"`
	NextReleaseUSD *decimal.Decimal `json:"next_release_usd,omitempty"`
}

type AmountLimitView struct {
	Requests    *int64           `json:"requests,omitempty"`
	TotalTokens *int64           `json:"total_tokens,omitempty"`
	CostUSD     *decimal.Decimal `json:"cost_usd,omitempty"`
}

type CheckResult struct {
	Allowed            bool             `json:"allowed"`
	ReservationGroupID *string          `json:"reservation_group_id,omitempty"`
	Decisions          []PolicyDecision `json:"decisions"`
	Violations         []PolicyDecision `json:"violations,omitempty"`
	RetryAfterSeconds  int64            `json:"retry_after_seconds,omitempty"`
	ResetAt            *time.Time       `json:"reset_at,omitempty"`
	TagRefusal         *TagRefusal      `json:"tag_refusal,omitempty"`
}

type LimitExceededError struct {
	Result *CheckResult
}

func (e *LimitExceededError) Error() string {
	if e != nil && e.Result != nil && e.Result.TagRefusal != nil {
		return e.Result.TagRefusal.Message()
	}
	if e == nil || e.Result == nil || len(e.Result.Violations) == 0 {
		return "usage limit exceeded"
	}
	v := e.Result.Violations[0]
	return fmt.Sprintf("usage limit exceeded for %s policy %d", v.Policy.ScopeKind, v.Policy.ID)
}

func NormalizeStringPtr(v *string) *string {
	if v == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*v)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func SubjectUserID(key string) (uint, bool) {
	raw, ok := strings.CutPrefix(key, "user:")
	if !ok || raw == "" || strings.TrimLeft(raw, "0123456789") != "" {
		return 0, false
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 || id > uint64(^uint(0)) {
		return 0, false
	}
	return uint(id), true
}

func SubjectKey(policy Policy, subject Subject) string {
	if policy.Allocation == AllocationPerTag && policy.TagKey != nil {
		if value, refusal := TagValue(policy, subject); refusal == "" {
			return TagSubjectPrefix + value
		}
	}
	if policy.ScopeKind == ScopeUser {
		return fmt.Sprintf("user:%d", subject.UserID)
	}
	if policy.Allocation == AllocationPerUser {
		return fmt.Sprintf("user:%d", subject.UserID)
	}
	return SharedSubjectKey
}
