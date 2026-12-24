package modelrouter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/accesspolicy"
)

type Classifier interface {
	Classify(ctx context.Context, req ClassifyRequest) (*Classification, error)
}

type ClassifyRequest struct {
	Model    string
	State    State
	Question ChoiceQuestion
	Extra    map[string]ChoiceQuestion
	Timeout  time.Duration
}

type Classification struct {
	Choice        string
	Confidence    float64
	Probabilities map[string]float64
	Version       string
	InputTokens   int
	Latency       time.Duration
	Extra         map[string]ChoiceAnswer
}

type Resolver interface {
	SelectProviderModelForModelPublicID(ctx context.Context, modelPublicID string) (*domainmodel.ProviderModel, *domainmodel.Provider, error)
}

type Subject struct {
	OrganizationID uint
	TeamID         *uint
	UserID         uint
	APIKeyID       string
}

type AccessPolicies interface {
	Load(ctx context.Context, subject Subject) (accesspolicy.Set, error)
}

type Request struct {
	Subject              Subject
	Dialect              Dialect
	Body                 []byte
	EstimatedInputTokens int
	CacheOnly            bool
	Continuation         *Continuation
	Session              string
	PreviousModel        string
	ToolFailures         int
	Tags                 []string
}

type Continuation struct {
	Model      string
	ProviderID uint
}

type Reason string

const (
	ReasonClassified            Reason = "classified"
	ReasonLowConfidence         Reason = "low_confidence_escalated"
	ReasonClassifierFailed      Reason = "classifier_failed"
	ReasonNoRequestText         Reason = "no_request_text"
	ReasonClassifierSkipped     Reason = "classifier_skipped"
	ReasonContinuation          Reason = "continuation"
	ReasonCorrectionEscalated   Reason = "correction_escalated"
	ReasonRule                  Reason = "rule"
	ReasonToolFailuresEscalated Reason = "tool_failures_escalated"
)

const (
	PickedByStrength  = "strength"
	PickedByNativeAPI = "native_api"
)

const (
	RejectUnavailable   = "unavailable"
	RejectNotGenerative = "not_generative"
	RejectAccessPolicy  = "access_policy"
	RejectContextWindow = "context_window"
	RejectOtherProvider = "other_provider"
)

const maxRecordedRejections = 16

// Rejection is a candidate the router passed over, and why.
type Rejection struct {
	Model  string `json:"model"`
	Tier   string `json:"tier"`
	Reason string `json:"reason"`
}

// Decision is what the router chose and why. It is recorded as
// token_usage.routing_decision.model_route and returned by the admin preview.
type Decision struct {
	Requested string `json:"requested"`
	Model     string `json:"model"`
	Tier      string `json:"tier"`
	// TierRank is Tier's position in the policy, 0 = the cheapest. Tier names
	// are the administrator's; the rank is what orders them in a report.
	TierRank              int                `json:"tier_rank"`
	ClassifiedTier        string             `json:"classified_tier,omitempty"`
	Reason                Reason             `json:"reason"`
	Confidence            *float64           `json:"confidence,omitempty"`
	Probabilities         map[string]float64 `json:"probabilities,omitempty"`
	Classifier            string             `json:"classifier"`
	ClassifierVersion     string             `json:"classifier_version,omitempty"`
	ClassifierLatencyMS   int64              `json:"classifier_latency_ms,omitempty"`
	ClassifierInputTokens int                `json:"classifier_input_tokens,omitempty"`
	ClassifierError       string             `json:"classifier_error,omitempty"`
	// Task is the kind of work the classifier named (Policy.Tasks), and its
	// confidence; absent when the policy names none or the call failed.
	// TaskApplied: the confidence reached the policy's floor, so the tier's
	// strengths ordered its candidates.
	Task           string   `json:"task,omitempty"`
	TaskConfidence *float64 `json:"task_confidence,omitempty"`
	TaskApplied    bool     `json:"task_applied,omitempty"`
	// PickedBy says why this model served rather than the tier's first
	// servable candidate: PickedByStrength or PickedByNativeAPI; empty when the
	// tier's own order decided.
	PickedBy string `json:"picked_by,omitempty"`
	// Correction: the classifier judged this follow-up a complaint, correction
	// or retry of an earlier answer; CorrectionProbability is its answer. The
	// question is asked only when the request has earlier turns, so both are
	// absent on a conversation's first turn.
	Correction            bool     `json:"correction,omitempty"`
	CorrectionProbability *float64 `json:"correction_probability,omitempty"`
	// PreviousModel, PreviousTier and PreviousTierRank are how the session's
	// previous human turn was routed, when this replica remembers it. A
	// correction is evidence against that route, not this one.
	PreviousModel    string `json:"previous_model,omitempty"`
	PreviousTier     string `json:"previous_tier,omitempty"`
	PreviousTierRank *int   `json:"previous_tier_rank,omitempty"`
	// Sticky: the previous turn's model served instead of the other model, of
	// the same or a cheaper tier, the walk chose — the request reached the
	// policy's StickyMinContextTokens, and switching would forfeit its prompt
	// cache. Absent when the walk chose the previous model by itself.
	Sticky bool `json:"sticky,omitempty"`
	// ToolFailures: the failed tool steps of this turn, when enough failed in a
	// row to move it up. EscalationHeld: it was not moved, because a cap was
	// reached (max_turns, max_spend_share) or the spend could not be read
	// (spend_unknown).
	ToolFailures   int    `json:"tool_failures,omitempty"`
	EscalationHeld string `json:"escalation_held,omitempty"`
	// Cached: the classification was reused from an earlier request with the
	// same human turns — every tool-loop turn after the first — or, with
	// Coalesced, shared with a concurrent request that was already asking.
	// Either way this request carries no classifier usage. Of the requests
	// sharing one call, exactly one is not Cached and carries its tokens and
	// latency: the first to receive the answer, even when the request that
	// started the call has gone away.
	Cached bool `json:"cached,omitempty"`
	// Coalesced: the classification was the answer to an identical concurrent
	// request's call, which this one waited for instead of calling again.
	Coalesced     bool   `json:"coalesced,omitempty"`
	PolicyScope   string `json:"policy_scope"`
	PolicyVersion int    `json:"policy_version"`
	// AccessPolicyObserved: an observe-mode access policy would have refused
	// the chosen model. It was dispatched, as observe mode means.
	AccessPolicyObserved bool `json:"access_policy_observed,omitempty"`
	// ContextWindowIgnored: no candidate's declared context window fit the
	// request estimate, so the window check was waived rather than refusing a
	// request whose estimate (bytes/4) may overstate it.
	ContextWindowIgnored bool `json:"context_window_ignored,omitempty"`
	// ContinuationUnpinned: the request continues a conversation, but no
	// candidate is served by the provider that holds it, so it was routed
	// without the pin — the upstream answers as it would a direct request.
	ContinuationUnpinned bool        `json:"continuation_unpinned,omitempty"`
	Rejected             []Rejection `json:"rejected,omitempty"`
	// BaselineModel is what the request would have run on had every request
	// gone to the strongest tier: the model itself when it did, otherwise that
	// tier's first candidate this request did not find unservable. The usage
	// writer prices the request's tokens at it (baseline_cost_usd), which is
	// how a report shows what routing saved. Empty when there is no such
	// candidate.
	BaselineModel string `json:"baseline_model,omitempty"`
	// FallbackFrom: the models of this same request that were tried before
	// this one and could not answer, in order. Absent on the first attempt.
	FallbackFrom []string `json:"fallback_from,omitempty"`
	// Rule is the policy rule that decided, and RuleMode whether it is on or a
	// canary; RuleTrials are the rules that matched before it without deciding.
	Rule       string      `json:"rule,omitempty"`
	RuleMode   RuleMode    `json:"rule_mode,omitempty"`
	RuleTrials []RuleTrial `json:"rule_trials,omitempty"`

	alternates      []Alternate
	afterEscalation bool
	remember        func(Alternate)
}

type Alternate struct {
	Model    string
	Tier     string
	TierRank int
	Observed bool
}

const maxAlternates = 2

func (d *Decision) Alternates() []Alternate {
	if d == nil {
		return nil
	}
	return d.alternates
}

func (d *Decision) WithAlternates(alternates ...Alternate) *Decision {
	d.alternates = alternates
	return d
}

func (d *Decision) UseAlternate(i int) *Decision {
	next := *d
	alt := d.alternates[i]
	next.FallbackFrom = append(next.FallbackFrom, d.Model)
	for _, tried := range d.alternates[:i] {
		next.FallbackFrom = append(next.FallbackFrom, tried.Model)
	}
	next.Model, next.Tier, next.TierRank = alt.Model, alt.Tier, alt.TierRank
	next.AccessPolicyObserved = alt.Observed
	next.PickedBy, next.Sticky, next.ContextWindowIgnored = "", false, false
	if d.remember != nil {
		d.remember(alt)
	}
	return &next
}

func (d *Decision) JSON() json.RawMessage {
	raw, err := json.Marshal(d)
	if err != nil {
		return nil
	}
	return raw
}

type NoCandidateError struct {
	Denied   bool
	Rejected []Rejection
}

func (e *NoCandidateError) Error() string {
	if e.Denied {
		return fmt.Sprintf("%s: no candidate model is permitted by the organization's access policies", VirtualModelID)
	}
	return fmt.Sprintf("%s: no candidate model is available", VirtualModelID)
}

const (
	classificationCacheSize   = 8192
	classificationCacheTTL    = 15 * time.Minute
	classificationCacheMaxAge = time.Hour
	maxClassifierErrorLen     = 200
	classifierBackoff         = 30 * time.Second
	accessPolicyCacheTTL      = 15 * time.Second
)

var errClassifierSkipped = errors.New("not classified: this call generates nothing, and its turns had not been classified yet")

type Router struct {
	policies   *Service
	classifier Classifier
	resolver   Resolver
	access     AccessPolicies
	cache      *ttlCache[string, cachedClassification]
	accessSets *ttlCache[string, accesspolicy.Set]
	sessions   *sessionMemory
	now        func() time.Time
	spend      EscalationSpendReader
	spendCache *ttlCache[string, cachedSpend]

	flightMu sync.Mutex
	flights  map[string]*classifyFlight

	backoffMu sync.Mutex
	backoff   map[string]time.Time
}

func NewRouter(policies *Service, classifier Classifier, resolver Resolver, access AccessPolicies) *Router {
	return &Router{
		policies:   policies,
		classifier: classifier,
		resolver:   resolver,
		access:     access,
		cache:      newSlidingTTLCache[string, cachedClassification](classificationCacheSize, classificationCacheTTL, classificationCacheMaxAge, nil),
		accessSets: newTTLCache[string, accesspolicy.Set](classificationCacheSize, accessPolicyCacheTTL, nil),
		sessions:   newSessionMemory(nil),
		now:        time.Now,
		spendCache: newTTLCache[string, cachedSpend](classificationCacheSize, escalationSpendCacheTTL, nil),
		backoff:    map[string]time.Time{},
		flights:    map[string]*classifyFlight{},
	}
}

func (r *Router) Enabled(ctx context.Context, organizationID uint) (*Policy, bool) {
	if r == nil || r.policies == nil {
		return nil, false
	}
	p, err := r.policies.Effective(ctx, organizationID)
	if err != nil || p == nil || !p.Enabled {
		return nil, false
	}
	return p, true
}

func (r *Router) Route(ctx context.Context, req Request) (*Decision, error) {
	if r == nil || r.policies == nil {
		return nil, nil
	}
	policy, err := r.policies.Effective(ctx, req.Subject.OrganizationID)
	if err != nil {
		return nil, err
	}
	if policy == nil || !policy.Enabled {
		return nil, nil
	}
	d, err := r.route(ctx, policy, req, true)
	observeDecision(d, err)
	return d, err
}

func (r *Router) Preview(ctx context.Context, policy *Policy, req Request) (*Decision, error) {
	return r.route(ctx, policy, req, false)
}

func (r *Router) route(ctx context.Context, policy *Policy, req Request, live bool) (*Decision, error) {
	d := &Decision{
		Requested:     VirtualModelID,
		Classifier:    policy.ClassifierModel,
		PolicyScope:   policy.Scope(),
		PolicyVersion: policy.Version,
	}
	set, err := r.accessPolicies(ctx, req.Subject)
	if err != nil {
		return nil, fmt.Errorf("load access policies: %w", err)
	}
	turns := humanTurnsOf(req.Dialect, req.Body)
	var session sessionRef
	if live {
		session = refOf(req.Subject, req.Session, turns)
	}
	prevRank := r.previousTurn(policy, req, session, d)

	var pin uint
	if c := req.Continuation; c != nil {
		pin = c.ProviderID
		if r.keepConversationModel(ctx, policy, c, set, req.EstimatedInputTokens, d) {
			return r.decided(ctx, policy, req, set, session, d), nil
		}
	}

	prefs := preference{dialect: req.Dialect, native: policy.PreferNativeAPI}
	start, judged := 0, false
	judge := func() (string, preference) {
		if !judged {
			judged = true
			start, prefs.task = r.judge(ctx, policy, req, turns, live, prevRank, d)
		}
		if d.ClassifiedTier == "" {
			return "", prefs
		}
		return policy.Tiers[start].Name, prefs
	}
	rule := r.matchRules(ctx, ruleMatch{policy: policy, req: req, set: set, session: session, turns: turns, pin: pin, live: live, judge: judge}, d)
	var models []string
	if rule != nil {
		d.Rule, d.RuleMode, d.Reason = rule.Name, rule.Mode, ReasonRule
		start, models = policy.ruleStart(*rule), rule.Use.Models
	} else {
		judge()
	}
	if err := r.place(ctx, policy, start, models, set, req.EstimatedInputTokens, pin, prefs, d); err != nil {
		return d, err
	}
	if d.ContinuationUnpinned {
		pin = 0
	}
	if rule == nil {
		r.stick(ctx, policy, req, set, pin, prevRank, d)
	}
	if live && !req.CacheOnly && req.Continuation == nil {
		d.alternates = r.alternates(ctx, policy, set, req.EstimatedInputTokens, prefs, d)
	}
	return r.decided(ctx, policy, req, set, session, d), nil
}

func (r *Router) judge(ctx context.Context, policy *Policy, req Request, turns []string, live bool, prevRank int, d *Decision) (start int, applied string) {
	start = policy.FallbackIndex()
	state := stateOf(turns)
	if state.Empty() {
		d.Reason = ReasonNoRequestText
	} else if cls, src, err := r.classify(ctx, policy, req.Subject, state, live, req.CacheOnly); errors.Is(err, errClassifierSkipped) {
		d.Reason = ReasonClassifierSkipped
	} else if err != nil {
		d.Reason = ReasonClassifierFailed
		d.ClassifierError = truncate(err.Error(), maxClassifierErrorLen)
	} else if i := policy.TierIndex(strings.ToLower(strings.TrimSpace(cls.Choice))); i < 0 {
		d.Reason = ReasonClassifierFailed
		d.ClassifierError = truncate(fmt.Sprintf("classifier chose %q, which is not a tier", cls.Choice), maxClassifierErrorLen)
	} else {
		confidence := cls.Confidence
		d.ClassifiedTier = policy.Tiers[i].Name
		d.Confidence = &confidence
		d.Probabilities = cls.Probabilities
		d.ClassifierVersion = cls.Version
		d.Cached = src != sourceCalled
		d.Coalesced = src == sourceCoalesced
		if !d.Cached {
			d.ClassifierInputTokens = cls.InputTokens
			d.ClassifierLatencyMS = cls.Latency.Milliseconds()
		}
		d.Reason = ReasonClassified
		start = i
		if confidence < policy.MinConfidence && i < len(policy.Tiers)-1 {
			start = i + 1
			d.Reason = ReasonLowConfidence
		}
		if ans, ok := cls.Extra[TaskQuestionID]; ok {
			if task := strings.ToLower(strings.TrimSpace(ans.Choice)); policy.TaskIndex(task) >= 0 {
				taskConfidence := ans.Confidence
				d.Task, d.TaskConfidence = task, &taskConfidence
				if taskConfidence >= policy.TaskMinConfidence {
					d.TaskApplied = true
					applied = task
				}
			}
		}
		if ans, ok := cls.Extra[CorrectionQuestionID]; ok && ans.Noul != nil {
			p := *ans.Noul
			d.CorrectionProbability = &p
			d.Correction = p >= correctionThreshold
		}
	}

	if d.Correction && policy.EscalateOnCorrection && prevRank >= 0 {
		if floor := min(prevRank+1, len(policy.Tiers)-1); start < floor {
			start = floor
			d.Reason = ReasonCorrectionEscalated
		}
	}
	return r.escalateToolFailures(ctx, policy, req, start, d), applied
}

func (r *Router) place(ctx context.Context, policy *Policy, start int, models []string, set accesspolicy.Set, estimated int, pin uint, prefs preference, d *Decision) error {
	err := r.pick(ctx, policy, start, models, set, estimated, pin, prefs, d)
	var nc *NoCandidateError
	if pin != 0 && errors.As(err, &nc) {
		d.ContinuationUnpinned = true
		err = r.pick(ctx, policy, start, models, set, estimated, 0, prefs, d)
	}
	return err
}

func (r *Router) stick(ctx context.Context, policy *Policy, req Request, set accesspolicy.Set, pin uint, prevRank int, d *Decision) {
	if d.Correction || d.afterEscalation || prevRank < 0 || d.Model == d.PreviousModel || d.TierRank > prevRank ||
		policy.StickyMinContextTokens <= 0 || req.EstimatedInputTokens < policy.StickyMinContextTokens {
		return
	}
	reason, observed := r.check(ctx, d.PreviousModel, set, req.EstimatedInputTokens, pin)
	if reason != "" {
		return
	}
	d.Model, d.Tier, d.TierRank = d.PreviousModel, policy.Tiers[prevRank].Name, prevRank
	d.AccessPolicyObserved = observed
	d.ContextWindowIgnored = false
	d.PickedBy = ""
	d.Sticky = true
}

func (r *Router) previousTurn(policy *Policy, req Request, session sessionRef, d *Decision) int {
	prev := r.sessions.previous(session)
	if m := strings.ToLower(strings.TrimSpace(req.PreviousModel)); m != "" {
		prev = &sessionTurn{model: m, rank: -1}
	}
	if prev == nil {
		return -1
	}
	d.PreviousModel, d.afterEscalation = prev.model, prev.escalated
	hint := -1
	if prev.policyScope == policy.Scope() && prev.policyVersion == policy.Version {
		hint = prev.rank
	}
	rank := policy.modelTier(prev.model, hint)
	switch {
	case rank >= 0:
		d.PreviousTier, d.PreviousTierRank = policy.Tiers[rank].Name, &rank
	case prev.tier != "":
		recorded := prev.rank
		d.PreviousTier, d.PreviousTierRank = prev.tier, &recorded
	}
	return rank
}

func (r *Router) decided(ctx context.Context, policy *Policy, req Request, set accesspolicy.Set, session sessionRef, d *Decision) *Decision {
	d.BaselineModel = r.baselineModel(ctx, policy, set, req.EstimatedInputTokens, d)
	if !req.CacheOnly {
		d.remember = func(served Alternate) {
			r.sessions.record(session, sessionTurn{
				model: served.Model, tier: served.Tier, rank: served.TierRank,
				policyScope: policy.Scope(), policyVersion: policy.Version, escalated: d.Reason == ReasonToolFailuresEscalated,
			})
		}
		d.remember(Alternate{Model: d.Model, Tier: d.Tier, TierRank: d.TierRank})
	}
	return d
}

func (r *Router) alternates(ctx context.Context, policy *Policy, set accesspolicy.Set, estimated int, prefs preference, d *Decision) []Alternate {
	passed := map[string]bool{d.Model: true}
	for _, rj := range d.Rejected {
		passed[rj.Model] = true
	}
	var out []Alternate
	for _, ti := range walkFrom(d.TierRank, len(policy.Tiers)) {
		tier := policy.Tiers[ti]
		for _, m := range prefs.order(tier) {
			if passed[m] {
				continue
			}
			passed[m] = true
			reason, observed := r.check(ctx, m, set, estimated, 0)
			if reason != "" {
				continue
			}
			out = append(out, Alternate{Model: m, Tier: tier.Name, TierRank: ti, Observed: observed})
			if len(out) == maxAlternates {
				return out
			}
		}
	}
	return out
}

func walkFrom(start, tiers int) []int {
	order := make([]int, 0, tiers)
	for i := start; i < tiers; i++ {
		order = append(order, i)
	}
	for i := start - 1; i >= 0; i-- {
		order = append(order, i)
	}
	return order
}

func (r *Router) baselineModel(ctx context.Context, policy *Policy, set accesspolicy.Set, estimated int, d *Decision) string {
	strongest := len(policy.Tiers) - 1
	if strongest < 0 {
		return ""
	}
	if d.TierRank == strongest {
		return d.Model
	}
	refused := make(map[string]bool, len(d.Rejected))
	for _, rj := range d.Rejected {
		if rj.Reason != RejectOtherProvider {
			refused[rj.Model] = true
		}
	}
	for _, m := range policy.Tiers[strongest].Models {
		if refused[m] {
			continue
		}
		if reason, _ := r.check(ctx, m, set, estimated, 0); reason == "" {
			return m
		}
	}
	return ""
}

func (r *Router) keepConversationModel(ctx context.Context, policy *Policy, c *Continuation, set accesspolicy.Set, estimated int, d *Decision) bool {
	model := strings.ToLower(strings.TrimSpace(c.Model))
	if model == "" {
		return false
	}
	for ti, t := range policy.Tiers {
		for _, m := range t.Models {
			if m != model {
				continue
			}
			reason, observed := r.check(ctx, m, set, estimated, c.ProviderID)
			if reason != "" {
				return false
			}
			d.Model, d.Tier, d.TierRank, d.Reason = m, t.Name, ti, ReasonContinuation
			d.AccessPolicyObserved = observed
			return true
		}
	}
	return false
}

func (r *Router) accessPolicies(ctx context.Context, s Subject) (accesspolicy.Set, error) {
	if r.access == nil {
		return accesspolicy.NewSet(), nil
	}
	team := uint(0)
	if s.TeamID != nil {
		team = *s.TeamID
	}
	key := fmt.Sprintf("%d|%d|%d|%s", s.OrganizationID, team, s.UserID, s.APIKeyID)
	if set, ok := r.accessSets.get(key); ok {
		return set, nil
	}
	set, err := r.access.Load(ctx, s)
	if err != nil {
		return accesspolicy.Set{}, err
	}
	r.accessSets.put(key, set)
	return set, nil
}

func (r *Router) pick(ctx context.Context, policy *Policy, start int, models []string, set accesspolicy.Set, estimated int, pin uint, prefs preference, d *Decision) error {
	var rejected []Rejection
	denied, considered := 0, 0
	var lastResort *Rejection
	var lastResortRank int
	var lastResortObserved bool
	for _, c := range policy.candidates(start, models, prefs) {
		considered++
		tier := policy.Tiers[c.rank]
		reason, observed := r.check(ctx, c.model, set, estimated, pin)
		if reason == "" {
			d.Model, d.Tier, d.TierRank = c.model, tier.Name, c.rank
			d.AccessPolicyObserved = observed
			d.Rejected = capRejections(rejected)
			if len(models) == 0 {
				d.PickedBy = prefs.pickedBy(tier, c.model, d.Rejected)
			}
			return nil
		}
		if reason == RejectAccessPolicy {
			denied++
		}
		if reason == RejectContextWindow && lastResort == nil {
			lastResort = &Rejection{Model: c.model, Tier: tier.Name}
			lastResortRank = c.rank
			lastResortObserved = observed
		}
		rejected = append(rejected, Rejection{Model: c.model, Tier: tier.Name, Reason: reason})
	}
	if lastResort != nil {
		d.Model, d.Tier, d.TierRank = lastResort.Model, lastResort.Tier, lastResortRank
		d.AccessPolicyObserved = lastResortObserved
		d.ContextWindowIgnored = true
		d.Rejected = capRejections(rejected)
		return nil
	}
	d.Rejected = capRejections(rejected)
	return &NoCandidateError{Denied: considered > 0 && denied == considered, Rejected: d.Rejected}
}

type candidate struct {
	model string
	rank  int
}

func (p *Policy) candidates(start int, models []string, prefs preference) []candidate {
	var out []candidate
	for _, m := range models {
		out = append(out, candidate{model: m, rank: p.modelTier(m, -1)})
	}
	for _, ti := range walkFrom(start, len(p.Tiers)) {
		for _, m := range prefs.order(p.Tiers[ti]) {
			if !slices.Contains(models, m) {
				out = append(out, candidate{model: m, rank: ti})
			}
		}
	}
	return out
}

type preference struct {
	task    string
	dialect Dialect
	native  bool
}

func (p preference) order(tier Tier) []string {
	if p.task == "" && !p.native {
		return tier.Models
	}
	out := append([]string(nil), tier.Models...)
	sort.SliceStable(out, func(i, j int) bool { return p.rank(tier, out[i]) < p.rank(tier, out[j]) })
	return out
}

func (p preference) rank(tier Tier, model string) int {
	rank := 0
	if !tier.StrongAt(model, p.task) {
		rank += 2
	}
	if p.native && !nativeAPI(model, p.dialect) {
		rank++
	}
	return rank
}

func (p preference) pickedBy(tier Tier, model string, rejected []Rejection) string {
	refused := make(map[string]bool, len(rejected))
	for _, rj := range rejected {
		if rj.Tier == tier.Name {
			refused[rj.Model] = true
		}
	}
	for _, m := range tier.Models {
		if refused[m] {
			continue
		}
		if m == model {
			return ""
		}
		break
	}
	if tier.StrongAt(model, p.task) {
		return PickedByStrength
	}
	if p.native && nativeAPI(model, p.dialect) {
		return PickedByNativeAPI
	}
	return ""
}

func nativeAPI(model string, dialect Dialect) bool {
	switch dialect {
	case DialectMessages:
		return strings.HasPrefix(model, "anthropic/")
	case DialectResponses:
		return strings.HasPrefix(model, "openai/")
	default:
	}
	return false
}

func (r *Router) check(ctx context.Context, modelID string, set accesspolicy.Set, estimated int, pin uint) (string, bool) {
	if r.resolver == nil {
		return RejectUnavailable, false
	}
	pm, provider, err := r.resolver.SelectProviderModelForModelPublicID(ctx, modelID)
	if err != nil || pm == nil || provider == nil {
		return RejectUnavailable, false
	}
	if provider.Kind == domainmodel.ProviderJev {
		return RejectNotGenerative, false
	}
	if pin != 0 && provider.ID != pin {
		return RejectOtherProvider, false
	}
	decision := set.AllowsModel(pm.ModelPublicID, provider.PublicID)
	if !decision.Allowed && decision.Enforced {
		return RejectAccessPolicy, false
	}
	observed := !decision.Allowed
	if estimated > 0 && pm.TokenLimits != nil && pm.TokenLimits.ContextLength > 0 && estimated > pm.TokenLimits.ContextLength {
		return RejectContextWindow, observed
	}
	return "", observed
}

func capRejections(r []Rejection) []Rejection {
	if len(r) > maxRecordedRejections {
		return r[:maxRecordedRejections]
	}
	return r
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
