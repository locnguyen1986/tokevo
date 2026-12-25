package capture

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func quoted(t *testing.T, s string) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(s)
	require.NoError(t, err)
	return b
}

func imported(t *testing.T, o LangfuseObservation, change func(*Settings)) (Built, map[string]any) {
	t.Helper()
	s := DefaultSettings(1)
	s.Mode = ModeFull
	if change != nil {
		change(&s)
	}
	if o.StartTime.IsZero() {
		o.StartTime = importNow
	}
	b, err := Build(langfuseEvent(1, langfuseExecutionID(1, o), o, Decision{Capture: true, Mode: ModeFull, Settings: s, Destination: DestinationPlatform}), "p", "b")
	require.NoError(t, err)
	raw, err := Gunzip(b.Payload)
	require.NoError(t, err)
	var env map[string]any
	require.NoError(t, json.Unmarshal(raw, &env))
	return b, env
}

func steps(t *testing.T, b Built, env map[string]any) Step {
	t.Helper()
	blocks := map[string][]byte{}
	if len(b.Sidecar) > 0 {
		raw, err := Gunzip(b.Sidecar)
		require.NoError(t, err)
		var sc Sidecar
		require.NoError(t, json.Unmarshal(raw, &sc))
		for k, v := range sc.Blocks {
			blocks[k] = v
		}
	}
	if split, ok := storedSplit(env); ok {
		env["request"].(map[string]any)["body"] = Join(split, blocks)
	}
	return StepsFrom([]map[string]any{env})[0]
}

func TestLangfuseShapesBecomeConversations(t *testing.T) {
	for name, tc := range map[string]struct {
		input, output, dialect, system, user, answer string
	}{
		"text": {"what?", "this", DialectOpenAIChat, "", "what?", "this"},
		"chat body and message": {`{"messages":[{"role":"system","content":"be brief"},{"role":"user","content":"what?"}],"tools":[]}`,
			`{"role":"assistant","content":"this"}`, DialectOpenAIChat, "be brief", "what?", "this"},
		"list of messages and completion": {`[{"role":"user","content":"what?"}]`,
			`{"choices":[{"message":{"role":"assistant","content":"this"}}]}`, DialectOpenAIChat, "", "what?", "this"},
		"anthropic body and message": {`{"system":"be brief","messages":[{"role":"user","content":[{"type":"text","text":"what?"}]}]}`,
			`{"role":"assistant","content":[{"type":"text","text":"this"}],"stop_reason":"end_turn"}`, DialectAnthropicMessages, "be brief", "what?", "this"},
		"anthropic blocks after a chat list": {`[{"role":"system","content":"be brief"},{"role":"user","content":"what?"}]`,
			`[{"type":"text","text":"this"}]`, DialectAnthropicMessages, "be brief", "what?", "this"},
		"anthropic body and plain text": {`{"system":"be brief","messages":[{"role":"user","content":"what?"}]}`, "this",
			DialectAnthropicMessages, "be brief", "what?", "this"},
		"responses body": {`{"instructions":"be brief","input":"what?"}`,
			`{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"this"}]}]}`, DialectOpenAIResponses, "be brief", "what?", "this"},
		"responses output after a chat list": {`[{"role":"user","content":"what?"}]`,
			`[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"this"}]}]`, DialectOpenAIResponses, "", "what?", "this"},
	} {
		t.Run(name, func(t *testing.T) {
			b, env := imported(t, LangfuseObservation{ID: "a", Input: quoted(t, tc.input), Output: quoted(t, tc.output)}, nil)
			require.Equal(t, tc.dialect, b.Index.Dialect)
			require.Equal(t, tc.user+"\n"+tc.answer, b.Index.PreviewText)
			st := steps(t, b, env)
			require.Equal(t, tc.system, st.System)
			require.Len(t, st.NewInput, 1)
			require.Equal(t, tc.user, textOf(st.NewInput[0].Content))
			require.NotNil(t, st.Response)
			require.Equal(t, tc.answer, textOf(st.Response.Content))
		})
	}
}

func TestOtherShapesStayReadableAndFound(t *testing.T) {
	b, env := imported(t, LangfuseObservation{ID: "a", Input: json.RawMessage(`{"question":"what\u0000?"}`), Output: json.RawMessage(`[1,2]`)}, nil)
	require.Equal(t, "unknown", b.Index.Dialect)
	require.Equal(t, `{"question":"what?"}`+"\n[1,2]", b.Index.PreviewText)
	require.Equal(t, map[string]any{"raw": "[1,2]"}, env["response"].(map[string]any)["final"])

	b, _ = imported(t, LangfuseObservation{ID: "a"}, nil)
	require.False(t, b.Index.Partial)
	require.Empty(t, b.Index.PreviewText)
}

func TestImportedRecordCarriesLabelsAndNoAccount(t *testing.T) {
	secret := "sk-ant-" + "abcdefghijklmnopqrstuvwxyz"
	o := LangfuseObservation{ID: "a", ProjectID: "p1", TraceID: "t1", SessionID: "s 1/2", UserID: "42", TraceName: "nightly " + secret, Model: "m",
		StartTime: importNow, EndTime: importNow.Add(2 * time.Second), CompletionStartTime: importNow.Add(500 * time.Millisecond),
		Tags: []string{"Prod Run", "bad!tag", secret}, Input: quoted(t, "my key is "+secret), TotalCost: "1.25e-05",
		Usage: map[string]json.Number{"input": "10", "output": "3", "input_cached_tokens": "4", "nonsense": "-1"}, ModelParameters: json.RawMessage(`{"temperature":0.5,"tools":"x"}`)}
	b, env := imported(t, o, nil)
	i := b.Index
	require.Equal(t, SourceLangfuse, i.Source)
	require.Empty(t, i.UserID)
	require.Equal(t, SourceLangfuse, i.ClientName)
	require.Regexp(t, `^langfuse:p1:session:[0-9a-f]{32}$`, i.ClientSessionID)
	require.Equal(t, []string{"prod-run"}, i.Tags)
	require.Equal(t, 2, i.TagsRejected)
	require.Equal(t, []int{10, 3, 4, 2000, 500}, []int{i.PromptTokens, i.CompletionTokens, i.CacheReadTokens, i.DurationMS, i.TTFTMS})
	from := env["imported"].(map[string]any)
	require.Equal(t, "0.0000125", from["reported_cost_usd"])
	require.Equal(t, "42", from["user_label"])
	require.Equal(t, "nightly [REDACTED:anthropic_key]", from["trace_name"])
	all, _ := json.Marshal(env)
	require.NotContains(t, string(all), secret)
	require.NotContains(t, i.PreviewText, secret)
	require.Equal(t, 0.5, env["request"].(map[string]any)["body"].(map[string]any)["fields"].(map[string]any)["temperature"])

	o.Level, o.StatusMessage, o.SessionID = "ERROR", "it broke", ""
	b, env = imported(t, o, func(s *Settings) { s.Redact = false })
	require.Equal(t, 0, b.Index.Status)
	require.Equal(t, "reported_error", b.Index.ErrorClass)
	require.Equal(t, "it broke", env["response"].(map[string]any)["error_body"])
	require.Equal(t, "langfuse:p1:trace:t1", b.Index.ClientSessionID)
}

func TestExecutionIDsAreStableAndPerOrganization(t *testing.T) {
	o := LangfuseObservation{ID: "a", ProjectID: "p1"}
	require.Equal(t, langfuseExecutionID(1, o), langfuseExecutionID(1, o))
	require.NotEqual(t, langfuseExecutionID(1, o), langfuseExecutionID(2, o))
	require.NotEqual(t, langfuseExecutionID(1, o), langfuseExecutionID(1, LangfuseObservation{ID: "a", ProjectID: "p2"}))
}
