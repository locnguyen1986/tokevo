package routeadvice

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"tokevo/core/internal/domain/insights/routinginsights"
	"tokevo/core/internal/domain/routing/evalrun"
	"tokevo/core/internal/domain/routing/modelrouter"
	"tokevo/core/internal/domain/usage/tokenusage"
)

const (
	TrafficWindow = 28 * 24 * time.Hour
	EvalWindow    = 90 * 24 * time.Hour

	maxRuns       = 20
	minCases      = 10
	minEqualCases = 20
	minTried      = 100
	minCanary     = 50
	minFollowUps  = 50
	firstPercent  = 10
)

var cheaperBy = decimal.RequireFromString("0.8")

type Kind string

const (
	KindStrength     Kind = "strength"
	KindTryCheaper   Kind = "try_cheaper"
	KindStartCanary  Kind = "start_canary"
	KindBackToShadow Kind = "back_to_shadow"
	KindReorder      Kind = "reorder"
)

// Suggestion is one change to a policy, with the policy as it would be.
type Suggestion struct {
	ID       string
	Kind     Kind
	Summary  string
	Evidence []string
	Caution  string
	Policy   *modelrouter.Policy
}

type Advice struct {
	Policy      *modelrouter.Policy
	Since       time.Time
	Requests    int64
	Evaluations int
	Suggestions []Suggestion
}

type Policies interface {
	Get(ctx context.Context, organizationID *uint) (*modelrouter.Policy, error)
	Check(ctx context.Context, p *modelrouter.Policy) error
}

type Reports interface {
	Report(ctx context.Context, q tokenusage.AnalyticsQuery, g routinginsights.Granularity, opts routinginsights.Options) (*routinginsights.Report, error)
}

type Runs interface {
	List(ctx context.Context, name string, limit int) ([]evalrun.Run, error)
	Get(ctx context.Context, id string) (*evalrun.Run, error)
}

type Service struct {
	policies Policies
	reports  Reports
	runs     Runs
	now      func() time.Time
}

func NewService(policies *modelrouter.Service, reports *routinginsights.Service, runs evalrun.Repository) *Service {
	return &Service{policies: policies, reports: reports, runs: runs, now: time.Now}
}

func (s *Service) Advise(ctx context.Context, organizationID *uint) (*Advice, error) {
	policy, err := s.policies.Get(ctx, organizationID)
	if err != nil || policy == nil {
		return nil, err
	}
	now := s.now()
	since := now.Add(-TrafficWindow)
	if policy.UpdatedAt.After(since) {
		since = policy.UpdatedAt
	}
	report, err := s.reports.Report(ctx, tokenusage.AnalyticsQuery{
		Scope: tokenusage.AnalyticsScope{OrganizationID: organizationID}, StartDate: since, EndDate: now,
	}, routinginsights.GranularityDay, routinginsights.Options{})
	if err != nil {
		return nil, err
	}
	runs, err := s.recentRuns(ctx, now.Add(-EvalWindow))
	if err != nil {
		return nil, err
	}
	out := &Advice{Policy: policy, Since: since, Requests: report.Totals.Requests, Evaluations: len(runs)}
	found := fromRuns(policy, runs)
	found = append(found, fromRules(policy, report.ByRule)...)
	found = append(found, fromCorrections(policy, report.ByPreviousModel)...)
	for _, one := range found {
		if err := s.policies.Check(ctx, one.Policy); err == nil {
			out.Suggestions = append(out.Suggestions, one)
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return out, nil
}

func (s *Service) recentRuns(ctx context.Context, since time.Time) ([]evalrun.Run, error) {
	listed, err := s.runs.List(ctx, "", 200)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []evalrun.Run
	for _, run := range listed {
		if run.CreatedAt.Before(since) || len(out) == maxRuns {
			break
		}
		if seen[run.SetDigest] {
			continue
		}
		seen[run.SetDigest] = true
		full, err := s.runs.Get(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		if full != nil {
			out = append(out, *full)
		}
	}
	return out, nil
}

type comparison struct {
	cases, before, after, wins, losses int
	priced                             int
	costBefore, costAfter              decimal.Decimal
}

func (c comparison) cheaper() bool {
	return c.priced == c.cases && c.costBefore.IsPositive() && c.costAfter.LessThanOrEqual(c.costBefore.Mul(cheaperBy))
}

func (c comparison) better() bool {
	return c.cases >= minCases && signTest(c.wins, c.losses) < significant
}

func (c comparison) asGoodForLess() bool {
	return c.cases >= minEqualCases && c.losses <= c.wins && c.cheaper()
}

func (c comparison) evidence(before, after string) string {
	line := fmt.Sprintf("%d test cases: %s passed %d, %s passed %d", c.cases, after, c.after, before, c.before)
	if c.priced == c.cases {
		line += fmt.Sprintf("; they cost $%s and $%s", c.costAfter.Round(4), c.costBefore.Round(4))
	}
	return line
}

func compare(runs []evalrun.Run, tier, task, before, after string) comparison {
	var out comparison
	seen := map[[2]string]bool{}
	for _, run := range runs {
		a, b := column(run, before), column(run, after)
		if a < 0 || b < 0 {
			continue
		}
		for _, res := range run.Results {
			if res.Task != task || (tier != "" && res.Tier != tier) {
				continue
			}
			key := [2]string{run.Name, res.Case}
			if seen[key] {
				continue
			}
			seen[key] = true
			x, y := res.Outcomes[a], res.Outcomes[b]
			if x.Status == evalrun.StatusError || y.Status == evalrun.StatusError {
				continue
			}
			out.cases++
			passedBefore, passedAfter := x.Status == evalrun.StatusPass, y.Status == evalrun.StatusPass
			if passedBefore {
				out.before++
			}
			if passedAfter {
				out.after++
			}
			if passedAfter && !passedBefore {
				out.wins++
			}
			if passedBefore && !passedAfter {
				out.losses++
			}
			if x.CostUSD != nil && y.CostUSD != nil {
				out.priced++
				out.costBefore = out.costBefore.Add(*x.CostUSD)
				out.costAfter = out.costAfter.Add(*y.CostUSD)
			}
		}
	}
	return out
}

func column(run evalrun.Run, model string) int {
	return slices.IndexFunc(run.Candidates, func(c evalrun.Candidate) bool { return !c.Draft && strings.EqualFold(c.Model, model) })
}

func first(tier modelrouter.Tier, task string) string {
	for _, m := range tier.Models {
		if tier.StrongAt(m, task) {
			return m
		}
	}
	return tier.Models[0]
}

func fromRuns(p *modelrouter.Policy, runs []evalrun.Run) []Suggestion {
	var out []Suggestion
	for _, task := range p.Tasks {
		for i, tier := range p.Tiers {
			if len(tier.Models) == 0 {
				continue
			}
			current := first(tier, task.Name)
			if s, ok := strength(p, i, task.Name, current, runs); ok {
				out = append(out, s)
			}
			if i > 0 && p.OrganizationID == nil && len(p.Tiers[i-1].Models) > 0 {
				if s, ok := tryCheaper(p, i, task.Name, current, runs); ok {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

func strength(p *modelrouter.Policy, rank int, task, current string, runs []evalrun.Run) (Suggestion, bool) {
	tier := p.Tiers[rank]
	var best string
	var with comparison
	for _, model := range tier.Models {
		if model == current {
			continue
		}
		c := compare(runs, "", task, current, model)
		if !c.better() && !c.asGoodForLess() {
			continue
		}
		if best == "" || c.after*with.cases > with.after*c.cases || (c.after*with.cases == with.after*c.cases && c.costAfter.LessThan(with.costAfter)) {
			best, with = model, c
		}
	}
	if best == "" {
		return Suggestion{}, false
	}
	next := clone(p)
	t := &next.Tiers[rank]
	for _, model := range t.Models {
		if model == best {
			break
		}
		kept := slices.DeleteFunc(slices.Clone(t.Strengths[model]), func(s string) bool { return s == task })
		if len(kept) == 0 {
			delete(t.Strengths, model)
		} else {
			t.Strengths[model] = kept
		}
	}
	if !t.StrongAt(best, task) {
		if t.Strengths == nil {
			t.Strengths = map[string][]string{}
		}
		t.Strengths[best] = append(slices.Clone(t.Strengths[best]), task)
	}
	return Suggestion{
		ID:       id(KindStrength, tier.Name, task, best),
		Kind:     KindStrength,
		Summary:  fmt.Sprintf("In tier %s, let %s go first for work of the kind %s", tier.Name, best, task),
		Evidence: []string{with.evidence(current, best)},
		Caution:  "The change applies to every request of this kind at once.",
		Policy:   next,
	}, true
}

func tryCheaper(p *modelrouter.Policy, rank int, task, current string, runs []evalrun.Run) (Suggestion, bool) {
	from, to := p.Tiers[rank], p.Tiers[rank-1]
	model := first(to, task)
	c := compare(runs, from.Name, task, current, model)
	if model == current || !c.asGoodForLess() || len(p.Rules) >= modelrouter.MaxRules {
		return Suggestion{}, false
	}
	for _, r := range p.Rules {
		if slices.Contains(r.When.Task, task) && slices.Contains(r.When.Tier, from.Name) {
			return Suggestion{}, false
		}
	}
	name := freeName(p.Rules, "try-"+task+"-"+to.Name)
	next := clone(p)
	next.Rules = append(next.Rules, modelrouter.Rule{
		Name: name, Mode: modelrouter.RuleShadow,
		When: modelrouter.RuleWhen{Tier: []string{from.Name}, Task: []string{task}},
		Use:  modelrouter.RuleUse{Tier: to.Name},
	})
	return Suggestion{
		ID:       id(KindTryCheaper, from.Name, task, to.Name),
		Kind:     KindTryCheaper,
		Summary:  fmt.Sprintf("Try tier %s instead of %s for work of the kind %s", to.Name, from.Name, task),
		Evidence: []string{c.evidence(current, model)},
		Caution:  "The new rule starts in shadow: it records what it would have cost and changes no answer.",
		Policy:   next,
	}, true
}

func fromRules(p *modelrouter.Policy, rows []routinginsights.RuleRow) []Suggestion {
	row := func(name, outcome string) routinginsights.RuleRow {
		for _, r := range rows {
			if r.Rule == name && r.Outcome == outcome {
				return r
			}
		}
		return routinginsights.RuleRow{}
	}
	var out []Suggestion
	for i, rule := range p.Rules {
		switch rule.Mode {
		case modelrouter.RuleOn:
			continue
		case modelrouter.RuleShadow:
			tried := row(rule.Name, modelrouter.TrialShadow)
			if tried.PricedRequests < minTried || !tried.PricedSpendUSD.IsPositive() ||
				tried.RuleCostUSD.GreaterThan(tried.PricedSpendUSD.Mul(cheaperBy)) {
				continue
			}
			next := clone(p)
			next.Rules[i].Mode, next.Rules[i].Percent = modelrouter.RuleCanary, firstPercent
			out = append(out, Suggestion{
				ID:      id(KindStartCanary, rule.Name),
				Kind:    KindStartCanary,
				Summary: fmt.Sprintf("Apply rule %s to %d%% of conversations", rule.Name, firstPercent),
				Evidence: []string{fmt.Sprintf("%d requests matched in shadow: they cost $%s and would have cost $%s",
					tried.PricedRequests, tried.PricedSpendUSD.Round(4), tried.RuleCostUSD.Round(4))},
				Caution: "Shadow shows the cost only. The canary is what shows whether the answers are good enough.",
				Policy:  next,
			})
		case modelrouter.RuleCanary:
			applied, control := row(rule.Name, string(modelrouter.RuleCanary)), row(rule.Name, modelrouter.TrialControl)
			if applied.Requests < minCanary || control.Requests < minCanary ||
				!clearlyHigher(applied.Errors, applied.Requests, control.Errors, control.Requests) {
				continue
			}
			next := clone(p)
			next.Rules[i].Mode, next.Rules[i].Percent = modelrouter.RuleShadow, 0
			out = append(out, Suggestion{
				ID:      id(KindBackToShadow, rule.Name),
				Kind:    KindBackToShadow,
				Summary: fmt.Sprintf("Stop applying rule %s and keep it in shadow", rule.Name),
				Evidence: []string{fmt.Sprintf("%d of %d requests failed with the rule, %d of %d without it",
					applied.Errors, applied.Requests, control.Errors, control.Requests)},
				Policy: next,
			})
		}
	}
	return out
}

func fromCorrections(p *modelrouter.Policy, rows []routinginsights.CorrectionRow) []Suggestion {
	of := func(model string) (routinginsights.CorrectionRow, bool) {
		i := slices.IndexFunc(rows, func(r routinginsights.CorrectionRow) bool { return r.Model == model })
		if i < 0 || rows[i].FollowUps < minFollowUps {
			return routinginsights.CorrectionRow{}, false
		}
		return rows[i], true
	}
	var out []Suggestion
	for i, tier := range p.Tiers {
		if len(tier.Models) < 2 {
			continue
		}
		lead, ok := of(tier.Models[0])
		if !ok {
			continue
		}
		var best routinginsights.CorrectionRow
		for _, model := range tier.Models[1:] {
			other, ok := of(model)
			if !ok || !clearlyHigher(lead.Corrections, lead.FollowUps, other.Corrections, other.FollowUps) {
				continue
			}
			if best.Model == "" || other.Corrections*best.FollowUps < best.Corrections*other.FollowUps {
				best = other
			}
		}
		if best.Model == "" {
			continue
		}
		next := clone(p)
		rest := slices.DeleteFunc(slices.Clone(tier.Models), func(m string) bool { return m == best.Model })
		next.Tiers[i].Models = append([]string{best.Model}, rest...)
		out = append(out, Suggestion{
			ID:      id(KindReorder, tier.Name, best.Model),
			Kind:    KindReorder,
			Summary: fmt.Sprintf("In tier %s, try %s before %s", tier.Name, best.Model, lead.Model),
			Evidence: []string{fmt.Sprintf("People corrected %d of %d answers of %s and %d of %d answers of %s",
				lead.Corrections, lead.FollowUps, lead.Model, best.Corrections, best.FollowUps, best.Model)},
			Caution: "The two models did not answer the same questions. An evaluation compares them on equal ones.",
			Policy:  next,
		})
	}
	return out
}

func id(kind Kind, parts ...string) string {
	return string(kind) + ":" + strings.Join(parts, ":")
}

func freeName(rules []modelrouter.Rule, want string) string {
	taken := func(name string) bool {
		return slices.ContainsFunc(rules, func(r modelrouter.Rule) bool { return r.Name == name })
	}
	if len(want) > 29 {
		want = want[:29]
	}
	name := want
	for n := 2; taken(name); n++ {
		name = fmt.Sprintf("%s-%d", want, n)
	}
	return name
}

func clone(p *modelrouter.Policy) *modelrouter.Policy {
	next := *p
	next.Tiers = slices.Clone(p.Tiers)
	for i, t := range p.Tiers {
		if t.Strengths == nil {
			continue
		}
		next.Tiers[i].Strengths = make(map[string][]string, len(t.Strengths))
		for model, tasks := range t.Strengths {
			next.Tiers[i].Strengths[model] = slices.Clone(tasks)
		}
	}
	next.Rules = slices.Clone(p.Rules)
	return &next
}
