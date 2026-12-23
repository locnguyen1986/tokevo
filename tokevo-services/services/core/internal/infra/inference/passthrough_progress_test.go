package inference

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func progressOf(t *testing.T, step time.Duration, events ...string) []PassthroughUsage {
	t.Helper()
	var got []PassthroughUsage
	s := newUsageScanner("text/event-stream")
	s.progress = newUsageProgress(func(u PassthroughUsage) { got = append(got, u) })
	at := time.Unix(1_700_000_000, 0)
	s.progress.now = func() time.Time { return at }
	for _, e := range events {
		_, err := s.Write([]byte("data: " + e + "\n\n"))
		require.NoError(t, err)
		at = at.Add(step)
	}
	return got
}

// Anthropic states the input side first, so one report is made at the start, and
// the event that ends the message makes none: its usage is about to be settled.
func TestUsageProgressReportsTheAnthropicInputSideOnce(t *testing.T) {
	got := progressOf(t, time.Minute,
		`{"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":10,"cache_read_input_tokens":2000,"cache_creation_input_tokens":300,"output_tokens":1}}}`,
		`{"type":"content_block_delta","delta":{"type":"text_delta","text":"hi"}}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":50}}`)
	require.Len(t, got, 1)
	require.Equal(t, []int{10, 1, 2000, 300},
		[]int{got[0].PromptTokens, got[0].CompletionTokens, got[0].CacheReadTokens, got[0].CacheWriteTokens})
}

// A provider that restates its total on every chunk is reported at most once per
// interval, always with the running total.
func TestUsageProgressIsThrottled(t *testing.T) {
	chunk := func(n string) string {
		return `{"id":"c1","object":"chat.completion.chunk","choices":[{"delta":{"content":"x"}}],"usage":{"prompt_tokens":7,"completion_tokens":` + n + `}}`
	}
	got := progressOf(t, 4*time.Second, chunk("1"), chunk("2"), chunk("3"), chunk("4"), chunk("5"))
	require.Len(t, got, 2)
	require.Equal(t, 1, got[0].CompletionTokens)
	require.Equal(t, 4, got[1].CompletionTokens)
}

// Nothing that could not be charged is reported as progress.
func TestUsageProgressLeavesOutWhatCannotBeCharged(t *testing.T) {
	require.Empty(t, progressOf(t, time.Minute,
		`{"id":"c1","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":2045,"completion_tokens":1,"estimated":true}}`),
		"a provider's own estimate")
	require.Empty(t, progressOf(t, time.Minute,
		`{"id":"c1","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":9}}}`),
		"a contradiction")
	require.Empty(t, progressOf(t, time.Minute,
		`{"id":"c1","object":"chat.completion.chunk","choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`{"id":"c1","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":5,"completion_tokens":9}}`),
		"a finished stream")
}
