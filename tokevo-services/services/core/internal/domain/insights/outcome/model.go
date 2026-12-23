package outcome

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/lib/pq"
	"github.com/shopspring/decimal"
)

type Attribution string

const (
	AttributionNone       Attribution = "none"
	AttributionRuns       Attribution = "runs"
	AttributionExecutions Attribution = "executions"
	AttributionWindow     Attribution = "window"
)

// Metrics is a flat object of numbers: loc_added, loc_deleted, files_changed,
// tests_added, review_comments, quality_score, story_points, … Numeric so they
// sum; flat so a report cannot smuggle a document in. Stored as jsonb.
type Metrics map[string]float64

func (m Metrics) Value() (driver.Value, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (m *Metrics) Scan(src any) error {
	if src == nil {
		*m = Metrics{}
		return nil
	}
	var raw []byte
	switch v := src.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return fmt.Errorf("outcome.Metrics: cannot scan %T", src)
	}
	out := map[string]float64{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			return fmt.Errorf("outcome.Metrics: %w", err)
		}
	}
	*m = out
	return nil
}

func (m Metrics) LinesChanged() float64 {
	return m["loc_added"] + m["loc_deleted"]
}

func (m Metrics) Keys() []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Outcome is one reported business outcome and the spend attributed to it.
//
// Reporter identity — organization, team, user, API key — is the CREDENTIAL's,
// taken from the signed principal at report time, never from the body.
type Outcome struct {
	ReporterNS       string   `json:"reporter_ns"`
	Revision         int64    `json:"revision"`
	ExpectedRevision int64    `json:"-" gorm:"-"`
	RevisionReason   string   `json:"-" gorm:"-"`
	PayloadHash      string   `json:"-"`
	AttributionState string   `json:"attribution_state"`
	AcceptanceStatus string   `json:"acceptance_status"`
	RubricVersion    string   `json:"rubric_version"`
	RunIDs           []string `json:"run_ids,omitempty" gorm:"-"`

	ID             int64   `gorm:"primaryKey;autoIncrement" json:"id"`
	OrganizationID int64   `gorm:"column:organization_id" json:"organization_id"`
	TeamID         *int64  `gorm:"column:team_id" json:"team_id,omitempty"`
	UserID         *int64  `gorm:"column:user_id" json:"user_id,omitempty"`
	APIKeyID       *string `gorm:"column:api_key_id;type:uuid" json:"api_key_id,omitempty"`

	// Kind is the outcome's class: pr_merged, commit, task_completed,
	// ticket_closed, review_completed, deploy, custom … lower snake case, and
	// the reporter's to define beyond the documented set.
	Kind string `gorm:"column:kind" json:"kind"`
	// Source names the reporter: github_action, gitlab_ci, cli, api, …
	Source string `gorm:"column:source" json:"source"`
	// ExternalID is the idempotency key inside (organization, kind): a report
	// that names the same one updates the row instead of adding another.
	ExternalID    *string `gorm:"column:external_id" json:"external_id,omitempty"`
	Repo          *string `gorm:"column:repo" json:"repo,omitempty"`
	Ref           *string `gorm:"column:ref" json:"ref,omitempty"`
	Title         *string `gorm:"column:title" json:"title,omitempty"`
	URL           *string `gorm:"column:url" json:"url,omitempty"`
	WorkloadClass *string `gorm:"column:workload_class" json:"workload_class,omitempty"`
	Metrics       Metrics `gorm:"column:metrics;type:jsonb" json:"metrics"`

	// Linkage: the executions that produced the outcome, or the window of the
	// reporter's usage that did. Attribution records which one was used.
	ExecutionIDs pq.StringArray `gorm:"column:execution_ids;type:uuid[]" json:"execution_ids,omitempty"`
	WindowStart  *time.Time     `gorm:"column:window_start" json:"window_start,omitempty"`
	WindowEnd    *time.Time     `gorm:"column:window_end" json:"window_end,omitempty"`

	Attribution        Attribution     `gorm:"column:attribution" json:"attribution"`
	AttributedCostUSD  decimal.Decimal `gorm:"column:attributed_cost_usd;type:numeric(24,12)" json:"attributed_cost_usd"`
	AttributedTokens   int64           `gorm:"column:attributed_tokens" json:"attributed_tokens"`
	AttributedRequests int64           `gorm:"column:attributed_requests" json:"attributed_requests"`

	OccurredAt time.Time `gorm:"column:occurred_at" json:"occurred_at"`
	CreatedAt  time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt  time.Time `gorm:"column:updated_at;autoUpdateTime" json:"updated_at"`
}

func (Outcome) TableName() string { return "usage_outcomes" }

type Attributed struct {
	CostUSD  decimal.Decimal
	Tokens   int64
	Requests int64
}

func ratio(n decimal.Decimal, d decimal.Decimal) *decimal.Decimal {
	if d.IsZero() {
		return nil
	}
	r := n.Div(d).Round(6)
	return &r
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }
