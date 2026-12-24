package guardrail

import (
	"regexp/syntax"
	"strings"
	"unicode/utf8"
)

const tailLimit = holdback - 8

const unboundedLen = 1 << 20

const (
	maskWhole    = -1
	maskAnyGroup = 0
)

type tracker struct {
	prog  *syntax.Prog
	group int
}

func newTracker(pattern string, group int) (*tracker, error) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, err
	}
	if re.MaxCap() == 0 {
		group = maskWhole
	}
	if maskedLen(re, group) <= tailLimit {
		return nil, nil
	}
	prog, err := syntax.Compile(re.Simplify())
	if err != nil {
		return nil, err
	}
	return &tracker{prog: prog, group: group}, nil
}

func capLen(n int) int { return minInt(n, unboundedLen) }

func maxLen(re *syntax.Regexp) int {
	switch re.Op {
	case syntax.OpLiteral:
		if re.Flags&syntax.FoldCase != 0 {
			return capLen(3 * len(re.Rune))
		}
		return capLen(len(string(re.Rune)))
	case syntax.OpCharClass:
		if n := len(re.Rune); n > 0 {
			if l := utf8.RuneLen(re.Rune[n-1]); l > 0 {
				return l
			}
		}
		return utf8.UTFMax
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return utf8.UTFMax
	case syntax.OpStar, syntax.OpPlus:
		return unboundedLen
	case syntax.OpQuest, syntax.OpCapture:
		return maxLen(re.Sub[0])
	case syntax.OpRepeat:
		if re.Max < 0 {
			return unboundedLen
		}
		return capLen(re.Max * maxLen(re.Sub[0]))
	case syntax.OpConcat:
		n := 0
		for _, s := range re.Sub {
			n = capLen(n + maxLen(s))
		}
		return n
	case syntax.OpAlternate:
		n := 0
		for _, s := range re.Sub {
			n = maxInt(n, maxLen(s))
		}
		return n
	default:
		return 0
	}
}

func hasGroup(re *syntax.Regexp, group int) bool {
	if re.Op == syntax.OpCapture && (group == maskAnyGroup || re.Cap == group) {
		return true
	}
	for _, s := range re.Sub {
		if hasGroup(s, group) {
			return true
		}
	}
	return false
}

func maskedLen(re *syntax.Regexp, group int) int {
	if group == maskWhole || !hasGroup(re, group) {
		return maxLen(re)
	}
	switch re.Op {
	case syntax.OpCapture:
		if group == maskAnyGroup || re.Cap == group {
			return maxLen(re)
		}
		return maskedLen(re.Sub[0], group)
	case syntax.OpConcat:
		for i, s := range re.Sub {
			if !hasGroup(s, group) {
				continue
			}
			n := maskedLen(s, group)
			for _, rest := range re.Sub[i+1:] {
				n = capLen(n + maxLen(rest))
			}
			return n
		}
	case syntax.OpAlternate:
		n := 0
		for _, s := range re.Sub {
			n = maxInt(n, maskedLen(s, group))
		}
		return n
	default:
	}
	return maxLen(re)
}

type liveThread struct {
	pc          uint32
	start, mask int
}

type liveRun struct {
	t        *tracker
	pending  []liveThread
	waiting  []liveThread
	seen     []uint32
	gen      uint32
	prev     rune
	matched  bool
	matchEnd int
}

func newLiveRun(t *tracker, prev rune) *liveRun {
	return &liveRun{t: t, seen: make([]uint32, len(t.prog.Inst)), prev: prev}
}

func (r *liveRun) follow(th liveThread, flags syntax.EmptyOp, pos int) bool {
	if r.seen[th.pc] == r.gen {
		return false
	}
	r.seen[th.pc] = r.gen
	in := &r.t.prog.Inst[th.pc]
	next := th
	next.pc = in.Out
	switch in.Op {
	case syntax.InstAlt, syntax.InstAltMatch:
		if r.follow(next, flags, pos) {
			return true
		}
		next.pc = in.Arg
		return r.follow(next, flags, pos)
	case syntax.InstEmptyWidth:
		return syntax.EmptyOp(in.Arg)&^flags == 0 && //nolint:gosec // G115: an EmptyOp is six flag bits
			r.follow(next, flags, pos)
	case syntax.InstCapture:
		if next.mask < 0 && in.Arg%2 == 0 && (r.t.group == maskAnyGroup || int(in.Arg/2) == r.t.group) {
			next.mask = pos
		}
		return r.follow(next, flags, pos)
	case syntax.InstNop:
		return r.follow(next, flags, pos)
	case syntax.InstMatch:
		r.matched, r.matchEnd = true, pos
		return true
	case syntax.InstFail:
		return false
	default:
		r.waiting = append(r.waiting, th)
		return false
	}
}

func (r *liveRun) step(c rune, pos int, seed bool) bool {
	flags := syntax.EmptyOpContext(r.prev, c)
	r.gen++
	r.waiting = r.waiting[:0]
	done := false
	for _, th := range r.pending {
		if done = r.follow(th, flags, pos); done {
			break
		}
	}
	if seed && !done && !r.matched {
		th := liveThread{pc: uint32(r.t.prog.Start), start: pos, mask: -1} //nolint:gosec // G115: an instruction index
		if r.t.group == maskWhole {
			th.mask = pos
		}
		r.follow(th, flags, pos)
	}
	r.pending = r.pending[:0]
	if len(r.waiting) == 0 {
		return false
	}
	for _, th := range r.waiting {
		if in := &r.t.prog.Inst[th.pc]; in.MatchRune(c) {
			th.pc = in.Out
			r.pending = append(r.pending, th)
		}
	}
	r.prev = c
	return true
}

func (t *tracker) undecided(text string, from int, prev rune, once bool) *liveRun {
	r := newLiveRun(t, prev)
	for pos := from; pos < len(text); {
		c, size := utf8.DecodeRuneInString(text[pos:])
		if r.step(c, pos, !once || pos == from) {
			pos += size
			continue
		}
		if once {
			return nil
		}
		if r.matched && r.matchEnd > from {
			from, r.matched = r.matchEnd, false
			pos = from
			r.prev, _ = utf8.DecodeLastRuneInString(text[:pos])
			continue
		}
		r.matched, r.prev = false, c
		pos += size
	}
	if len(r.pending) == 0 {
		return nil
	}
	return r
}

func (r *liveRun) start() int { return r.pending[0].start }

func (r *liveRun) mask() int {
	first := -1
	for _, th := range r.pending {
		if th.mask >= 0 && (first < 0 || th.mask < first) {
			first = th.mask
		}
	}
	return first
}

func (r *liveRun) swallow(text string) (n int, done bool) {
	for n < len(text) {
		c, size := utf8.DecodeRuneInString(text[n:])
		if !r.step(c, n, false) {
			return n, true
		}
		n += size
		if len(r.pending) == 0 {
			return n, true
		}
	}
	return n, false
}

type outputTracker struct {
	*tracker
	rule   *compiledRule
	entity string
}

type undecidedMatch struct {
	outputTracker
	run  *liveRun
	mask int
}

func (c *Compiled) buildOutputTrackers() error {
	add := func(r *compiledRule, entity, pattern string, a Action) error {
		if a != ActionMask && a != ActionBlock {
			return nil
		}
		t, err := newTracker(pattern, maskWhole)
		if err != nil {
			return invalid("pattern %q: %v", pattern, err)
		}
		if t != nil {
			c.trackers = append(c.trackers, outputTracker{tracker: t, rule: r, entity: entity})
		}
		return nil
	}
	for _, r := range c.rules {
		if !r.Stage.covers(StageOutput) {
			continue
		}
		for _, ce := range r.custom {
			if err := add(r, ce.Name, ce.Pattern, r.actionFor(ce.Name)); err != nil {
				return err
			}
		}
		for _, re := range r.patterns {
			if err := add(r, "pattern", re.String(), r.Action); err != nil {
				return err
			}
		}
		if r.keywordRe != nil {
			if err := add(r, "keyword", r.keywordRe.String(), r.Action); err != nil {
				return err
			}
		}
		if r.Type == RulePII && r.entities["email"] {
			a := r.actionFor("email")
			c.emailOutput = c.emailOutput || a == ActionMask || a == ActionBlock
		}
		if r.Type == RuleSecrets && (r.Action == ActionMask || r.Action == ActionBlock) {
			c.secretOutput = append(c.secretOutput, r)
		}
	}
	return nil
}

func (c *Compiled) undecided(text string, textStart bool) (*undecidedMatch, int) {
	context := len(text)
	var first *undecidedMatch
	prev := rune(' ')
	if textStart {
		prev = -1
	}
	note := func(t outputTracker, r *liveRun) {
		if r == nil {
			return
		}
		context = minInt(context, r.start())
		if m := r.mask(); m >= 0 && (first == nil || m < first.mask) {
			first = &undecidedMatch{outputTracker: t, run: r, mask: m}
		}
	}
	for _, t := range c.trackers {
		note(t, t.undecided(text, 0, prev, false))
	}
	if len(c.secretOutput) == 0 || c.secrets == nil {
		return first, context
	}
	e := c.secrets
	lower := asciiLower(text)
	track := func(idx, from int, at rune, once bool) {
		sr := e.rules[idx]
		for _, r := range c.secretOutput {
			if !r.exclude[sr.id] {
				note(outputTracker{tracker: sr.tracker, rule: r, entity: sr.id}, sr.tracker.undecided(text, from, at, once))
				return
			}
		}
	}
	searched := map[int]bool{}
	e.ac.scan(lower, func(kw, end int) {
		for _, idx := range e.kwRules[kw] {
			sr := e.rules[idx]
			if sr.tracker == nil {
				continue
			}
			if sr.anchored == nil {
				searched[idx] = true
				continue
			}
			st := end - e.ac.lens[kw]
			if st+anchoredWindow <= len(text) || (sr.wordStart && st > 0 && isASCIIWord(text[st-1])) {
				continue
			}
			track(idx, st, -1, true)
		}
	})
	for _, idx := range e.searched {
		ok := searched[idx]
		for _, lit := range e.rules[idx].required {
			ok = ok || strings.Contains(lower, lit)
		}
		if ok {
			track(idx, 0, prev, false)
		}
	}
	return first, context
}

func undecidedEmail(text string) int {
	i := len(text)
	for i > 0 && len(text)-i < 256 && isDomainByte(text[i-1]) {
		i--
	}
	if i == 0 || text[i-1] != '@' {
		return len(text)
	}
	i--
	for p := i; i > 0 && p-i < 64 && isEmailLocal(text[i-1]); {
		i--
	}
	return i
}

func notAtStart(pattern string) string {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return ""
	}
	found := false
	var visit func(re *syntax.Regexp)
	visit = func(re *syntax.Regexp) {
		if re.Op == syntax.OpBeginText {
			re.Op, found = syntax.OpNoMatch, true
		}
		for _, s := range re.Sub {
			visit(s)
		}
	}
	visit(re)
	if !found {
		return ""
	}
	return re.String()
}
