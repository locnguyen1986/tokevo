package evalrun

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func usd(s string) *decimal.Decimal {
	d := decimal.RequireFromString(s)
	return &d
}

func sample() *Run {
	return &Run{
		Name: " support ", SetDigest: strings.Repeat("ab", 32),
		Candidates: []Candidate{{Model: "a/small", Passed: 99}, {Model: "tokevo/auto", Draft: true}},
		Results: []CaseResult{
			{Case: "one", Outcomes: []Outcome{{Status: StatusPass, CostUSD: usd("0.001"), DurationMS: 30}, {Status: StatusPass, CostUSD: usd("0.02"), DurationMS: 5, Model: "a/large"}}},
			{Case: "two", Outcomes: []Outcome{{Status: StatusFail, CostUSD: usd("0.002"), DurationMS: 10, Reason: strings.Repeat("é", 400)}, {Status: StatusError}}},
			{Case: "three", Outcomes: []Outcome{{Status: StatusPass, DurationMS: 20}, {Status: StatusPass, CostUSD: usd("0.01"), DurationMS: 7}}},
		},
	}
}

func TestTotalsAreCountedFromTheResults(t *testing.T) {
	r := sample()
	if err := r.Prepare(); err != nil {
		t.Fatal(err)
	}
	a, b := r.Candidates[0], r.Candidates[1]
	if a.Passed != 2 || a.Failed != 1 || a.Unpriced != 1 || a.CostUSD.String() != "0.003" || a.MedianMS != 20 {
		t.Errorf("%+v", a)
	}
	if b.Passed != 2 || b.Errors != 1 || b.Unpriced != 0 || b.CostUSD.String() != "0.03" || !b.Draft || b.MedianMS != 7 {
		t.Errorf("%+v", b)
	}
	if r.Name != "support" || r.Cases != 3 || len([]rune(r.Results[1].Outcomes[0].Reason)) != MaxReason {
		t.Errorf("%+v", r)
	}
}

func TestAnIncompleteRunIsRefused(t *testing.T) {
	for name, change := range map[string]func(*Run){
		"no name":         func(r *Run) { r.Name = " " },
		"digest":          func(r *Run) { r.SetDigest = "x" },
		"no candidates":   func(r *Run) { r.Candidates = nil },
		"no cases":        func(r *Run) { r.Results = nil },
		"same case":       func(r *Run) { r.Results[1].Case = "one" },
		"missing outcome": func(r *Run) { r.Results[0].Outcomes = r.Results[0].Outcomes[:1] },
		"status":          func(r *Run) { r.Results[0].Outcomes[0].Status = "ok" },
		"negative cost":   func(r *Run) { r.Results[0].Outcomes[0].CostUSD = usd("-1") },
	} {
		r := sample()
		change(r)
		if r.Prepare() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
