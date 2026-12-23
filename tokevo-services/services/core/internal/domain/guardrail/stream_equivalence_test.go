package guardrail

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

// streamFormat renders one text as an answer and as a stream, and reads the
// text a client would see back from both.
type streamFormat struct {
	dialect Dialect
	body    func(text string) string
	deltas  func(chunks []string) []string
	read    func(stream string) string
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func event(v map[string]any) string {
	return "event: " + v["type"].(string) + "\ndata: " + jsonOf(v) + "\n\n"
}

// eventsOf decodes the data of every event of a stream.
func eventsOf(stream string) []map[string]any {
	var out []map[string]any
	for _, ev := range strings.Split(stream, "\n\n") {
		if i := strings.Index(ev, "data: "); i >= 0 {
			var v map[string]any
			if json.Unmarshal([]byte(ev[i+6:]), &v) == nil {
				out = append(out, v)
			}
		}
	}
	return out
}

func at(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			a, _ := v.([]any)
			if k >= len(a) {
				return nil
			}
			v = a[k]
		}
	}
	return v
}

func textAt(v any, path ...any) string {
	s, _ := at(v, path...).(string)
	return s
}

func chatChunkOf(delta map[string]any, finish any) string {
	return "data: " + jsonOf(map[string]any{"id": "c1", "object": "chat.completion.chunk", "model": "m",
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}}) + "\n\n"
}

var streamFormats = []streamFormat{
	{
		dialect: DialectChat,
		body: func(text string) string {
			return jsonOf(map[string]any{"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": text}}}})
		},
		deltas: func(chunks []string) []string {
			var out []string
			for _, c := range chunks {
				out = append(out, chatChunkOf(map[string]any{"content": c}, nil))
			}
			return append(out, chatChunkOf(map[string]any{}, "stop"), "data: [DONE]\n\n")
		},
		read: func(stream string) string {
			s := ""
			for _, v := range eventsOf(stream) {
				s += textAt(v, "choices", 0, "delta", "content")
			}
			return s
		},
	},
	{
		dialect: DialectMessages,
		body: func(text string) string {
			return jsonOf(map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}})
		},
		deltas: func(chunks []string) []string {
			out := []string{event(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})}
			for _, c := range chunks {
				out = append(out, anthropicDelta(0, c))
			}
			return append(out, event(map[string]any{"type": "content_block_stop", "index": 0}), event(map[string]any{"type": "message_stop"}))
		},
		read: func(stream string) string {
			s := ""
			for _, v := range eventsOf(stream) {
				s += textAt(v, "delta", "text")
			}
			return s
		},
	},
	{
		dialect: DialectResponses,
		body: func(text string) string {
			return jsonOf(map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": text}}}}})
		},
		deltas: func(chunks []string) []string {
			var out []string
			for _, c := range chunks {
				out = append(out, event(map[string]any{"type": "response.output_text.delta", "item_id": "m1", "output_index": 0, "content_index": 0, "delta": c}))
			}
			return append(out, event(map[string]any{"type": "response.output_text.done", "item_id": "m1", "output_index": 0,
				"content_index": 0, "text": strings.Join(chunks, "")}))
		},
		read: func(stream string) string {
			s, done := "", ""
			for _, v := range eventsOf(stream) {
				s += textAt(v, "delta")
				done += textAt(v, "text")
			}
			if s != done {
				return s + "\n<<the done event differs>>\n" + done
			}
			return s
		},
	},
}

// whole is the text of the same answer without streaming.
func (sf streamFormat) whole(t *testing.T, plan *OutputPlan, text string) string {
	t.Helper()
	status, out := plan.Body(200, []byte(sf.body(text)))
	if status != 200 {
		t.Fatalf("status %d: %s", status, out)
	}
	var v any
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatal(err)
	}
	switch sf.dialect {
	case DialectChat:
		return textAt(v, "choices", 0, "message", "content")
	case DialectMessages:
		return textAt(v, "content", 0, "text")
	default:
		return textAt(v, "output", 0, "content", 0, "text")
	}
}

// pieces cuts s into pieces of n bytes, never inside a character (a delta is a
// JSON string, so it cannot carry half of one).
func pieces(s string, n int) []string {
	var out []string
	for len(s) > 0 {
		cut := minInt(n, len(s))
		for cut < len(s) && !utf8.RuneStart(s[cut]) {
			cut++
		}
		out = append(out, s[:cut])
		s = s[cut:]
	}
	return out
}

func fakeJWT(payload int) string {
	return "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ" + repeatTo("zdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6", payload) +
		".SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV7adQssw5c"
}

func fakePEM(lines int) string {
	armor := "RSA " + "PRIVATE KEY-----"
	return "-----BEGIN " + armor + "\n" + strings.Repeat("MIIEowIBAAKCAQEA0Z3VS5JJcds3xfn/ygWyF8PbnGy0AHB7MaGqs1bYw\n", lines) + "-----END " + armor
}

type equivalenceCase struct {
	name, value, text string // value must be gone from text's answer
	policy            Policy
}

func equivalenceCases() []equivalenceCase {
	secrets := secretsPolicy(ActionMask)
	pii := func(entities ...string) Policy { return piiPolicy(ActionMask, entities...) }
	custom := func(patterns ...string) Policy {
		return Policy{Name: "c", Enabled: true, Rules: []Rule{{ID: "re", Type: RuleRegex, Stage: StageBoth, Action: ActionMask,
			Enabled: true, Patterns: patterns}}}
	}
	words := Policy{Name: "w", Enabled: true, Rules: []Rule{{ID: "kw", Type: RuleKeyword, Stage: StageBoth, Action: ActionMask,
		Enabled: true, WholeWord: true, Words: []string{"apollo", strings.Repeat("long phrase ", 30) + "end"}}}}
	key := "q8Zr2LxV7nPw4TbK9mYc3HdF6sJg1AeU5oXi"
	base64 := repeatTo("q8Zr2LxV7nPw4TbK9mYc3HdF6sJg1AeU5oXi+/", 290)
	return []equivalenceCase{
		{"generic api key", key, `Config: api_key = "` + key + `" done.`, secrets},
		{"long value without spaces", base64, "secret=" + base64 + " done.", secrets},
		{"anthropic key", fakeAnthropic, "Set " + fakeAnthropic + " and restart.", secrets},
		{"password in url", "S3cr3tPassw0rd99", "Use postgres://admin:S3cr3tPassw0rd99@db.example.internal:5432/app now.", secrets},
		{"jwt", fakeJWT(400), "The token is " + fakeJWT(400) + " today.", secrets},
		{"private key", "MIIEowIBAAKCAQEA", "Key:\n" + fakePEM(8) + "\nKeep it.", secrets},
		{"curl header far from the command", key, "curl -s https://example.com/" + strings.Repeat("path/", 150) + ` -H "Authorization: Bearer ` + key + `" ok`, secrets},
		{"kubernetes secret", "aHVudGVyMmh1bnRlcjI", "data:\n  password: aHVudGVyMmh1bnRlcjI=\nmetadata:\n  name: " + strings.Repeat("n", 120) + "\nkind: Secret\n", secrets},
		{"email", "jane.doe@acme.com", "Gửi cho 日本語 jane.doe@acme.com nhé, or mailto:jane.doe@acme.com.", pii("email")},
		{"email with a long domain", "jane.doe@", "To jane.doe@" + strings.Repeat("sub-domain-label.", 13) + "example.com now", pii("email")},
		{"ssn by context", "536228847", "Your social security number is 536228847 on file.", pii("us_ssn")},
		{"card and expiry", "4111 1111", "Card 4111 1111 1111 1111 12/28 ok", pii("credit_card")},
		{"iban", "DE89", "Pay DE89 3704 0044 0532 0130 00 EUR by Friday", pii("iban", "credit_card")},
		{"ip and port", "8.8.8.8", "host 8.8.8.8 53, 2001:4860:4860::8888 too", pii("ip_address")},
		{"numbers in a row", "4111", strings.Repeat("120 4 77 ", 12) + "4111 1111 1111 1111 5500 0000 0000 0004 " + strings.Repeat("31 5 ", 12), pii("credit_card", "phone")},
		{"pattern without a maximum", "inner", "a <secret>" + strings.Repeat("inner words ", 50) + "</secret> b <secret>inner</secret> c", custom(`(?s)<secret>.*?</secret>`)},
		{"greedy to the end of the line", "hunter2", "password: hunter2 " + strings.Repeat("and more ", 60) + "\nnext line", custom(`(?i)password:.*`)},
		{"optional long tail", "code-77", "x code-77 " + strings.Repeat("filler ", 60) + "end-77 y", custom(`code-77(?:.*end-77)?`)},
		{"anchored to the start", "Dear", "Dear Jane, Dear John, " + strings.Repeat("words ", 80), custom(`^Dear \w+`, `\w+$`)},
		{"repeating match", "0123456789", strings.Repeat("0123456789", 60) + "123", custom(`\d{16}`)},
		{"keywords", "apollo ", "apollo and apollonia, " + strings.Repeat("long phrase ", 30) + "end.", words},
	}
}

// A streamed answer reads the same as the same answer without streaming,
// wherever the provider cuts it: at every position, and into pieces of every
// small size down to single bytes. Text before and after the value makes sure
// that the stream has to release text on both sides of it. With -short (and the
// race detector, in CI) only some of the cuts are tried.
func TestStreamMatchesWholeAnswerAtEveryBoundary(t *testing.T) {
	filler := strings.Repeat("The service then starts as usual. ", 40)
	step, sizes := 1, []int{1, 2, 3, 7, 40, 256, 257, 1000}
	if testing.Short() {
		step, sizes = 23, []int{1, 40, 257}
	}
	for _, tc := range equivalenceCases() {
		t.Run(tc.name, func(t *testing.T) {
			// Cases share rules and normalizing writes to them, so it comes first.
			rt := runtimeFor(t, tc.policy)
			t.Parallel()
			for _, sf := range streamFormats {
				check := func(label, text, want string, chunks []string) {
					t.Helper()
					got := sf.read(runStream(t, rt.outputPlan(sf.dialect, nil, EventMeta{}), sf.deltas(chunks)))
					if got != want {
						t.Fatalf("%s, %s:\nstream %q\nwhole  %q", sf.dialect, label, got, want)
					}
				}
				for _, text := range []string{tc.text, "Start. " + filler + "\n" + tc.text + "\n" + filler} {
					want := sf.whole(t, rt.outputPlan(sf.dialect, nil, EventMeta{}), text)
					if text == tc.text && strings.Contains(want, tc.value) && tc.name != "anchored to the start" {
						t.Fatalf("the whole answer is not masked: %s", want)
					}
					for _, n := range sizes {
						check(fmt.Sprintf("pieces of %d", n), text, want, pieces(text, n))
					}
				}
				tail := tc.text + "\n" + filler
				want := sf.whole(t, rt.outputPlan(sf.dialect, nil, EventMeta{}), tail)
				for i := 1; i < len(tc.text); i += step {
					if utf8.RuneStart(tail[i]) {
						check(fmt.Sprintf("cut at %d", i), tail, want, []string{tail[:i], tail[i:]})
					}
				}
			}
		})
	}
}

// The same holds for values, fragments and ordinary text mixed at random, under
// many rules at once. The seeds are fixed, so a failure repeats.
func TestStreamMatchesWholeAnswerOnRandomMixes(t *testing.T) {
	p := secretsPolicy(ActionMask)
	p.Rules = append(p.Rules, piiPolicy(ActionMask, "email", "phone", "us_phone", "sg_phone", "credit_card", "iban", "us_ssn", "ip_address").Rules...)
	p.Rules = append(p.Rules, patternPolicy(ActionMask, `(?s)<secret>.*?</secret>`, `(?i)password:.*`).Rules...)
	rt := runtimeFor(t, p)
	parts := []string{"token = ", "key: \"", "curl ", "data:", "kind: secret", "\n", " ", "api_key=", "-----BEGIN ", "PRIVATE KEY-----",
		"mobile ", "123 456 789 ", "@", "://", "user:pass@", "const x = 1;\n", fakePEM(20)}
	for _, tc := range equivalenceCases() {
		parts = append(parts, tc.text)
	}
	seeds := int64(90)
	if testing.Short() {
		seeds = 9
	}
	for seed := int64(0); seed < seeds; seed++ {
		r := rand.New(rand.NewSource(seed))
		var sb strings.Builder
		for i := 4 + r.Intn(8); i > 0; i-- {
			part := parts[r.Intn(len(parts))]
			if r.Intn(4) == 0 {
				part = strings.ToValidUTF8(part[r.Intn(len(part)):], "")
			}
			sb.WriteString(part)
			if r.Intn(2) == 0 {
				sb.WriteString(strings.Repeat("Some ordinary words here. ", r.Intn(30)))
			}
		}
		text, most := sb.String(), 1+r.Intn(60)
		var chunks []string
		for rest := text; rest != ""; {
			n := minInt(len(rest), 1+r.Intn(most))
			for n < len(rest) && !utf8.RuneStart(rest[n]) {
				n++
			}
			chunks, rest = append(chunks, rest[:n]), rest[n:]
		}
		sf := streamFormats[seed%3]
		want := sf.whole(t, rt.outputPlan(sf.dialect, nil, EventMeta{}), text)
		if got := sf.read(runStream(t, rt.outputPlan(sf.dialect, nil, EventMeta{}), sf.deltas(chunks))); got != want {
			t.Fatalf("seed %d, %s:\nstream %q\nwhole  %q", seed, sf.dialect, got, want)
		}
	}
}
