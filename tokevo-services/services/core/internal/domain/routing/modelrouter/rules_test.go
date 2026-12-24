package modelrouter

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/routing/accesspolicy"
)

func rulePolicy(rules ...Rule) *Policy {
	p := validPolicy()
	p.Enabled = true
	p.Tasks = DefaultTasks()
	p.TaskMinConfidence = 0.5
	p.Rules = rules
	return p
}

func ruleRouter(p *Policy, cls *fakeClassifier, missing ...string) *Router {
	res := resolverWith()
	for _, t := range p.Tiers {
		for _, m := range t.Models {
			res.models[m] = resolverWith(m).models[m]
		}
	}
	for _, m := range missing {
		delete(res.models, m)
	}
	r, _ := newTestRouter(p, cls, res, fakeAccess{set: accesspolicy.NewSet()})
	return r
}

func toStrongest(p *Policy) string { return p.Tiers[len(p.Tiers)-1].Models[0] }

func TestRules_TheFirstLiveRuleDecidesWithoutTheClassifier(t *testing.T) {
	cls := &fakeClassifier{answer: classified("fast", 0.9)}
	p := rulePolicy(
		Rule{Name: "other-tag", Mode: RuleOn, When: RuleWhen{Tag: []string{"job:day"}}, Use: RuleUse{Tier: "fast"}},
		Rule{Name: "nightly", Mode: RuleOn, When: RuleWhen{Tag: []string{"job:*"}}, Use: RuleUse{Tier: "frontier"}},
		Rule{Name: "never", Mode: RuleOn, Use: RuleUse{Tier: "fast"}},
	)
	d, err := ruleRouter(p, cls).Route(context.Background(), Request{Dialect: DialectChat, Body: chatBody("hello there"), Tags: []string{"job:nightly"}})
	require.NoError(t, err)
	require.Equal(t, "nightly", d.Rule)
	require.Equal(t, RuleOn, d.RuleMode)
	require.Equal(t, ReasonRule, d.Reason)
	require.Equal(t, toStrongest(p), d.Model)
	require.Empty(t, d.RuleTrials)
	require.Empty(t, cls.calls)
}

func TestRules_NoMatchLeavesThePolicyToDecide(t *testing.T) {
	cls := &fakeClassifier{answer: classified("fast", 0.9)}
	p := rulePolicy(Rule{Name: "nightly", Mode: RuleOn, When: RuleWhen{Tag: []string{"job:nightly"}}, Use: RuleUse{Tier: "frontier"}})
	d, err := ruleRouter(p, cls).Route(context.Background(), Request{Dialect: DialectChat, Body: chatBody("hello there")})
	require.NoError(t, err)
	require.Empty(t, d.Rule)
	require.Equal(t, "fast", d.Tier)
	require.Len(t, cls.calls, 1)
}

func TestRules_EveryConditionMustHold(t *testing.T) {
	yes, no := true, false
	team := uint(7)
	body := []byte(`{"messages":[{"role":"user","content":"hi"}],"tools":[{"name":"x"}]}`)
	req := Request{Subject: Subject{TeamID: &team}, Dialect: DialectMessages, Body: body, EstimatedInputTokens: 500, Tags: []string{"a", "b"}}
	for name, c := range map[string]struct {
		when RuleWhen
		want bool
	}{
		"nothing set":     {RuleWhen{}, true},
		"team":            {RuleWhen{Team: []uint{3, 7}}, true},
		"another team":    {RuleWhen{Team: []uint{3}}, false},
		"tag":             {RuleWhen{Tag: []string{"x", "b"}}, true},
		"another tag":     {RuleWhen{Tag: []string{"x"}}, false},
		"api":             {RuleWhen{API: []string{"messages"}}, true},
		"another api":     {RuleWhen{API: []string{"chat"}}, false},
		"tools":           {RuleWhen{Tools: &yes}, true},
		"no tools":        {RuleWhen{Tools: &no}, false},
		"size":            {RuleWhen{MinInputTokens: 500, MaxInputTokens: 500}, true},
		"too small":       {RuleWhen{MinInputTokens: 501}, false},
		"too large":       {RuleWhen{MaxInputTokens: 499}, false},
		"one of two wins": {RuleWhen{Team: []uint{7}, Tag: []string{"x"}}, false},
	} {
		require.Equal(t, c.want, c.when.matchesRequest(req), name)
	}
	req.Subject.TeamID = nil
	require.False(t, RuleWhen{Team: []uint{7}}.matchesRequest(req))
}

func TestRules_DifficultyAndTaskAskTheClassifierOnce(t *testing.T) {
	cls := &fakeClassifier{answer: withTask(classified("fast", 0.9), "coding", 0.9)}
	p := rulePolicy(
		Rule{Name: "hard", Mode: RuleOn, When: RuleWhen{Tier: []string{"frontier"}}, Use: RuleUse{Tier: "fast"}},
		Rule{Name: "code", Mode: RuleOn, When: RuleWhen{Task: []string{"coding"}, Tier: []string{"fast"}}, Use: RuleUse{Tier: "frontier"}},
	)
	d, err := ruleRouter(p, cls).Route(context.Background(), Request{Dialect: DialectChat, Body: chatBody("write a parser")})
	require.NoError(t, err)
	require.Equal(t, "code", d.Rule)
	require.Equal(t, "fast", d.ClassifiedTier)
	require.Equal(t, "frontier", d.Tier)
	require.Len(t, cls.calls, 1)
}

func TestRules_AClassificationThatFailsMatchesNoDifficulty(t *testing.T) {
	cls := &fakeClassifier{err: fmt.Errorf("down")}
	p := rulePolicy(Rule{Name: "all-tiers", Mode: RuleOn, When: RuleWhen{Tier: []string{"fast", "frontier"}}, Use: RuleUse{Tier: "fast"}})
	d, err := ruleRouter(p, cls).Route(context.Background(), Request{Dialect: DialectChat, Body: chatBody("write a parser")})
	require.NoError(t, err)
	require.Empty(t, d.Rule)
	require.Equal(t, ReasonClassifierFailed, d.Reason)
}

func TestRules_AShadowIsRecordedAndDecidesNothing(t *testing.T) {
	cls := &fakeClassifier{answer: classified("fast", 0.9)}
	p := rulePolicy(Rule{Name: "try", Mode: RuleShadow, Use: RuleUse{Tier: "frontier"}})
	d, err := ruleRouter(p, cls).Route(context.Background(), Request{Dialect: DialectChat, Body: chatBody("hello there")})
	require.NoError(t, err)
	require.Equal(t, "fast", d.Tier)
	require.Equal(t, ReasonClassified, d.Reason)
	require.Empty(t, d.Rejected)
	require.Equal(t, []RuleTrial{{Rule: "try", Outcome: TrialShadow, Model: toStrongest(p), Tier: "frontier"}}, d.RuleTrials)
}

func TestRules_ACanaryKeepsAConversationOnOneSide(t *testing.T) {
	cls := &fakeClassifier{answer: classified("fast", 0.9)}
	p := rulePolicy(Rule{Name: "try", Mode: RuleCanary, Percent: 30, Use: RuleUse{Tier: "frontier"}})
	r := ruleRouter(p, cls)
	applied := 0
	for i := range 400 {
		req := Request{Dialect: DialectChat, Body: chatBody("hello there"), Session: fmt.Sprintf("session-%d", i)}
		first, err := r.Route(context.Background(), req)
		require.NoError(t, err)
		again, err := r.Route(context.Background(), req)
		require.NoError(t, err)
		require.Equal(t, first.Rule, again.Rule)
		if first.Rule == "" {
			require.Equal(t, TrialControl, first.RuleTrials[0].Outcome)
			require.Equal(t, toStrongest(p), first.RuleTrials[0].Model)
			continue
		}
		require.Equal(t, RuleCanary, first.RuleMode)
		require.Equal(t, "frontier", first.Tier)
		applied++
	}
	require.InDelta(t, 120, applied, 40)
	d, err := r.Preview(context.Background(), p, Request{Dialect: DialectChat, Body: chatBody("hello there")})
	require.NoError(t, err)
	require.Equal(t, "try", d.Rule)
}

func TestRules_NamedModelsGoFirstAndTheirTierFollows(t *testing.T) {
	p := rulePolicy()
	p.Tiers[0].Models = []string{"a/one", "a/two"}
	p.Rules = []Rule{{Name: "two", Mode: RuleOn, Use: RuleUse{Models: []string{"a/two"}}}}
	cls := &fakeClassifier{answer: classified("frontier", 0.9)}
	d, err := ruleRouter(p, cls).Route(context.Background(), Request{Dialect: DialectChat, Body: chatBody("hello there")})
	require.NoError(t, err)
	require.Equal(t, "a/two", d.Model)
	require.Empty(t, d.PickedBy)

	d, err = ruleRouter(p, cls, "a/two").Route(context.Background(), Request{Dialect: DialectChat, Body: chatBody("hello there")})
	require.NoError(t, err)
	require.Equal(t, "a/one", d.Model)
	require.Equal(t, []Rejection{{Model: "a/two", Tier: "fast", Reason: RejectUnavailable}}, d.Rejected)
}

func TestRules_AnAccessPolicyStillRefusesTheModel(t *testing.T) {
	p := rulePolicy(Rule{Name: "up", Mode: RuleOn, Use: RuleUse{Tier: "frontier"}})
	r := ruleRouter(p, &fakeClassifier{answer: classified("fast", 0.9)})
	r.access = fakeAccess{set: accesspolicy.NewSet(accesspolicy.Policy{
		ScopeKind: accesspolicy.ScopeOrg, AllowedModels: []string{"mock/large-b"}, EnforcementMode: accesspolicy.ModeBlock,
	})}
	d, err := r.Route(context.Background(), Request{Subject: Subject{OrganizationID: 1}, Dialect: DialectChat, Body: chatBody("hello there")})
	require.NoError(t, err)
	require.Equal(t, "up", d.Rule)
	require.Equal(t, "mock/large-b", d.Model)
}

func TestRules_AContinuationKeepsItsModel(t *testing.T) {
	p := rulePolicy(Rule{Name: "up", Mode: RuleOn, Use: RuleUse{Tier: "frontier"}})
	r := ruleRouter(p, &fakeClassifier{answer: classified("fast", 0.9)})
	d, err := r.Route(context.Background(), Request{Dialect: DialectResponses, Body: chatBody("hello there"),
		Continuation: &Continuation{Model: p.Tiers[0].Models[0]}})
	require.NoError(t, err)
	require.Equal(t, ReasonContinuation, d.Reason)
	require.Empty(t, d.Rule)
}

func TestRules_Validation(t *testing.T) {
	ok := Rule{Name: "r", Mode: RuleOn, Use: RuleUse{Tier: "fast"}}
	with := func(change func(*Rule)) []Rule {
		r := ok
		change(&r)
		return []Rule{r}
	}
	for message, rules := range map[string][]Rule{
		"":                       {ok},
		"named twice":            {ok, ok},
		"mode must be":           with(func(r *Rule) { r.Mode = "" }),
		"percent between":        with(func(r *Rule) { r.Mode = RuleCanary }),
		"percent goes with":      with(func(r *Rule) { r.Percent = 5 }),
		"either a tier or":       with(func(r *Rule) { r.Use = RuleUse{} }),
		"not one of the tiers":   with(func(r *Rule) { r.Use.Tier = "gone" }),
		"not a model of any":     with(func(r *Rule) { r.Use = RuleUse{Models: []string{"x/y"}} }),
		"is not a tag":           with(func(r *Rule) { r.When.Tag = []string{"a*b"} }),
		"when.tag needs":         with(func(r *Rule) { r.When.Tag = []string{" "} }),
		"when.team needs":        with(func(r *Rule) { r.When.Team = []uint{0} }),
		"must be chat":           with(func(r *Rule) { r.When.API = []string{"voice"} }),
		"kinds of work":          with(func(r *Rule) { r.When.Task = []string{"gone"} }),
		"matches tier":           with(func(r *Rule) { r.When.Tier = []string{"gone"} }),
		"below min_input_tokens": with(func(r *Rule) { r.When.MinInputTokens, r.When.MaxInputTokens = 5, 4 }),
		"at most 20 rules":       make([]Rule, 21),
	} {
		p := rulePolicy(rules...)
		p.Normalize()
		err := p.Validate()
		if message == "" {
			require.NoError(t, err)
			continue
		}
		require.ErrorContains(t, err, message)
	}
}

func TestRules_AnUnknownFieldIsRefused(t *testing.T) {
	var r Rule
	require.ErrorContains(t, json.Unmarshal([]byte(`{"name":"r","mode":"on","when":{"tags":["x"]},"use":{"tier":"fast"}}`), &r), "tags")
	require.NoError(t, json.Unmarshal([]byte(`{"name":"r","mode":"on","when":{"tag":["x"]},"use":{"tier":"fast"}}`), &r))
}
