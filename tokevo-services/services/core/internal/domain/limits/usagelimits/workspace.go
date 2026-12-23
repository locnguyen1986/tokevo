package usagelimits

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type BudgetTarget struct {
	ScopeKind ScopeKind `json:"scope_kind"`
	ID        uint      `json:"id"`
	Name      string    `json:"name"`
}
type BudgetWorkspace struct {
	OrganizationID uint           `json:"organization_id"`
	BudgetTimeZone string         `json:"budget_time_zone"`
	Policies       []Policy       `json:"policies"`
	Targets        []BudgetTarget `json:"targets"`
	Windows        []Window       `json:"windows"`
	Periods        []PeriodStatus `json:"periods"`
	Inherited      []Policy       `json:"inherited"`
}

type PeriodStatus struct {
	PolicyID       int64            `json:"policy_id"`
	SubjectKey     string           `json:"subject_key"`
	WindowID       int64            `json:"window_id"`
	PeriodStart    time.Time        `json:"period_start"`
	PeriodEnd      time.Time        `json:"period_end"`
	Used           Amount           `json:"used"`
	Reserved       Amount           `json:"reserved"`
	NextReleaseUSD *decimal.Decimal `json:"next_release_usd,omitempty"`
	ExtraUSD       decimal.Decimal  `json:"extra_usd"`
}

func SummarizePeriods(policy Policy, windows []Window, now time.Time) []PeriodStatus {
	bySubject := map[string][]Window{}
	var order []string
	for _, w := range windows {
		if w.PolicyID != policy.ID || w.Status != "active" {
			continue
		}
		if _, seen := bySubject[w.SubjectKey]; !seen {
			order = append(order, w.SubjectKey)
		}
		bySubject[w.SubjectKey] = append(bySubject[w.SubjectKey], w)
	}
	out := make([]PeriodStatus, 0, len(order))
	for _, subject := range order {
		ws := bySubject[subject]
		if NormalizedWindowKind(policy.WindowKind) == WindowRolling {
			summary := SummarizeRolling(policy, ws, now)
			newest := int64(0)
			var newestStart time.Time
			for _, w := range ws {
				if !w.WindowStart.Before(summary.PeriodStart) && (newest == 0 || w.WindowStart.After(newestStart)) {
					newest, newestStart = w.ID, w.WindowStart
				}
			}
			if newest == 0 {
				continue
			}
			out = append(out, PeriodStatus{PolicyID: policy.ID, SubjectKey: subject, WindowID: newest,
				PeriodStart: summary.PeriodStart, PeriodEnd: summary.PeriodEnd,
				Used: summary.Used, Reserved: summary.Reserved, NextReleaseUSD: summary.NextReleaseUSD})
			continue
		}
		for _, w := range ws {
			if w.WindowStart.After(now) || !w.WindowEnd.After(now) {
				continue
			}
			out = append(out, PeriodStatus{PolicyID: policy.ID, SubjectKey: subject, WindowID: w.ID,
				PeriodStart: w.WindowStart, PeriodEnd: w.WindowEnd, ExtraUSD: w.ExtraCostUSD,
				Used:     Amount{Requests: w.UsedRequests, TotalTokens: w.UsedTotalTokens, CostUSD: w.UsedCostUSD},
				Reserved: Amount{Requests: w.ReservedRequests, TotalTokens: w.ReservedTotalTokens, CostUSD: w.ReservedCostUSD}})
			break
		}
	}
	return heaviestTagPeriods(policy, out)
}

const MaxTagPeriods = 100

func heaviestTagPeriods(policy Policy, periods []PeriodStatus) []PeriodStatus {
	if policy.Allocation != AllocationPerTag || len(periods) <= MaxTagPeriods {
		return periods
	}
	sort.SliceStable(periods, func(i, j int) bool {
		a, b := periods[i], periods[j]
		costA, costB := a.Used.CostUSD.Add(a.Reserved.CostUSD), b.Used.CostUSD.Add(b.Reserved.CostUSD)
		if !costA.Equal(costB) {
			return costA.GreaterThan(costB)
		}
		return a.Used.Requests+a.Reserved.Requests > b.Used.Requests+b.Reserved.Requests
	})
	return periods[:MaxTagPeriods]
}

func (s *Service) BudgetWorkspace(ctx context.Context, orgID uint) (*BudgetWorkspace, error) {
	if orgID == 0 {
		return nil, NewValidationError("organization is required")
	}
	return s.repo.BudgetWorkspace(ctx, orgID, time.Now())
}

func (s *Service) SetBudgetTimeZone(ctx context.Context, orgID uint, zone string) (string, error) {
	if orgID == 0 {
		return "", NewValidationError("organization is required")
	}
	zone = strings.TrimSpace(zone)
	if zone == "" {
		zone = DefaultTimeZone
	}
	if err := ValidateTimeZone(zone); err != nil {
		return "", err
	}
	return zone, s.repo.SetBudgetTimeZone(ctx, orgID, zone)
}
