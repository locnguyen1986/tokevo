package guardrail

import (
	"encoding/json"
	"strings"
	"testing"
)

func patternPolicy(a Action, patterns ...string) Policy {
	return Policy{Name: "c", Enabled: true, Rules: []Rule{{ID: "re", Type: RuleRegex, Stage: StageBoth, Action: a, Enabled: true, Patterns: patterns}}}
}

// An output block sees the same matches as a mask, also when what identifies
// the value left the holdback long ago.
func TestStreamBlocksWhatTheWholeAnswerBlocks(t *testing.T) {
	text := "Your social security number is 536228847 on file. " + strings.Repeat("More text. ", 60)
	for _, sf := range streamFormats {
		plan := runtimeFor(t, piiPolicy(ActionBlock, "us_ssn")).outputPlan(sf.dialect, nil, EventMeta{})
		if status, _ := plan.Body(200, []byte(sf.body(text))); status != 400 {
			t.Fatalf("%s: the whole answer is not blocked", sf.dialect)
		}
		out := runStream(t, plan, sf.deltas(pieces(text, 3)))
		if strings.Contains(sf.read(out), "5362") {
			t.Errorf("%s: value sent before the block:\n%s", sf.dialect, out)
		}
	}
}

// A stream never holds more than the limits say, whatever the pattern, and a
// match that never ends is masked instead of let through.
func TestStreamHoldIsBounded(t *testing.T) {
	line := "one more line of the internal report, "
	long := "Intro. <secret>" + strings.Repeat(line, 1500)
	t.Run("masks what is held", func(t *testing.T) {
		for _, sf := range streamFormats {
			f := runtimeFor(t, patternPolicy(ActionMask, `(?s)<secret>.*?</secret>`)).
				outputPlan(sf.dialect, nil, EventMeta{}).Stream(&strings.Builder{}).(*streamFilter)
			var out strings.Builder
			f.dst = &out
			most := 0
			for _, ev := range sf.deltas(append(pieces(long, 11), "</secret> Outro.")) {
				if _, err := f.Write([]byte(ev)); err != nil {
					t.Fatal(err)
				}
				for _, ch := range f.text {
					most = maxInt(most, len(ch.text))
				}
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			got := sf.read(out.String())
			got, _, _ = strings.Cut(got, "\n<<") // the done event masks one time too
			if got != "Intro. [REDACTED] Outro." {
				t.Errorf("%s: %.200q", sf.dialect, got)
			}
			if limit := maxHeld + maxHeld/16 + leftContext + holdback; most > limit {
				t.Errorf("%s: %d bytes kept, limit %d", sf.dialect, most, limit)
			}
		}
	})
	t.Run("a block rule ends the stream", func(t *testing.T) {
		sf := streamFormats[0]
		out := runStream(t, runtimeFor(t, patternPolicy(ActionBlock, `(?s)<secret>.*?</secret>`)).
			outputPlan(sf.dialect, nil, EventMeta{}), sf.deltas(pieces(long, 500)))
		if strings.Contains(out, "report") || !strings.Contains(out, "content_filter") {
			t.Errorf("%.300s", out)
		}
	})
	t.Run("ordinary text is not held", func(t *testing.T) {
		sf := streamFormats[0]
		p := secretsPolicy(ActionMask)
		p.Rules = append(p.Rules, piiPolicy(ActionMask, "email", "phone", "credit_card").Rules...)
		f := runtimeFor(t, p).outputPlan(sf.dialect, nil, EventMeta{}).Stream(&strings.Builder{}).(*streamFilter)
		text := strings.Repeat("Read the api key from the config, keep the token secret and mail ops@acme.com. ", 60)
		for _, ev := range sf.deltas(pieces(text, 4))[:len(text)/4] {
			if _, err := f.Write([]byte(ev)); err != nil {
				t.Fatal(err)
			}
			if ch := f.text["c0.content"]; len(ch.text)-ch.sent > holdback+evalStep+64 {
				t.Fatalf("%d bytes held", len(ch.text)-ch.sent)
			}
		}
	})
}

// A stand-in split across chunks is restored, and one that begins another
// stand-in does not win over it.
func TestRestorePrefersTheLongestStandIn(t *testing.T) {
	restore := map[string]string{"192.0.2.1": "10.1.1.1", "192.0.2.15": "10.9.9.9", "u1234567@example.com": "jane@acme.com"}
	text := "hosts 192.0.2.15, 192.0.2.1 and u1234567@example.com"
	want := "hosts 10.9.9.9, 10.1.1.1 and jane@acme.com"
	for i := 0; i < 50; i++ {
		if got := NewRestorer(restore).Apply(text); got != want {
			t.Fatalf("got %q", got)
		}
	}
	rt := runtimeFor(t, piiPolicy(ActionCloak, "email", "ip_address"))
	for _, sf := range streamFormats {
		for n := 1; n < len(text); n++ {
			if got := sf.read(runStream(t, rt.outputPlan(sf.dialect, restore, EventMeta{}), sf.deltas(pieces(text, n)))); got != want {
				t.Fatalf("%s, pieces of %d: %q", sf.dialect, n, got)
			}
		}
	}
}

// Every field that a non-streaming answer is screened in is screened in a
// stream too.
func TestStreamScreensEveryField(t *testing.T) {
	half := len(fakeAnthropic) / 2
	split := func(mk func(s string) string) []string {
		return []string{mk("key " + fakeAnthropic[:half]), mk(fakeAnthropic[half:] + " ok")}
	}
	chatField := func(field string) []string {
		return append(split(func(s string) string { return chatChunkOf(map[string]any{field: s}, nil) }), chatChunkOf(map[string]any{}, "stop"))
	}
	responses := func(family, field string) []string {
		ev := func(kind string, more map[string]any) string {
			more["type"], more["item_id"], more["output_index"] = family+kind, "i1", 0
			return event(more)
		}
		return append(split(func(s string) string { return ev(".delta", map[string]any{"delta": s}) }),
			ev(".done", map[string]any{field: "key " + fakeAnthropic + " ok"}))
	}
	block := func(b map[string]any, deltas ...string) []string {
		out := []string{event(map[string]any{"type": "content_block_start", "index": 0, "content_block": b})}
		return append(append(out, deltas...), event(map[string]any{"type": "content_block_stop", "index": 0}))
	}
	cases := map[string]struct {
		dialect Dialect
		events  []string
	}{
		"chat refusal":           {DialectChat, chatField("refusal")},
		"chat reasoning_content": {DialectChat, chatField("reasoning_content")},
		"chat function_call": {DialectChat, append(split(func(s string) string {
			return chatChunkOf(map[string]any{"function_call": map[string]any{"arguments": s}}, nil)
		}), chatChunkOf(map[string]any{}, "function_call"))},
		"chat custom tool": {DialectChat, append(split(func(s string) string {
			return chatChunkOf(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "custom": map[string]any{"input": s}}}}, nil)
		}), chatChunkOf(map[string]any{}, "tool_calls"))},
		"responses refusal":     {DialectResponses, responses("response.refusal", "refusal")},
		"responses code":        {DialectResponses, responses("response.code_interpreter_call_code", "code")},
		"responses mcp":         {DialectResponses, responses("response.mcp_call_arguments", "arguments")},
		"responses custom tool": {DialectResponses, responses("response.custom_tool_call_input", "input")},
		"messages tool result": {DialectMessages, block(map[string]any{"type": "web_search_tool_result",
			"content": []any{map[string]any{"type": "web_search_result", "title": "key " + fakeAnthropic + " ok"}}})},
		"messages input in the start event": {DialectMessages, block(map[string]any{"type": "tool_use", "id": "t",
			"input": map[string]any{"cmd": "key " + fakeAnthropic + " ok"}})},
		"messages mcp_tool_use": {DialectMessages, block(map[string]any{"type": "mcp_tool_use", "id": "t", "input": map[string]any{}},
			split(func(s string) string {
				return event(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": s}})
			})...)},
	}
	for name, tc := range cases {
		out := runStream(t, runtimeFor(t, secretsPolicy(ActionMask)).outputPlan(tc.dialect, nil, EventMeta{}), tc.events)
		if strings.Contains(out, fakeAnthropic[:half]) || strings.Contains(out, fakeAnthropic[half:]) {
			t.Errorf("%s: leaked:\n%s", name, out)
		}
		if !strings.Contains(out, "key [ANTHROPIC_API_KEY] ok") {
			t.Errorf("%s: not masked as expected:\n%s", name, out)
		}
		for _, ev := range strings.Split(strings.TrimSpace(out), "\n\n") {
			if _, data, _ := parseEvent([]byte(ev)); !json.Valid(data) {
				t.Errorf("%s: invalid event %s", name, ev)
			}
		}
	}
}

// Reasoning that is still held goes out before the answer that follows it.
func TestStreamKeepsReasoningBeforeTheAnswer(t *testing.T) {
	out := runStream(t, runtimeFor(t, secretsPolicy(ActionMask)).outputPlan(DialectChat, nil, EventMeta{}), []string{
		chatChunkOf(map[string]any{"reasoning_content": "thinking", "content": ""}, nil),
		chatChunkOf(map[string]any{"content": "answer"}, nil), chatChunkOf(map[string]any{}, "stop")})
	if r, a := strings.Index(out, "thinking"), strings.Index(out, "answer"); r < 0 || a < r {
		t.Fatalf("order changed:\n%s", out)
	}
}

// A custom tool call gets the real value back, in the deltas, the done event
// and the finished item.
func TestStreamRestoresCustomToolInput(t *testing.T) {
	in := runtimeFor(t, piiPolicy(ActionCloak, "email")).
		Input([]byte(`{"model":"m","input":"add jane.doe@acme.com"}`), "/responses", EventMeta{})
	standIn := ""
	for s := range in.Decision.Restore {
		standIn = s
	}
	patch := "*** Begin Patch\n+" + standIn
	id := map[string]any{"item_id": "c", "output_index": 0}
	with := func(typ, k string, v any) string {
		m := map[string]any{"type": typ, k: v}
		for a, b := range id {
			m[a] = b
		}
		return event(m)
	}
	out := runStream(t, in.Output, []string{
		with("response.custom_tool_call_input.delta", "delta", patch[:20]), with("response.custom_tool_call_input.delta", "delta", patch[20:]),
		with("response.custom_tool_call_input.done", "input", patch),
		with("response.output_item.done", "item", map[string]any{"type": "custom_tool_call", "id": "c", "name": "apply_patch", "input": patch})})
	if strings.Contains(out, standIn) || strings.Count(out, "jane.doe@acme.com") != 3 {
		t.Fatalf("not restored:\n%s", out)
	}
}

// Tool arguments are masked where their name identifies the value, as in a
// non-streaming answer, and stay valid JSON.
func TestStreamToolArgumentsMatchTheWholeAnswer(t *testing.T) {
	key := "q8Zr2LxV7nPw4TbK9mYc3HdF6sJg1AeU5oXi"
	p := secretsPolicy(ActionMask)
	p.Rules = append(p.Rules, piiPolicy(ActionMask, "email", "credit_card").Rules...)
	args := `{"api_key":"` + key + `","note":"first\njane@acme.com","card":4111111111111111}`
	plan := runtimeFor(t, p).outputPlan(DialectChat, nil, EventMeta{})
	records := 0
	plan.onMatches = func(ms []Match) { records += len(ms) }
	out := runStream(t, plan, []string{
		chatChunkOf(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"name": "f", "arguments": args}}}}, nil),
		chatChunkOf(map[string]any{}, "tool_calls")})
	got := ""
	for _, v := range eventsOf(out) {
		got += textAt(v, "choices", 0, "delta", "tool_calls", 0, "function", "arguments")
	}
	if want := `{"api_key":"[GENERIC_API_KEY]","note":"first\n[EMAIL]","card":"[CREDIT_CARD]"}`; got != want {
		t.Fatalf("got %s", got)
	}
	if records != 3 {
		t.Fatalf("%d matches recorded, want 3", records)
	}
}

// Responses repeats a text in up to four summary events; its match is one.
func TestStreamRecordsAMatchOnce(t *testing.T) {
	text := "key " + fakeAnthropic
	part := map[string]any{"type": "output_text", "text": text}
	item := map[string]any{"type": "message", "id": "m", "content": []any{part}}
	pos := func(typ, k string, v any) string {
		return event(map[string]any{"type": typ, "item_id": "m", "output_index": 0, "content_index": 0, k: v})
	}
	summaries := []string{pos("response.output_text.done", "text", text), pos("response.content_part.done", "part", part),
		event(map[string]any{"type": "response.output_item.done", "output_index": 0, "item": item}),
		event(map[string]any{"type": "response.completed", "response": map[string]any{"id": "r", "output": []any{item}}})}
	deltas := []string{pos("response.output_text.delta", "delta", text[:30]), pos("response.output_text.delta", "delta", text[30:])}
	for name, events := range map[string][]string{"with deltas": append(deltas, summaries...), "summaries only": summaries} {
		plan := runtimeFor(t, secretsPolicy(ActionMask)).outputPlan(DialectResponses, nil, EventMeta{})
		n := 0
		plan.onMatches = func(ms []Match) { n += len(ms) }
		out := runStream(t, plan, events)
		if n != 1 || strings.Contains(out, "sk-ant") {
			t.Errorf("%s: %d matches recorded, want 1:\n%s", name, n, out)
		}
	}
}

func TestOverlapLeavesNothingOver(t *testing.T) {
	rt := runtimeFor(t, Policy{Name: "o", Enabled: true, Rules: []Rule{
		{ID: "e", Type: RulePII, Stage: StageBoth, Enabled: true, Action: ActionCloak, Entities: []string{"email"}},
		{ID: "k", Type: RuleKeyword, Stage: StageBoth, Enabled: true, Action: ActionMask, Words: []string{"apollo"}}}})
	res := rt.Input([]byte(`{"messages":[{"role":"user","content":"mail john.apollo@acme.com now"}]}`), "/chat/completions", EventMeta{})
	if !strings.Contains(string(res.Body), `"mail [REDACTED] now"`) {
		t.Fatalf("part of the address is left: %s", res.Body)
	}
}

// The same holds for the answer, whole or streamed.
func TestUnscreenableAnswerFollowsFailMode(t *testing.T) {
	deep := `{"choices":[{"index":0,"message":{"content":"` + fakeAnthropic + `"},"delta":{"content":"` + fakeAnthropic + `"}}],"x":` + deepJSON(600) + `}`
	for _, mode := range []string{FailOpen, FailClosed} {
		rt := runtimeFor(t, secretsPolicy(ActionMask))
		rt.Settings.FailMode = mode
		n := 0
		rt.sink = func(Event) { n++ }
		plan := rt.outputPlan(DialectChat, nil, EventMeta{})
		status, body := plan.Body(200, []byte(deep))
		stream := runStream(t, plan, []string{"data: " + deep + "\n\n"})
		refused := status == 503 && !strings.Contains(string(body), "sk-ant") && !strings.Contains(stream, "sk-ant") && strings.Contains(stream, "content_filter")
		relayed := status == 200 && string(body) == deep && strings.Contains(stream, "sk-ant")
		if (mode == FailClosed && !refused) || (mode == FailOpen && !relayed) || n != 2 {
			t.Errorf("%s: status %d, %d events, stream %.200s", mode, status, n, stream)
		}
	}
}

func BenchmarkStream4K(b *testing.B) {
	p := secretsPolicy(ActionMask)
	p.Rules = append(p.Rules, piiPolicy(ActionMask, "email", "phone", "sg_phone", "credit_card", "iban", "us_ssn", "ip_address").Rules...)
	_ = p.Normalize()
	c, _ := Compile(&p)
	rt := &Runtime{Policy: c, Settings: DefaultSettings()}
	text := strings.Repeat("Please refactor the handler so the API key is read from config, then email jane@acme.com. ", 45)
	var events [][]byte
	for i := 0; i < len(text); i += 4 {
		events = append(events, []byte(anthropicDelta(0, text[i:minInt(i+4, len(text))])))
	}
	b.SetBytes(int64(len(text)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := rt.outputPlan(DialectMessages, nil, EventMeta{}).Stream(discard{})
		for _, ev := range events {
			_, _ = w.Write(ev)
		}
		_ = w.Close()
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
