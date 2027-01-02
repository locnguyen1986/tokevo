package capture

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

var syncAt = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func envelope(t *testing.T, raw string) map[string]any {
	t.Helper()
	var env map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	require.NoError(t, dec.Decode(&env))
	return env
}

const syncEnvelope = `{"client":{"run_id":"r1","workload_class":"factory","user_agent":"claude-cli"},"routing":{"route":"/v1/messages"},
"timing":{"started_at":"2026-12-01T09:59:57Z"},
"request":{"body":{"model":"m","max_tokens":50,"stream":true,"suffix":"secret ending","thinking":{"type":"enabled"},"system":"be kind","messages":[{"role":"user","content":"secret plan"}],"tools":[{"name":"Bash"}]}},
"response":{"final":{"role":"assistant","content":[{"type":"text","text":"secret answer"}]},"error_body":"secret error"}}`

func syncedRow() Row {
	cost, team := "0.0125", int64(4)
	return Row{ExecutionID: "e1", CreatedAt: syncAt, UserID: "7", UserEmail: "ada@acme.test", UserName: "Ada", TeamID: &team, ModelRequested: "m",
		ModelUpstream: "vendor/m", ClientName: "claude-code", Dialect: DialectAnthropicMessages, Tags: []string{"eval", "repo:acme/shop"}, Status: 200,
		PromptTokens: 10, CompletionTokens: 5, CacheReadTokens: 100, DurationMS: 3000, TTFTMS: 400, CostUSD: &cost, SessionKey: "s1", CaptureMode: string(ModeFull)}
}

func TestACallBecomesAGenerationWithEverythingInIt(t *testing.T) {
	s := langfuseSpan(Sync{OrganizationID: 1, Content: SyncFull, People: SyncNames}, syncedRow(), envelope(t, syncEnvelope))
	require.Len(t, s.TraceID, 32)
	require.Len(t, s.SpanID, 16)
	require.Equal(t, "claude-code", s.Name)
	require.Equal(t, syncAt.Add(-3*time.Second), s.Start)
	require.Equal(t, syncAt, s.End)
	require.Equal(t, []string{"eval", "repo:acme/shop"}, s.Lists["langfuse.trace.tags"])
	for k, want := range map[string]string{
		"langfuse.observation.type": "generation", "langfuse.trace.name": "factory", "langfuse.session.id": "s1", "langfuse.user.id": "ada@acme.test",
		"langfuse.observation.model.name": "vendor/m", "langfuse.observation.completion_start_time": "2026-12-01T09:59:57.4Z",
		lfMeta + "user_name": "Ada", lfMeta + "team_id": "4", lfMeta + "run_id": "r1", lfMeta + "route": "/v1/messages",
	} {
		require.Equal(t, want, s.Text[k], k)
	}
	require.JSONEq(t, `{"input":10,"output":5,"cache_read_input_tokens":100,"total":115}`, s.Text["langfuse.observation.usage_details"])
	require.JSONEq(t, `{"total":0.0125}`, s.Text["langfuse.observation.cost_details"])
	require.JSONEq(t, `{"max_tokens":50,"suffix":"secret ending","thinking":{"type":"enabled"}}`, s.Text["langfuse.observation.model.parameters"])
	require.JSONEq(t, `{"tools":[{"name":"Bash"}],"messages":[{"role":"system","content":"be kind"},{"role":"user","content":"secret plan"}]}`, s.Text[lfInput])
	require.JSONEq(t, `{"role":"assistant","content":[{"type":"text","text":"secret answer"}]}`, s.Text[lfOutput])

	other := syncedRow()
	other.ExecutionID = "e2"
	same := langfuseSpan(Sync{OrganizationID: 1, Content: SyncFull}, other, envelope(t, syncEnvelope))
	require.Equal(t, s.TraceID, same.TraceID, "the calls of a run are one trace")
	require.NotEqual(t, s.SpanID, same.SpanID)
	require.NotEqual(t, s.TraceID, langfuseSpan(Sync{OrganizationID: 2}, syncedRow(), envelope(t, syncEnvelope)).TraceID)
}

func TestFiguresAndCodesCarryNoTextAndNoName(t *testing.T) {
	row := syncedRow()
	row.Status, row.ErrorClass = 529, "overloaded_error"
	s := langfuseSpan(Sync{OrganizationID: 1, Content: SyncFigures, People: SyncCodes}, row, envelope(t, syncEnvelope))
	raw, err := json.Marshal(s)
	require.NoError(t, err)
	for _, kept := range []string{"secret", "ada@", "Ada", "be kind", "Bash", `"7"`} {
		require.NotContains(t, string(raw), kept)
	}
	require.Regexp(t, `^user-[0-9a-f]{12}$`, s.Text["langfuse.user.id"])
	require.Equal(t, "ERROR", s.Text["langfuse.observation.level"])
	require.Equal(t, "overloaded_error", s.Text["langfuse.observation.status_message"])
}

func TestInputAndOutputOfEachAPI(t *testing.T) {
	for _, c := range []struct{ body, want string }{
		{`{"model":"m","messages":[{"role":"user","content":"a"}]}`, `[{"role":"user","content":"a"}]`},
		{`{"input":[{"role":"user","content":"a"}],"instructions":"b"}`, `[{"role":"system","content":"b"},{"role":"user","content":"a"}]`},
		{`{"input":"a"}`, `{"input":"a"}`},
		{`{"raw":"not json"}`, `"not json"`},
	} {
		require.JSONEq(t, c.want, compact(syncInput(envelope(t, c.body))))
	}
	require.JSONEq(t, `{"content":"a"}`, compact(syncOutput(DialectOpenAIChat, envelope(t, `{"choices":[{"message":{"content":"a"}}]}`))))
	require.JSONEq(t, `[1]`, compact(syncOutput(DialectOpenAIResponses, envelope(t, `{"output":[1]}`))))
	require.JSONEq(t, `{"data":1}`, compact(syncOutput(DialectImageGeneration, envelope(t, `{"data":1}`))))
}

type writerFunc func([]LangfuseSpan) error

func (f writerFunc) Project(context.Context, LangfuseAccess) (LangfuseProject, error) {
	return LangfuseProject{Name: "research"}, nil
}
func (f writerFunc) Send(_ context.Context, _ LangfuseAccess, s []LangfuseSpan) error { return f(s) }

func TestOneBadCallDoesNotStopTheOthers(t *testing.T) {
	span := func(id, input string) LangfuseSpan {
		return LangfuseSpan{ExecutionID: id, Text: map[string]string{lfInput: input, lfOutput: "fine"}}
	}
	var got []LangfuseSpan
	m := NewSyncer(nil, writerFunc(func(s []LangfuseSpan) error {
		for _, x := range s {
			if x.ExecutionID == "bad" {
				return &LangfuseError{Code: LangfuseBadAnswer}
			}
			if x.Text[lfInput] == "huge" {
				return &LangfuseError{Code: LangfuseTooLarge}
			}
		}
		got = append(got, s...)
		return nil
	}), zerolog.Nop())
	done, failed, err := m.deliver(context.Background(), LangfuseAccess{}, []LangfuseSpan{span("a", "x"), span("bad", "x"), span("big", "huge"), span("b", "x")})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"a", "big", "b"}, done)
	require.Equal(t, map[string]string{"bad": LangfuseBadAnswer}, failed)
	for _, s := range got {
		if s.ExecutionID == "big" {
			require.Empty(t, s.Text[lfInput])
			require.Equal(t, "fine", s.Text[lfOutput])
			require.NotEmpty(t, s.Text[lfMeta+"input_omitted"])
		}
	}

	down := NewSyncer(nil, writerFunc(func([]LangfuseSpan) error { return &LangfuseError{Code: LangfuseUnavailable} }), zerolog.Nop())
	done, failed, err = down.deliver(context.Background(), LangfuseAccess{}, []LangfuseSpan{span("a", "x")})
	require.Error(t, err)
	require.Empty(t, done)
	require.Empty(t, failed, "an outage is not the fault of a call")
}

func TestSyncRequestIsCheckedBeforeAnyCall(t *testing.T) {
	req := func(change func(*SyncRequest)) error {
		r := SyncRequest{Access: LangfuseAccess{BaseURL: "https://cloud.langfuse.com/", PublicKey: "pk", SecretKey: "sk"}}
		change(&r)
		_, err := r.normalize(Sync{BaseURL: "https://cloud.langfuse.com", PublicKey: "pk"}, true, false)
		return err
	}
	require.NoError(t, req(func(*SyncRequest) {}))
	require.NoError(t, req(func(r *SyncRequest) { r.Access.SecretKey = "" }), "the stored key is kept for the same project")
	for name, change := range map[string]func(*SyncRequest){
		"another address needs the key again": func(r *SyncRequest) { r.Access.BaseURL, r.Access.SecretKey = "https://evil.example", "" },
		"another project needs the key again": func(r *SyncRequest) { r.Access.PublicKey, r.Access.SecretKey = "pk2", "" },
		"a private address":                   func(r *SyncRequest) { r.Access.BaseURL = "https://10.0.0.1" },
		"both kinds of key":                   func(r *SyncRequest) { r.Access.ProjectID = "p" },
		"unknown content":                     func(r *SyncRequest) { r.Content = "some" },
		"unknown people":                      func(r *SyncRequest) { r.People = "some" },
		"too many days":                       func(r *SyncRequest) { r.PastDays = 9999 },
	} {
		require.ErrorIs(t, req(change), ErrInvalid, name)
	}
}
