package persondirectory

import "time"

const DedupeWindow = 30 * time.Minute

const (
	MethodSession       = "session"
	MethodImpersonation = "impersonation"
	MethodCLI           = "cli"
)

type LoginEvent struct {
	ID          int64
	UserID      uint
	OccurredAt  time.Time
	Method      string
	Provider    string
	ClientName  string
	IPHash      string
	UserAgent   string
	ActorUserID *uint
}

type RecordLoginInput struct {
	UserID      uint
	Method      string
	Provider    string
	ClientName  string
	IP          string
	UserAgent   string
	ActorUserID *uint
}

type Membership struct {
	OrganizationID uint
	PublicID       string
	Name           string
	Slug           string
	Role           string
	IsPersonal     bool
	IsOwner        bool
	JoinedAt       *time.Time
}

const (
	KindLogin      = "login"
	KindRequest    = "request"
	KindAdmin      = "admin"
	KindSession    = "session"
	KindMembership = "membership"
)

const (
	SeverityInfo  = "info"
	SeverityError = "error"
)

type ActivityEvent struct {
	At       time.Time         `json:"at"`
	Kind     string            `json:"kind"`
	Title    string            `json:"title"`
	Detail   string            `json:"detail,omitempty"`
	Severity string            `json:"severity,omitempty"`
	Count    int               `json:"count,omitempty"`
	Ref      map[string]string `json:"ref,omitempty"`
}

type UsageStat struct {
	Requests     int64
	Tokens       int64
	PromptTokens int64
	OutputTokens int64
	CostUSD      float64
	ActiveDays   int
	LastRequest  *time.Time
}

type ErrorStat struct {
	Total          int64
	Failed         int64
	DominantClass  string
	DominantStatus int
}

func (e ErrorStat) Rate() float64 {
	if e.Total <= 0 {
		return 0
	}
	return float64(e.Failed) / float64(e.Total)
}

type DayPoint struct {
	Day      time.Time `json:"day"`
	Requests int64     `json:"requests"`
	Tokens   int64     `json:"tokens"`
	CostUSD  float64   `json:"cost_usd"`
}

type NamedCount struct {
	Name     string  `json:"name"`
	Requests int64   `json:"requests"`
	Tokens   int64   `json:"tokens"`
	CostUSD  float64 `json:"cost_usd"`
}

type Breakdown struct {
	ByModel  []NamedCount `json:"by_model"`
	ByClient []NamedCount `json:"by_client"`
	ByKey    []NamedCount `json:"by_key"`
	PeakHour *int         `json:"peak_hour,omitempty"`
}

type Activity struct {
	At     *time.Time
	Kind   string
	Client string
}

type Person struct {
	ID          uint
	Email       string
	Username    string
	Name        string
	Picture     string
	Provider    string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	LastLoginAt *time.Time

	LastActivity Activity
	LoginCount   int64
	Usage        UsageStat
	Errors       ErrorStat
	Spark        []int64
	Memberships  []Membership
	OrgTeams     []TeamRef
	OrgState     *OrgMemberState

	Enabled            bool
	IsAdmin            bool
	KeysTotal          int64
	KeysLive           int64
	LastKeyUsedAt      *time.Time
	LiveSessions       int64
	PrimaryOrgName     string
	PrimaryOrgRole     string
	PrimaryOrgPersonal bool
	OrgCount           int64
}

type Stats struct {
	Total          int64 `json:"total"`
	Disabled       int64 `json:"disabled"`
	ActiveToday    int64 `json:"active_today"`
	Idle14d        int64 `json:"idle_14d"`
	NeverRequested int64 `json:"never_requested"`
	NeverLoggedIn  int64 `json:"never_logged_in"`
	WithErrors24h  int64 `json:"with_errors_24h"`
}

const (
	FilterActiveToday    = "active_today"
	FilterIdle14d        = "idle_14d"
	FilterNeverLoggedIn  = "never_logged_in"
	FilterNeverRequested = "never_requested"
	FilterErrors24h      = "errors_24h"
)

const (
	SortLastActive = "last_active"
	SortCreated    = "created"
	SortRequests   = "requests"
	SortName       = "name"
)

type ListQuery struct {
	Limit        int
	Offset       int
	Search       string
	Activity     string
	OrgID        uint
	PersonalOnly bool
	Sort         string
	Window       Window

	Suspended    *bool
	SuspendedIDs []uint

	TeamID             uint
	IncludeDescendants bool
	OrgRoles           []string
	PlatformRole       *PlatformRoleFilter
	IncludeDisabled    bool
}

type OrgMemberState struct {
	Disabled   bool
	DisabledAt *time.Time
}

type Window struct {
	Start time.Time
	End   time.Time
}

func (w Window) Days() int {
	d := int(w.End.Sub(w.Start).Hours() / 24)
	if d < 1 {
		return 1
	}
	return d
}

type ListResult struct {
	People []Person
	Total  int64
}

type Detail struct {
	Person           Person
	Memberships      []Membership
	Daily            []DayPoint
	Breakdown        Breakdown
	LoginHistoryFrom *time.Time
}

type AuditEntry struct {
	ID         string     `json:"id"`
	At         time.Time  `json:"at"`
	AdminID    string     `json:"admin_user_id,omitempty"`
	AdminEmail string     `json:"admin_email,omitempty"`
	Action     string     `json:"action"`
	Resource   string     `json:"resource_type,omitempty"`
	ResourceID string     `json:"resource_id,omitempty"`
	StatusCode int        `json:"status_code,omitempty"`
	Error      string     `json:"error_message,omitempty"`
	IPAddress  string     `json:"ip_address,omitempty"`
	UserAgent  string     `json:"user_agent,omitempty"`
	Payload    []byte     `json:"-"`
	Expires    *time.Time `json:"-"`
}

type AuditQuery struct {
	Actor      string
	Action     string
	Resource   string
	ResourceID string
	From       time.Time
	To         time.Time
	Limit      int
	Offset     int
}
