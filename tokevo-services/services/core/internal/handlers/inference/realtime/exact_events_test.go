package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"tokevo/contract"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/content/guardrail"
	"tokevo/core/internal/domain/content/guardrail/guardrailtest"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/handlers/inference/guardrailhook"
	"tokevo/core/internal/infra/realtimestore"

	"github.com/rs/zerolog"
)

func writeRaw(t *testing.T, conn *websocket.Conn, raw string) {
	t.Helper()
	require.NoError(t, conn.Write(context.Background(), websocket.MessageText, []byte(raw)))
}

func dialSession(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(context.Background(), url+"/v1/realtime?model=gpt-realtime-2.1", nil) //nolint:bodyclose // the websocket owns the response
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() })
	readUntil(t, conn, "session.created")
	return conn
}

// The event core acts on is the one the provider reads: exact keys, the last
// occurrence of a duplicate, escapes decoded, nested keys ignored.
func TestEventType_ReadsKeysAsTheProviderDoes(t *testing.T) {
	for raw, want := range map[string]string{
		`{"type":"response.create","Type":"x"}`:            "response.create",
		`{"TYPE":"x"}`:                                     "",
		`{"type":"x","type":"response.create"}`:            "response.create",
		`{"\u0074ype":"response.create"}`:                  "response.create",
		`{"type":"response.create","response":{"type":1}}`: "response.create",
	} {
		ev, err := eventType([]byte(raw))
		require.NoError(t, err, raw)
		require.Equal(t, want, ev.Type, raw)
	}
	for _, raw := range []string{`[]`, `{"type":1}`, `x`, `{"type":"a"} {}`} {
		_, err := eventType([]byte(raw))
		require.Error(t, err, raw)
	}
}

// A response.create cannot hide behind a differently cased key: it is
// admitted, capped and settled like any other.
func TestSession_ADisguisedResponseCreateIsMetered(t *testing.T) {
	up, url, settledTurns := harness(t)
	conn := dialSession(t, url)
	writeRaw(t, conn, `{"type":"response.create","Type":"x","response":{}}`)
	readUntil(t, conn, "response.done")
	eventually(t, func() bool { return len(settledTurns()) == 1 })
	created := up.frames("response.create")
	require.Len(t, created, 1)
	require.EqualValues(t, 1000, created[0]["response"].(map[string]any)["max_output_tokens"])
}

func TestSession_AudioIsCountedFromTheExactKey(t *testing.T) {
	up, url, _ := harness(t)
	conn := dialSession(t, url)
	h := up.h
	audio := strings.Repeat("AAAA", 16_000) // 48,000 bytes, one second
	writeRaw(t, conn, `{"type":"input_audio_buffer.append","audio":"`+audio+`","Audio":"","AUDIO":7}`)
	eventually(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for s := range h.sessions {
			s.mu.Lock()
			total := s.audioTotal
			s.mu.Unlock()
			if total > 0.99 {
				return true
			}
		}
		return false
	})
}

// A response with no ticket could never be charged, so it is cancelled.
func TestSession_AResponseCoreDidNotAdmitIsCancelled(t *testing.T) {
	up, url, _ := harness(t)
	dialSession(t, url)
	up.h.mu.Lock()
	var s *session
	for open := range up.h.sessions {
		s = open
	}
	up.h.mu.Unlock()
	require.NotNil(t, s)
	s.responseCreated(context.Background(), []byte(`{"type":"response.created","response":{"id":"resp_stray"}}`))
	eventually(t, func() bool {
		cancelled := up.frames("response.cancel")
		return len(cancelled) == 1 && cancelled[0]["response_id"] == "resp_stray"
	})
}

// A billing outage is a server error, never a lack of credit.
func TestSession_ABillingOutageIsNotInsufficientQuota(t *testing.T) {
	up, url, _ := harness(t)
	conn := dialSession(t, url)
	up.h.mu.Lock()
	for s := range up.h.sessions {
		s.meter.refuse = func(creditgate.Request) error { return errors.New("dial tcp 10.0.0.1: refused") }
	}
	up.h.mu.Unlock()
	writeRaw(t, conn, `{"type":"response.create"}`)
	e := readUntil(t, conn, "error")["error"].(map[string]any)
	require.Equal(t, "server_error", e["type"])
	require.Equal(t, "billing_unavailable", e["code"])
}

type unreadableStore struct{ realtimestore.Store }

func (unreadableStore) Get(context.Context, string) (string, bool, error) {
	return "", false, errors.New("store unavailable")
}

// A store that cannot be read does not say the call is gone.
func TestHangup_AStoreErrorIsNotUnknownCall(t *testing.T) {
	up, url, _ := harness(t)
	up.h.store = unreadableStore{realtimestore.NewMemory()}
	resp, err := http.Post("http"+strings.TrimPrefix(url, "ws")+"/v1/realtime/calls/rtc_x/hangup", "application/json", http.NoBody)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
}

// A row with no provider model id sends the bare id the provider knows.
func TestResolveModel_UsesTheSharedUpstreamModelID(t *testing.T) {
	up, _, _ := harness(t)
	pm := realtimePM("openai/gpt-realtime-2.1")
	pm.Kind, pm.ProviderOriginalModelID = domainmodel.ProviderOpenAI, ""
	up.h.resolver = fakeResolver{models: map[string]*domainmodel.ProviderModel{"openai/gpt-realtime-2.1": pm}}
	m, _, problem := up.h.resolveModel(context.Background(), "openai/gpt-realtime-2.1", "realtime")
	require.Empty(t, problem)
	require.Equal(t, "gpt-realtime-2.1", m.upstream)
}

// A billing outage during speech is a 503 before audio and a fixed SSE
// message after it; the internal error is never sent.
func TestSpeech_ABillingOutageIsNotAProviderFailure(t *testing.T) {
	failAfter := func(n int) func(creditgate.Request) error {
		return func(creditgate.Request) error {
			if n--; n < 0 {
				return errors.New("dial tcp 10.0.0.1:8093: refused")
			}
			return nil
		}
	}
	up, url, _ := harness(t)
	up.h.refuse = failAfter(1)                                          // the affordability probe passes
	resp := postSpeech(t, url, map[string]any{"input": "Hello there."}) //nolint:bodyclose // the post helper closes the body in t.Cleanup
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	var body ErrorResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.Equal(t, "billing_unavailable", *body.Error.Code)

	up.h.refuse = failAfter(2)                                                                            // and the first sentence
	resp = postSpeech(t, url, map[string]any{"input": "Hello there. Again now.", "stream_format": "sse"}) //nolint:bodyclose // the post helper closes the body in t.Cleanup
	require.Equal(t, http.StatusOK, resp.StatusCode)
	raw := new(strings.Builder)
	_, err := io.Copy(raw, resp.Body)
	require.NoError(t, err)
	require.Contains(t, raw.String(), `"code":"billing_unavailable"`)
	require.NotContains(t, raw.String(), "10.0.0.1")
}

// Speech instructions reach the model, so the organization's policy screens
// them with the input.
func TestSpeech_InstructionsAreScreened(t *testing.T) {
	up, _, _ := harness(t)
	svc := guardrail.NewService(guardrailtest.New(), guardrailtest.Features{9: true}, nil, zerolog.Nop())
	rule := guardrail.Rule{ID: "s", Type: guardrail.RuleSecrets, Stage: guardrail.StageBoth, Action: guardrail.ActionMask, Enabled: true}
	policy := guardrail.Policy{Name: "p", Enabled: true, IsDefault: true, Rules: []guardrail.Rule{rule}}
	p, err := svc.Create(context.Background(), 9, policy, "admin")
	require.NoError(t, err)

	const secret = "AKIAZ7Q4W2E6R3T5Y7UA"
	speak := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/audio/speech",
			strings.NewReader(`{"input":"Hello there.","instructions":"Calm `+secret+` voice"}`))
		contract.SetAppUser(c, &contract.AppUser{ID: 7})
		c.Set("organization_id", uint(9))
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: 7, OrgID: 9}})
		guardrailhook.Middleware(svc)(c)
		up.h.Speech(c)
		return rec
	}
	require.Equal(t, http.StatusOK, speak().Code)
	updates := up.frames("session.update")
	require.Len(t, updates, 1)
	instructions := updates[0]["session"].(map[string]any)["instructions"].(string)
	require.NotContains(t, instructions, secret, "a masking policy covers the instructions")
	require.Contains(t, instructions, "voice")

	policy.Rules[0].Action = guardrail.ActionBlock
	_, err = svc.Update(context.Background(), 9, p.PublicID, policy, 1, "admin", "")
	require.NoError(t, err)
	require.NotEqual(t, http.StatusOK, speak().Code)
	require.Len(t, up.frames("session.update"), 1, "a blocked request reaches no provider")
}
