package projectcost

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func usd(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func budget(s string) *decimal.Decimal {
	d := usd(s)
	return &d
}

type fakeRepo struct {
	Repository
	all   []Project
	cells func(from, middle, to time.Time) []Cell
	saved Draft
}

func (f *fakeRepo) List(context.Context, uint) ([]Project, error) { return f.all, nil }
func (f *fakeRepo) Create(_ context.Context, _ uint, id string, d Draft) (*Project, error) {
	f.saved = d
	return &Project{ID: id}, nil
}
func (f *fakeRepo) Cells(_ context.Context, _ uint, from, middle, to time.Time, _ string) ([]Cell, error) {
	return f.cells(from, middle, to), nil
}
func (f *fakeRepo) Outcomes(context.Context, uint, time.Time, time.Time) ([]OutcomeCell, error) {
	return []OutcomeCell{{ProjectID: "web", Results: 3, CostUSD: usd("12")}, {ProjectID: "web", Ticket: true, CostUSD: usd("5")}}, nil
}

func TestADraftIsCheckedAndNormalized(t *testing.T) {
	repo := &fakeRepo{}
	saved, err := NewService(repo).Create(context.Background(), 1, Draft{Name: " Web shop ", MonthlyBudgetUSD: budget("500.50"), Sources: []Source{
		{Kind: SourceTag, Value: " Repo:Acme/Web ", Label: "ignored"}, {Kind: SourceTag, Value: "repo:acme/web"},
		{Kind: SourceAPIKey, Value: "6F1C2A7E-0D4B-4E8A-9B2C-3F5D6E7A8B9C", Label: "ci"},
	}})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(saved.ID, "prj_"))
	require.Equal(t, "Web shop", repo.saved.Name)
	require.Equal(t, []Source{{Kind: SourceTag, Value: "repo:acme/web"}, {Kind: SourceAPIKey, Value: "6f1c2a7e-0d4b-4e8a-9b2c-3f5d6e7a8b9c", Label: "ci"}}, repo.saved.Sources)

	for name, draft := range map[string]Draft{
		"no name":            {Name: "  "},
		"long name":          {Name: strings.Repeat("a", 81)},
		"two lines":          {Name: "a\nb"},
		"zero budget":        {Name: "a", MonthlyBudgetUSD: budget("0")},
		"negative budget":    {Name: "a", MonthlyBudgetUSD: budget("-1")},
		"fraction of a cent": {Name: "a", MonthlyBudgetUSD: budget("1.001")},
		"huge budget":        {Name: "a", MonthlyBudgetUSD: budget("1000000001")},
		"bad tag":            {Name: "a", Sources: []Source{{Kind: SourceTag, Value: "two words"}}},
		"bad key":            {Name: "a", Sources: []Source{{Kind: SourceAPIKey, Value: "sk_live"}}},
		"bad kind":           {Name: "a", Sources: []Source{{Kind: "person", Value: "1"}}},
		"too many sources":   {Name: "a", Sources: make([]Source, MaxSources+1)},
	} {
		_, err := NewService(repo).Create(context.Background(), 1, draft)
		require.ErrorIs(t, err, ErrInvalid, name)
	}
}

func TestCostsKeepTheTotalOfTheOrganization(t *testing.T) {
	archived := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	repo := &fakeRepo{all: []Project{
		{ID: "web", MonthlyBudgetUSD: budget("10")}, {ID: "api", MonthlyBudgetUSD: budget("100")}, {ID: "idle"},
		{ID: "old", ArchivedAt: &archived}, {ID: "old-with-cost", ArchivedAt: &archived, MonthlyBudgetUSD: budget("1")},
	}}
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	repo.cells = func(from, middle, to time.Time) []Cell {
		if from.Equal(middle) {
			require.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), from)
			require.Equal(t, now, to)
			return []Cell{{Scope: CellProject, ProjectID: "web", Current: true, Requests: 1, CostUSD: usd("8")}, {Scope: CellProject, ProjectID: "api", Current: true, Requests: 1, CostUSD: usd("100.01")}}
		}
		return []Cell{
			{Scope: CellProject, ProjectID: "web", Current: true, Model: "a", Requests: 2, CostUSD: usd("4")},
			{Scope: CellProject, ProjectID: "web", Current: false, Model: "a", Requests: 1, CostUSD: usd("1")},
			{Scope: CellProject, ProjectID: "api", Current: true, Model: "a", Requests: 2, CostUSD: usd("4.5")},
			{Scope: CellProject, ProjectID: "old-with-cost", Current: true, Model: "a", Requests: 1, CostUSD: usd("0.1")},
			{Scope: CellUnassigned, Current: true, Model: "a", Requests: 1, CostUSD: usd("2")},
			{Scope: CellTotal, Current: true, Model: "a", Requests: 4, CostUSD: usd("7")},
			{Scope: CellTotal, Current: false, Model: "a", Requests: 1, CostUSD: usd("1")},
		}
	}
	s := NewService(repo).WithClock(func() time.Time { return now })
	start, end := now.AddDate(0, 0, -7), now
	costs, err := s.Costs(context.Background(), 1, start, end)
	require.NoError(t, err)
	require.Equal(t, now.AddDate(0, 0, -14), costs.PreviousStart)
	require.Equal(t, "7", costs.Total.CostUSD.String())
	require.Equal(t, "2", costs.Unassigned.CostUSD.String())
	ids, states := []string{}, map[string]BudgetState{}
	for _, p := range costs.Projects {
		ids = append(ids, p.Project.ID)
		states[p.Project.ID] = p.BudgetState
	}
	require.Equal(t, []string{"api", "web", "old-with-cost", "idle"}, ids)
	require.Equal(t, map[string]BudgetState{"api": BudgetOver, "web": BudgetNear, "old-with-cost": BudgetNone, "idle": BudgetNone}, states)
	require.EqualValues(t, 3, costs.Projects[1].Outcomes.MergedPullRequests)
	require.Equal(t, "4", costs.Projects[1].Outcomes.CostPerPullRequest.String())
	require.Nil(t, costs.Projects[1].Outcomes.CostPerTicket, "money spent and no ticket closed is no cost per ticket")
	require.Equal(t, "1", costs.Projects[1].PreviousCostUSD.String())

	for _, bad := range []time.Time{end, end.AddDate(0, 0, -93)} {
		_, err = s.Costs(context.Background(), 1, bad, end)
		require.ErrorIs(t, err, ErrInvalid)
	}
}

func TestAChangeIsSplitIntoRequestsModelsAndTheRest(t *testing.T) {
	models := map[string]*Figures{
		"small": {PreviousRequests: 10, PreviousCostUSD: usd("10"), Requests: 10, CostUSD: usd("10")},
		"large": {PreviousRequests: 0, Requests: 10, CostUSD: usd("50")},
	}
	total := Figures{PreviousRequests: 10, PreviousCostUSD: usd("10"), Requests: 20, CostUSD: usd("60")}
	e := explain(total, models)
	require.Equal(t, []string{"10", "40", "0"}, []string{e.RequestsUSD.String(), e.ModelsUSD.String(), e.OtherUSD.String()})

	models = map[string]*Figures{"small": {PreviousRequests: 3, PreviousCostUSD: usd("1"), Requests: 7, CostUSD: usd("5")}}
	total = *models["small"]
	e = explain(total, models)
	require.Equal(t, "0", e.ModelsUSD.String(), "one model has no mix")
	require.Equal(t, "4", e.RequestsUSD.Add(e.ModelsUSD).Add(e.OtherUSD).String(), "the parts add up to the change")

	require.Nil(t, explain(Figures{Requests: 1, CostUSD: usd("1")}, nil), "nothing to compare with")
}

func TestTheWeekIsTheLastCompleteOne(t *testing.T) {
	repo := &fakeRepo{all: []Project{{ID: "up", Name: "Up", MonthlyBudgetUSD: budget("5")}, {ID: "down", Name: "Down", MonthlyBudgetUSD: budget("500")}, {ID: "same", Name: "Same"}}}
	monday := time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)
	repo.cells = func(from, middle, to time.Time) []Cell {
		require.Equal(t, monday.AddDate(0, 0, 7), to)
		if from.Equal(middle) {
			require.Equal(t, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), from, "the month in which the week ends")
			return []Cell{{Scope: CellProject, ProjectID: "up", Current: true, Requests: 1, CostUSD: usd("6")}}
		}
		require.Equal(t, monday, middle)
		require.Equal(t, monday.AddDate(0, 0, -7), from)
		return []Cell{
			{Scope: CellProject, ProjectID: "up", Current: true, Model: "a", Requests: 2, CostUSD: usd("6")},
			{Scope: CellProject, ProjectID: "up", Model: "a", Requests: 1, CostUSD: usd("3")},
			{Scope: CellProject, ProjectID: "down", Model: "a", Requests: 1, CostUSD: usd("4")},
			{Scope: CellTotal, Current: true, Model: "a", Requests: 2, CostUSD: usd("6")},
			{Scope: CellTotal, Model: "a", Requests: 2, CostUSD: usd("7")},
		}
	}
	for _, now := range []time.Time{time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 11, 23, 59, 0, 0, time.UTC)} {
		week, err := NewService(repo).WithClock(func() time.Time { return now }).LastWeek(context.Background(), 1)
		require.NoError(t, err)
		require.Equal(t, monday, week.Start)
		require.Equal(t, "-1", week.ChangeUSD.String())
		require.Len(t, week.Grew, 1)
		require.Equal(t, "3", week.Grew[0].Explained.RequestsUSD.String())
		require.Len(t, week.Shrank, 1)
		require.Nil(t, week.Shrank[0].Explained)
		require.Equal(t, 3, week.Projects)
		require.Len(t, week.Budgets, 1)
		require.Equal(t, BudgetOver, week.Budgets[0].State)
	}
}
