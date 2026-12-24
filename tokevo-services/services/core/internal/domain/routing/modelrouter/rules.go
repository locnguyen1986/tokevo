package modelrouter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"tokevo/core/internal/domain/routing/accesspolicy"
)

type RuleMode string

const (
	RuleShadow RuleMode = "shadow"
	RuleCanary RuleMode = "canary"
	RuleOn     RuleMode = "on"
)

const (
	TrialShadow  = "shadow"
	TrialControl = "control"
)

const (
	MaxRules          = 20
	maxRuleValues     = 20
	maxRuleTokens     = 10000000
	maxRecordedTrials = 4
)

// Rule sends the requests it matches to a tier or to models of the policy. The
// first live rule that matches decides; with none, the policy itself does.
type Rule struct {
	Name string `json:"name" example:"nightly-batch"`
	// Mode is shadow (only record what the rule would choose), canary (apply it
	// to Percent of the conversations) or on.
	Mode    RuleMode `json:"mode" example:"shadow" enums:"shadow,canary,on"`
	Percent int      `json:"percent,omitempty" example:"10"`
	When    RuleWhen `json:"when"`
	Use     RuleUse  `json:"use"`
}

// RuleWhen is what a request must be for a rule to match: every field that is
// set must hold, and one of a field's values is enough. Nothing set matches
// every request.
type RuleWhen struct {
	// Team lists team ids.
	Team []uint `json:"team,omitempty"`
	// Tag lists request tags; a trailing * matches any ending.
	Tag []string `json:"tag,omitempty" example:"job:nightly"`
	// API lists the APIs the request arrives on: chat, messages, responses.
	API []string `json:"api,omitempty" example:"messages"`
	// Tools is whether the request offers the model tools.
	Tools          *bool `json:"tools,omitempty"`
	MinInputTokens int   `json:"min_input_tokens,omitempty"`
	MaxInputTokens int   `json:"max_input_tokens,omitempty" example:"4000"`
	// Tier lists the tiers the policy would have started from, and Task the
	// kinds of work: with either, the request is classified first.
	Tier []string `json:"tier,omitempty" example:"fast"`
	Task []string `json:"task,omitempty" example:"coding"`
}

// RuleUse is where a matching request goes: a tier, or models of the policy's
// tiers tried in this order before the tier of the first one.
type RuleUse struct {
	Tier   string   `json:"tier,omitempty" example:"fast"`
	Models []string `json:"models,omitempty"`
}

// RuleTrial is a rule that matched without deciding: a shadow, or a canary for
// a conversation outside its share (control). Model is what it would have
// chosen, and the usage writer adds cost_usd, the same tokens at its price.
type RuleTrial struct {
	Rule    string `json:"rule"`
	Outcome string `json:"outcome" enums:"shadow,control"`
	Model   string `json:"model,omitempty"`
	Tier    string `json:"tier,omitempty"`
}

func (r *Rule) UnmarshalJSON(raw []byte) error {
	type plain Rule
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var out plain
	if err := dec.Decode(&out); err != nil {
		return fmt.Errorf("rule: %w", err)
	}
	*r = Rule(out)
	return nil
}

var ruleTagPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/@-]{0,63}\*?$`)

func normalizeNames(values []string) []string {
	var out []string
	for _, v := range values {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func (r *Rule) normalize() {
	r.Name = strings.ToLower(strings.TrimSpace(r.Name))
	r.Mode = RuleMode(strings.ToLower(strings.TrimSpace(string(r.Mode))))
	r.Use.Tier = strings.ToLower(strings.TrimSpace(r.Use.Tier))
	r.Use.Models = normalizeNames(r.Use.Models)
	for _, list := range []*[]string{&r.When.Tag, &r.When.API, &r.When.Tier, &r.When.Task} {
		set := *list != nil
		*list = normalizeNames(*list)
		if set && *list == nil {
			*list = []string{}
		}
	}
}

func (p *Policy) validateRules() error {
	if len(p.Rules) > MaxRules {
		return invalid("a policy has at most %d rules", MaxRules)
	}
	names := make(map[string]bool, len(p.Rules))
	for i, r := range p.Rules {
		if !tierNamePattern.MatchString(r.Name) {
			return invalid("rules[%d].name %q must be 1-32 characters of a-z, 0-9, '_' or '-'", i, r.Name)
		}
		if names[r.Name] {
			return invalid("rule %q is named twice", r.Name)
		}
		names[r.Name] = true
		if err := p.validateRule(r); err != nil {
			return err
		}
	}
	return nil
}

func (p *Policy) validateRule(r Rule) error {
	switch r.Mode {
	case RuleShadow, RuleOn:
		if r.Percent != 0 {
			return invalid("rule %q: percent goes with mode canary", r.Name)
		}
	case RuleCanary:
		if r.Percent < 1 || r.Percent > 99 {
			return invalid("rule %q: a canary needs a percent between 1 and 99", r.Name)
		}
	default:
		return invalid("rule %q: mode must be shadow, canary or on", r.Name)
	}
	if (r.Use.Tier == "") == (len(r.Use.Models) == 0) {
		return invalid("rule %q: use names either a tier or models", r.Name)
	}
	if r.Use.Tier != "" && p.TierIndex(r.Use.Tier) < 0 {
		return invalid("rule %q uses %q, which is not one of the tiers", r.Name, r.Use.Tier)
	}
	if len(r.Use.Models) > MaxModelsPerTier {
		return invalid("rule %q uses more than %d models", r.Name, MaxModelsPerTier)
	}
	for _, m := range r.Use.Models {
		if p.modelTier(m, -1) < 0 {
			return invalid("rule %q uses %q, which is not a model of any tier", r.Name, m)
		}
	}
	return p.validateWhen(r)
}

func (p *Policy) validateWhen(r Rule) error {
	w := r.When
	for field, list := range map[string][]string{"tag": w.Tag, "api": w.API, "tier": w.Tier, "task": w.Task} {
		if (list != nil && len(list) == 0) || len(list) > maxRuleValues {
			return invalid("rule %q: when.%s needs between 1 and %d values, or is left out", r.Name, field, maxRuleValues)
		}
	}
	if (w.Team != nil && len(w.Team) == 0) || len(w.Team) > maxRuleValues || slices.Contains(w.Team, 0) {
		return invalid("rule %q: when.team needs between 1 and %d team ids, or is left out", r.Name, maxRuleValues)
	}
	for _, tag := range w.Tag {
		if !ruleTagPattern.MatchString(tag) {
			return invalid("rule %q: %q is not a tag", r.Name, tag)
		}
	}
	for _, api := range w.API {
		switch Dialect(api) {
		case DialectChat, DialectMessages, DialectResponses:
		default:
			return invalid("rule %q: api %q must be chat, messages or responses", r.Name, api)
		}
	}
	for _, tier := range w.Tier {
		if p.TierIndex(tier) < 0 {
			return invalid("rule %q matches tier %q, which is not one of the tiers", r.Name, tier)
		}
	}
	for _, task := range w.Task {
		if p.TaskIndex(task) < 0 {
			return invalid("rule %q matches task %q, which is not one of the policy's kinds of work", r.Name, task)
		}
	}
	if w.MinInputTokens < 0 || w.MinInputTokens > maxRuleTokens || w.MaxInputTokens < 0 || w.MaxInputTokens > maxRuleTokens {
		return invalid("rule %q: input tokens must be between 0 and %d", r.Name, maxRuleTokens)
	}
	if w.MaxInputTokens > 0 && w.MaxInputTokens < w.MinInputTokens {
		return invalid("rule %q: max_input_tokens is below min_input_tokens", r.Name)
	}
	return nil
}

func (w RuleWhen) matchesRequest(req Request) bool {
	switch {
	case len(w.Team) > 0 && (req.Subject.TeamID == nil || !slices.Contains(w.Team, *req.Subject.TeamID)),
		len(w.API) > 0 && !slices.Contains(w.API, string(req.Dialect)),
		w.MinInputTokens > 0 && req.EstimatedInputTokens < w.MinInputTokens,
		w.MaxInputTokens > 0 && req.EstimatedInputTokens > w.MaxInputTokens,
		len(w.Tag) > 0 && !slices.ContainsFunc(w.Tag, func(want string) bool { return hasTag(req.Tags, want) }):
		return false
	}
	return w.Tools == nil || *w.Tools == offersTools(req.Body)
}

func (w RuleWhen) asksClassifier() bool { return len(w.Tier) > 0 || len(w.Task) > 0 }

func (w RuleWhen) matchesClass(tier, task string) bool {
	return (len(w.Tier) == 0 || slices.Contains(w.Tier, tier)) && (len(w.Task) == 0 || slices.Contains(w.Task, task))
}

func hasTag(tags []string, want string) bool {
	if prefix, ok := strings.CutSuffix(want, "*"); ok {
		return slices.ContainsFunc(tags, func(tag string) bool { return strings.HasPrefix(tag, prefix) })
	}
	return slices.Contains(tags, want)
}

func offersTools(body []byte) bool {
	var req struct {
		Tools []json.RawMessage `json:"tools"`
	}
	return json.Unmarshal(body, &req) == nil && len(req.Tools) > 0
}

func (r Rule) inCanary(s Subject, session sessionRef, turns []string) bool {
	key := session.key
	if key == "" {
		first := ""
		if len(turns) > 0 {
			first = turns[0]
		}
		key = fmt.Sprintf("%d|%d|%s|%s", s.OrganizationID, s.UserID, s.APIKeyID, first)
	}
	sum := sha256.Sum256([]byte(r.Name + "|" + key))
	return int(binary.BigEndian.Uint32(sum[:4])%100) < r.Percent
}

type ruleMatch struct {
	policy  *Policy
	req     Request
	set     accesspolicy.Set
	session sessionRef
	turns   []string
	pin     uint
	live    bool
	judge   func() (tier string, prefs preference)
}

func (r *Router) matchRules(ctx context.Context, m ruleMatch, d *Decision) *Rule {
	for i := range m.policy.Rules {
		rule := &m.policy.Rules[i]
		if !rule.When.matchesRequest(m.req) {
			continue
		}
		if rule.When.asksClassifier() {
			tier, prefs := m.judge()
			if tier == "" || !rule.When.matchesClass(tier, prefs.task) {
				continue
			}
		}
		outcome := TrialShadow
		switch {
		case rule.Mode == RuleOn, rule.Mode == RuleCanary && (!m.live || rule.inCanary(m.req.Subject, m.session, m.turns)):
			return rule
		case rule.Mode == RuleCanary:
			outcome = TrialControl
		}
		if len(d.RuleTrials) < maxRecordedTrials {
			trial := RuleTrial{Rule: rule.Name, Outcome: outcome}
			var would Decision
			prefs := preference{dialect: m.req.Dialect, native: m.policy.PreferNativeAPI}
			if r.place(ctx, m.policy, m.policy.ruleStart(*rule), rule.Use.Models, m.set, m.req.EstimatedInputTokens, m.pin, prefs, &would) == nil {
				trial.Model, trial.Tier = would.Model, would.Tier
			}
			d.RuleTrials = append(d.RuleTrials, trial)
		}
	}
	return nil
}

func (p *Policy) ruleStart(r Rule) int {
	if r.Use.Tier != "" {
		return p.TierIndex(r.Use.Tier)
	}
	return p.modelTier(r.Use.Models[0], -1)
}
