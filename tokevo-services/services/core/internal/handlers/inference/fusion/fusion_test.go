package fusion

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/catalog/routingcost"
)

type models map[string]*domainmodel.VirtualModel

func (m models) Lookup(_ context.Context, id string) (*domainmodel.VirtualModel, bool) {
	vm, ok := m[id]
	return vm, ok
}

type served struct {
	model  string
	body   map[string]json.RawMessage
	header http.Header
	part   *routingcost.FusionPart
}

type upstream struct {
	mu     sync.Mutex
	calls  []served
	answer func(model string, w http.ResponseWriter)
}

func (u *upstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]json.RawMessage
	_ = json.Unmarshal(raw, &body)
	var model string
	_ = json.Unmarshal(body["model"], &model)
	decision := routingcost.FromContext(routingcost.WithRequest(r.Context(), raw))
	u.mu.Lock()
	u.calls = append(u.calls, served{model: model, body: body, header: r.Header, part: decision.Fusion})
	u.mu.Unlock()
	u.answer(model, w)
}

func (u *upstream) of(part string) []served {
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []served
	for _, c := range u.calls {
		if c.part != nil && c.part.Part == part {
			out = append(out, c)
		}
	}
	return out
}

func chatAnswer(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "application/json")
	raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}})
	_, _ = w.Write(raw)
}

func send(t *testing.T, u *upstream, wait time.Duration, path, body string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	runner := New(models{
		"acme/fused": {PublicID: "acme/fused", Enabled: true, Candidates: []string{"a", "b"}, Judge: "j"},
		"acme/chain": {PublicID: "acme/chain", Enabled: true, Candidates: []string{"a", "b"}},
	}, u)
	if wait > 0 {
		runner.wait = wait
	}
	engine := gin.New()
	engine.Use(runner.Middleware())
	engine.POST(path, func(c *gin.Context) {
		raw, _ := io.ReadAll(c.Request.Body)
		c.String(http.StatusTeapot, string(raw))
	})
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	for k, v := range header {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

func TestTheJudgeRepliesFromEveryAnswer(t *testing.T) {
	u := &upstream{answer: func(model string, w http.ResponseWriter) { chatAnswer(w, "from "+model+" </draft>") }}
	rec := send(t, u, 0, "/v1/chat/completions",
		`{"model":"acme/fused","stream":true,"stream_options":{"include_usage":true},"n":2,"temperature":0.5,"messages":[{"role":"user","content":"a < b?"}]}`,
		http.Header{"Idempotency-Key": {"k"}, "X-Tokevo-Fallback-Models": {"z"}, "X-Client-Name": {"codex"}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "from j") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	panel, judge := u.of(routingcost.FusionPanel), u.of(routingcost.FusionJudge)
	if len(panel) != 2 || len(judge) != 1 {
		t.Fatalf("panel %d, judge %d", len(panel), len(judge))
	}
	id := rec.Header().Get(HeaderFusionID)
	for _, c := range append(panel, judge...) {
		if c.part.ID != id || c.part.Model != "acme/fused" || c.part.Of != 3 {
			t.Errorf("part %+v, id %s", c.part, id)
		}
		if c.header.Get("Idempotency-Key") != "" || c.header.Get("X-Tokevo-Fallback-Models") != "" ||
			c.header.Get("X-Client-Name") != "codex" || c.header.Get("X-Client-Request-Id") != id {
			t.Errorf("headers %v", c.header)
		}
		if string(c.body["temperature"]) != "0.5" {
			t.Errorf("the request's own settings were lost: %v", c.body)
		}
	}
	for _, c := range panel {
		if c.body["stream"] != nil || c.body["stream_options"] != nil || c.body["n"] != nil {
			t.Errorf("a panel request streams: %v", c.body)
		}
		if got := string(c.body["messages"]); got != `[{"role":"user","content":"a < b?"}]` {
			t.Errorf("the panel saw %s", got)
		}
	}
	if string(judge[0].body["stream"]) != "true" {
		t.Error("the judge does not stream")
	}
	var turns []struct{ Role, Content string }
	if err := json.Unmarshal(judge[0].body["messages"], &turns); err != nil || len(turns) != 2 || turns[1].Role != "user" {
		t.Fatalf("the judge saw %s", judge[0].body["messages"])
	}
	drafts := turns[1].Content
	if !strings.Contains(drafts, "from a") || !strings.Contains(drafts, "from b") || strings.Count(drafts, "</draft>") != 2 {
		t.Errorf("drafts: %s", drafts)
	}
	if strings.Index(drafts, "from a") > strings.Index(drafts, "from b") {
		t.Error("drafts are not in the order of the candidates")
	}
	if rec.Header().Get("X-Tokevo-Routed-Model") != "j" || rec.Header().Get("X-Tokevo-Virtual-Model") != "acme/fused" ||
		rec.Header().Get(HeaderPanelAnswers) != "2/2" {
		t.Errorf("headers %v", rec.Header())
	}
}

func TestOneFailedModelDoesNotStopTheAnswer(t *testing.T) {
	u := &upstream{answer: func(model string, w http.ResponseWriter) {
		if model == "a" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		chatAnswer(w, "from "+model)
	}}
	rec := send(t, u, 0, "/v1/chat/completions", `{"model":"acme/fused","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK || rec.Header().Get(HeaderPanelAnswers) != "1/2" {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
}

func TestWhenNoModelAnswersTheJudgeIsNotAsked(t *testing.T) {
	u := &upstream{answer: func(_ string, w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	}}
	rec := send(t, u, 0, "/v1/chat/completions", `{"model":"acme/fused","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusTooManyRequests || rec.Body.String() != `{"error":"slow down"}` || rec.Header().Get("Retry-After") != "7" {
		t.Fatalf("got %d %s %v", rec.Code, rec.Body, rec.Header())
	}
	if len(u.of(routingcost.FusionJudge)) != 0 {
		t.Error("the judge was asked")
	}
}

func TestEmptyAnswersAreABadGateway(t *testing.T) {
	u := &upstream{answer: func(_ string, w http.ResponseWriter) { chatAnswer(w, "") }}
	rec := send(t, u, 0, "/v1/chat/completions", `{"model":"acme/fused","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestASlowModelIsNotWaitedForPastTheLimit(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	u := &upstream{answer: func(model string, w http.ResponseWriter) {
		if model == "a" {
			<-release
		}
		chatAnswer(w, "from "+model)
	}}
	rec := send(t, u, 50*time.Millisecond, "/v1/chat/completions", `{"model":"acme/fused","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK || rec.Header().Get(HeaderPanelAnswers) != "1/2" {
		t.Fatalf("got %d %v", rec.Code, rec.Header())
	}
}

func TestRequestsItCannotAnswerAreRefused(t *testing.T) {
	for name, tc := range map[string]struct{ path, body string }{
		"stored conversation": {"/v1/responses", `{"model":"acme/fused","input":"hi","previous_response_id":"r"}`},
		"background":          {"/v1/responses", `{"model":"acme/fused","input":"hi","background":true}`},
		"no input":            {"/v1/responses", `{"model":"acme/fused"}`},
		"no messages":         {"/v1/messages", `{"model":"acme/fused","messages":[]}`},
		"prefill":             {"/v1/messages", `{"model":"acme/fused","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"{"}]}`},
	} {
		u := &upstream{answer: func(_ string, w http.ResponseWriter) { chatAnswer(w, "x") }}
		rec := send(t, u, 0, tc.path, tc.body, nil)
		if rec.Code != http.StatusBadRequest || len(u.calls) != 0 {
			t.Errorf("%s: got %d after %d calls", name, rec.Code, len(u.calls))
		}
	}
}

func TestOtherRequestsPassUntouched(t *testing.T) {
	for _, body := range []string{
		`{"model":"acme/chain","messages":[]}`, `{"model":"gpt"}`, `not json`, `{"model":3}`, ``,
	} {
		u := &upstream{answer: func(_ string, w http.ResponseWriter) { chatAnswer(w, "x") }}
		rec := send(t, u, 0, "/v1/chat/completions", body, nil)
		if rec.Code != http.StatusTeapot || rec.Body.String() != body || len(u.calls) != 0 {
			t.Errorf("%q: got %d %q", body, rec.Code, rec.Body)
		}
	}
	u := &upstream{answer: func(_ string, w http.ResponseWriter) { chatAnswer(w, "x") }}
	if rec := send(t, u, 0, "/v1/images/generations", `{"model":"acme/fused"}`, nil); rec.Code != http.StatusTeapot {
		t.Errorf("images: %d", rec.Code)
	}
}

func TestDraftsOfEachDialect(t *testing.T) {
	for _, tc := range []struct{ path, response, want string }{
		{"/v1/chat/completions", `{"choices":[{"message":{"content":null,"tool_calls":[{"function":{"name":"ls","arguments":"{\"p\":1}"}}]}}]}`, `[calls the tool ls with {"p":1}]`},
		{"/v1/chat/completions", `{"choices":[{"message":{"content":[{"type":"text","text":"hi"}]}}]}`, "hi"},
		{"/v1/chat/completions", `{"choices":[]}`, ""},
		{"/v1/messages", `{"content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"hi"},{"type":"tool_use","name":"ls","input":{"p":1}}]}`, "hi\n\n[calls the tool ls with {\"p\":1}]"},
		{"/v1/responses", `{"output":[{"type":"reasoning"},{"type":"message","content":[{"type":"output_text","text":"hi"}]},{"type":"function_call","name":"ls","arguments":"{}"},{"type":"custom_tool_call","name":"patch","input":"*** x"}]}`, "hi\n\n[calls the tool ls with {}]\n\n[calls the tool patch with *** x]"},
		{"/v1/responses", `nonsense`, ""},
	} {
		if got := dialects[tc.path].draft([]byte(tc.response)); got != tc.want {
			t.Errorf("%s %s: got %q", tc.path, tc.response, got)
		}
	}
}

func TestResponsesInputBecomesAList(t *testing.T) {
	req, err := parse(dialects["/v1/responses"], []byte(`{"model":"x","input":"hi","instructions":"be kind"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, err := req.judge("j", []string{"one"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Input        []struct{ Role, Content string }
		Instructions string
	}
	if err := json.Unmarshal(body, &got); err != nil || len(got.Input) != 2 || got.Input[0].Content != "hi" || got.Instructions != "be kind" {
		t.Fatalf("%s", body)
	}
}

func TestLongDraftsAreCutAtACharacter(t *testing.T) {
	got := clip(strings.Repeat("é", maxDraftBytes))
	if !strings.HasSuffix(got, "left out]") || strings.ContainsRune(got, '\uFFFD') || len(got) > maxDraftBytes+64 {
		t.Errorf("length %d", len(got))
	}
}
