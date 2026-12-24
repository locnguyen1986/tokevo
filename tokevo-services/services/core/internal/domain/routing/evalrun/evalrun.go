package evalrun

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
)

const (
	MaxCases      = 500
	MaxCandidates = 8
	MaxReason     = 300
	maxName       = 120
	maxCaseID     = 80
	maxModel      = 200
	maxDuration   = 24 * 60 * 60 * 1000
)

const (
	StatusPass  = "pass"
	StatusFail  = "fail"
	StatusError = "error"
)

// Candidate is one model, or one router, that answered every case.
type Candidate struct {
	Model string `json:"model" example:"tokevo/auto"`
	// Draft says the model was chosen by a routing policy that was not saved.
	Draft    bool `json:"draft,omitempty"`
	Passed   int  `json:"passed"`
	Failed   int  `json:"failed"`
	Errors   int  `json:"errors"`
	Unpriced int  `json:"unpriced"`
	// CostUSD is what the answers cost; answers without a known cost are counted in unpriced.
	CostUSD   decimal.Decimal `json:"cost_usd" swaggertype:"string" example:"0.0412"`
	MedianMS  int64           `json:"median_ms"`
	durations []int64
}

// Outcome is how one candidate did on one case.
type Outcome struct {
	Status string `json:"status" enums:"pass,fail,error"`
	// Model is the model that served, when a router chose it.
	Model      string           `json:"model,omitempty"`
	CostUSD    *decimal.Decimal `json:"cost_usd,omitempty" swaggertype:"string"`
	DurationMS int64            `json:"duration_ms"`
	Reason     string           `json:"reason,omitempty"`
}

// CaseResult is one case with an outcome for every candidate, in their order.
type CaseResult struct {
	Case string `json:"case" example:"refund-policy"`
	// Tier and Task are what the router's classifier said about the case.
	Tier     string    `json:"tier,omitempty" example:"fast"`
	Task     string    `json:"task,omitempty" example:"writing"`
	Outcomes []Outcome `json:"outcomes"`
}

// Run is one evaluation of a test set.
type Run struct {
	ID   string `json:"id" example:"evl_9f2c"`
	Name string `json:"name" example:"support-answers"`
	// SetDigest identifies the content of the test set: runs with the same digest can be compared.
	SetDigest string `json:"set_digest"`
	// PolicyVersion is the version of the platform routing policy at the time.
	PolicyVersion *int             `json:"policy_version,omitempty"`
	JudgeModel    string           `json:"judge_model,omitempty"`
	JudgeCostUSD  *decimal.Decimal `json:"judge_cost_usd,omitempty" swaggertype:"string"`
	Cases         int              `json:"cases"`
	Candidates    []Candidate      `json:"candidates"`
	Results       []CaseResult     `json:"results,omitempty"`
	CreatedBy     *uint            `json:"created_by,omitempty"`
	CreatedAt     time.Time        `json:"created_at"`
}

type Repository interface {
	Create(ctx context.Context, run *Run) error
	List(ctx context.Context, name string, limit int) ([]Run, error)
	Get(ctx context.Context, id string) (*Run, error)
	Delete(ctx context.Context, id string) (bool, error)
}

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func text(what, s string, limit int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > limit {
		return "", fmt.Errorf("%s must be 1 to %d characters", what, limit)
	}
	return s, nil
}

func (r *Run) Prepare() error {
	var err error
	if r.Name, err = text("name", r.Name, maxName); err != nil {
		return err
	}
	if !digestPattern.MatchString(r.SetDigest) {
		return fmt.Errorf("set_digest must be a SHA-256 in lower-case hex")
	}
	if len(r.JudgeModel) > maxModel {
		return fmt.Errorf("judge_model must be at most %d characters", maxModel)
	}
	if r.JudgeCostUSD != nil && r.JudgeCostUSD.IsNegative() {
		return fmt.Errorf("judge_cost_usd cannot be negative")
	}
	if len(r.Candidates) == 0 || len(r.Candidates) > MaxCandidates {
		return fmt.Errorf("a run has 1 to %d candidates", MaxCandidates)
	}
	if len(r.Results) == 0 || len(r.Results) > MaxCases {
		return fmt.Errorf("a run has 1 to %d cases", MaxCases)
	}
	for i := range r.Candidates {
		c := &r.Candidates[i]
		if c.Model, err = text("a candidate's model", c.Model, maxModel); err != nil {
			return err
		}
		*c = Candidate{Model: c.Model, Draft: c.Draft}
	}
	seen := map[string]bool{}
	for i := range r.Results {
		res := &r.Results[i]
		if res.Case, err = text("a case's id", res.Case, maxCaseID); err != nil {
			return err
		}
		if seen[res.Case] {
			return fmt.Errorf("case %q is there twice", res.Case)
		}
		seen[res.Case] = true
		if len(res.Tier) > maxCaseID || len(res.Task) > maxCaseID {
			return fmt.Errorf("case %q: tier and task are at most %d characters", res.Case, maxCaseID)
		}
		if len(res.Outcomes) != len(r.Candidates) {
			return fmt.Errorf("case %q needs one outcome for each candidate", res.Case)
		}
		for j := range res.Outcomes {
			if err := r.Candidates[j].add(&res.Outcomes[j]); err != nil {
				return fmt.Errorf("case %q: %w", res.Case, err)
			}
		}
	}
	for i := range r.Candidates {
		c := &r.Candidates[i]
		slices.Sort(c.durations)
		if n := len(c.durations); n > 0 {
			c.MedianMS = c.durations[n/2]
		}
	}
	r.Cases = len(r.Results)
	return nil
}

func (c *Candidate) add(o *Outcome) error {
	switch o.Status {
	case StatusPass:
		c.Passed++
	case StatusFail:
		c.Failed++
	case StatusError:
		c.Errors++
	default:
		return fmt.Errorf("status must be pass, fail or error")
	}
	if o.DurationMS < 0 || o.DurationMS > maxDuration || len(o.Model) > maxModel {
		return fmt.Errorf("duration_ms or model is out of range")
	}
	if runes := []rune(o.Reason); len(runes) > MaxReason {
		o.Reason = string(runes[:MaxReason])
	}
	switch {
	case o.CostUSD != nil && o.CostUSD.IsNegative():
		return fmt.Errorf("cost_usd cannot be negative")
	case o.CostUSD != nil:
		c.CostUSD = c.CostUSD.Add(*o.CostUSD)
	case o.Status != StatusError:
		c.Unpriced++
	}
	if o.Status != StatusError {
		c.durations = append(c.durations, o.DurationMS)
	}
	return nil
}
