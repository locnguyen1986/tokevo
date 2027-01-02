package langfuse

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/content/capture"
)

func TestSendWritesTracesAsDocumented(t *testing.T) {
	var got map[string]any
	base := serve(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/public/otel/v1/traces", r.URL.Path)
		require.Equal(t, "4", r.Header.Get("X-Langfuse-Ingestion-Version"))
		require.Equal(t, "application/json", r.Header.Get("Content-Type"))
		require.Equal(t, "Bearer sk-secret", r.Header.Get("Authorization"))
		require.Equal(t, "p1", r.Header.Get("Langfuse-Project-Id"))
		raw, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(raw, &got))
		_, _ = w.Write([]byte(`{}`))
	})
	err := New(true).Send(context.Background(), capture.LangfuseAccess{BaseURL: base, ProjectID: "p1", SecretKey: "sk-secret"}, []capture.LangfuseSpan{{
		TraceID: "aa", SpanID: "bb", Name: "run", Start: from, End: to, Error: "overloaded", Text: map[string]string{"b": "<2>", "a": "1"}, Lists: map[string][]string{"c": {"x", "y"}}}})
	require.NoError(t, err)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, `{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"tokevo"}}]},"scopeSpans":[{"scope":{"name":"tokevo"},"spans":[
{"traceId":"aa","spanId":"bb","name":"run","kind":3,"startTimeUnixNano":"1796083200000000000","endTimeUnixNano":"1796169600000000000","status":{"code":2,"message":"overloaded"},
"attributes":[{"key":"a","value":{"stringValue":"1"}},{"key":"b","value":{"stringValue":"<2>"}},{"key":"c","value":{"arrayValue":{"values":[{"stringValue":"x"},{"stringValue":"y"}]}}}]}]}]}]}`, string(raw))
}

func TestProjectChecksTheKeyAndTheTraceAddress(t *testing.T) {
	traces := http.StatusOK
	base := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			require.Equal(t, "/api/public/projects", r.URL.Path)
			_, _ = w.Write([]byte(`{"data":[{"id":"p1","name":"Research"}]}`))
			return
		}
		w.WriteHeader(traces)
	})
	ask := func() (capture.LangfuseProject, string) {
		p, err := New(true).Project(context.Background(), capture.LangfuseAccess{BaseURL: base, PublicKey: "pk", SecretKey: "sk-secret"})
		var refused *capture.LangfuseError
		if errors.As(err, &refused) {
			return p, refused.Code
		}
		require.NoError(t, err)
		return p, ""
	}
	p, code := ask()
	require.Empty(t, code)
	require.Equal(t, "Research", p.Name)
	traces = http.StatusBadRequest
	_, code = ask()
	require.Empty(t, code, "an empty list of traces may be refused; the address exists")
	traces = http.StatusNotFound
	_, code = ask()
	require.Equal(t, capture.LangfuseUnsupported, code)
}

func TestSendSaysWhatWentWrong(t *testing.T) {
	for status, want := range map[int]string{401: capture.LangfuseRefused, 413: capture.LangfuseTooLarge, 422: capture.LangfuseBadAnswer,
		429: capture.LangfuseLimited, 503: capture.LangfuseUnavailable, 302: capture.LangfuseRedirected} {
		base := serve(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		var refused *capture.LangfuseError
		require.ErrorAs(t, New(true).Send(context.Background(), capture.LangfuseAccess{BaseURL: base, PublicKey: "pk", SecretKey: "sk"}, nil), &refused)
		require.Equal(t, want, refused.Code, status)
	}
	for _, answer := range []string{`{"partialSuccess":{"rejectedSpans":"2"}}`, `{"partialSuccess":{"rejectedSpans":2}}`} {
		base := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(answer)) })
		require.Error(t, New(true).Send(context.Background(), capture.LangfuseAccess{BaseURL: base, PublicKey: "pk", SecretKey: "sk"}, nil))
	}
	var refused *capture.LangfuseError
	require.ErrorAs(t, New(false).Send(context.Background(), capture.LangfuseAccess{BaseURL: "http://127.0.0.1:1", PublicKey: "pk", SecretKey: "sk"}, nil), &refused)
	require.Equal(t, capture.LangfuseBlocked, refused.Code)
}
