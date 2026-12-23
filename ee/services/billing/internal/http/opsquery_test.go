package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// The row cap must not shorten the age filter: the console offers one day.
func TestOpsQueryBounds(t *testing.T) {
	request := func(query string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/?"+query, nil)
		return c
	}
	for raw, want := range map[string]time.Duration{
		"": 0, "abc": 0, "-5": 0, "0": 0, "3600": time.Hour, "86400": 24 * time.Hour,
		"9223372036854775807": maxOpsQueryAge,
	} {
		if got := ageQuery(request("min_age_seconds=" + raw)); got != want {
			t.Errorf("min_age_seconds=%q = %v, want %v", raw, got, want)
		}
	}
	if got := intQuery(request("limit=5000"), "limit", 100); got != maxOpsQueryLimit {
		t.Errorf("limit = %d, want %d", got, maxOpsQueryLimit)
	}
}
