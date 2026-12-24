package inference

import (
	"strings"
	"testing"
)

func TestUsageScanner_JSONBothWireShapes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		body       string
		prompt     int
		completion int
		model      string
	}{
		{
			name:       "anthropic",
			body:       `{"type":"message","model":"tokevo-1-preview","usage":{"input_tokens":2015,"output_tokens":45}}`,
			prompt:     2015,
			completion: 45,
			model:      "tokevo-1-preview",
		},
		{
			name:       "openai",
			body:       `{"object":"chat.completion","model":"tokevo-1-preview","usage":{"prompt_tokens":10,"completion_tokens":3,"total_tokens":13}}`,
			prompt:     10,
			completion: 3,
			model:      "tokevo-1-preview",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newUsageScanner("application/json")
			if _, err := s.Write([]byte(tc.body)); err != nil {
				t.Fatalf("write: %v", err)
			}
			got := s.Usage()
			if !got.Found {
				t.Fatal("expected usage to be found")
			}
			if got.PromptTokens != tc.prompt || got.CompletionTokens != tc.completion {
				t.Fatalf("got %d/%d, want %d/%d", got.PromptTokens, got.CompletionTokens, tc.prompt, tc.completion)
			}
			if got.Model != tc.model {
				t.Fatalf("model: got %q want %q", got.Model, tc.model)
			}
		})
	}
}

func TestUsageScanner_AnthropicSSESplitsAcrossEvents(t *testing.T) {
	stream := strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"model":"tokevo-1-preview","usage":{"input_tokens":2015,"output_tokens":1}}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"hi"}}`,
		``,
		`event: message_delta`,
		`data: {"type":"message_delta","usage":{"output_tokens":45}}`,
		``,
	}, "\n")

	s := newUsageScanner("text/event-stream; charset=utf-8")
	s.Write([]byte(stream))

	got := s.Usage()
	if !got.Found {
		t.Fatal("expected usage from the SSE stream")
	}
	if got.PromptTokens != 2015 {
		t.Fatalf("prompt: got %d want 2015", got.PromptTokens)
	}
	if got.CompletionTokens != 45 {
		t.Fatalf("completion: got %d want 45 (message_delta must win over message_start)", got.CompletionTokens)
	}
}

func TestUsageScanner_OpenAISSEFinalChunk(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"object":"chat.completion.chunk","choices":[{"delta":{"content":"hi"}}]}`,
		`data: {"object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":7,"completion_tokens":2}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	s := newUsageScanner("text/event-stream")
	s.Write([]byte(stream))

	got := s.Usage()
	if !got.Found || got.PromptTokens != 7 || got.CompletionTokens != 2 {
		t.Fatalf("got %+v, want 7/2 found", got)
	}
}

func TestUsageScanner_WritesNeverFail(t *testing.T) {
	s := newUsageScanner("application/json")
	chunk := []byte(strings.Repeat("x", 4096))
	for i := 0; i < 600; i++ {
		n, err := s.Write(chunk)
		if err != nil {
			t.Fatalf("write %d returned error: %v", i, err)
		}
		if n != len(chunk) {
			t.Fatalf("write %d reported %d of %d bytes — io.Copy would treat that as a short write", i, n, len(chunk))
		}
	}
	if got := s.Usage(); got.Found {
		t.Fatalf("a truncated JSON body must not report usage, got %+v", got)
	}
}

func TestUsageScanner_SSEKeepsTailNotHead(t *testing.T) {
	s := newUsageScanner("text/event-stream")
	filler := "data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"" + strings.Repeat("y", 900) + "\"}}\n"
	for i := 0; i < 2000; i++ {
		s.Write([]byte(filler))
	}
	s.Write([]byte("data: {\"type\":\"message_delta\",\"usage\":{\"input_tokens\":11,\"output_tokens\":22}}\n"))

	got := s.Usage()
	if !got.Found || got.PromptTokens != 11 || got.CompletionTokens != 22 {
		t.Fatalf("tail usage lost: got %+v, want 11/22", got)
	}
}

func TestUsageScanner_NoUsageReported(t *testing.T) {
	s := newUsageScanner("application/json")
	s.Write([]byte(`{"object":"chat.completion","choices":[{"message":{"content":"hi"}}]}`))
	if got := s.Usage(); got.Found {
		t.Fatalf("expected Found=false when the upstream reports no usage, got %+v", got)
	}
}

func TestUsageScanner_MalformedBodyIsSafe(t *testing.T) {
	s := newUsageScanner("application/json")
	s.Write([]byte("<html>502 Bad Gateway</html>"))
	if got := s.Usage(); got.Found {
		t.Fatalf("malformed body must not report usage, got %+v", got)
	}
}

func TestUsageScanner_OpenAIInterimEstimateDoesNotInflatePrompt(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"id":"chatcmpl-aaeb","object":"chat.completion.chunk","model":"tokevo-1-preview","choices":[{"index":0,"delta":{"content":"OK"}}]}`,
		`data: {"id":"chatcmpl-aaeb","object":"chat.completion.chunk","model":"tokevo-1-preview","choices":[{"index":0,"delta":{"reasoning_content":"."}}],"usage":{"prompt_tokens":2045,"completion_tokens":35,"total_tokens":2080,"estimated":true}}`,
		`data: {"id":"chatcmpl-aaeb","object":"chat.completion.chunk","model":"tokevo-1-preview","choices":[],"usage":{"prompt_tokens":9,"total_tokens":45,"completion_tokens":36}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	s := newUsageScanner("text/event-stream")
	s.Write([]byte(stream))

	got := s.Usage()
	if !got.Found {
		t.Fatal("expected usage from the SSE stream")
	}
	if got.PromptTokens != 9 {
		t.Fatalf("prompt: got %d want 9 — an estimated interim frame must not override the terminal frame", got.PromptTokens)
	}
	if got.CompletionTokens != 36 {
		t.Fatalf("completion: got %d want 36", got.CompletionTokens)
	}
}

func TestUsageScanner_OpenAISplicedCompletionsAreSummed(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"id":"chatcmpl-a","object":"chat.completion.chunk","choices":[{"delta":{"reasoning_content":"x"}}],"usage":{"prompt_tokens":2040,"completion_tokens":21,"estimated":true}}`,
		`data: {"id":"chatcmpl-a","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":6,"total_tokens":30,"completion_tokens":24}}`,
		`data: {"id":"chatcmpl-b","object":"chat.completion.chunk","choices":[{"delta":{"reasoning_content":"y"}}],"usage":{"prompt_tokens":2040,"completion_tokens":22,"estimated":true}}`,
		`data: {"id":"chatcmpl-b","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":6,"total_tokens":30,"completion_tokens":24}}`,
		`data: {"id":"chatcmpl-c","object":"chat.completion.chunk","choices":[{"delta":{"reasoning_content":"z"}}],"usage":{"prompt_tokens":2051,"completion_tokens":1,"estimated":true}}`,
		`data: {"id":"chatcmpl-c","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":6,"total_tokens":8,"completion_tokens":2}}`,
		`data: {"id":"chatcmpl-d","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`,
		``,
	}, "\n")

	s := newUsageScanner("text/event-stream")
	s.Write([]byte(stream))

	got := s.Usage()
	if got.PromptTokens != 18 || got.CompletionTokens != 50 {
		t.Fatalf("got %d/%d, want 18/50 (6+6+6 prompt, 24+24+2 completion)", got.PromptTokens, got.CompletionTokens)
	}
}

func TestUsageScanner_OpenAIEstimateOnlyStillReports(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"delta":{"content":"hi"}}],"usage":{"prompt_tokens":100,"completion_tokens":5,"estimated":true}}`,
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"delta":{"content":"!"}}],"usage":{"prompt_tokens":100,"completion_tokens":9,"estimated":true}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	s := newUsageScanner("text/event-stream")
	s.Write([]byte(stream))

	got := s.Usage()
	if !got.Found || got.PromptTokens != 100 || got.CompletionTokens != 9 {
		t.Fatalf("got %+v, want 100/9 found (latest estimate)", got)
	}
}

func TestAnExplicitZeroUsageObjectIsFound(t *testing.T) {
	zero := 0
	var out PassthroughUsage
	mergeWireUsage(&out, &wireUsage{InputTokens: &zero, OutputTokens: &zero})

	if !out.Found {
		t.Fatal("a provider that reported an all-zero usage object HAS evidenced the " +
			"generation; treating it as absent releases the hold and books the ceiling " +
			"as platform loss for a request the provider said was free")
	}
	if out.PromptTokens != 0 || out.CompletionTokens != 0 {
		t.Fatalf("the counts must stay what was reported: in=%d out=%d",
			out.PromptTokens, out.CompletionTokens)
	}

	var none PassthroughUsage
	mergeWireUsage(&none, &wireUsage{})
	if none.Found {
		t.Fatal("a usage object carrying no counters at all evidences nothing")
	}
}

func TestUsageScanner_AnthropicMessageStartSurvivesALongStream(t *testing.T) {
	var stream strings.Builder
	stream.WriteString("event: message_start\n")
	stream.WriteString(`data: {"type":"message_start","message":{"model":"claude-sonnet-4-5",` +
		`"usage":{"input_tokens":4,"output_tokens":1,"cache_read_input_tokens":120000,` +
		`"cache_creation_input_tokens":8000}}}` + "\n\n")
	filler := "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0," +
		"\"delta\":{\"type\":\"text_delta\",\"text\":\"" + strings.Repeat("y", 1000) + "\"}}\n\n"
	for stream.Len() < 3<<20 {
		stream.WriteString(filler)
	}
	stream.WriteString("event: message_delta\n")
	stream.WriteString(`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},` +
		`"usage":{"output_tokens":91}}` + "\n\n")
	stream.WriteString("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")

	s := newUsageScanner("text/event-stream")
	body := stream.String()
	const chunk = 777
	for i := 0; i < len(body); i += chunk {
		end := i + chunk
		if end > len(body) {
			end = len(body)
		}
		s.Write([]byte(body[i:end]))
	}

	got := s.Usage()
	if !got.Found {
		t.Fatal("expected usage to be found")
	}
	if got.PromptTokens != 4 || got.CacheReadTokens != 120000 || got.CacheWriteTokens != 8000 {
		t.Fatalf("message_start's counters were lost off the front of the stream: got "+
			"prompt=%d cacheRead=%d cacheWrite=%d, want 4/120000/8000",
			got.PromptTokens, got.CacheReadTokens, got.CacheWriteTokens)
	}
	if got.CompletionTokens != 91 {
		t.Fatalf("completion = %d, want 91 from message_delta", got.CompletionTokens)
	}
	if got.Model != "claude-sonnet-4-5" {
		t.Fatalf("model = %q, want the one message_start echoed", got.Model)
	}
}

func TestUsageScanner_SSEEventSplitByteByByteAcrossWrites(t *testing.T) {
	stream := `data: {"type":"message_start","message":{"usage":{"input_tokens":2015,"cache_read_input_tokens":500}}}` + "\n" +
		`data: {"type":"message_delta","usage":{"output_tokens":45}}`
	s := newUsageScanner("text/event-stream")
	for i := 0; i < len(stream); i++ {
		s.Write([]byte{stream[i]})
	}
	got := s.Usage()
	if !got.Found || got.PromptTokens != 2015 || got.CacheReadTokens != 500 || got.CompletionTokens != 45 {
		t.Fatalf("got %+v, want 2015/500/45", got)
	}
}

func TestUsageScanner_SSEOversizedLineIsDroppedNotBuffered(t *testing.T) {
	s := newUsageScanner("text/event-stream")
	s.Write([]byte(`data: {"type":"message_start","message":{"usage":{"input_tokens":7}}}` + "\n"))
	huge := []byte("data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"")
	s.Write(huge)
	for written := len(huge); written < maxUsageScanBytes+4096; written += 4096 {
		s.Write([]byte(strings.Repeat("z", 4096)))
	}
	s.Write([]byte("\"}}\n"))
	if s.line.Len() != 0 {
		t.Fatalf("an oversized line must not be retained, %d bytes buffered", s.line.Len())
	}
	s.Write([]byte(`data: {"type":"message_delta","usage":{"output_tokens":3}}` + "\n"))
	got := s.Usage()
	if !got.Found || got.PromptTokens != 7 || got.CompletionTokens != 3 {
		t.Fatalf("usage around an oversized line was lost: got %+v, want 7/3", got)
	}
}

func TestUsageScanner_OversizedJSONBodyKeepsTrailingUsage(t *testing.T) {
	decoy := `Here is the shape: \"usage\": {\"input_tokens\": 999999, \"output_tokens\": 999999}.`
	for _, tc := range []struct {
		name                  string
		body                  string
		prompt, completion    int
		cacheRead, cacheWrite int
		model                 string
	}{
		{
			name: "openai: a 3 MiB tool-call argument ahead of the usage object",
			body: `{"id":"chatcmpl-1","object":"chat.completion","model":"tokevo-1-preview",` +
				`"choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"id":"call_1",` +
				`"type":"function","function":{"name":"write_file","arguments":"` +
				strings.Repeat("A", 3<<20) + decoy + `"}}]},"finish_reason":"tool_calls"}],` +
				`"usage":{"prompt_tokens":1200,"completion_tokens":800000,"total_tokens":801200,` +
				`"prompt_tokens_details":{"cached_tokens":200}},"system_fingerprint":"fp_1"}`,
			prompt: 1000, completion: 800000, cacheRead: 200,
			model: "tokevo-1-preview",
		},
		{
			name: "anthropic: a base64 block ahead of the usage object",
			body: `{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-4-5",` +
				`"content":[{"type":"text","text":"` + strings.Repeat("Qk", 1<<20) + decoy + `"}],` +
				`"stop_reason":"end_turn","stop_sequence":null,` +
				`"usage":{"input_tokens":4,"output_tokens":91,"cache_read_input_tokens":120000,` +
				`"cache_creation_input_tokens":8000}}`,
			prompt: 4, completion: 91, cacheRead: 120000, cacheWrite: 8000,
			model: "claude-sonnet-4-5",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.body) <= maxUsageScanBytes {
				t.Fatalf("the fixture must exceed the head cap to exercise the tail path")
			}
			s := newUsageScanner("application/json")
			body := tc.body
			for len(body) > 0 {
				n := 16 << 10
				if n > len(body) {
					n = len(body)
				}
				s.Write([]byte(body[:n]))
				body = body[n:]
			}
			if s.projection.out.Len() > usageTailBytes {
				t.Fatal("the head cap was not reached")
			}
			got := s.Usage()
			if !got.Found {
				t.Fatalf("usage at the end of an oversized body was dropped: %+v", got)
			}
			if got.PromptTokens != tc.prompt || got.CompletionTokens != tc.completion ||
				got.CacheReadTokens != tc.cacheRead || got.CacheWriteTokens != tc.cacheWrite {
				t.Fatalf("got prompt=%d completion=%d cacheRead=%d cacheWrite=%d, want %d/%d/%d/%d",
					got.PromptTokens, got.CompletionTokens, got.CacheReadTokens, got.CacheWriteTokens,
					tc.prompt, tc.completion, tc.cacheRead, tc.cacheWrite)
			}
			if got.Inconsistent {
				t.Fatalf("the decoy inside the content string was taken for the usage object: %s", got.Contradiction)
			}
			if got.Model != tc.model {
				t.Fatalf("model = %q, want %q from the head", got.Model, tc.model)
			}
		})
	}
}

func TestUsageScanner_UsageStraddlingTheHeadCapIsFound(t *testing.T) {
	usage := `,"usage":{"input_tokens":33,"output_tokens":44}}`
	prefix := `{"type":"message","model":"claude-sonnet-4-5","content":[{"type":"text","text":"`
	fillerLen := maxUsageScanBytes - 20 - len(prefix) - len(`"}]`)
	body := prefix + strings.Repeat("x", fillerLen) + `"}]` + usage

	s := newUsageScanner("application/json")
	s.Write([]byte(body))
	if s.projection.out.Len() > usageTailBytes {
		t.Fatalf("fixture is %d bytes, must exceed the %d cap", len(body), maxUsageScanBytes)
	}
	got := s.Usage()
	if !got.Found || got.PromptTokens != 33 || got.CompletionTokens != 44 {
		t.Fatalf("usage across the head/tail seam was lost: got %+v, want 33/44", got)
	}
	if got.Model != "claude-sonnet-4-5" {
		t.Fatalf("model = %q", got.Model)
	}
}

func TestUsageScanner_OversizedJSONBodyWithoutUsageStaysUnfound(t *testing.T) {
	s := newUsageScanner("application/json")
	s.Write([]byte(`{"object":"chat.completion","choices":[{"message":{"content":"` +
		strings.Repeat("w", maxUsageScanBytes+1024) + `"}}]}`))
	if got := s.Usage(); got.Found {
		t.Fatalf("expected Found=false, got %+v", got)
	}
}

func TestUsageScannerRecoversAfterMalformedSSEWithoutBlankLine(t *testing.T) {
	for _, bad := range []string{"[DONE]", "not-json", `{bad}`, `{bad`, "\"unterminated", strings.Repeat("x", 600)} {
		for _, newline := range []string{"\n", "\r\n"} {
			t.Run(bad[:min(len(bad), 20)]+newline, func(t *testing.T) {
				scanner := newUsageScanner("text/event-stream")
				body := `data: {"id":"first","object":"chat.completion.chunk","usage":{"prompt_tokens":10,"completion_tokens":2}}` + newline +
					"data: " + bad + newline + `data: {"id":"second","object":"chat.completion.chunk","usage":{"prompt_tokens":20,"completion_tokens":3}}` + newline
				for i := 0; i < len(body); i++ {
					_, _ = scanner.Write([]byte{body[i]})
				}
				got := scanner.Usage()
				if !got.Found || got.PromptTokens != 30 || got.CompletionTokens != 5 {
					t.Fatalf("lost later completion: %+v", got)
				}
			})
		}
	}
}

func TestUsageScanner_SSETopLevelErrorIsAFailure(t *testing.T) {
	long := strings.Repeat("x", 4096)
	for _, test := range []struct {
		event  string
		failed bool
	}{
		{`{"error":{"message":"overloaded","type":"server_error","code":503}}`, true},
		{`{"id":"c1","error": {"message":"` + long + `"},"choices":[]}`, true},
		{`{"error":"upstream closed"}`, true},
		{`{"error":"` + long + `"}`, true},
		{`{"error":null,"choices":[{"delta":{"content":"hi"}}]}`, false},
		{`{"error":{},"choices":[]}`, false},
		{`{"error":"","choices":[]}`, false},
		{`{"error":false,"choices":[]}`, false},
		{`{"choices":[{"delta":{"content":"{\"error\":{\"a\":1}}"},"error":{"code":1}}]}`, false},
	} {
		s := newUsageScanner("text/event-stream")
		stream := "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: " + test.event + "\n\ndata: [DONE]\n\n"
		for _, b := range []byte(stream) {
			s.Write([]byte{b})
		}
		if got := s.Usage().ErrorClass != ""; got != test.failed {
			t.Errorf("%.60s: failed = %v, want %v", test.event, got, test.failed)
		}
	}
}
