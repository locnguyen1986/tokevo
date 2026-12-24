package guardrail

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"time"
	"unicode/utf8"
)

type Action string

const (
	ActionAllow Action = "allow"
	ActionFlag  Action = "flag"
	ActionMask  Action = "mask"
	ActionCloak Action = "cloak"
	ActionBlock Action = "block"
)

func (a Action) severity() int {
	switch a {
	case ActionBlock:
		return 4
	case ActionCloak:
		return 3
	case ActionMask:
		return 2
	case ActionFlag:
		return 1
	}
	return 0
}

func Stricter(a, b Action) Action {
	if b.severity() > a.severity() {
		return b
	}
	return a
}

func (a Action) valid() bool { return a.severity() > 0 }

type Stage string

const (
	StageInput  Stage = "input"
	StageOutput Stage = "output"
	StageBoth   Stage = "both"
)

func (s Stage) covers(at Stage) bool { return s == StageBoth || s == at }

type RuleType string

const (
	RuleSecrets         RuleType = "secrets"
	RulePII             RuleType = "pii"
	RuleKeyword         RuleType = "keyword"
	RuleRegex           RuleType = "regex"
	RuleMaxChars        RuleType = "max_chars"
	RulePromptInjection RuleType = "prompt_injection"
	RuleToolCall        RuleType = "tool_call"
)

const (
	BlockScopeWhole  = "whole_request"
	BlockScopeLatest = "latest_turn"
)

const (
	SegmentsUntrusted = "untrusted"
	SegmentsAll       = "all"
)

const (
	MaxRules          = 32
	MaxCustomEntities = 25
	MaxPatterns       = 100
	MaxPatternBytes   = 10 << 10
	MaxKeywords       = 1000
	MaxNameLen        = 64
	DefaultThreshold  = 0.5
)

type CustomEntity struct {
	Name     string `json:"name"`
	Pattern  string `json:"pattern"`
	Checksum string `json:"checksum,omitempty"`
	MaskWith string `json:"mask_with,omitempty"`
}

type Rule struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Type    RuleType `json:"type"`
	Stage   Stage    `json:"stage"`
	Action  Action   `json:"action"`
	Enabled bool     `json:"enabled"`

	Entities      []string          `json:"entities,omitempty"`
	EntityActions map[string]Action `json:"entity_actions,omitempty"`
	Custom        []CustomEntity    `json:"custom,omitempty"`
	Threshold     float64           `json:"threshold,omitempty"`
	Exclude       []string          `json:"exclude,omitempty"`
	Words         []string          `json:"words,omitempty"`
	WholeWord     bool              `json:"whole_word,omitempty"`
	Patterns      []string          `json:"patterns,omitempty"`
	MaskWith      string            `json:"mask_with,omitempty"`
	Limit         int               `json:"limit,omitempty"`
	Segments      string            `json:"segments,omitempty"`
	BlockScope    string            `json:"block_scope,omitempty"`
	Tools         []string          `json:"tools,omitempty"`
	Arguments     []ToolArgument    `json:"arguments,omitempty"`
}

type Policy struct {
	ID                   int64     `json:"-"`
	PublicID             string    `json:"id"`
	OrganizationID       uint      `json:"-"`
	Name                 string    `json:"name"`
	Description          string    `json:"description"`
	Enabled              bool      `json:"enabled"`
	IsDefault            bool      `json:"is_default"`
	Rules                []Rule    `json:"rules"`
	AllowUnscreenedVoice bool      `json:"allow_unscreened_voice"`
	Version              int       `json:"version"`
	CreatedBy            string    `json:"created_by"`
	UpdatedBy            string    `json:"updated_by"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

type PolicyVersion struct {
	Version              int       `json:"version"`
	Name                 string    `json:"name"`
	Enabled              bool      `json:"enabled"`
	Rules                []Rule    `json:"rules"`
	AllowUnscreenedVoice bool      `json:"allow_unscreened_voice"`
	ChangedBy            string    `json:"changed_by"`
	ChangedAt            time.Time `json:"changed_at"`
	ChangeNote           string    `json:"change_note,omitempty"`
}

var ErrInvalid = errors.New("invalid guardrail")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

var ruleIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,47}$`)
var customNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

func (p *Policy) Normalize() error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > MaxNameLen {
		return invalid("name must be 1-%d characters", MaxNameLen)
	}
	if len(p.Description) > 500 {
		return invalid("description must be at most 500 characters")
	}
	if len(p.Rules) > MaxRules {
		return invalid("a guardrail holds at most %d rules", MaxRules)
	}
	seen := map[string]bool{}
	for i := range p.Rules {
		r := &p.Rules[i]
		if r.ID == "" {
			r.ID = fmt.Sprintf("%s-%d", strings.ReplaceAll(string(r.Type), "_", "-"), i+1)
		}
		if !ruleIDPattern.MatchString(r.ID) {
			return invalid("rule id %q must be lowercase letters, digits, - or _", r.ID)
		}
		if seen[r.ID] {
			return invalid("rule id %q is used twice", r.ID)
		}
		seen[r.ID] = true
		if err := r.normalize(); err != nil {
			return invalid("rule %s: %s", r.ID, strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": "))
		}
	}
	if p.Rules == nil {
		p.Rules = []Rule{}
	}
	return nil
}

func (r *Rule) normalize() error {
	if r.Stage == "" {
		r.Stage = StageInput
	}
	if r.Stage != StageInput && r.Stage != StageOutput && r.Stage != StageBoth {
		return invalid("stage must be input, output or both")
	}
	if r.Action == "" {
		r.Action = ActionFlag
	}
	if !r.Action.valid() && (r.Action != ActionAllow || r.Type != RuleToolCall) {
		return invalid("action must be flag, mask, cloak or block")
	}
	if r.BlockScope == "" {
		r.BlockScope = BlockScopeWhole
	}
	if r.BlockScope != BlockScopeWhole && r.BlockScope != BlockScopeLatest {
		return invalid("block_scope must be whole_request or latest_turn")
	}
	if len(r.Name) > 80 {
		return invalid("name must be at most 80 characters")
	}
	switch r.Type {
	case RuleSecrets:
		if r.Action == ActionCloak {
			return invalid("secrets are masked or blocked, never cloaked")
		}
	case RulePII:
		if len(r.Entities) == 0 && len(r.Custom) == 0 {
			return invalid("choose at least one entity")
		}
		if len(r.Custom) > MaxCustomEntities {
			return invalid("at most %d custom entities", MaxCustomEntities)
		}
		known := map[string]bool{}
		for _, e := range r.Entities {
			if _, ok := entityCatalog[e]; !ok {
				return invalid("unknown entity %q", e)
			}
			known[e] = true
		}
		for i := range r.Custom {
			ce := &r.Custom[i]
			if !customNamePattern.MatchString(ce.Name) {
				return invalid("custom entity name %q must be lowercase letters, digits or _", ce.Name)
			}
			if _, clash := entityCatalog[ce.Name]; clash || known[ce.Name] {
				return invalid("custom entity %q clashes with another entity", ce.Name)
			}
			if err := checkPattern(ce.Pattern); err != nil {
				return err
			}
			if ce.Checksum != "" && ce.Checksum != "luhn" {
				return invalid("custom entity checksum must be empty or luhn")
			}
			if len(ce.MaskWith) > 64 {
				return invalid("mask_with must be at most 64 characters")
			}
			known[ce.Name] = true
		}
		for e, a := range r.EntityActions {
			if !known[e] {
				return invalid("entity_actions names %q, which the rule does not detect", e)
			}
			if !a.valid() {
				return invalid("entity_actions[%s] must be flag, mask, cloak or block", e)
			}
		}
		if r.Threshold == 0 {
			r.Threshold = DefaultThreshold
		}
		if r.Threshold < 0 || r.Threshold > 1 {
			return invalid("threshold must be between 0 and 1")
		}
	case RuleKeyword:
		if len(r.Words) == 0 || len(r.Words) > MaxKeywords {
			return invalid("between 1 and %d words", MaxKeywords)
		}
		words := r.Words[:0]
		for _, w := range r.Words {
			if w = strings.TrimSpace(w); w != "" {
				words = append(words, w)
			}
		}
		if len(words) == 0 {
			return invalid("between 1 and %d words", MaxKeywords)
		}
		r.Words = words
	case RuleRegex:
		if len(r.Patterns) == 0 || len(r.Patterns) > MaxPatterns {
			return invalid("between 1 and %d patterns", MaxPatterns)
		}
		for _, pat := range r.Patterns {
			if err := checkPattern(pat); err != nil {
				return err
			}
		}
	case RuleMaxChars:
		if r.Limit <= 0 {
			return invalid("limit must be a positive number of characters")
		}
		r.Action = ActionBlock
		if r.Stage == StageOutput || r.Stage == StageBoth {
			r.Stage = StageInput
		}
	case RulePromptInjection:
		if r.Segments == "" {
			r.Segments = SegmentsUntrusted
		}
		if r.Segments != SegmentsUntrusted && r.Segments != SegmentsAll {
			return invalid("segments must be untrusted or all")
		}
		if r.Action == ActionMask || r.Action == ActionCloak {
			return invalid("prompt injection is flagged or blocked")
		}
	case RuleToolCall:
		return normalizeToolRule(r)
	default:
		return invalid("unknown rule type %q", r.Type)
	}
	return nil
}

func checkPattern(pat string) error {
	if pat == "" || len(pat) > MaxPatternBytes {
		return invalid("patterns must be 1-%d bytes", MaxPatternBytes)
	}
	if _, err := syntax.Parse(pat, syntax.Perl); err != nil {
		return invalid("pattern %q does not compile (RE2 syntax): %v", pat, err)
	}
	return nil
}

func (r *Rule) actionFor(entity string) Action {
	if a, ok := r.EntityActions[entity]; ok {
		return a
	}
	return r.Action
}
