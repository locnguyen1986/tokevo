package modelrouter

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

const VirtualModelID = domainmodel.VirtualAutoModelID

func IsVirtualModel(model string) bool {
	return strings.EqualFold(strings.TrimSpace(model), VirtualModelID)
}

const (
	DefaultClassifierModel   = "jev/jev-latest"
	DefaultMinConfidence     = 0.5
	DefaultClassifierTimeout = 1500 * time.Millisecond

	MinClassifierTimeout = 100 * time.Millisecond
	MaxClassifierTimeout = 10 * time.Second
	MinTiers             = 2
	MaxTiers             = 6
	MaxModelsPerTier     = 8
	MaxTierDescription   = 600

	DefaultTaskMinConfidence = 0.5
	MinTasks                 = 2
	MaxTasks                 = 12
	MaxTaskDescription       = 300

	DefaultStickyMinContextTokens = 20000
	MaxStickyMinContextTokens     = 2000000
)

var tierNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

type Tier struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Models      []string            `json:"models"`
	Strengths   map[string][]string `json:"strengths,omitempty"`
}

func (t Tier) StrongAt(model, task string) bool {
	if task == "" {
		return false
	}
	for _, s := range t.Strengths[model] {
		if s == task {
			return true
		}
	}
	return false
}

type Task struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type Policy struct {
	ID                     uint
	OrganizationID         *uint
	Enabled                bool
	ClassifierModel        string
	MinConfidence          float64
	ClassifierTimeout      time.Duration
	FallbackTier           string
	Tiers                  []Tier
	Tasks                  []Task
	TaskMinConfidence      float64
	PreferNativeAPI        bool
	EscalateOnCorrection   bool
	EscalateOnToolFailures *ToolFailureEscalation
	StickyMinContextTokens int
	Rules                  []Rule
	Version                int
	UpdatedBy              *uint
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

func (p *Policy) Scope() string {
	if p.OrganizationID != nil {
		return "organization"
	}
	return "platform"
}

func (p *Policy) TaskIndex(name string) int {
	for i, t := range p.Tasks {
		if t.Name == name {
			return i
		}
	}
	return -1
}

func (p *Policy) TierIndex(name string) int {
	for i, t := range p.Tiers {
		if t.Name == name {
			return i
		}
	}
	return -1
}

func (p *Policy) AsksCorrection() bool {
	return p.EscalateOnCorrection || p.StickyMinContextTokens > 0
}

func (p *Policy) modelTier(model string, rank int) int {
	if rank >= 0 && rank < len(p.Tiers) && slices.Contains(p.Tiers[rank].Models, model) {
		return rank
	}
	for i, t := range p.Tiers {
		if slices.Contains(t.Models, model) {
			return i
		}
	}
	return -1
}

func (p *Policy) FallbackIndex() int {
	if i := p.TierIndex(p.FallbackTier); i >= 0 {
		return i
	}
	return len(p.Tiers) - 1
}

func (p *Policy) Normalize() {
	p.ClassifierModel = strings.ToLower(strings.TrimSpace(p.ClassifierModel))
	p.FallbackTier = strings.ToLower(strings.TrimSpace(p.FallbackTier))
	for i := range p.Tiers {
		t := &p.Tiers[i]
		t.Name = strings.ToLower(strings.TrimSpace(t.Name))
		t.Description = strings.TrimSpace(t.Description)
		models := make([]string, 0, len(t.Models))
		for _, m := range t.Models {
			if m = strings.ToLower(strings.TrimSpace(m)); m != "" {
				models = append(models, m)
			}
		}
		t.Models = models
		if len(t.Strengths) > 0 {
			strengths := make(map[string][]string, len(t.Strengths))
			for m, tasks := range t.Strengths {
				m = strings.ToLower(strings.TrimSpace(m))
				var kept []string
				for _, task := range tasks {
					if task = strings.ToLower(strings.TrimSpace(task)); task != "" {
						kept = append(kept, task)
					}
				}
				if m != "" && len(kept) > 0 {
					strengths[m] = append(strengths[m], kept...)
				}
			}
			t.Strengths = strengths
		}
		if len(t.Strengths) == 0 {
			t.Strengths = nil
		}
	}
	for i := range p.Tasks {
		p.Tasks[i].Name = strings.ToLower(strings.TrimSpace(p.Tasks[i].Name))
		p.Tasks[i].Description = strings.TrimSpace(p.Tasks[i].Description)
	}
	for i := range p.Rules {
		p.Rules[i].normalize()
	}
}

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalid(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

func (p *Policy) Validate() error {
	if p.ClassifierModel == "" {
		return invalid("classifier_model is required")
	}
	if IsVirtualModel(p.ClassifierModel) {
		return invalid("classifier_model cannot be %s", VirtualModelID)
	}
	if p.MinConfidence < 0 || p.MinConfidence > 1 {
		return invalid("min_confidence must be between 0 and 1")
	}
	if p.ClassifierTimeout < MinClassifierTimeout || p.ClassifierTimeout > MaxClassifierTimeout {
		return invalid("classifier_timeout_ms must be between %d and %d",
			MinClassifierTimeout.Milliseconds(), MaxClassifierTimeout.Milliseconds())
	}
	if len(p.Tiers) < MinTiers || len(p.Tiers) > MaxTiers {
		return invalid("a policy needs between %d and %d tiers, ordered cheapest first", MinTiers, MaxTiers)
	}
	names := make(map[string]bool, len(p.Tiers))
	for i, t := range p.Tiers {
		if !tierNamePattern.MatchString(t.Name) {
			return invalid("tiers[%d].name %q must be 1-32 characters of a-z, 0-9, '_' or '-'", i, t.Name)
		}
		if names[t.Name] {
			return invalid("tier name %q is used twice", t.Name)
		}
		names[t.Name] = true
		if t.Description == "" {
			return invalid("tier %q needs a description: it is what the classifier judges the request against", t.Name)
		}
		if len([]rune(t.Description)) > MaxTierDescription {
			return invalid("tier %q description is longer than %d characters", t.Name, MaxTierDescription)
		}
		if len(t.Models) == 0 || len(t.Models) > MaxModelsPerTier {
			return invalid("tier %q needs between 1 and %d models", t.Name, MaxModelsPerTier)
		}
		seen := make(map[string]bool, len(t.Models))
		for _, m := range t.Models {
			if IsVirtualModel(m) {
				return invalid("tier %q cannot route to %s itself", t.Name, VirtualModelID)
			}
			if seen[m] {
				return invalid("tier %q lists %q twice", t.Name, m)
			}
			seen[m] = true
		}
	}
	if p.FallbackTier != "" && !names[p.FallbackTier] {
		return invalid("fallback_tier %q is not one of the tiers", p.FallbackTier)
	}
	if p.StickyMinContextTokens < 0 || p.StickyMinContextTokens > MaxStickyMinContextTokens {
		return invalid("sticky_min_context_tokens must be between 0 (off) and %d", MaxStickyMinContextTokens)
	}
	if err := p.EscalateOnToolFailures.validate(); err != nil {
		return err
	}
	if err := p.validateTasks(); err != nil {
		return err
	}
	return p.validateRules()
}

func (p *Policy) validateTasks() error {
	if p.TaskMinConfidence < 0 || p.TaskMinConfidence > 1 {
		return invalid("task_min_confidence must be between 0 and 1")
	}
	if len(p.Tasks) > 0 && (len(p.Tasks) < MinTasks || len(p.Tasks) > MaxTasks) {
		return invalid("tasks: a policy names between %d and %d kinds of work, or none", MinTasks, MaxTasks)
	}
	tasks := make(map[string]bool, len(p.Tasks))
	for i, t := range p.Tasks {
		if !tierNamePattern.MatchString(t.Name) {
			return invalid("tasks[%d].name %q must be 1-32 characters of a-z, 0-9, '_' or '-'", i, t.Name)
		}
		if tasks[t.Name] {
			return invalid("task %q is named twice", t.Name)
		}
		tasks[t.Name] = true
		if t.Description == "" {
			return invalid("task %q needs a description: it is what the classifier judges the request against", t.Name)
		}
		if len([]rune(t.Description)) > MaxTaskDescription {
			return invalid("task %q description is longer than %d characters", t.Name, MaxTaskDescription)
		}
	}
	for _, tier := range p.Tiers {
		if len(tier.Strengths) == 0 {
			continue
		}
		if len(p.Tasks) == 0 {
			return invalid("tier %q lists strengths, but the policy names no kinds of work (tasks) for them to refer to", tier.Name)
		}
		listed := make(map[string]bool, len(tier.Models))
		for _, m := range tier.Models {
			listed[m] = true
		}
		for m, strong := range tier.Strengths {
			if !listed[m] {
				return invalid("tier %q lists strengths for %q, which is not one of its models", tier.Name, m)
			}
			seen := make(map[string]bool, len(strong))
			for _, task := range strong {
				if !tasks[task] {
					return invalid("tier %q: %q is not one of the policy's kinds of work", tier.Name, task)
				}
				if seen[task] {
					return invalid("tier %q lists %q twice for %q", tier.Name, task, m)
				}
				seen[task] = true
			}
		}
	}
	return nil
}

func DefaultTiers() []Tier {
	return []Tier{
		{Name: "fast", Description: "A small, fast model is enough: greetings, thanks, short factual lookups, " +
			"one-line commands, typo fixes, format conversion, trivial renames or edits.", Models: []string{}},
		{Name: "balanced", Description: "A capable mid-size model is needed: ordinary coding tasks such as writing " +
			"a function with tests, fixing a clear bug, writing a query, explaining or refactoring a small piece " +
			"of code, a short comparison.", Models: []string{}},
		{Name: "frontier", Description: "The strongest model is needed: deep multi-step reasoning, system or " +
			"architecture design with trade-offs, subtle concurrency or distributed-systems bugs, security " +
			"review, proofs, large migrations or refactors.", Models: []string{}},
	}
}

func DefaultTasks() []Task {
	return []Task{
		{Name: "chat", Description: "Conversation or a quick fact: greetings, thanks, a short factual or how-to question with no real work."},
		{Name: "coding", Description: "Writing, editing, explaining or testing ordinary code, scripts, queries, configs or CI files."},
		{Name: "frontend", Description: "User-interface work: web or mobile UI components, HTML/CSS, layout, styling, accessibility, front-end performance."},
		{Name: "debugging", Description: "Finding the cause of a specific failure, error, leak or wrong behaviour and fixing it."},
		{Name: "architecture", Description: "System design, trade-offs between approaches, large migrations or refactoring plans."},
		{Name: "security", Description: "Security review, vulnerabilities, threat analysis, authentication or authorization safety."},
		{Name: "math", Description: "Mathematics, proofs, derivations, formal reasoning or algorithm complexity."},
		{Name: "writing", Description: "Prose for people: translation, proofreading, commit messages, release notes, docs, posts, emails."},
		{Name: "research", Description: "Comparing options, synthesising information or analysing a long document to reach conclusions."},
		{Name: "other", Description: "Anything the other kinds do not describe."},
	}
}
