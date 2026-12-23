package billingops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/contract"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/billing/billingbreaker"
)

type fakeBreakers struct {
	tripped map[billingbreaker.Key]string // cleared by, "" while tripped
}

func (f *fakeBreakers) ListTripped(context.Context, int) ([]billingbreaker.State, error) {
	var out []billingbreaker.State
	for k, by := range f.tripped {
		if by == "" {
			out = append(out, billingbreaker.State{Key: k, Overages: 2, ExcessTotal: decimal.RequireFromString("0.35")})
		}
	}
	return out, nil
}

func (f *fakeBreakers) Clear(_ context.Context, k billingbreaker.Key, by string) (bool, error) {
	if current, ok := f.tripped[k]; !ok || current != "" {
		return false, nil
	}
	f.tripped[k] = by
	return true, nil
}

type auditRows struct{ rows []audit.AdminAuditEntry }

func (a *auditRows) Log(_ context.Context, e audit.AdminAuditEntry) { a.rows = append(a.rows, e) }

func TestPricingBreakersAreListedAndClearedWithAnAuditRow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key := billingbreaker.Key{Producer: "chat.completions", Provider: "anthropic", PricingVersion: "pv1"}
	breakers, log := &fakeBreakers{tripped: map[billingbreaker.Key]string{key: ""}}, &auditRows{}
	h := NewBreakerHandler(breakers, log, zerolog.Nop())
	principal := &contract.Principal{ID: 3, Email: "op@example.com"}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if principal != nil {
			contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: *principal})
		}
	})
	r.GET("/b", h.List)
	r.POST("/b/clear", h.Clear)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}

	require.Contains(t, call(http.MethodGet, "/b", "").Body.String(), `"excess_total":"0.35"`)

	valid := `{"producer":"chat.completions","provider":"anthropic","pricing_version":"pv1","reason":"price checked"}`
	require.Equal(t, http.StatusBadRequest, call(http.MethodPost, "/b/clear", strings.Replace(valid, "price checked", "", 1)).Code)
	require.Equal(t, http.StatusNotFound, call(http.MethodPost, "/b/clear", strings.Replace(valid, "pv1", "pv2", 1)).Code)
	principal = nil
	require.Equal(t, http.StatusUnauthorized, call(http.MethodPost, "/b/clear", valid).Code)
	require.Empty(t, log.rows)

	principal = &contract.Principal{ID: 3, Email: "op@example.com"}
	require.Equal(t, http.StatusOK, call(http.MethodPost, "/b/clear", valid).Code)
	require.Equal(t, "op@example.com", breakers.tripped[key])
	require.Len(t, log.rows, 1)
	require.Equal(t, "clear_pricing_breaker", log.rows[0].Action)
	require.JSONEq(t, `{"breakers":[]}`, call(http.MethodGet, "/b", "").Body.String())
	require.Equal(t, http.StatusNotFound, call(http.MethodPost, "/b/clear", valid).Code)
}
