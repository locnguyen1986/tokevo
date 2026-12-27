package projectcost

import (
	"context"
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/usage/usagereport"
)

type CellScope string

const (
	CellProject    CellScope = "project"
	CellUnassigned CellScope = "unassigned"
	CellTotal      CellScope = "total"
)

type Cell struct {
	Scope       CellScope
	ProjectID   string
	Current     bool
	Model       string
	Requests    int64
	CostUSD     decimal.Decimal
	OwnRequests int64
	OwnCostUSD  decimal.Decimal
}

type TeamCell struct {
	TeamID   uint
	Name     string
	Current  bool
	Requests int64
	CostUSD  decimal.Decimal
}

type Outcomes struct {
	// MergedPullRequests leaves out what was rejected, reverted or is not decided yet.
	MergedPullRequests int64 `json:"merged_pull_requests"`
	ClosedTickets      int64 `json:"closed_tickets"`
	// CostPerPullRequest is what the project spent on pull requests, rejected and reverted ones included, ÷ merged_pull_requests. Null without one.
	CostPerPullRequest *decimal.Decimal `json:"cost_per_pull_request" swaggertype:"string" example:"4.1"`
	CostPerTicket      *decimal.Decimal `json:"cost_per_ticket" swaggertype:"string" example:"1.25"`
}

type OutcomeCell struct {
	ProjectID string
	Ticket    bool
	Results   int64
	CostUSD   decimal.Decimal
}

func costPer(cost decimal.Decimal, results int64) *decimal.Decimal {
	if results == 0 {
		return nil
	}
	per := cost.Div(decimal.NewFromInt(results)).Round(6)
	return &per
}

func outcomesOf(cells []OutcomeCell) map[string]Outcomes {
	out := map[string]Outcomes{}
	for _, c := range cells {
		o := out[c.ProjectID]
		if c.Ticket {
			o.ClosedTickets, o.CostPerTicket = c.Results, costPer(c.CostUSD, c.Results)
		} else {
			o.MergedPullRequests, o.CostPerPullRequest = c.Results, costPer(c.CostUSD, c.Results)
		}
		out[c.ProjectID] = o
	}
	return out
}

type Figures struct {
	CostUSD          decimal.Decimal `json:"cost_usd" swaggertype:"string" example:"184.22"`
	Requests         int64           `json:"requests"`
	PreviousCostUSD  decimal.Decimal `json:"previous_cost_usd" swaggertype:"string" example:"120.5"`
	PreviousRequests int64           `json:"previous_requests"`
}

func (f *Figures) add(current bool, requests int64, cost decimal.Decimal) {
	if current {
		f.Requests += requests
		f.CostUSD = f.CostUSD.Add(cost)
		return
	}
	f.PreviousRequests += requests
	f.PreviousCostUSD = f.PreviousCostUSD.Add(cost)
}

type BudgetState string

const (
	BudgetNone  BudgetState = "none"
	BudgetUnder BudgetState = "under"
	BudgetNear  BudgetState = "near"
	BudgetOver  BudgetState = "over"
)

var nearBudget = decimal.New(8, -1)

func budgetState(budget *decimal.Decimal, spent decimal.Decimal) BudgetState {
	switch {
	case budget == nil:
		return BudgetNone
	case spent.GreaterThan(*budget):
		return BudgetOver
	case spent.GreaterThanOrEqual(budget.Mul(nearBudget)):
		return BudgetNear
	}
	return BudgetUnder
}

type ProjectCost struct {
	Project Project `json:"project"`
	Figures
	// MonthCostUSD is the cost of this calendar month so far, in UTC.
	MonthCostUSD decimal.Decimal `json:"month_cost_usd" swaggertype:"string" example:"310.75"`
	// BudgetState compares the month so far with the monthly budget: `none`, `under`, `near` (from 80%) or `over`.
	BudgetState BudgetState `json:"budget_state" example:"near"`
	Outcomes    Outcomes    `json:"outcomes"`
}

type Costs struct {
	Start         time.Time `json:"start"`
	End           time.Time `json:"end"`
	PreviousStart time.Time `json:"previous_start"`
	// Total counts every request once, also when it belongs to two projects.
	Total      Figures       `json:"total"`
	Unassigned Figures       `json:"unassigned"`
	Projects   []ProjectCost `json:"projects"`
}

type tally struct {
	total      Figures
	unassigned Figures
	models     map[string]map[string]*Figures
	projects   map[string]*Figures
	totals     map[string]*Figures
	own        map[string]*Figures
}

func figuresOf[K comparable](in map[K]*Figures, key K) *Figures {
	if in[key] == nil {
		in[key] = &Figures{}
	}
	return in[key]
}

func tallyOf(cells []Cell) tally {
	t := tally{models: map[string]map[string]*Figures{}, projects: map[string]*Figures{}, totals: map[string]*Figures{}, own: map[string]*Figures{}}
	for _, c := range cells {
		model := usagereport.PublicModelName(c.Model)
		switch c.Scope {
		case CellTotal:
			t.total.add(c.Current, c.Requests, c.CostUSD)
			figuresOf(t.totals, model).add(c.Current, c.Requests, c.CostUSD)
		case CellUnassigned:
			t.unassigned.add(c.Current, c.Requests, c.CostUSD)
		case CellProject:
			figuresOf(t.projects, c.ProjectID).add(c.Current, c.Requests, c.CostUSD)
			figuresOf(t.own, c.ProjectID).add(c.Current, c.OwnRequests, c.OwnCostUSD)
			if t.models[c.ProjectID] == nil {
				t.models[c.ProjectID] = map[string]*Figures{}
			}
			figuresOf(t.models[c.ProjectID], model).add(c.Current, c.Requests, c.CostUSD)
		}
	}
	return t
}

func (t tally) of(id string) Figures {
	if f := t.projects[id]; f != nil {
		return *f
	}
	return Figures{}
}

func checkWindow(start, end time.Time) error {
	switch {
	case !end.After(start):
		return invalid("the window must end after it starts")
	case end.Sub(start) > MaxWindow:
		return invalid("cost by project is read per request, for windows up to %d days", int(MaxWindow.Hours()/24))
	}
	return nil
}

func monthOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func (s *Service) monthCosts(ctx context.Context, orgID uint, all []Project, end time.Time) (map[string]*Figures, error) {
	budgeted := false
	for _, p := range all {
		budgeted = budgeted || (p.MonthlyBudgetUSD != nil && p.ArchivedAt == nil)
	}
	start := monthOf(end.Add(-time.Microsecond))
	if !budgeted {
		return map[string]*Figures{}, nil
	}
	cells, err := s.repo.Cells(ctx, orgID, start, start, end, "")
	if err != nil {
		return nil, err
	}
	return tallyOf(cells).projects, nil
}

func (s *Service) Costs(ctx context.Context, orgID uint, start, end time.Time) (*Costs, error) {
	if err := checkWindow(start, end); err != nil {
		return nil, err
	}
	all, err := s.repo.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	previous := start.Add(-end.Sub(start))
	cells, err := s.repo.Cells(ctx, orgID, previous, start, end, "")
	if err != nil {
		return nil, err
	}
	month, err := s.monthCosts(ctx, orgID, all, s.now().UTC())
	if err != nil {
		return nil, err
	}
	cellsOfOutcomes, err := s.repo.Outcomes(ctx, orgID, start, end)
	if err != nil {
		return nil, err
	}
	outcomes := outcomesOf(cellsOfOutcomes)
	t := tallyOf(cells)
	out := &Costs{Start: start.UTC(), End: end.UTC(), PreviousStart: previous.UTC(), Total: t.total, Unassigned: t.unassigned, Projects: []ProjectCost{}}
	for _, p := range all {
		figures := t.of(p.ID)
		if p.ArchivedAt != nil && figures.Requests == 0 {
			continue
		}
		row := ProjectCost{Project: p, Figures: figures, BudgetState: BudgetNone, Outcomes: outcomes[p.ID]}
		if p.ArchivedAt == nil && p.MonthlyBudgetUSD != nil {
			row.MonthCostUSD = figuresOf(month, p.ID).CostUSD
			row.BudgetState = budgetState(p.MonthlyBudgetUSD, row.MonthCostUSD)
		}
		out.Projects = append(out.Projects, row)
	}
	sort.SliceStable(out.Projects, func(i, j int) bool { return out.Projects[i].CostUSD.GreaterThan(out.Projects[j].CostUSD) })
	return out, nil
}

type BreakdownRow struct {
	Name string `json:"name" example:"Platform team"`
	Figures
}

type Breakdown struct {
	Project Project        `json:"project"`
	Total   Figures        `json:"total"`
	Teams   []BreakdownRow `json:"teams"`
	Models  []BreakdownRow `json:"models"`
}

func (s *Service) Breakdown(ctx context.Context, orgID uint, id string, start, end time.Time) (*Breakdown, error) {
	if err := checkWindow(start, end); err != nil {
		return nil, err
	}
	all, err := s.repo.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	var project *Project
	for i := range all {
		if all[i].ID == id {
			project = &all[i]
		}
	}
	if project == nil {
		return nil, ErrNotFound
	}
	previous := start.Add(-end.Sub(start))
	cells, err := s.repo.Cells(ctx, orgID, previous, start, end, "")
	if err != nil {
		return nil, err
	}
	teams, err := s.repo.Teams(ctx, orgID, id, previous, start, end)
	if err != nil {
		return nil, err
	}
	t := tallyOf(cells)
	byTeam, names := map[uint]*Figures{}, map[uint]string{}
	for _, c := range teams {
		names[c.TeamID] = c.Name
		figuresOf(byTeam, c.TeamID).add(c.Current, c.Requests, c.CostUSD)
	}
	out := &Breakdown{Project: *project, Total: t.of(id), Teams: []BreakdownRow{}, Models: []BreakdownRow{}}
	for team, f := range byTeam {
		out.Teams = append(out.Teams, BreakdownRow{Name: names[team], Figures: *f})
	}
	for model, f := range t.models[id] {
		out.Models = append(out.Models, BreakdownRow{Name: model, Figures: *f})
	}
	byCost(out.Teams)
	byCost(out.Models)
	return out, nil
}

func byCost(rows []BreakdownRow) {
	sort.Slice(rows, func(i, j int) bool {
		if c := rows[i].CostUSD.Cmp(rows[j].CostUSD); c != 0 {
			return c > 0
		}
		return rows[i].Name < rows[j].Name
	})
}

type MemberProject struct {
	ID          string           `json:"id" example:"prj_3f0c8f0e5f6b4b0f"`
	Name        string           `json:"name" example:"Web shop"`
	CostUSD     *decimal.Decimal `json:"cost_usd,omitempty" swaggertype:"string" example:"184.22"`
	Requests    *int64           `json:"requests,omitempty"`
	OwnCostUSD  decimal.Decimal  `json:"own_cost_usd" swaggertype:"string" example:"20.4"`
	OwnRequests int64            `json:"own_requests"`
}

type MemberProjects struct {
	Start    time.Time       `json:"start"`
	End      time.Time       `json:"end"`
	Projects []MemberProject `json:"projects"`
}

func (s *Service) Mine(ctx context.Context, orgID uint, userID string, start, end time.Time, totals bool) (*MemberProjects, error) {
	if err := checkWindow(start, end); err != nil {
		return nil, err
	}
	all, err := s.repo.List(ctx, orgID)
	if err != nil {
		return nil, err
	}
	cells, err := s.repo.Cells(ctx, orgID, start, start, end, userID)
	if err != nil {
		return nil, err
	}
	t := tallyOf(cells)
	out := &MemberProjects{Start: start.UTC(), End: end.UTC(), Projects: []MemberProject{}}
	for _, p := range all {
		own := t.own[p.ID]
		if own == nil || own.Requests == 0 {
			continue
		}
		mine := MemberProject{ID: p.ID, Name: p.Name, OwnCostUSD: own.CostUSD, OwnRequests: own.Requests}
		if totals {
			whole := t.of(p.ID)
			mine.CostUSD, mine.Requests = &whole.CostUSD, &whole.Requests
		}
		out.Projects = append(out.Projects, mine)
	}
	sort.SliceStable(out.Projects, func(i, j int) bool { return out.Projects[i].OwnCostUSD.GreaterThan(out.Projects[j].OwnCostUSD) })
	return out, nil
}
