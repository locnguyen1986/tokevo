package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	dto "github.com/prometheus/client_model/go"
)

func TestObserveRequests_PanicDoesNotLeakInflight(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(observeRequests())
	r.GET("/v1/models", func(c *gin.Context) { panic("boom") })

	before := inflightValue(t, "control")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected the recovered 500, got %d", w.Code)
	}
	if after := inflightValue(t, "control"); after != before {
		t.Fatalf("in-flight gauge leaked across a panic: %v -> %v", before, after)
	}
}

func inflightValue(t *testing.T, class string) float64 {
	t.Helper()
	g, err := metricInflight.GetMetricWithLabelValues(class)
	if err != nil {
		t.Fatalf("gauge: %v", err)
	}
	var m = &dto.Metric{}
	if err := g.Write(m); err != nil {
		t.Fatalf("write: %v", err)
	}
	return m.GetGauge().GetValue()
}

func TestObserveRequests_ClientAbortIsNotA500(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(observeRequests())
	r.GET("/v1/models", func(c *gin.Context) { panic(http.ErrAbortHandler) })

	before := requestCount(t, "GET", "control", "/v1/models", "499")
	before500 := requestCount(t, "GET", "control", "/v1/models", "500")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil).WithContext(ctx)

	w := httptest.NewRecorder()
	func() {
		defer func() { _ = recover() }()
		r.ServeHTTP(w, req)
	}()

	if got := requestCount(t, "GET", "control", "/v1/models", "499"); got != before+1 {
		t.Fatalf("client abort should record 499, got delta %v", got-before)
	}
	if got := requestCount(t, "GET", "control", "/v1/models", "500"); got != before500 {
		t.Fatalf("client abort must not inflate the 5xx series, got delta %v", got-before500)
	}
}

func TestObserveRequests_UpstreamTruncationIsNot499(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(observeRequests())
	r.GET("/v1/models", func(c *gin.Context) { panic(http.ErrAbortHandler) })

	before499 := requestCount(t, "GET", "control", "/v1/models", "499")
	before502 := requestCount(t, "GET", "control", "/v1/models", "502")

	w := httptest.NewRecorder()
	func() {
		defer func() { _ = recover() }()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	}()

	if got := requestCount(t, "GET", "control", "/v1/models", "502"); got != before502+1 {
		t.Fatalf("an upstream truncation with a live client should record 502, got delta %v", got-before502)
	}
	if got := requestCount(t, "GET", "control", "/v1/models", "499"); got != before499 {
		t.Fatalf("an upstream truncation must not be written off as a client disconnect, got delta %v", got-before499)
	}
}

func requestCount(t *testing.T, method, class, route, status string) float64 {
	t.Helper()
	c, err := metricRequests.GetMetricWithLabelValues(method, class, route, status)
	if err != nil {
		t.Fatalf("counter: %v", err)
	}
	var m = &dto.Metric{}
	if err := c.Write(m); err != nil {
		t.Fatalf("write: %v", err)
	}
	return m.GetCounter().GetValue()
}
