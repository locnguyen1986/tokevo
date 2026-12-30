package outcomes

import (
	"context"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"tokevo/contract"
	"tokevo/core/internal/domain/insights/outcome"
)

type admissionRepo struct {
	*memRepo
	outcome.RunRepository
	outcome.ExperimentRepository
	run            outcome.Run
	lookups, reads int
	cost           decimal.Decimal
	costs          int
}

func (r *admissionRepo) RunCost(context.Context, outcome.Run) (decimal.Decimal, error) {
	r.costs++
	return r.cost, nil
}

func (r *admissionRepo) LookupRun(_ context.Context, a outcome.Actor, _ string) (outcome.Run, error) {
	r.lookups++
	if a.OrganizationID != r.run.OrganizationID || a.Namespace() != r.run.ReporterNS {
		return outcome.Run{}, fmt.Errorf("unavailable")
	}
	return r.run, nil
}
func (r *admissionRepo) ReadRun(context.Context, outcome.Actor, string) (outcome.RunReport, error) {
	r.reads++
	return outcome.RunReport{}, fmt.Errorf("aggregation must not run during admission")
}
func (r *admissionRepo) ApprovedModels(context.Context, outcome.Actor, string) ([]string, error) {
	return nil, nil
}
func TestRunAdmissionOwnOpenRunOnlyWithoutAggregation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	id := "448a1b96-e742-4ffc-91fd-d9811333743f"
	for _, tc := range []struct {
		org   int64
		state string
		want  bool
	}{{6, "running", true}, {7, "running", false}, {6, "completed", false}} {
		repo := &admissionRepo{memRepo: &memRepo{}, run: outcome.Run{ID: id, OrganizationID: 6, ReporterNS: "user:42", State: tc.state, StartedAt: time.Now()}}
		route := NewRoute(NewHandler(outcome.NewServiceWith(repo, nil, time.Now)), nil, nil)
		upstream := false
		r := gin.New()
		r.Use(func(c *gin.Context) {
			contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: 42, OrgID: tc.org}})
		})
		r.Use(route.ValidateRun())
		r.POST("/inference", func(c *gin.Context) { upstream = true; c.Status(200) })
		req := httptest.NewRequest("POST", "/inference", nil)
		req.Header.Set("X-Tokevo-Run-Id", id)
		r.ServeHTTP(httptest.NewRecorder(), req)
		if upstream != tc.want || repo.lookups != 1 || repo.reads != 0 {
			t.Fatalf("org=%d state=%s upstream=%v lookups=%d aggregation=%d", tc.org, tc.state, upstream, repo.lookups, repo.reads)
		}
	}
}

func TestARunIsRefusedOnceItsCostReachesItsBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	five := decimal.NewFromInt(5)
	for name, tc := range map[string]struct {
		budget *decimal.Decimal
		cost   string
		status int
		costs  int
	}{
		"no budget never sums":  {nil, "900", 200, 0},
		"below":                 {&five, "4.999999", 200, 1},
		"exactly at the budget": {&five, "5", 400, 1},
		"above":                 {&five, "5.2", 400, 1},
	} {
		t.Run(name, func(t *testing.T) {
			run := outcome.Run{ID: "448a1b96-e742-4ffc-91fd-d9811333743f", OrganizationID: 6, ReporterNS: "user:42", State: "running", StartedAt: time.Now(), BudgetUSD: tc.budget}
			repo := &admissionRepo{memRepo: &memRepo{}, run: run, cost: decimal.RequireFromString(tc.cost)}
			route := NewRoute(NewHandler(outcome.NewServiceWith(repo, nil, time.Now)), nil, nil)
			r := gin.New()
			r.Use(func(c *gin.Context) {
				contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: 42, OrgID: 6}})
			}, route.ValidateRun())
			r.POST("/inference", func(c *gin.Context) { c.Status(200) })
			req := httptest.NewRequest("POST", "/inference", nil)
			req.Header.Set("X-Tokevo-Run-Id", run.ID)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.status || repo.costs != tc.costs {
				t.Fatalf("status=%d costs=%d body=%s", w.Code, repo.costs, w.Body)
			}
			if tc.status == 400 && (!strings.Contains(w.Body.String(), "run_budget_reached") || !strings.Contains(w.Body.String(), "$5.")) {
				t.Fatalf("the refusal does not say why: %s", w.Body)
			}
		})
	}
}
