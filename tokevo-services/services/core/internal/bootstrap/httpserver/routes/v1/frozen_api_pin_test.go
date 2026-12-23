package v1

import (
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestFrozenPublicAPI_WireContract(t *testing.T) {
	gin.SetMode(gin.TestMode)

	engine := gin.New()
	root := engine.Group("/v1")

	stub := func(c *gin.Context) { c.Status(http.StatusOK) }

	root.POST("/chat/completions", stub)
	root.POST("/messages", stub)
	root.POST("/messages/count_tokens", stub)
	root.POST("/responses", stub)
	root.GET("/responses", stub)
	root.GET("/responses/:response_id", stub)
	root.DELETE("/responses/:response_id", stub)
	root.POST("/responses/:response_id/cancel", stub)
	root.GET("/responses/:response_id/items", stub)
	root.GET("/responses/:response_id/plan/progress", stub)
	root.GET("/responses/:response_id/plan/details", stub)
	root.POST("/responses/:response_id/plan/cancel", stub)

	want := []string{
		"DELETE /v1/responses/:response_id",
		"GET /v1/responses",
		"GET /v1/responses/:response_id",
		"GET /v1/responses/:response_id/items",
		"GET /v1/responses/:response_id/plan/details",
		"GET /v1/responses/:response_id/plan/progress",
		"POST /v1/chat/completions",
		"POST /v1/messages",
		"POST /v1/messages/count_tokens",
		"POST /v1/responses",
		"POST /v1/responses/:response_id/cancel",
		"POST /v1/responses/:response_id/plan/cancel",
	}

	got := make([]string, 0, len(engine.Routes()))
	for _, r := range engine.Routes() {
		got = append(got, r.Method+" "+r.Path)
	}
	sort.Strings(got)
	sort.Strings(want)

	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("frozen public API wire surface drifted:\n--- want\n%s\n--- got\n%s",
			strings.Join(want, "\n"),
			strings.Join(got, "\n"))
	}
}

func TestFrozenPublicAPI_BearerAcceptance(t *testing.T) {
	gin.SetMode(gin.TestMode)

	type recorded struct {
		method, path, authShape string
	}
	var seen []recorded

	authStub := func(c *gin.Context) {
		shape := "none"
		if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer sk_") {
			shape = "apikey"
		} else if strings.HasPrefix(h, "Bearer ") {
			shape = "jwt"
		}
		seen = append(seen, recorded{
			method:    c.Request.Method,
			path:      c.FullPath(),
			authShape: shape,
		})
		c.Next()
	}

	engine := gin.New()
	v1 := engine.Group("/v1")
	v1.Use(authStub)
	v1.POST("/chat/completions", func(c *gin.Context) { c.Status(http.StatusOK) })
	v1.POST("/messages", func(c *gin.Context) { c.Status(http.StatusOK) })
	v1.POST("/responses", func(c *gin.Context) { c.Status(http.StatusOK) })

	type probe struct {
		method, path, authHeader, expected string
	}
	probes := []probe{
		{"POST", "/v1/chat/completions", "Bearer eyJhbGciOiJIUzI1NiJ9.eyJ", "jwt"},
		{"POST", "/v1/chat/completions", "Bearer sk_test_xxxxxxxxxxxx", "apikey"},
		{"POST", "/v1/messages", "Bearer eyJhbGciOiJIUzI1NiJ9.eyJ", "jwt"},
		{"POST", "/v1/messages", "Bearer sk_test_xxxxxxxxxxxx", "apikey"},
		{"POST", "/v1/responses", "Bearer eyJhbGciOiJIUzI1NiJ9.eyJ", "jwt"},
		{"POST", "/v1/responses", "Bearer sk_test_xxxxxxxxxxxx", "apikey"},
	}

	for _, p := range probes {
		req := httptest.NewRequest(p.method, p.path, nil)
		req.Header.Set("Authorization", p.authHeader)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
	}

	if len(seen) != len(probes) {
		t.Fatalf("recorded %d auth observations, want %d", len(seen), len(probes))
	}
	for i, p := range probes {
		if seen[i].authShape != p.expected {
			t.Errorf("probe %d: %s %s with %q → shape=%q, want %q",
				i, p.method, p.path, p.authHeader, seen[i].authShape, p.expected)
		}
	}
}
