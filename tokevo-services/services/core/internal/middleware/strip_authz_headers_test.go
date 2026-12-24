package middlewares

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
)

func TestStripAuthzHeaders_RemovesEveryListedHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.Use(StripAuthzHeaders())

	var seen map[string][]string
	r.GET("/probe", func(c *gin.Context) {
		seen = make(map[string][]string, len(c.Request.Header))
		for k, v := range c.Request.Header {
			seen[k] = v
		}
		c.Status(200)
	})

	req := httptest.NewRequest("GET", "/probe", nil)

	for _, h := range contract.AllAuthzHeaders() {
		req.Header.Set(h, "spoofed-"+h)
	}
	for _, h := range contract.ForwardedIdentityHeaders() {
		req.Header.Set(h, "spoofed-"+h)
	}
	for _, h := range contract.LegacyIdentityHeaders() {
		req.Header.Set(h, "spoofed-"+h)
	}

	const (
		dispatchSourceHdr = "X-Tokevo-Dispatch-Source"
		eventHdr          = "X-Tokevo-Event"
		taskIDHdr         = "X-Tokevo-TaskId"
	)
	req.Header.Set(dispatchSourceHdr, "slack")
	req.Header.Set(eventHdr, "task.completed")
	req.Header.Set(taskIDHdr, "task-123")

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	mustBeGone := func(name string) {
		t.Helper()
		canonical := canonicalHeaderName(name)
		if _, ok := seen[canonical]; ok {
			t.Errorf("header %q must be stripped on ingress, but it survived", name)
		}
	}
	for _, h := range contract.AllAuthzHeaders() {
		mustBeGone(h)
	}
	for _, h := range contract.ForwardedIdentityHeaders() {
		mustBeGone(h)
	}
	for _, h := range contract.LegacyIdentityHeaders() {
		mustBeGone(h)
	}

	mustSurvive := func(name, want string) {
		t.Helper()
		canonical := canonicalHeaderName(name)
		got, ok := seen[canonical]
		if !ok {
			t.Errorf("application header %q was stripped — must pass through", name)
			return
		}
		if len(got) == 0 || got[0] != want {
			t.Errorf("application header %q = %v, want %q", name, got, want)
		}
	}
	mustSurvive(dispatchSourceHdr, "slack")
	mustSurvive(eventHdr, "task.completed")
	mustSurvive(taskIDHdr, "task-123")
}

func TestStripAuthzHeaders_NoListedHeaderOverlapsAppNamespace(t *testing.T) {
	for _, h := range contract.LegacyIdentityHeaders() {
		if strings.HasPrefix(h, "X-Tokevo-") && !strings.HasPrefix(h, "X-Tokevo-Authz-") {
			t.Errorf("legacy-identity entry %q overlaps the bare X-Tokevo-* application namespace", h)
		}
	}
	for _, h := range contract.ForwardedIdentityHeaders() {
		if strings.HasPrefix(h, "X-Tokevo-") {
			t.Errorf("forwarded-identity entry %q overlaps the X-Tokevo-* namespace", h)
		}
	}
	for _, h := range contract.AllAuthzHeaders() {
		if !strings.HasPrefix(h, "X-Tokevo-Authz-") {
			t.Errorf("authz entry %q does not start with X-Tokevo-Authz-", h)
		}
	}
}

func canonicalHeaderName(s string) string {
	parts := strings.Split(strings.ToLower(s), "-")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, "-")
}
