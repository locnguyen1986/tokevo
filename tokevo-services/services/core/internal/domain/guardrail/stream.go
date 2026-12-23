package guardrail

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"hash"
	"io"
	"sort"
	"strings"
)

const (
	// holdback is how many bytes of model text a stream keeps back per text
	// channel. A match with a shorter maximum length is always whole before any
	// of its bytes leave; longer ones are followed by trackers (live.go).
	holdback = 256
	// evalStep is how much new text a channel collects before it is screened
	// again, so that a stream of tiny deltas is not screened once per delta. A
	// channel that already holds more waits for a sixteenth of what it holds.
	evalStep = 48
	// leftContext is how much text already sent stays available, because a
	// value is often recognized by what stands before it.
	leftContext = 1024
	// maxHeld is the most text an undecided match may hold back. It is twice
	// the furthest any built-in rule looks (anchoredWindow), so only a customer
	// pattern or an unbroken token without a maximum length gets there; what is
	// held is then masked (or blocked) as if it had matched.
	maxHeld = 16 << 10
)

// OutputPlan is what a forward applies to the answer: restore cloaked
// stand-ins and run the policy's output-stage rules.
type OutputPlan struct {
	compiled *Compiled
	opt      EvalOptions
	restorer *Restorer
	dialect  Dialect
	policy   string
	// failClosed is the organization's fail mode, for answers that cannot be
	// screened at all (see Unfilterable).
	failClosed bool
	onMatches  func([]Match)
	// onUnscreenable records an answer (or a stream event) that is valid JSON
	// but beyond what the parser reads.
	onUnscreenable func()
}

func (p *OutputPlan) unscreenable() {
	if p.onUnscreenable != nil {
		p.onUnscreenable()
	}
}

// Unfilterable is asked when an answer cannot be screened: it is too large to
// hold, or in an encoding core cannot decode. An organization that fails open
// gets it relayed as is (refuse false); one that fails closed gets the
// dialect's 503 guardrail_unavailable instead.
func (p *OutputPlan) Unfilterable() (status int, body []byte, refuse bool) {
	if p == nil || !p.failClosed {
		return 0, nil, false
	}
	status, body = UnavailableBody(p.dialect)
	return status, body, true
}

// Active reports whether the plan changes or screens anything.
func (p *OutputPlan) Active() bool { return p != nil }

func (p *OutputPlan) record(ms []Match) {
	if p.onMatches != nil && len(ms) > 0 {
		p.onMatches(ms)
	}
}

// rewriteText restores stand-ins and applies output masks to complete text.
func (p *OutputPlan) rewriteText(s string) (string, *Match) {
	return p.rewrite(s, map[matchKey]bool{})
}

// matchKey tells one finding from another within one text.
type matchKey struct{ rule, entity, value string }

func keyOf(m Match) matchKey { return matchKey{m.RuleID, m.Entity, m.value} }

// recordNew records the matches that are not in known yet. A nil known means
// that the text was recorded before.
func (p *OutputPlan) recordNew(ms []Match, known map[matchKey]bool) {
	if known == nil {
		return
	}
	fresh := make([]Match, 0, len(ms))
	for _, m := range ms {
		if !known[keyOf(m)] {
			fresh = append(fresh, m)
		}
	}
	p.record(fresh)
}

func (p *OutputPlan) rewrite(s string, known map[matchKey]bool) (string, *Match) {
	restored := p.restorer.Apply(s)
	if p.compiled == nil {
		return restored, nil
	}
	d := p.compiled.Evaluate([]Span{{Text: restored, Trust: TrustAssistant, Latest: true}}, p.opt)
	p.recordNew(d.Matches, known)
	if d.Block != nil {
		return restored, d.Block
	}
	return d.RewrittenText(0), nil
}

// rewriteJSONText screens a JSON text (a tool call's arguments) twice: as the
// text it is, like a non-streaming answer, because a name can identify the
// value beside it; then every string value on its own, decoded. Text that is
// not JSON is treated as plain text.
func (p *OutputPlan) rewriteJSONText(js string, known map[matchKey]bool) (string, *Match) {
	if _, err := parseJSON([]byte(js)); err != nil {
		return p.rewrite(js, known)
	}
	if p.compiled != nil {
		restored := p.restorer.Apply(js)
		d := p.compiled.Evaluate([]Span{{Text: restored, Trust: TrustAssistant, Latest: true}}, p.opt)
		p.recordNew(d.Matches, known)
		if d.Block != nil {
			return restored, d.Block
		}
		js = applyReplacements(restored, insideJSON(restored, resolveOverlaps(masks(d.Matches))))
		if known != nil {
			for _, m := range d.Matches {
				known[keyOf(m)] = true
			}
		}
	}
	root, err := parseJSON([]byte(js))
	if err != nil {
		return js, nil // a customer pattern matched the JSON syntax itself
	}
	var edits []tokenEdit
	var block *Match
	var visit func(n *node)
	visit = func(n *node) {
		switch n.kind {
		case 's':
			out, b := p.rewrite(n.str, known)
			if b != nil && block == nil {
				block = b
			}
			if out != n.str {
				edits = append(edits, tokenEdit{start: n.start, end: n.end, value: out})
			}
		case 'o':
			for _, v := range n.vals {
				visit(v)
			}
		case 'a':
			for _, v := range n.items {
				visit(v)
			}
		}
	}
	visit(root)
	if block != nil {
		return js, block
	}
	return string(applyTokenEdits([]byte(js), edits)), nil
}

func masks(ms []Match) []*Match {
	var out []*Match
	for i := range ms {
		if ms[i].Action == ActionMask {
			out = append(out, &ms[i])
		}
	}
	return out
}

// insideJSON fits replacements to JSON source: one never splits an escape
// sequence, and one for a bare number becomes a string.
func insideJSON(js string, ms []*Match) []*Match {
	if len(ms) == 0 {
		return nil
	}
	const outside, inside, escape = 0, 1, 2 // escape: a sequence's later bytes
	marks := make([]byte, len(js))
	quoted := false
	for i := 0; i < len(js); i++ {
		switch {
		case js[i] == '"':
			quoted = !quoted
			marks[i] = inside
		case quoted && js[i] == '\\':
			marks[i] = inside
			n := 1
			if i+1 < len(js) && js[i+1] == 'u' {
				n = 5
			}
			for ; n > 0 && i+1 < len(js); n-- {
				i++
				marks[i] = escape
			}
		case quoted:
			marks[i] = inside
		}
	}
	scalar := func(i int) bool {
		return marks[i] == outside && !strings.ContainsRune(",:{}[] \t\r\n", rune(js[i]))
	}
	out := ms[:0]
	for _, m := range ms {
		for m.Start < m.End && marks[m.Start] == escape {
			m.Start++
		}
		for m.End < len(js) && marks[m.End] == escape {
			m.End++
		}
		if m.Start == m.End {
			continue
		}
		if scalar(m.Start) && scalar(m.End-1) {
			for m.Start > 0 && scalar(m.Start-1) {
				m.Start--
			}
			for m.End < len(js) && scalar(m.End) {
				m.End++
			}
			m.replacement = string(encodeJSONString(m.replacement))
		}
		out = append(out, m)
	}
	return out
}

// Body filters a complete non-streaming answer. It returns the status and body
// to send; a block becomes the dialect's refusal.
func (p *OutputPlan) Body(status int, body []byte) (int, []byte) {
	if status < 200 || status > 299 {
		return status, body
	}
	root, err := parseJSON(body)
	if err != nil {
		if json.Valid(body) {
			p.unscreenable()
			if s, refusal, refuse := p.Unfilterable(); refuse {
				return s, refusal
			}
		}
		return status, body
	}
	spans := extractResponse(root)
	if len(spans) == 0 {
		return status, body
	}
	for i := range spans {
		spans[i].Text = p.restorer.Apply(spans[i].Text)
	}
	var d *Decision
	if p.compiled != nil {
		d = p.compiled.Evaluate(spans, p.opt)
		p.record(d.Matches)
		if d.Block != nil {
			return RefusalBody(p.dialect, p.policy, d.Block, StageOutput)
		}
	}
	var edits []tokenEdit
	for i, sp := range spans {
		out := sp.Text
		if d != nil {
			out = d.RewrittenText(i)
		}
		if out != sp.node.str {
			edits = append(edits, tokenEdit{start: sp.node.start, end: sp.node.end, value: out})
		}
	}
	return status, applyTokenEdits(body, edits)
}

// Stream wraps the client writer of an event-stream answer.
func (p *OutputPlan) Stream(dst io.Writer) io.WriteCloser {
	return &streamFilter{plan: p, dst: dst, text: map[string]*textChan{}, tools: map[string]*toolChan{},
		recorded: map[[sha256.Size]byte]bool{}}
}

// textChan is one stream of model text: a content block, a choice's field, an
// output item's part.
type textChan struct {
	raw       string // received, but may still end in the middle of a stand-in
	text      string // restored: context already sent, then what is held back
	sent      int    // bytes of text already sent
	cutStart  bool   // the answer's beginning is no longer in text
	screened  int    // len(text) when it was last screened
	swallowed *liveRun
	sum       hash.Hash // of everything received, to recognize the text in summaries

	index string // chat: the choice
	field string // chat: the delta's field
	meta  []byte // responses: the event's own fields, without the text
}

func (ch *textChan) held() bool { return ch.raw != "" || ch.sent < len(ch.text) }

type toolChan struct {
	start []byte // held content_block_start event (messages)
	json  string
	meta  []byte
	field string // chat: "function" or "custom"
}

type streamFilter struct {
	plan    *OutputPlan
	dst     io.Writer
	buf     []byte
	text    map[string]*textChan
	order   []string
	tools   map[string]*toolChan
	blocked bool
	err     error
	// chat: the latest chunk's id/created/model, for synthesized chunks
	chatHead []byte
	respID   []byte
	// recorded holds the texts whose matches were recorded: Responses repeats
	// every text in up to four summary events.
	recorded map[[sha256.Size]byte]bool
}

func (f *streamFilter) Write(p []byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	if f.blocked {
		return len(p), nil // the rest of the upstream answer is metered, not sent
	}
	f.buf = append(f.buf, p...)
	for !f.blocked {
		end, sep := eventEnd(f.buf)
		if end < 0 {
			break
		}
		ev := f.buf[:end+sep]
		f.handle(ev, f.buf[:end])
		f.buf = f.buf[end+sep:]
	}
	if f.blocked {
		f.buf = nil
	}
	return len(p), f.err
}

// Close flushes anything still held (a stream that ended without its stop
// events). An unterminated tail (an upstream that ended without the last
// blank line) is screened as one final event, in order, not relayed raw.
func (f *streamFilter) Close() error {
	if f.blocked || f.err != nil {
		return f.err
	}
	if tail := bytes.TrimRight(f.buf, "\r\n"); len(bytes.TrimSpace(tail)) > 0 {
		f.buf = nil
		f.handle(append(append([]byte(nil), tail...), '\n', '\n'), tail)
		if f.blocked || f.err != nil {
			return f.err
		}
	}
	f.buf = nil
	f.flushAll()
	return f.err
}

func eventEnd(b []byte) (int, int) {
	i := bytes.Index(b, []byte("\n\n"))
	j := bytes.Index(b, []byte("\r\n\r\n"))
	switch {
	case i < 0 && j < 0:
		return -1, 0
	case j >= 0 && (i < 0 || j < i):
		return j, 4
	default:
		return i, 2
	}
}

func (f *streamFilter) write(b []byte) {
	if f.err != nil {
		return
	}
	_, f.err = f.dst.Write(b)
}

func (f *streamFilter) writeEvent(name string, data []byte) {
	var b bytes.Buffer
	if name != "" {
		b.WriteString("event: ")
		b.WriteString(name)
		b.WriteByte('\n')
	}
	b.WriteString("data: ")
	b.Write(data)
	b.WriteString("\n\n")
	f.write(b.Bytes())
}

// parseEvent splits an SSE event into its name and single data payload.
func parseEvent(ev []byte) (name string, data []byte, ok bool) {
	lines := bytes.Split(bytes.ReplaceAll(ev, []byte("\r\n"), []byte("\n")), []byte("\n"))
	count := 0
	for _, ln := range lines {
		switch {
		case bytes.HasPrefix(ln, []byte("event:")):
			name = string(bytes.TrimSpace(ln[6:]))
		case bytes.HasPrefix(ln, []byte("data:")):
			data = bytes.TrimPrefix(ln[5:], []byte(" "))
			count++
		}
	}
	return name, data, count == 1
}

func (f *streamFilter) handle(full, ev []byte) {
	name, data, ok := parseEvent(ev)
	if !ok {
		f.write(full)
		return
	}
	if bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
		f.flushAll()
		if !f.blocked {
			f.write(full)
		}
		return
	}
	root, err := parseJSON(data)
	if err != nil && json.Valid(data) {
		f.plan.unscreenable()
		if f.plan.failClosed {
			f.block()
			return
		}
	}
	if err != nil || root.kind != 'o' {
		f.write(full)
		return
	}
	switch f.plan.dialect {
	case DialectMessages:
		f.messages(full, name, data, root)
	case DialectResponses:
		f.responses(full, name, data, root)
	default:
		f.chat(full, data, root)
	}
}

func raw(data []byte, n *node) []byte {
	if n == nil {
		return nil
	}
	return data[n.start:n.end]
}

// push appends model text to a channel and returns what may be sent now. With
// final, everything that is held is decided and returned.
func (f *streamFilter) push(ch *textChan, s string, final bool) (string, *Match) {
	if ch.sum != nil {
		_, _ = io.WriteString(ch.sum, s)
	}
	restored, rest := f.plan.restorer.next(ch.raw+s, final)
	ch.raw = rest
	if ch.swallowed != nil {
		n, done := ch.swallowed.swallow(restored)
		ch.text += restored
		ch.sent += n
		if final || done {
			ch.swallowed = nil
		}
		if !done {
			ch.sent = len(ch.text)
			ch.trim(ch.sent)
			return "", nil
		}
	} else {
		ch.text += restored
	}
	c := f.plan.compiled
	if c == nil {
		out := ch.text[ch.sent:]
		ch.text, ch.sent = "", 0
		return out, nil
	}
	held := len(ch.text) - ch.sent
	if held == 0 || !final && (held <= holdback || len(ch.text)-ch.screened < maxInt(evalStep, held/16)) {
		return "", nil
	}
	ch.screened = len(ch.text)
	d := c.Evaluate([]Span{{Text: ch.text, Trust: TrustAssistant, Latest: true, cutStart: ch.cutStart}}, f.plan.opt)
	cut, context := len(ch.text), len(ch.text)
	var open *undecidedMatch
	if !final {
		cut = clampUTF8(ch.text, len(ch.text)-holdback)
		if c.emailOutput {
			cut = minInt(cut, undecidedEmail(ch.text))
		}
		if open, context = c.undecided(ch.text, !ch.cutStart); open != nil {
			cut = minInt(cut, open.mask)
		}
		cut = maxInt(ch.sent, beforeMatches(d.Matches, cut, ActionMask, ActionBlock))
	}
	var kept []*Match
	var recorded []Match
	take := func(m *Match) (blocked bool) {
		recorded = append(recorded, *m)
		if m.Action == ActionMask {
			kept = append(kept, m)
		}
		return m.Action == ActionBlock
	}
	for i := range d.Matches {
		m := &d.Matches[i]
		if m.End > ch.sent && m.End <= cut && take(m) {
			f.plan.record(recorded)
			return "", m
		}
	}
	if open != nil && len(ch.text)-cut > maxHeld {
		// Nothing decides this match in time. Treat what is there as matched
		// and leave out the rest of it.
		m := &Match{RuleID: open.rule.ID, RuleType: open.rule.Type, Entity: open.entity, Action: open.rule.Action,
			Stage: StageOutput, Start: cut, End: len(ch.text), Score: 1, value: ch.text[cut:],
			replacement: maskTag(open.rule, hit{entity: open.entity})}
		if open.rule.Type == RulePII {
			m.Action = open.rule.actionFor(open.entity)
		}
		if take(m) {
			f.plan.record(recorded)
			return "", m
		}
		ch.swallowed = open.run
		cut = len(ch.text)
	}
	f.plan.record(recorded)
	from := ch.sent
	merged := resolveOverlaps(kept)
	for _, m := range merged {
		m.Start = maxInt(m.Start, from) // its beginning was already sent
	}
	for _, m := range merged {
		m.Start, m.End = m.Start-from, m.End-from
	}
	out := applyReplacements(ch.text[from:cut], merged)
	ch.sent = cut
	ch.trim(beforeMatches(d.Matches, minInt(context, maxInt(0, cut-leftContext)), ActionFlag, ActionMask, ActionBlock))
	return out, nil
}

// beforeMatches moves cut back until no match with one of the actions lies
// across it.
func beforeMatches(ms []Match, cut int, actions ...Action) int {
	for moved := true; moved; {
		moved = false
		for i := range ms {
			m := &ms[i]
			if m.Start >= cut || m.End <= cut {
				continue
			}
			for _, a := range actions {
				if m.Action == a {
					cut, moved = m.Start, true
				}
			}
		}
	}
	return cut
}

// trim drops the text before keep, but always leaves the text before the
// unsent part within the context limits.
func (ch *textChan) trim(keep int) {
	keep = minInt(maxInt(keep, ch.sent-maxHeld), maxInt(0, ch.sent-leftContext))
	keep = clampUTF8(ch.text, keep)
	if keep <= 0 {
		return
	}
	ch.text = strings.Clone(ch.text[keep:])
	ch.sent -= keep
	ch.screened = maxInt(0, ch.screened-keep)
	ch.cutStart = true
}

func (f *streamFilter) channel(key string) *textChan {
	ch := f.text[key]
	if ch == nil {
		ch = &textChan{}
		if f.plan.dialect == DialectResponses {
			ch.sum = sha256.New()
		}
		f.text[key] = ch
		f.order = append(f.order, key)
	}
	return ch
}

// flush decides and sends what a channel still holds.
func (f *streamFilter) flush(key string) {
	ch := f.text[key]
	if ch == nil || f.blocked {
		return
	}
	if ch.held() {
		out, blk := f.push(ch, "", true)
		if blk != nil {
			f.block()
			return
		}
		f.emitTextDelta(key, ch, out)
	}
	if ch.sum != nil {
		f.recorded[[sha256.Size]byte(ch.sum.Sum(nil))] = true
	}
}

func (f *streamFilter) flushAll() {
	for _, k := range f.order {
		f.flush(k)
	}
}

// emitTextDelta writes a synthesized delta carrying out on channel k.
func (f *streamFilter) emitTextDelta(k string, ch *textChan, out string) {
	if out == "" {
		return
	}
	text := string(encodeJSONString(out))
	switch f.plan.dialect {
	case DialectMessages:
		f.writeEvent("content_block_delta", []byte(`{"type":"content_block_delta","index":`+k+
			`,"delta":{"type":"text_delta","text":`+text+`}}`))
	case DialectResponses:
		f.writeEvent(ch.field, []byte(`{`+string(ch.meta)+`,"delta":`+text+`}`))
	default:
		f.writeEvent("", f.chatChunk(`{"index":`+ch.index+`,"delta":{`+string(encodeJSONString(ch.field))+`:`+text+`},"finish_reason":null}`))
	}
}

// ── block: end the stream the way the dialect already defines ──────────────

func (f *streamFilter) block() {
	if f.blocked {
		return
	}
	switch f.plan.dialect {
	case DialectMessages:
		for _, k := range f.order {
			if f.text[k] != nil {
				f.writeEvent("content_block_stop", []byte(`{"type":"content_block_stop","index":`+k+`}`))
			}
		}
		f.writeEvent("message_delta", []byte(`{"type":"message_delta","delta":{"stop_reason":"refusal","stop_sequence":null},"usage":{"output_tokens":0}}`))
		f.writeEvent("message_stop", []byte(`{"type":"message_stop"}`))
	case DialectResponses:
		id := []byte(`null`)
		if f.respID != nil {
			id = f.respID
		}
		f.writeEvent("response.incomplete", []byte(`{"type":"response.incomplete","response":{"id":`+string(id)+
			`,"object":"response","status":"incomplete","incomplete_details":{"reason":"content_filter"}}}`))
	default:
		f.writeEvent("", f.chatChunk(`{"index":0,"delta":{},"finish_reason":"content_filter"}`))
		f.write([]byte("data: [DONE]\n\n"))
	}
	f.blocked = true
}

// ── Anthropic Messages ─────────────────────────────────────────────────────

func (f *streamFilter) messages(full []byte, name string, data []byte, root *node) {
	idx := string(raw(data, root.get("index")))
	switch root.strOf("type") {
	case "content_block_start":
		cb := root.get("content_block")
		switch cb.strOf("type") {
		case "text":
			f.channel(idx)
			if tn := cb.get("text"); tn != nil && tn.kind == 's' && tn.str != "" {
				f.writeEvent(name, applyTokenEdits(data, []tokenEdit{{start: tn.start, end: tn.end}}))
				f.pushText(idx, tn.str)
				return
			}
		default:
			if strings.HasSuffix(cb.strOf("type"), "tool_use") {
				f.tools[idx] = &toolChan{start: append([]byte(nil), full...)}
				return
			}
			// a tool's result arrives whole in its start event
			f.rewriteSummary(name, data, full, cb)
			return
		}
	case "content_block_delta":
		delta := root.get("delta")
		switch delta.strOf("type") {
		case "text_delta":
			ch := f.channel(idx)
			tn := delta.get("text")
			if tn == nil || tn.kind != 's' {
				break
			}
			out, blk := f.push(ch, tn.str, false)
			if blk != nil {
				f.block()
				return
			}
			if out == "" {
				return
			}
			f.writeEvent(name, applyTokenEdits(data, []tokenEdit{{start: tn.start, end: tn.end, value: out}}))
			return
		case "input_json_delta":
			if tc := f.tools[idx]; tc != nil {
				tc.json += delta.strOf("partial_json")
				return
			}
		}
	case "content_block_stop":
		if tc := f.tools[idx]; tc != nil {
			delete(f.tools, idx)
			if tc.json == "" {
				// the whole input, if any, is in the start event
				sname, sdata, _ := parseEvent(bytes.TrimRight(tc.start, "\r\n"))
				if sroot, err := parseJSON(sdata); err == nil {
					f.rewriteSummary(sname, sdata, tc.start, sroot.get("content_block"))
				}
				if !f.blocked {
					f.write(full)
				}
				return
			}
			out, blk := f.plan.rewriteJSONText(tc.json, map[matchKey]bool{})
			if blk != nil {
				f.block()
				return
			}
			f.write(tc.start)
			f.writeEvent("content_block_delta", []byte(`{"type":"content_block_delta","index":`+idx+
				`,"delta":{"type":"input_json_delta","partial_json":`+string(encodeJSONString(out))+`}}`))
			f.write(full)
			return
		}
		f.flush(idx)
		if f.blocked {
			return
		}
		delete(f.text, idx)
	}
	f.write(full)
}

// pushText adds text to a channel and sends what is decided as its own delta.
func (f *streamFilter) pushText(key, s string) {
	ch := f.channel(key)
	out, blk := f.push(ch, s, false)
	if blk != nil {
		f.block()
		return
	}
	f.emitTextDelta(key, ch, out)
}

// ── OpenAI Chat Completions ────────────────────────────────────────────────

func (f *streamFilter) chatChunk(choice string) []byte {
	head := f.chatHead
	if head == nil {
		head = []byte(`"object":"chat.completion.chunk"`)
	}
	return []byte(`{` + string(head) + `,"choices":[` + choice + `]}`)
}

func (f *streamFilter) chat(full, data []byte, root *node) {
	var head []string
	for _, k := range []string{"id", "object", "created", "model"} {
		if v := root.get(k); v != nil {
			head = append(head, `"`+k+`":`+string(raw(data, v)))
		}
	}
	if len(head) > 0 {
		f.chatHead = []byte(join(head, ","))
	}
	choices := root.get("choices")
	if choices == nil || choices.kind != 'a' || len(choices.items) == 0 {
		f.write(full)
		return
	}
	var edits []tokenEdit
	var pre [][]byte
	for _, ch := range choices.items {
		idx := string(raw(data, ch.get("index")))
		if idx == "" {
			idx = "0"
		}
		key := "c" + idx
		delta := ch.get("delta")
		fr := ch.get("finish_reason")
		finishing := fr != nil && fr.kind == 's'
		if delta != nil && delta.kind == 'o' {
			e, blk := f.chatDelta(data, delta, key, idx, finishing)
			if blk {
				f.block()
				return
			}
			edits = append(edits, e...)
		}
		// Text of a field that this chunk does not continue goes out first:
		// always when the choice ends, and when another field takes over (the
		// answer after its reasoning).
		for _, k := range f.order {
			tc := f.text[k]
			if tc == nil || !strings.HasPrefix(k, key+".") || !tc.held() {
				continue
			}
			if n := delta.get(tc.field); n != nil && n.kind == 's' && n.str != "" || !finishing && !startsText(delta) {
				continue
			}
			out, blk := f.push(tc, "", true)
			if blk != nil {
				f.block()
				return
			}
			if out != "" {
				pre = append(pre, f.chatChunk(`{"index":`+idx+`,"delta":{`+string(encodeJSONString(tc.field))+`:`+
					string(encodeJSONString(out))+`},"finish_reason":null}`))
			}
		}
		if finishing {
			var calls []string
			var keys []string
			for tkey := range f.tools {
				if strings.HasPrefix(tkey, key+".") {
					keys = append(keys, tkey)
				}
			}
			sort.Strings(keys)
			for _, tkey := range keys {
				tc := f.tools[tkey]
				delete(f.tools, tkey)
				if tc.json == "" {
					continue
				}
				rewrite := f.plan.rewriteJSONText
				if tc.field == "custom" {
					rewrite = f.plan.rewrite
				}
				out, blk := rewrite(tc.json, map[matchKey]bool{})
				if blk != nil {
					f.block()
					return
				}
				value := string(encodeJSONString(out))
				switch {
				case tc.meta == nil:
					pre = append(pre, f.chatChunk(`{"index":`+idx+`,"delta":{"function_call":{"arguments":`+value+`}},"finish_reason":null}`))
				case tc.field == "custom":
					calls = append(calls, `{"index":`+string(tc.meta)+`,"custom":{"input":`+value+`}}`)
				default:
					calls = append(calls, `{"index":`+string(tc.meta)+`,"function":{"arguments":`+value+`}}`)
				}
			}
			if len(calls) > 0 {
				pre = append(pre, f.chatChunk(`{"index":`+idx+`,"delta":{"tool_calls":[`+join(calls, ",")+`]},"finish_reason":null}`))
			}
		}
	}
	for _, p := range pre {
		f.writeEvent("", p)
	}
	if len(edits) == 0 {
		f.write(full)
		return
	}
	f.writeEvent("", applyTokenEdits(data, edits))
}

// startsText reports whether a chunk carries text of any field.
func startsText(delta *node) bool {
	if delta == nil {
		return false
	}
	for i, k := range delta.keys {
		if v := delta.vals[i]; !skipKeys[k] && v.kind == 's' && v.str != "" {
			return true
		}
	}
	return false
}

// chatDelta screens one choice's delta: every text field is a channel of its
// own (content, refusal, a provider's reasoning field), tool arguments are held
// until the choice ends, and nested values are screened as they come.
func (f *streamFilter) chatDelta(data []byte, delta *node, key, idx string, finishing bool) (edits []tokenEdit, blocked bool) {
	hold := func(tkey, field string, meta []byte, n *node) {
		if n == nil || n.kind != 's' {
			return
		}
		tc := f.tools[tkey]
		if tc == nil {
			tc = &toolChan{field: field, meta: meta}
			f.tools[tkey] = tc
		}
		tc.json += n.str
		edits = append(edits, tokenEdit{start: n.start, end: n.end, value: ""})
	}
	for i, k := range delta.keys {
		v := delta.vals[i]
		switch {
		case k == "tool_calls" && v.kind == 'a':
			for _, call := range v.items {
				n := string(raw(data, call.get("index")))
				if n == "" {
					n = "0"
				}
				hold(key+".tool."+n, "function", []byte(n), call.get("function").get("arguments"))
				hold(key+".custom."+n, "custom", []byte(n), call.get("custom").get("input"))
			}
		case k == "function_call" && v.kind == 'o':
			hold(key+".function_call", "function", nil, v.get("arguments"))
		case skipKeys[k]:
		case v.kind == 's':
			ch := f.channel(key + "." + k)
			ch.index, ch.field = idx, k
			out, blk := f.push(ch, v.str, finishing)
			if blk != nil {
				return nil, true
			}
			edits = append(edits, tokenEdit{start: v.start, end: v.end, value: out})
		default:
			w := &walker{}
			w.walk(v, k, TrustAssistant, true)
			for _, sp := range w.spans {
				out, blk := f.plan.rewriteText(sp.Text)
				if blk != nil {
					return nil, true
				}
				if out != sp.Text {
					edits = append(edits, tokenEdit{start: sp.node.start, end: sp.node.end, value: out})
				}
			}
		}
	}
	return edits, false
}

// ── OpenAI Responses ───────────────────────────────────────────────────────

// responseTexts are the event families that stream model text, and the field
// that repeats it whole in the family's done event.
var responseTexts = map[string]string{
	"response.output_text":                "text",
	"response.refusal":                    "refusal",
	"response.code_interpreter_call_code": "code",
}

// responseInputs are the families that stream a tool call's input, held until
// it is complete.
var responseInputs = map[string]string{
	"response.function_call_arguments": "arguments",
	"response.mcp_call_arguments":      "arguments",
	"response.custom_tool_call_input":  "input",
}

func (f *streamFilter) responses(full []byte, name string, data []byte, root *node) {
	t := root.strOf("type")
	family, isDelta := strings.CutSuffix(t, ".delta")
	family, isDone := strings.CutSuffix(family, ".done")
	key := family + "/" + root.strOf("item_id") + "/" + string(raw(data, root.get("content_index")))
	if field, ok := responseTexts[family]; ok && isDelta {
		dn := root.get("delta")
		if dn == nil || dn.kind != 's' {
			f.write(full)
			return
		}
		ch := f.channel(key)
		if ch.meta == nil {
			ch.field, ch.meta = t, eventFields(data, root)
		}
		out, blk := f.push(ch, dn.str, false)
		if blk != nil {
			f.block()
			return
		}
		if out != "" {
			f.writeEvent(name, applyTokenEdits(data, []tokenEdit{{start: dn.start, end: dn.end, value: out}}))
		}
		return
	} else if ok && isDone {
		f.flush(key)
		delete(f.text, key)
		if !f.blocked {
			f.rewriteSummary(name, data, full, root.get(field))
		}
		return
	}
	if field, ok := responseInputs[family]; ok && isDelta {
		tc := f.tools[key]
		if tc == nil {
			tc = &toolChan{meta: eventFields(data, root)}
			f.tools[key] = tc
		}
		tc.json += root.strOf("delta")
		return
	} else if ok && isDone {
		f.inputDone(full, name, data, root, key, family, field)
		return
	}
	switch t {
	case "response.created", "response.in_progress":
		if id := root.get("response").get("id"); id != nil {
			f.respID = append([]byte(nil), raw(data, id)...)
		}
	case "response.content_part.added", "response.content_part.done":
		f.rewriteSummary(name, data, full, root.get("part"))
		return
	case "response.output_item.added", "response.output_item.done":
		f.rewriteSummary(name, data, full, root.get("item"))
		return
	case "response.completed", "response.incomplete", "response.failed":
		f.flushAll()
		if !f.blocked {
			f.rewriteSummary(name, data, full, root.get("response").get("output"))
		}
		return
	}
	f.write(full)
}

// inputDone releases a tool call's input: one delta with all of it, then the
// done event.
func (f *streamFilter) inputDone(full []byte, name string, data []byte, root *node, key, family, field string) {
	tc := f.tools[key]
	delete(f.tools, key)
	n := root.get(field)
	input := ""
	switch {
	case n != nil && n.kind == 's':
		input = n.str
	case tc != nil:
		input = tc.json
	default:
		f.write(full)
		return
	}
	out, blk := f.rewriteField(field, input)
	if blk != nil {
		f.block()
		return
	}
	meta := eventFields(data, root, field)
	if tc != nil {
		meta = tc.meta
	}
	f.writeEvent(family+".delta", []byte(`{`+string(retyped(meta, family+".delta"))+`,"delta":`+string(encodeJSONString(out))+`}`))
	if n == nil || n.kind != 's' {
		f.write(full)
		return
	}
	f.writeEvent(name, applyTokenEdits(data, []tokenEdit{{start: n.start, end: n.end, value: out}}))
}

// eventFields is an event's own fields without its type, the text it carries
// and what belongs to that one event, for the deltas written in its place.
func eventFields(data []byte, root *node, without ...string) []byte {
	parts := []string{`"type":` + string(encodeJSONString(root.strOf("type")))}
next:
	for i, k := range root.keys {
		switch k {
		case "type", "delta", "sequence_number", "logprobs", "obfuscation":
			continue
		}
		for _, w := range without {
			if k == w {
				continue next
			}
		}
		parts = append(parts, string(encodeJSONString(k))+`:`+string(raw(data, root.vals[i])))
	}
	return []byte(join(parts, ","))
}

// retyped replaces the leading type of eventFields.
func retyped(fields []byte, eventType string) []byte {
	rest := ""
	if i := bytes.IndexByte(fields, ','); i >= 0 {
		rest = string(fields[i:])
	}
	return []byte(`"type":` + string(encodeJSONString(eventType)) + rest)
}

// rewriteField screens the complete text of one field. A text whose matches
// were recorded before is rewritten without recording them again.
func (f *streamFilter) rewriteField(field, s string) (string, *Match) {
	sum := sha256.Sum256([]byte(s))
	var known map[matchKey]bool
	if !f.recorded[sum] {
		f.recorded[sum] = true
		known = map[matchKey]bool{}
	}
	if field == "arguments" {
		return f.plan.rewriteJSONText(s, known)
	}
	return f.plan.rewrite(s, known)
}

// rewriteSummary rewrites the texts under n in an event that carries complete
// content: a done or completed event, which repeats what the deltas carried, or
// content that has no deltas. It reads the fields a non-streaming answer is
// screened by.
func (f *streamFilter) rewriteSummary(name string, data, full []byte, n *node) {
	w := &walker{}
	w.walk(n, "", TrustAssistant, true)
	var edits []tokenEdit
	for _, sp := range w.spans {
		field := sp.Path[strings.LastIndexByte(sp.Path, '.')+1:]
		out, blk := f.rewriteField(field, sp.Text)
		if blk != nil {
			// Text that only appears in a summary event (no deltas came
			// first) can still match a block rule: end the stream rather
			// than send the restored original.
			f.block()
			return
		}
		if out != sp.Text {
			edits = append(edits, tokenEdit{start: sp.node.start, end: sp.node.end, value: out})
		}
	}
	if len(edits) == 0 {
		f.write(full)
		return
	}
	f.writeEvent(name, applyTokenEdits(data, edits))
}

func join(parts []string, sep string) string {
	var b bytes.Buffer
	for i, p := range parts {
		if i > 0 {
			b.WriteString(sep)
		}
		b.WriteString(p)
	}
	return b.String()
}
