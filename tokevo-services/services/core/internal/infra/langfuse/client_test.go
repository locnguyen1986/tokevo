package langfuse

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/content/capture"
)

const page = `{"data":[{"id":"o1","traceId":"t1","projectId":"p1","type":"GENERATION","startTime":"2026-12-01T10:00:00.000Z","endTime":"2026-12-01T10:00:02.000Z",
"input":"{\"messages\":[]}","output":"hi","usageDetails":{"input":3},"totalCost":0.0000125,"model":"m","tags":["a"]},{"id":7}],"meta":{"cursor":"next"}}`

var (
	from = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to   = from.AddDate(0, 0, 1)
)

func ask(t *testing.T, c *Client, access capture.LangfuseAccess) (capture.LangfusePage, string) {
	t.Helper()
	got, err := c.Observations(context.Background(), access, capture.LangfuseQuery{From: from, To: to, Cursor: "c 1", Limit: 7, Fields: "core,io"})
	var refused *capture.LangfuseError
	if errors.As(err, &refused) {
		require.NotContains(t, err.Error(), "sk-secret")
		return got, refused.Code
	}
	require.NoError(t, err)
	return got, ""
}

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

func TestObservationsAsksAsDocumentedAndReadsAPage(t *testing.T) {
	var auth, project string
	base := serve(t, func(w http.ResponseWriter, r *http.Request) {
		auth, project = r.Header.Get("Authorization"), r.Header.Get("Langfuse-Project-Id")
		require.Equal(t, "/sub/api/public/v2/observations", r.URL.Path)
		q := r.URL.Query()
		require.Equal(t, []string{"GENERATION", "core,io", "7", "c 1", "2026-12-01T00:00:00.000Z", "2026-12-02T00:00:00.000Z"},
			[]string{q.Get("type"), q.Get("fields"), q.Get("limit"), q.Get("cursor"), q.Get("fromStartTime"), q.Get("toStartTime")})
		_, _ = w.Write([]byte(page))
	}) + "/sub"
	got, code := ask(t, New(true), capture.LangfuseAccess{BaseURL: base, PublicKey: "pk", SecretKey: "sk-secret"})
	require.Empty(t, code)
	require.Equal(t, "Basic "+base64.StdEncoding.EncodeToString([]byte("pk:sk-secret")), auth)
	require.Empty(t, project)
	require.Len(t, got.Rows, 1)
	require.Equal(t, 1, got.Unreadable)
	require.Equal(t, "next", got.Cursor)
	require.Equal(t, "p1", got.Rows[0].ProjectID)
	require.Equal(t, "0.0000125", got.Rows[0].TotalCost.String())

	_, code = ask(t, New(true), capture.LangfuseAccess{BaseURL: base, ProjectID: "p1", SecretKey: "sk-secret"})
	require.Empty(t, code)
	require.Equal(t, "Bearer sk-secret", auth)
	require.Equal(t, "p1", project)
}

func TestPrivateAddressesAreRefusedBeforeAnythingIsSent(t *testing.T) {
	reached := false
	base := serve(t, func(http.ResponseWriter, *http.Request) { reached = true })
	access := capture.LangfuseAccess{BaseURL: base, PublicKey: "pk", SecretKey: "sk-secret"}
	_, code := ask(t, New(false), access)
	require.Equal(t, capture.LangfuseBlocked, code)
	access.BaseURL = strings.Replace(base, "127.0.0.1", "localhost", 1)
	_, code = ask(t, New(false), access)
	require.Equal(t, capture.LangfuseBlocked, code, "a name that resolves to a private address is refused at the dial")
	require.False(t, reached)
	access.BaseURL = "http://169.254.169.254"
	_, code = ask(t, New(true), access)
	require.Equal(t, capture.LangfuseBlocked, code, "the metadata service stays closed when private addresses are allowed")
}

func TestARedirectIsNeverFollowed(t *testing.T) {
	reached := false
	other := serve(t, func(http.ResponseWriter, *http.Request) { reached = true })
	base := serve(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other, http.StatusFound) })
	_, code := ask(t, New(true), capture.LangfuseAccess{BaseURL: base, PublicKey: "pk", SecretKey: "sk-secret"})
	require.Equal(t, capture.LangfuseRedirected, code)
	require.False(t, reached)
}

func TestRefusalsBecomeCodes(t *testing.T) {
	for status, want := range map[int]string{401: capture.LangfuseRefused, 403: capture.LangfuseRefused, 404: capture.LangfuseUnsupported,
		501: capture.LangfuseUnsupported, 413: capture.LangfuseTooLarge, 429: capture.LangfuseLimited, 500: capture.LangfuseUnavailable,
		503: capture.LangfuseUnavailable, 400: capture.LangfuseBadAnswer, 204: capture.LangfuseBadAnswer} {
		base := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			if status != 204 {
				_, _ = w.Write([]byte("internal details sk-secret"))
			}
		})
		_, code := ask(t, New(true), capture.LangfuseAccess{BaseURL: base, PublicKey: "pk", SecretKey: "sk-secret"})
		require.Equal(t, want, code, status)
	}
	for _, body := range []string{"<html>", "{}", `{"data":[]}`} {
		base := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
		_, code := ask(t, New(true), capture.LangfuseAccess{BaseURL: base, PublicKey: "pk", SecretKey: "sk-secret"})
		require.Equal(t, capture.LangfuseBadAnswer, code, body)
	}
}

func TestAnAnswerOverTheLimitIsTooLarge(t *testing.T) {
	base := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(page)) })
	c := New(true)
	c.max = 100
	_, code := ask(t, c, capture.LangfuseAccess{BaseURL: base, PublicKey: "pk", SecretKey: "sk-secret"})
	require.Equal(t, capture.LangfuseTooLarge, code)
}

func TestRetryAfter(t *testing.T) {
	now := from
	require.Equal(t, 42*time.Second, retryAfter("42", now))
	require.Equal(t, time.Minute, retryAfter(now.Add(time.Minute).Format(http.TimeFormat), now))
	require.Equal(t, 10*time.Second, retryAfter("soon", now))
	require.Equal(t, 10*time.Second, retryAfter("-1", now))
}
