package guardrailadmin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"

	"tokevo/contract"
	"tokevo/core/internal/domain/content/guardrail"
	"tokevo/core/internal/domain/content/guardrail/guardrailtest"
)

func newRouter(features guardrailtest.Features) (*gin.Engine, *guardrail.Service) {
	gin.SetMode(gin.TestMode)
	svc := guardrail.NewService(guardrailtest.New(), features, []byte("s"), zerolog.Nop())
	h := NewHandler(svc, features, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: 3, OrgID: 1, Email: "admin@acme.example"}})
	})
	r.GET("/guardrails", h.Overview)
	r.POST("/guardrails", h.Create)
	r.PUT("/guardrails/:policyId", h.Update)
	r.POST("/guardrails/test", h.Test)
	r.GET("/org/:id", h.PlatformOrgSummary)
	return r, svc
}

func call(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(rec, req)
	return rec
}

func TestFeatureOffRefusesWritesButOverviewExplains(t *testing.T) {
	r, _ := newRouter(guardrailtest.Features{})
	rec := call(r, http.MethodGet, "/guardrails", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"feature_enabled":false`) {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(r, http.MethodPost, "/guardrails", `{"name":"x","rules":[]}`)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "feature_disabled") {
		t.Fatalf("create with feature off: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCreateValidateConflictAndTest(t *testing.T) {
	r, _ := newRouter(guardrailtest.Features{1: true})
	rec := call(r, http.MethodPost, "/guardrails", `{"name":"x","rules":[{"type":"regex","patterns":["(?<=a)"]}]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_guardrail") {
		t.Fatalf("invalid regex: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(r, http.MethodPost, "/guardrails", `{"name":"acme","is_default":true,"rules":[{"id":"pii","type":"pii","stage":"both","action":"mask","enabled":true,"entities":["email"]}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data guardrail.Policy `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	body := `{"name":"acme","rules":[{"id":"pii","type":"pii","action":"block","enabled":true,"entities":["email"]}],"version":1}`
	if rec = call(r, http.MethodPut, "/guardrails/"+created.Data.PublicID, body); rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	if rec = call(r, http.MethodPut, "/guardrails/"+created.Data.PublicID, body); rec.Code != http.StatusConflict {
		t.Fatalf("stale update must 409: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(r, http.MethodPost, "/guardrails/test", `{"policy_id":"`+created.Data.PublicID+`","format":"text","input":"mail jane@acme.com"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"action":"block"`) || !strings.Contains(rec.Body.String(), "guardrail_blocked") {
		t.Fatalf("sandbox: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPlatformSummaryCarriesNoRules(t *testing.T) {
	r, svc := newRouter(guardrailtest.Features{1: true})
	_ = svc
	call(r, http.MethodPost, "/guardrails", `{"name":"acme","is_default":true,"rules":[{"id":"kw","type":"keyword","enabled":true,"words":["project-falcon"]}]}`)
	rec := call(r, http.MethodGet, "/org/1", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "project-falcon") || strings.Contains(rec.Body.String(), "rules") {
		t.Fatalf("platform summary leaked tenant rules: %d %s", rec.Code, rec.Body.String())
	}
}

func TestMalformedEventFiltersAreRefused(t *testing.T) {
	svc := guardrail.NewService(guardrailtest.New(), guardrailtest.Features{1: true}, []byte("s"), zerolog.Nop())
	r := eventsRouter(svc)
	for _, path := range []string{"/events?limit=ten", "/events?before=x", "/stats?days=week", "/export?before=x"} {
		if rec := call(r, http.MethodGet, path, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	if rec := call(r, http.MethodGet, "/events?limit=10", ""); rec.Code != http.StatusOK {
		t.Errorf("a valid filter: %d %s", rec.Code, rec.Body.String())
	}
}

// pagedEvents returns full pages until failAt, which answers an error; 0 never
// fails and never ends.
type pagedEvents struct {
	*guardrailtest.Repo
	failAt, calls int
}

func (p *pagedEvents) ListEvents(context.Context, uint, guardrail.EventFilter) ([]guardrail.Event, error) {
	p.calls++
	if p.calls == p.failAt {
		return nil, errors.New("database went away")
	}
	return []guardrail.Event{{ID: int64(1_000_000 - p.calls), OrganizationID: 1, PolicyName: "acme"}}, nil
}

func eventsRouter(svc *guardrail.Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := NewHandler(svc, guardrailtest.Features{1: true}, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: 3, OrgID: 1}})
	})
	r.GET("/events", h.Events)
	r.GET("/stats", h.Stats)
	r.GET("/export", h.Export)
	return r
}

func TestExportNeverPassesAShorterFileOffAsComplete(t *testing.T) {
	failing := &pagedEvents{Repo: guardrailtest.New(), failAt: 2}
	rec := call(eventsRouter(guardrail.NewService(failing, guardrailtest.Features{1: true}, []byte("s"), zerolog.Nop())), http.MethodGet, "/export", "")
	if rec.Code < 500 || strings.Contains(rec.Body.String(), "acme") {
		t.Fatalf("a failed page: %d %s", rec.Code, rec.Body.String())
	}
	endless := &pagedEvents{Repo: guardrailtest.New()}
	rec = call(eventsRouter(guardrail.NewService(endless, guardrailtest.Features{1: true}, []byte("s"), zerolog.Nop())), http.MethodGet, "/export", "")
	if rec.Code != http.StatusOK || rec.Header().Get("X-Tokevo-Export-Truncated") != "true" {
		t.Fatalf("a capped file must say so: %d %v", rec.Code, rec.Header())
	}
}
