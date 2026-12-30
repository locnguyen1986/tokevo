package outcome

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"strings"
	"time"
)

func (a Actor) Namespace() string {
	if a.APIKeyID != "" {
		return "key:" + a.APIKeyID
	}
	return fmt.Sprintf("user:%d", a.UserID)
}

type Run struct {
	ID             string     `json:"id" gorm:"type:uuid"`
	OrganizationID int64      `json:"organization_id"`
	ReporterNS     string     `json:"reporter_ns"`
	UserID         int64      `json:"user_id"`
	APIKeyID       *string    `json:"api_key_id,omitempty" gorm:"type:uuid"`
	ExternalID     string     `json:"external_id"`
	Workload       string     `json:"workload"`
	Acceptance     string     `json:"acceptance"`
	State          string     `json:"state"`
	StartedAt      time.Time  `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at,omitempty"`
	// BudgetUSD stops the run's next request once its metered cost has reached it. Null without a budget.
	BudgetUSD *decimal.Decimal `json:"budget_usd,omitempty" swaggertype:"string" example:"5"`
}

func (Run) TableName() string { return "workload_runs" }

type RunReport struct {
	SchemaVersion     string          `json:"schema_version"`
	Details           []RunExecution  `json:"execution_details"`
	DetailsTruncated  bool            `json:"details_truncated"`
	Children          []ProviderChild `json:"provider_children"`
	ChildrenTruncated bool            `json:"children_truncated"`
	OutcomeStatus     *string         `json:"outcome_status"`
	Run               Run             `json:"run"`
	Executions        int64           `json:"executions"`
	// CostUSD is the metered cost of the run so far.
	CostUSD decimal.Decimal `json:"cost_usd" swaggertype:"string" example:"4.2"`
	// BudgetReached says that the run's next request is refused.
	BudgetReached    bool                       `json:"budget_reached"`
	Tokens           int64                      `json:"tokens"`
	Costs            map[string]decimal.Decimal `json:"costs_by_basis"`
	SupplierEstimate decimal.Decimal            `json:"supplier_estimate_usd"`
	PricedExecutions int64                      `json:"priced_executions"`
}
type RunInput struct {
	ExternalID string `json:"external_id"`
	Workload   string `json:"workload"`
	Acceptance string `json:"acceptance"`
	// BudgetUSD refuses the run's requests once its metered cost has reached it. Leave it out for no budget.
	BudgetUSD *decimal.Decimal `json:"budget_usd,omitempty" swaggertype:"string" example:"5"`
}

type RunListItem struct {
	Run
	CostUSD       decimal.Decimal `json:"cost_usd" swaggertype:"string" example:"4.2"`
	Tokens        int64           `json:"tokens"`
	Requests      int64           `json:"requests"`
	BudgetReached bool            `json:"budget_reached"`
	Models        []string        `json:"models"`
	// Repository is the repo: tag of the run's requests, without the prefix.
	Repository string     `json:"repository,omitempty" example:"acme/shop"`
	Result     *RunResult `json:"result"`
}

type RunResult struct {
	Kind   string `json:"kind" example:"pr_merged"`
	Status string `json:"status" example:"reported"`
	Title  string `json:"title,omitempty"`
	URL    string `json:"url,omitempty"`
}

type RunList struct {
	Runs []RunListItem `json:"runs"`
	// Total counts every run that started in the period.
	Total int64 `json:"total"`
	// CostUSD is the metered cost of all of them.
	CostUSD decimal.Decimal `json:"cost_usd" swaggertype:"string" example:"96.4"`
	// Stopped counts those whose cost reached their budget.
	Stopped    int64 `json:"stopped"`
	NextOffset *int  `json:"next_offset"`
}

type RunListQuery struct {
	OrganizationID int64
	Start, End     time.Time
	Limit, Offset  int
}

func (r Run) Reached(cost decimal.Decimal) bool {
	return r.BudgetUSD != nil && cost.GreaterThanOrEqual(*r.BudgetUSD)
}

type RunRepository interface {
	LookupRun(context.Context, Actor, string) (Run, error)
	BeginRun(context.Context, Actor, RunInput) (Run, error)
	ReadRun(context.Context, Actor, string) (RunReport, error)
	EndRun(context.Context, Actor, string, string) (RunReport, error)
	ReconcileOutcomes(context.Context, int) error
	RunCost(context.Context, Run) (decimal.Decimal, error)
	ListRuns(context.Context, RunListQuery) (RunList, error)
}

var maxRunBudget = decimal.New(1, 6)

func (s *Service) BeginRun(ctx context.Context, a Actor, in RunInput) (Run, error) {
	in.ExternalID = strings.TrimSpace(in.ExternalID)
	in.Workload = strings.TrimSpace(in.Workload)
	in.Acceptance = strings.TrimSpace(in.Acceptance)
	if a.OrganizationID <= 0 || (a.APIKeyID == "" && a.UserID <= 0) || len(in.ExternalID) == 0 || len(in.ExternalID) > 256 || !workloadClassShape.MatchString(in.Workload) || len(in.Acceptance) == 0 || len(in.Acceptance) > 512 {
		return Run{}, validation(ctx, "external_id, workload and acceptance definition are required", "e040e86b-788b-4aa1-950c-68e1a31a4aca")
	}
	if in.BudgetUSD != nil && (!in.BudgetUSD.IsPositive() || in.BudgetUSD.GreaterThan(maxRunBudget) || !in.BudgetUSD.Equal(in.BudgetUSD.Round(6))) {
		return Run{}, validation(ctx, "budget_usd must be above 0, at most 1000000, with at most six decimals", "7b0f3c52-1f0e-4f57-9c0a-52b8f1f3a016")
	}
	repo, ok := s.repo.(RunRepository)
	if !ok {
		return Run{}, fmt.Errorf("workload run repository is unavailable")
	}
	return repo.BeginRun(ctx, a, in)
}
func (s *Service) ReadRun(ctx context.Context, a Actor, id string) (RunReport, error) {
	if _, err := uuid.Parse(id); err != nil {
		return RunReport{}, validation(ctx, "invalid run id", "c4342445-805b-4504-9a14-c0eb8cc53a6d")
	}
	repo, ok := s.repo.(RunRepository)
	if !ok {
		return RunReport{}, fmt.Errorf("workload run repository is unavailable")
	}
	return repo.ReadRun(ctx, a, id)
}
func (s *Service) EndRun(ctx context.Context, a Actor, id, state string) (RunReport, error) {
	if state != "completed" && state != "failed" {
		return RunReport{}, validation(ctx, "state must be completed or failed", "73d08323-ac40-40a4-af9a-209fd36c1eeb")
	}
	if _, err := uuid.Parse(id); err != nil {
		return RunReport{}, validation(ctx, "invalid run id", "b56a4182-433a-4b51-9121-c6d013c324e2")
	}
	repo, ok := s.repo.(RunRepository)
	if !ok {
		return RunReport{}, fmt.Errorf("workload run repository is unavailable")
	}
	return repo.EndRun(ctx, a, id, state)
}

func (s *Service) Reconcile(ctx context.Context) error {
	repo, ok := s.repo.(RunRepository)
	if !ok {
		return fmt.Errorf("workload run repository is unavailable")
	}
	return repo.ReconcileOutcomes(ctx, 100)
}

// Quantities are normalized metering evidence. Original provider payloads are not retained.
// Reasoning tokens are a subset of output and are not added to totals.
type RunExecution struct {
	ExecutionID         string          `json:"execution_id"`
	Model               string          `json:"model"`
	Provider            string          `json:"provider"`
	PromptTokens        int64           `json:"input_tokens"`
	CompletionTokens    int64           `json:"output_tokens"`
	CacheReadTokens     int64           `json:"cache_read_tokens"`
	CacheCreationTokens int64           `json:"cache_creation_tokens"`
	UsageReported       *bool           `json:"usage_reported"`
	CostBasis           string          `json:"cost_basis"`
	EstimatedCostUSD    decimal.Decimal `json:"cost_usd"`
	PricingVersion      *string         `json:"pricing_version"`
	DurationMS          *int64          `json:"duration_ms"`
	CreatedAt           time.Time       `json:"created_at"`
}
type ProviderChild struct {
	ExecutionID    string           `json:"execution_id"`
	ChildSeq       int              `json:"child_seq"`
	ProviderKey    string           `json:"provider"`
	ProviderModel  string           `json:"model"`
	EvidenceKind   string           `json:"evidence_kind"`
	Outcome        string           `json:"outcome"`
	Billable       bool             `json:"billable"`
	RatedActual    *decimal.Decimal `json:"rated_actual"`
	PricingVersion string           `json:"pricing_version"`
}

func (s *Service) RunForAdmission(ctx context.Context, a Actor, id string) (Run, error) {
	if _, err := uuid.Parse(id); err != nil {
		return Run{}, validation(ctx, "invalid run id", "ab2e2e2b-4917-46ba-b28d-34fc6722789a")
	}
	repo, ok := s.repo.(RunRepository)
	if !ok {
		return Run{}, fmt.Errorf("workload run repository is unavailable")
	}
	return repo.LookupRun(ctx, a, id)
}

func (s *Service) RunBudgetReached(ctx context.Context, run Run) (bool, error) {
	if run.BudgetUSD == nil {
		return false, nil
	}
	repo, ok := s.repo.(RunRepository)
	if !ok {
		return false, fmt.Errorf("workload run repository is unavailable")
	}
	cost, err := repo.RunCost(ctx, run)
	return err == nil && run.Reached(cost), err
}

const MaxRunListSpan = 92 * 24 * time.Hour

func (s *Service) ListRuns(ctx context.Context, q RunListQuery) (RunList, error) {
	if q.OrganizationID <= 0 || !q.End.After(q.Start) || q.End.Sub(q.Start) > MaxRunListSpan+24*time.Hour {
		return RunList{}, validation(ctx, "the period must end after it starts and cover at most 92 days", "0a4f7a0e-3a1d-4c1b-8f53-7f6b2f0f7016")
	}
	repo, ok := s.repo.(RunRepository)
	if !ok {
		return RunList{}, fmt.Errorf("workload run repository is unavailable")
	}
	return repo.ListRuns(ctx, q)
}
