package middlewares

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain"
)

func TestSetPrincipal_IdentityStaysOnTheRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/v1/models", nil)

	setPrincipal(c, domain.Principal{
		ID:         "23",
		AuthMethod: domain.AuthMethodAPIKey,
		Subject:    "8972beb8",
		Username:   "member@example.com",
		Email:      "member@example.com",
		Scopes:     []string{"auth.authenticated"},
	})

	for h, want := range map[string]string{
		"X-Principal-Id": "23",
		"X-Auth-Method":  "apikey",
		"X-User-ID":      "23",
		"X-User-Subject": "8972beb8",
		"X-User-Email":   "member@example.com",
		"X-Scopes":       "auth.authenticated",
	} {
		if got := c.Request.Header.Get(h); got != want {
			t.Errorf("request %s = %q, want %q", h, got, want)
		}
	}

	if n := len(c.Writer.Header()); n != 0 {
		t.Fatalf("response carries %d identity header(s), want none: %v", n, c.Writer.Header())
	}
}
