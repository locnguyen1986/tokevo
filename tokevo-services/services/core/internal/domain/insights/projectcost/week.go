package projectcost

import (
	"context"
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/usage/usagereport"
)

const maxMovers = 5

type Explanation struct {
	// RequestsUSD is the change from sending more or fewer requests.
	RequestsUSD decimal.Decimal `json:"requests_usd" swaggertype:"string" example:"40"`
	// ModelsUSD is the change from using dearer or cheaper models.
	ModelsUSD decimal.Decimal `json:"models_usd" swaggertype:"string" example:"20"`
	// OtherUSD is the rest: longer or shorter requests, cache use and prices.
	OtherUSD decimal.Decimal `json:"other_usd" swaggertype:"string" example:"3.72"`
}

type Change struct {
	ID   string `json:"id" example:"prj_3f0c8f0e5f6b4b0f"`
	Name string `json:"name" example:"Web shop"`
	Figures
	ChangeUSD decimal.Decimal `json:"change_usd" swaggertype:"string" example:"63.72"`
	// Explained is null when there is nothing in one of the two weeks to compare with.
	Explained *Explanation `json:"explained"`
}

type BudgetStatus struct {
	ID               string          `json:"id" example:"prj_3f0c8f0e5f6b4b0f"`
	Name             string          `json:"name" example:"Web shop"`
	MonthlyBudgetUSD decimal.Decimal `json:"monthly_budget_usd" swaggertype:"string" example:"500"`
	MonthCostUSD     decimal.Decimal `json:"month_cost_usd" swaggertype:"string" example:"430"`
	State            BudgetState     `json:"state" example:"near"`
}

type Week struct {
	Start      time.Time       `json:"start"`
	End        time.Time       `json:"end"`
	Total      Figures         `json:"total"`
	ChangeUSD  decimal.Decimal `json:"change_usd" swaggertype:"string" example:"63.72"`
	Explained  *Explanation    `json:"explained"`
	Unassigned Figures         `json:"unassigned"`
	Grew       []Change        `json:"grew"`
	Shrank     []Change        `json:"shrank"`
	// Budgets are the projects at 80% or more of their budget, for the calendar month in which the week ends, up to the end of the week.
	Budgets []BudgetStatus `json:"budgets"`
	// Projects is how many projects are not archived.
	Projects int `json:"projects"`
}

func explain(total Figures, models map[string]*Figures) *Explanation {
	if total.Requests == 0 || total.PreviousRequests == 0 {
		return nil
	}
	requests, before := decimal.NewFromInt(total.Requests), decimal.NewFromInt(total.PreviousRequests)
	average := total.PreviousCostUSD.Div(before)
	byRequests := requests.Sub(before).Mul(average)
	expected := decimal.Zero
	for _, m := range models {
		if m.PreviousRequests > 0 {
			expected = expected.Add(m.PreviousCostUSD.Div(decimal.NewFromInt(m.PreviousRequests)).Mul(decimal.NewFromInt(m.Requests)))
		} else {
			expected = expected.Add(m.CostUSD)
		}
	}
	byModels := expected.Sub(requests.Mul(average))
	out := &Explanation{RequestsUSD: byRequests.Round(6), ModelsUSD: byModels.Round(6)}
	out.OtherUSD = total.CostUSD.Sub(total.PreviousCostUSD).Sub(out.RequestsUSD).Sub(out.ModelsUSD)
	return out
}

func (s *Service) LastWeek(ctx context.Context, orgID uint) (*Week, error) {
	start := usagereport.LastWeek(s.now())
	end := start.AddDate(0, 0, 7)
	all, err := s.repo.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	cells, err := s.repo.Cells(ctx, orgID, start.AddDate(0, 0, -7), start, end, "")
	if err != nil {
		return nil, err
	}
	month, err := s.monthCosts(ctx, orgID, all, end)
	if err != nil {
		return nil, err
	}
	t := tallyOf(cells)
	out := &Week{Start: start, End: end, Total: t.total, ChangeUSD: t.total.CostUSD.Sub(t.total.PreviousCostUSD), Explained: explain(t.total, t.totals),
		Unassigned: t.unassigned, Grew: []Change{}, Shrank: []Change{}, Budgets: []BudgetStatus{}}
	for _, p := range all {
		f := t.of(p.ID)
		row := Change{ID: p.ID, Name: p.Name, Figures: f, ChangeUSD: f.CostUSD.Sub(f.PreviousCostUSD), Explained: explain(f, t.models[p.ID])}
		switch row.ChangeUSD.Sign() {
		case 1:
			out.Grew = append(out.Grew, row)
		case -1:
			out.Shrank = append(out.Shrank, row)
		}
		if p.ArchivedAt != nil {
			continue
		}
		out.Projects++
		if p.MonthlyBudgetUSD == nil {
			continue
		}
		spent := figuresOf(month, p.ID).CostUSD
		if state := budgetState(p.MonthlyBudgetUSD, spent); state != BudgetUnder {
			out.Budgets = append(out.Budgets, BudgetStatus{ID: p.ID, Name: p.Name, MonthlyBudgetUSD: *p.MonthlyBudgetUSD, MonthCostUSD: spent, State: state})
		}
	}
	out.Grew, out.Shrank = largest(out.Grew), largest(out.Shrank)
	sort.SliceStable(out.Budgets, func(i, j int) bool {
		a, b := out.Budgets[i], out.Budgets[j]
		return a.MonthCostUSD.Mul(b.MonthlyBudgetUSD).GreaterThan(b.MonthCostUSD.Mul(a.MonthlyBudgetUSD))
	})
	return out, nil
}

func largest(rows []Change) []Change {
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ChangeUSD.Abs().GreaterThan(rows[j].ChangeUSD.Abs()) })
	if len(rows) > maxMovers {
		return rows[:maxMovers]
	}
	return rows
}
