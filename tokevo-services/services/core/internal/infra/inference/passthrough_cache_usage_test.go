package inference

import (
	"strings"
	"testing"
)

func TestUsageScanner_CacheClassesReachTheSettlement(t *testing.T) {
	for _, tc := range []struct {
		name                                      string
		contentType                               string
		body                                      string
		wantFound                                 bool
		prompt, completion, cacheRead, cacheWrite int
		wantTotal                                 int
		wantInconsistent                          bool
	}{
		{
			name:        "anthropic json: a cached Claude Code forward",
			contentType: "application/json",
			body: `{"type":"message","model":"claude-sonnet-4-5","usage":{"input_tokens":4,` +
				`"output_tokens":91,"cache_read_input_tokens":120000,` +
				`"cache_creation_input_tokens":8000}}`,
			wantFound: true,
			prompt:    4, completion: 91, cacheRead: 120000, cacheWrite: 8000,
			wantTotal: 128095,
		},
		{
			name:        "anthropic json: cache-read alone does not shrink the prompt",
			contentType: "application/json",
			body:        `{"type":"message","usage":{"input_tokens":10,"output_tokens":2,"cache_read_input_tokens":5000}}`,
			wantFound:   true,
			prompt:      10, completion: 2, cacheRead: 5000,
			wantTotal: 5012,
		},
		{
			name:        "anthropic sse: the cache classes arrive on message_start",
			contentType: "text/event-stream",
			body: strings.Join([]string{
				`event: message_start`,
				`data: {"type":"message_start","message":{"model":"claude-sonnet-4-5","usage":` +
					`{"input_tokens":4,"output_tokens":1,"cache_read_input_tokens":120000,` +
					`"cache_creation_input_tokens":8000}}}`,
				``,
				`event: message_delta`,
				`data: {"type":"message_delta","usage":{"output_tokens":91}}`,
				``,
			}, "\n"),
			wantFound: true,
			prompt:    4, completion: 91, cacheRead: 120000, cacheWrite: 8000,
			wantTotal: 128095,
		},
		{
			name:        "openai json: cached_tokens is carved OUT of the prompt",
			contentType: "application/json",
			body: `{"object":"chat.completion","model":"gpt-5","usage":{"prompt_tokens":4013,` +
				`"completion_tokens":88,"total_tokens":4101,"prompt_tokens_details":{"cached_tokens":3968}}}`,
			wantFound: true,
			prompt:    45, completion: 88, cacheRead: 3968,
			wantTotal: 4101,
		},
		{
			name:        "openai sse: the terminal chunk's cached_tokens is carried",
			contentType: "text/event-stream",
			body: strings.Join([]string{
				`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"delta":{"content":"hi"}}]}`,
				``,
				`data: {"id":"c1","object":"chat.completion.chunk","choices":[],"usage":` +
					`{"prompt_tokens":4013,"completion_tokens":88,"prompt_tokens_details":{"cached_tokens":3968}}}`,
				``,
				`data: [DONE]`,
				``,
			}, "\n"),
			wantFound: true,
			prompt:    45, completion: 88, cacheRead: 3968,
			wantTotal: 4101,
		},
		{
			name:        "openai json: more cached than prompt is a contradiction",
			contentType: "application/json",
			body: `{"object":"chat.completion","usage":{"prompt_tokens":10,"completion_tokens":2,` +
				`"prompt_tokens_details":{"cached_tokens":900}}}`,
			wantFound: true,
			prompt:    10, completion: 2, cacheRead: 900,
			wantTotal:        912,
			wantInconsistent: true,
		},
		{
			name:        "a negative cache count is a broken report",
			contentType: "application/json",
			body:        `{"type":"message","usage":{"input_tokens":10,"output_tokens":2,"cache_read_input_tokens":-5}}`,
			wantFound:   true,
			prompt:      10, completion: 2, cacheRead: 0,
			wantTotal:        12,
			wantInconsistent: true,
		},
		{
			name:        "a cache-only usage object is still evidence",
			contentType: "application/json",
			body:        `{"type":"message","usage":{"cache_read_input_tokens":700}}`,
			wantFound:   true,
			cacheRead:   700,
			wantTotal:   700,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newUsageScanner(tc.contentType)
			if _, err := s.Write([]byte(tc.body)); err != nil {
				t.Fatalf("write: %v", err)
			}
			got := s.Usage()

			if got.Found != tc.wantFound {
				t.Fatalf("Found = %v, want %v", got.Found, tc.wantFound)
			}
			if got.PromptTokens != tc.prompt {
				t.Errorf("prompt = %d, want %d", got.PromptTokens, tc.prompt)
			}
			if got.CompletionTokens != tc.completion {
				t.Errorf("completion = %d, want %d", got.CompletionTokens, tc.completion)
			}
			if got.CacheReadTokens != tc.cacheRead {
				t.Errorf("cache-read = %d, want %d", got.CacheReadTokens, tc.cacheRead)
			}
			if got.CacheWriteTokens != tc.cacheWrite {
				t.Errorf("cache-write = %d, want %d", got.CacheWriteTokens, tc.cacheWrite)
			}
			if got.TotalTokens() != tc.wantTotal {
				t.Errorf("total = %d, want %d", got.TotalTokens(), tc.wantTotal)
			}
			if got.Inconsistent != tc.wantInconsistent {
				t.Errorf("Inconsistent = %v (%q), want %v",
					got.Inconsistent, got.Contradiction, tc.wantInconsistent)
			}
			if tc.wantInconsistent && got.Contradiction == "" {
				t.Error("a refused report must name the contradiction, or the log says nothing")
			}
		})
	}
}

func TestOpenAIEstimateReplacementDiscardsTheCachedBasisToo(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[],"usage":` +
			`{"prompt_tokens":2045,"completion_tokens":10,"estimated":true,` +
			`"prompt_tokens_details":{"cached_tokens":2000}}}`,
		``,
		`data: {"id":"c1","object":"chat.completion.chunk","choices":[],"usage":` +
			`{"prompt_tokens":9,"completion_tokens":12}}`,
		``,
	}, "\n")

	s := newUsageScanner("text/event-stream")
	if _, err := s.Write([]byte(stream)); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := s.Usage()

	if got.PromptTokens != 9 || got.CompletionTokens != 12 {
		t.Fatalf("measured frame must win outright: got %d/%d, want 9/12",
			got.PromptTokens, got.CompletionTokens)
	}
	if got.CacheReadTokens != 0 {
		t.Fatalf("the estimate's cached count (%d) survived onto the measured prompt; the "+
			"two frames count different things and blending them charges a prompt that "+
			"was never sent", got.CacheReadTokens)
	}
	if got.Inconsistent {
		t.Fatalf("nothing here contradicts itself: %q", got.Contradiction)
	}
}
