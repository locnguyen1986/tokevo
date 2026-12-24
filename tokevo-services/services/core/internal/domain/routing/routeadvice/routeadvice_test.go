package routeadvice

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/insights/routinginsights"
	"tokevo/core/internal/domain/routing/evalrun"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/usage/tokenusage"
)

func policy() *modelrouter.Policy {
	return &modelrouter.Policy{
		Version: 3,
		Tiers: []modelrouter.Tier{
			{Name: "fast", Models: []string{"a/small", "b/small"}, Strengths: map[string][]string{"a/small": {"coding", "math"}}},
			{Name: "strong", Models: []string{"a/large"}},
		},
		Tasks: []modelrouter.Task{{Name: "coding"}, {Name: "math"}},
	}
}

func usd(s string) *decimal.Decimal {
	d := decimal.RequireFromString(s)
	return &d
}

type answer struct {
	pass  bool
	price string
}

func run(name, tier, task string, cases int, models []string, answers func(i int) []answer) evalrun.Run {
	out := evalrun.Run{ID: name, Name: name, SetDigest: name, CreatedAt: time.Now()}
	for _, m := range models {
		out.Candidates = append(out.Candidates, evalrun.Candidate{Model: m})
	}
	for i := range cases {
		res := evalrun.CaseResult{Case: fmt.Sprint(i), Tier: tier, Task: task}
		for _, a := range answers(i) {
			status := evalrun.StatusFail
			if a.pass {
				status = evalrun.StatusPass
			}
			res.Outcomes = append(res.Outcomes, evalrun.Outcome{Status: status, CostUSD: usd(a.price)})
		}
		out.Results = append(out.Results, res)
	}
	return out
}

func kinds(found []Suggestion) []string {
	out := []string{}
	for _, s := range found {
		out = append(out, s.ID)
	}
	return out
}

func TestAModelThatPassesMoreGoesFirstForThatKind(t *testing.T) {
	p := policy()
	found := fromRuns(p, []evalrun.Run{run("set", "fast", "coding", 12, []string{"a/small", "b/small"}, func(i int) []answer {
		return []answer{{i < 3, "0.01"}, {i < 11, "0.02"}}
	})})
	if got := kinds(found); !slices.Equal(got, []string{"strength:fast:coding:b/small"}) {
		t.Fatal(got)
	}
	next := found[0].Policy
	if first(next.Tiers[0], "coding") != "b/small" || first(next.Tiers[0], "math") != "a/small" {
		t.Errorf("%v", next.Tiers[0].Strengths)
	}
	if first(p.Tiers[0], "coding") != "a/small" {
		t.Error("the stored policy was changed")
	}
}

func TestLittleOrMixedEvidenceSuggestsNothing(t *testing.T) {
	models := []string{"a/small", "b/small"}
	for name, r := range map[string]evalrun.Run{
		"few cases": run("set", "fast", "coding", 6, models, func(int) []answer { return []answer{{false, "0.02"}, {true, "0.01"}} }),
		"a draw at the same price": run("set", "fast", "coding", 40, models, func(i int) []answer {
			return []answer{{i%2 == 0, "0.01"}, {i%2 == 1, "0.01"}}
		}),
		"cheaper and worse": run("set", "fast", "coding", 40, models, func(i int) []answer { return []answer{{true, "0.02"}, {i > 2, "0.01"}} }),
		"another kind":      run("set", "fast", "poetry", 40, models, func(int) []answer { return []answer{{false, "0.02"}, {true, "0.01"}} }),
	} {
		if got := kinds(fromRuns(policy(), []evalrun.Run{r})); len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestACaseCountsOnceAcrossVersionsOfItsSet(t *testing.T) {
	one := run("set", "fast", "coding", 6, []string{"a/small", "b/small"}, func(int) []answer { return []answer{{false, "1"}, {true, "1"}} })
	if c := compare([]evalrun.Run{one, one}, "", "coding", "a/small", "b/small"); c.cases != 6 {
		t.Errorf("%d cases", c.cases)
	}
}

func TestACheaperTierIsTriedInShadow(t *testing.T) {
	p := policy()
	runs := []evalrun.Run{run("set", "strong", "math", 25, []string{"a/large", "a/small"}, func(i int) []answer {
		return []answer{{i != 0, "0.10"}, {i != 1, "0.01"}}
	})}
	found := fromRuns(p, runs)
	if got := kinds(found); !slices.Equal(got, []string{"try_cheaper:strong:math:fast"}) {
		t.Fatal(got)
	}
	rule := found[0].Policy.Rules[0]
	if rule.Mode != modelrouter.RuleShadow || rule.Use.Tier != "fast" || rule.Name != "try-math-fast" {
		t.Errorf("%+v", rule)
	}
	if again := fromRuns(found[0].Policy, runs); len(again) != 0 {
		t.Errorf("suggested twice: %v", kinds(again))
	}
	org := uint(7)
	p.OrganizationID = &org
	if got := fromRuns(p, runs); len(got) != 0 {
		t.Errorf("used the platform's tiers for an organization: %v", kinds(got))
	}
}

func TestARuleMovesByWhatItsTrafficShows(t *testing.T) {
	p := policy()
	p.Rules = []modelrouter.Rule{{Name: "cheap", Mode: modelrouter.RuleShadow}, {Name: "bad", Mode: modelrouter.RuleCanary, Percent: 10}}
	tried := func(n int64, spend, cost string) routinginsights.RuleRow {
		return routinginsights.RuleRow{Rule: "cheap", Outcome: "shadow", Requests: n, PricedRequests: n, PricedSpendUSD: *usd(spend), RuleCostUSD: *usd(cost)}
	}
	rows := []routinginsights.RuleRow{
		tried(150, "10", "2"),
		{Rule: "bad", Outcome: "canary", Requests: 100, Errors: 20},
		{Rule: "bad", Outcome: "control", Requests: 900, Errors: 9},
	}
	found := fromRules(p, rows)
	if got := kinds(found); !slices.Equal(got, []string{"start_canary:cheap", "back_to_shadow:bad"}) {
		t.Fatal(got)
	}
	if r := found[0].Policy.Rules[0]; r.Mode != modelrouter.RuleCanary || r.Percent != 10 {
		t.Errorf("%+v", r)
	}
	if r := found[1].Policy.Rules[1]; r.Mode != modelrouter.RuleShadow || r.Percent != 0 {
		t.Errorf("%+v", r)
	}
	for _, row := range []routinginsights.RuleRow{tried(20, "10", "2"), tried(150, "10", "9"), tried(150, "0", "0")} {
		if got := fromRules(p, []routinginsights.RuleRow{row}); len(got) != 0 {
			t.Errorf("%+v: %v", row, kinds(got))
		}
	}
}

func TestAModelPeopleCorrectMoreGoesSecond(t *testing.T) {
	rows := []routinginsights.CorrectionRow{{Model: "a/small", FollowUps: 200, Corrections: 60}, {Model: "b/small", FollowUps: 200, Corrections: 20}}
	found := fromCorrections(policy(), rows)
	if len(found) != 1 || !slices.Equal(found[0].Policy.Tiers[0].Models, []string{"b/small", "a/small"}) {
		t.Fatalf("%+v", found)
	}
	rows[1].Corrections = 50
	if got := fromCorrections(policy(), rows); len(got) != 0 {
		t.Errorf("60 and 50 of 200 are not clearly different: %v", kinds(got))
	}
}

type fakes struct {
	policy *modelrouter.Policy
	report routinginsights.Report
	query  tokenusage.AnalyticsQuery
	refuse bool
}

func (f *fakes) Get(context.Context, *uint) (*modelrouter.Policy, error) { return f.policy, nil }

func (f *fakes) Check(context.Context, *modelrouter.Policy) error {
	if f.refuse {
		return errors.New("a model left the catalog")
	}
	return nil
}

func (f *fakes) Report(_ context.Context, q tokenusage.AnalyticsQuery, _ routinginsights.Granularity, _ routinginsights.Options) (*routinginsights.Report, error) {
	f.query = q
	return &f.report, nil
}

type noRuns struct{ evalrun.Repository }

func (noRuns) List(context.Context, string, int) ([]evalrun.Run, error) { return nil, nil }

func TestTrafficCountsFromTheLastChangeAndOnlyValidPoliciesAreSuggested(t *testing.T) {
	now := time.Now()
	f := &fakes{policy: policy()}
	f.policy.UpdatedAt = now.Add(-time.Hour)
	f.report.ByPreviousModel = []routinginsights.CorrectionRow{{Model: "a/small", FollowUps: 200, Corrections: 60}, {Model: "b/small", FollowUps: 200, Corrections: 20}}
	s := &Service{policies: f, reports: f, runs: noRuns{}, now: func() time.Time { return now }}
	advice, err := s.Advise(context.Background(), nil)
	if err != nil || len(advice.Suggestions) != 1 || !f.query.StartDate.Equal(f.policy.UpdatedAt) {
		t.Fatalf("%+v %v", advice, err)
	}
	f.refuse = true
	if advice, err = s.Advise(context.Background(), nil); err != nil || len(advice.Suggestions) != 0 {
		t.Errorf("%+v %v", advice, err)
	}
	f.policy = nil
	if advice, err = s.Advise(context.Background(), nil); err != nil || advice != nil {
		t.Errorf("%+v %v", advice, err)
	}
}

func TestStatistics(t *testing.T) {
	if p := signTest(5, 0); p < 0.03 || p > 0.032 {
		t.Errorf("five of five: %f", p)
	}
	if signTest(0, 0) != 1 || signTest(3, 3) < 0.5 {
		t.Error("a draw is no evidence")
	}
	if clearlyHigher(1, 1, 0, 1) || !clearlyHigher(90, 100, 10, 100) {
		t.Error("intervals")
	}
}
