package guardrail

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Match struct {
	RuleID   string   `json:"rule_id"`
	RuleType RuleType `json:"rule_type"`
	Entity   string   `json:"entity"`
	Action   Action   `json:"action"`
	Stage    Stage    `json:"stage"`
	Path     string   `json:"path"`
	Start    int      `json:"start"`
	End      int      `json:"end"`
	Score    float64  `json:"score"`

	value       string
	replacement string
	span        int
}

func (m Match) Value() string { return m.value }

type compiledCustom struct {
	CustomEntity
	re compiledPattern
}

type compiledPattern struct {
	*regexp.Regexp
	cut *regexp.Regexp
}

func compilePattern(pattern string) (compiledPattern, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return compiledPattern{}, err
	}
	p := compiledPattern{Regexp: re, cut: re}
	if rest := notAtStart(pattern); rest != "" {
		if p.cut, err = regexp.Compile(rest); err != nil {
			return compiledPattern{}, err
		}
	}
	return p, nil
}

func (p compiledPattern) in(sp Span) *regexp.Regexp {
	if sp.cutStart {
		return p.cut
	}
	return p.Regexp
}

type compiledRule struct {
	*Rule
	entities  map[string]bool
	custom    []compiledCustom
	patterns  []compiledPattern
	keywordRe *regexp.Regexp
	exclude   map[string]bool
}

type Compiled struct {
	Policy       *Policy
	rules        []*compiledRule
	tools        []*toolRule
	secrets      *secretEngine
	trackers     []outputTracker
	secretOutput []*compiledRule
	emailOutput  bool
}

func Compile(p *Policy) (*Compiled, error) {
	c := &Compiled{Policy: p}
	needSecrets := false
	for i := range p.Rules {
		r := &p.Rules[i]
		if !r.Enabled {
			continue
		}
		if r.Type == RuleToolCall {
			tr, err := compileToolRule(r)
			if err != nil {
				return nil, err
			}
			c.tools = append(c.tools, tr)
			continue
		}
		cr := &compiledRule{Rule: r, entities: map[string]bool{}, exclude: map[string]bool{}}
		for _, e := range r.Entities {
			cr.entities[e] = true
		}
		for _, ce := range r.Custom {
			re, err := compilePattern(ce.Pattern)
			if err != nil {
				return nil, invalid("custom entity %s: %v", ce.Name, err)
			}
			cr.custom = append(cr.custom, compiledCustom{CustomEntity: ce, re: re})
		}
		for _, pat := range r.Patterns {
			re, err := compilePattern(pat)
			if err != nil {
				return nil, invalid("pattern %q: %v", pat, err)
			}
			cr.patterns = append(cr.patterns, re)
		}
		if len(r.Words) > 0 {
			quoted := make([]string, len(r.Words))
			for i, w := range r.Words {
				quoted[i] = regexp.QuoteMeta(w)
			}
			sort.Slice(quoted, func(a, b int) bool { return len(quoted[a]) > len(quoted[b]) })
			re, err := regexp.Compile(`(?i)(?:` + strings.Join(quoted, "|") + `)`)
			if err != nil {
				return nil, invalid("keywords: %v", err)
			}
			cr.keywordRe = re
		}
		for _, x := range r.Exclude {
			cr.exclude[x] = true
		}
		if r.Type == RuleSecrets {
			needSecrets = true
		}
		c.rules = append(c.rules, cr)
	}
	if needSecrets {
		eng, err := loadSecrets()
		if err != nil {
			return nil, err
		}
		c.secrets = eng
	}
	if err := c.buildOutputTrackers(); err != nil {
		return nil, err
	}
	return c, nil
}

type EvalOptions struct {
	Stage        Stage
	Cloaker      *Cloaker
	MaxScanBytes int
	FlagOnly     bool
}

type Decision struct {
	Action    Action
	Matches   []Match
	Block     *Match
	Truncated bool
	rewritten map[int]string
	Restore   map[string]string
	spans     []Span
}

func (d *Decision) Changed() bool { return d != nil && len(d.rewritten) > 0 }

func editPriority(a Action) int {
	switch a {
	case ActionMask:
		return 2
	case ActionCloak:
		return 1
	default:
	}
	return 0
}

func (c *Compiled) Evaluate(spans []Span, opt EvalOptions) *Decision {
	d := &Decision{spans: spans, rewritten: map[int]string{}}
	if c == nil {
		return d
	}
	included := make([]bool, len(spans))
	budget := opt.MaxScanBytes
	used := 0
	for i := len(spans) - 1; i >= 0; i-- {
		if budget > 0 && used+len(spans[i].Text) > budget {
			d.Truncated = true
			continue
		}
		used += len(spans[i].Text)
		included[i] = true
	}
	totalRunes := 0
	for i, sp := range spans {
		if !included[i] {
			continue
		}
		totalRunes += utf8.RuneCountInString(sp.Text)
		lower := asciiLower(sp.Text)
		for _, r := range c.rules {
			if !r.Stage.covers(opt.Stage) {
				continue
			}
			for _, h := range c.detect(r, sp, lower, opt.Stage) {
				m := Match{RuleID: r.ID, RuleType: r.Type, Entity: h.entity, Stage: opt.Stage, Path: sp.Path,
					Start: h.start, End: h.end, Score: h.score, value: sp.Text[h.start:h.end], span: i}
				m.Action = c.effectiveAction(r, h.entity, sp, opt)
				if m.Action == "" {
					continue
				}
				m.replacement = maskTag(r, h)
				d.Matches = append(d.Matches, m)
			}
		}
	}
	for _, r := range c.rules {
		if r.Type == RuleMaxChars && r.Stage.covers(opt.Stage) && totalRunes > r.Limit {
			a := ActionBlock
			if opt.FlagOnly {
				a = ActionFlag
			}
			d.Matches = append(d.Matches, Match{RuleID: r.ID, RuleType: r.Type, Entity: "size", Action: a, Stage: opt.Stage,
				Score: 1, span: -1})
		}
	}
	c.finish(d, opt)
	return d
}

func (c *Compiled) detect(r *compiledRule, sp Span, lower string, stage Stage) []hit {
	text := sp.Text
	switch r.Type {
	case RuleSecrets:
		if c.secrets == nil {
			return nil
		}
		return c.secrets.detect(text, lower, r.exclude)
	case RulePII:
		var out []hit
		for _, h := range detectPII(text, lower, r.entities) {
			if h.score >= r.Threshold {
				out = append(out, h)
			}
		}
		for _, ce := range r.custom {
			for _, m := range ce.re.in(sp).FindAllStringIndex(text, -1) {
				if m[1] == m[0] {
					continue
				}
				if ce.Checksum == "luhn" && !luhnValid(onlyDigits(text[m[0]:m[1]])) {
					continue
				}
				out = append(out, hit{start: m[0], end: m[1], entity: ce.Name, score: 0.9, ruleType: RulePII})
			}
		}
		return out
	case RuleKeyword:
		var out []hit
		for _, m := range r.keywordRe.FindAllStringIndex(text, -1) {
			if r.WholeWord && !wordBounded(text, m[0], m[1]) {
				continue
			}
			out = append(out, hit{start: m[0], end: m[1], entity: strings.ToLower(text[m[0]:m[1]]), score: 1, ruleType: RuleKeyword})
		}
		return out
	case RuleRegex:
		var out []hit
		for _, re := range r.patterns {
			for _, m := range re.in(sp).FindAllStringIndex(text, -1) {
				if m[1] > m[0] {
					out = append(out, hit{start: m[0], end: m[1], entity: "pattern", score: 1, ruleType: RuleRegex})
				}
			}
		}
		return out
	case RulePromptInjection:
		if stage != StageInput {
			return nil
		}
		if r.Segments != SegmentsAll && sp.Trust != TrustTool && (sp.Trust != TrustUser || !sp.Latest) {
			return nil
		}
		return detectInjection(text)
	default:
	}
	return nil
}

func wordBounded(s string, start, end int) bool {
	if start > 0 {
		r, _ := utf8.DecodeLastRuneInString(s[:start])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			return false
		}
	}
	if end < len(s) {
		r, _ := utf8.DecodeRuneInString(s[end:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			return false
		}
	}
	return true
}

func maskTag(r *compiledRule, h hit) string {
	switch r.Type {
	case RuleSecrets:
		return "[" + strings.ToUpper(strings.ReplaceAll(h.entity, "-", "_")) + "]"
	case RulePII:
		for _, ce := range r.custom {
			if ce.Name == h.entity {
				if ce.MaskWith != "" {
					return ce.MaskWith
				}
				return "[" + strings.ToUpper(ce.Name) + "]"
			}
		}
		return entityTag(h.entity)
	default:
	}
	if r.MaskWith != "" {
		return r.MaskWith
	}
	return "[REDACTED]"
}

func (c *Compiled) effectiveAction(r *compiledRule, entity string, sp Span, opt EvalOptions) Action {
	a := r.Action
	if r.Type == RulePII {
		a = r.actionFor(entity)
	}
	if a == ActionBlock && r.BlockScope == BlockScopeLatest && !sp.Latest {
		a = ActionFlag
	}
	if a == ActionCloak {
		info, builtin := entityCatalog[entity]
		switch {
		case opt.Stage == StageOutput:
			return ""
		case !builtin || !info.Cloakable || opt.Cloaker == nil:
			a = ActionMask
		}
	}
	if opt.FlagOnly {
		a = ActionFlag
	}
	return a
}

func (c *Compiled) finish(d *Decision, opt EvalOptions) {
	for i := range d.Matches {
		m := &d.Matches[i]
		d.Action = Stricter(d.Action, m.Action)
		if m.Action == ActionBlock && d.Block == nil {
			mm := *m
			d.Block = &mm
		}
	}
	if d.Action == ActionBlock {
		return
	}
	owner := map[string]string{}
	collided := map[string]bool{}
	for i := range d.Matches {
		m := &d.Matches[i]
		if m.Action != ActionCloak {
			continue
		}
		s, ok := opt.Cloaker.StandIn(m.Entity, m.value)
		if !ok {
			m.Action = ActionMask
			continue
		}
		key := normalizeForCloak(m.Entity, m.value)
		if prev, seen := owner[s]; seen && prev != key {
			collided[s] = true
		}
		owner[s] = key
		m.replacement = s
	}
	restore := map[string]string{}
	for i := range d.Matches {
		m := &d.Matches[i]
		if m.Action == ActionCloak && collided[m.replacement] {
			m.Action = ActionMask
			m.replacement = entityTag(m.Entity)
		}
		if m.Action == ActionCloak {
			restore[m.replacement] = m.value
		}
	}
	if len(restore) > 0 {
		d.Restore = restore
	}
	bySpan := map[int][]*Match{}
	for i := range d.Matches {
		m := &d.Matches[i]
		if (m.Action == ActionMask || m.Action == ActionCloak) && m.span >= 0 {
			bySpan[m.span] = append(bySpan[m.span], m)
		}
	}
	for idx, ms := range bySpan {
		kept := resolveOverlaps(ms)
		if len(kept) == 0 {
			continue
		}
		d.rewritten[idx] = applyReplacements(d.spans[idx].Text, kept)
	}
}

func resolveOverlaps(ms []*Match) []*Match {
	sort.Slice(ms, func(a, b int) bool {
		if ms[a].Start != ms[b].Start {
			return ms[a].Start < ms[b].Start
		}
		return ms[a].End > ms[b].End
	})
	var kept []*Match
	best := 0
	for _, m := range ms {
		n := len(kept)
		if n == 0 || m.Start >= kept[n-1].End {
			merged := *m
			kept, best = append(kept, &merged), m.End-m.Start
			continue
		}
		last := kept[n-1]
		if p, q := editPriority(m.Action), editPriority(last.Action); p > q || (p == q && m.End-m.Start > best) {
			start, end := last.Start, last.End
			*last = *m
			last.Start, last.End, best = start, end, m.End-m.Start
		}
		last.End = maxInt(last.End, m.End)
	}
	return kept
}

func applyReplacements(text string, kept []*Match) string {
	var b strings.Builder
	prev := 0
	for _, m := range kept {
		b.WriteString(text[prev:m.Start])
		b.WriteString(m.replacement)
		prev = m.End
	}
	b.WriteString(text[prev:])
	return b.String()
}

func (d *Decision) RewrittenText(i int) string {
	if s, ok := d.rewritten[i]; ok {
		return s
	}
	return d.spans[i].Text
}

func (d *Decision) applyToJSON(raw []byte) []byte {
	if !d.Changed() {
		return raw
	}
	edits := make([]tokenEdit, 0, len(d.rewritten))
	for i, s := range d.rewritten {
		n := d.spans[i].node
		if n == nil {
			continue
		}
		edits = append(edits, tokenEdit{start: n.start, end: n.end, value: s})
	}
	return applyTokenEdits(raw, edits)
}

type Restorer struct {
	values map[string]string
	lens   []int
	first  [256]bool
}

func NewRestorer(restore map[string]string) *Restorer {
	r := &Restorer{values: restore}
	seen := map[int]bool{}
	for s := range restore {
		if s == "" {
			continue
		}
		r.first[s[0]] = true
		if !seen[len(s)] {
			seen[len(s)] = true
			r.lens = append(r.lens, len(s))
		}
	}
	if len(r.lens) == 0 {
		return nil
	}
	sort.Sort(sort.Reverse(sort.IntSlice(r.lens)))
	return r
}

func (r *Restorer) Apply(s string) string {
	out, _ := r.next(s, true)
	return out
}

func (r *Restorer) next(s string, final bool) (out, rest string) {
	if r == nil {
		return s, ""
	}
	end := len(s)
	if !final {
		end = maxInt(0, len(s)-r.lens[0]+1)
	}
	var b strings.Builder
	prev, i := 0, 0
scan:
	for i < end {
		if r.first[s[i]] {
			for _, n := range r.lens {
				if i+n > len(s) {
					continue
				}
				if v, ok := r.values[s[i:i+n]]; ok {
					b.WriteString(s[prev:i])
					b.WriteString(v)
					i += n
					prev = i
					continue scan
				}
			}
		}
		i++
	}
	i = clampUTF8(s, i)
	if prev == 0 {
		return s[:i], s[i:]
	}
	b.WriteString(s[prev:i])
	return b.String(), s[i:]
}
