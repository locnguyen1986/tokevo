package projects

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/contract"
	"tokevo/core/internal/domain/insights/projectcost"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/handlers/inference/usagemeta"
)

type captured struct {
	projectcost.Repository
	draft projectcost.Draft
	user  string
}

func (c *captured) Create(_ context.Context, _ uint, id string, d projectcost.Draft) (*projectcost.Project, error) {
	c.draft = d
	return &projectcost.Project{ID: id}, nil
}

func TestSourcesFollowTheRulesOfRequestTags(t *testing.T) {
	for _, raw := range []string{"repo:acme/web", " Repo:Acme/Web ", "a", strings.Repeat("a", 64), strings.Repeat("a", 65), "", "-a", "two words", "é", "a,b", "team:a@b.c_d-e"} {
		repo := &captured{}
		want, valid := usagemeta.NormalizeTag(raw)
		_, err := projectcost.NewService(repo).Create(context.Background(), 1, projectcost.Draft{Name: "a", Sources: []projectcost.Source{{Kind: projectcost.SourceTag, Value: raw}}})
		require.Equal(t, valid, err == nil, raw)
		if valid {
			require.Equal(t, want, repo.draft.Sources[0].Value)
		}
	}
}

func TestTheWindowIncludesTheLastDay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	read := func(query string) (string, string, int) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/?"+query, nil)
		start, end, ok := window(c)
		if !ok {
			return "", "", w.Code
		}
		return start.Format("2006-01-02T15:04"), end.Format("2006-01-02T15:04"), 0
	}
	start, end, _ := read("start_date=2026-09-01&end_date=2026-09-30")
	require.Equal(t, []string{"2026-09-01T00:00", "2026-10-01T00:00"}, []string{start, end})
	start, end, _ = read("start_date=2026-09-01T07:00:00%2B07:00&end_date=2026-09-02T00:00:00Z")
	require.Equal(t, []string{"2026-09-01T00:00", "2026-09-02T00:00"}, []string{start, end})
	_, _, code := read("start_date=yesterday")
	require.Equal(t, http.StatusBadRequest, code)
}

func TestNothingAnswersWithoutAnOrganization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHandler(nil, nil, nil, nil, nil, nil)
	for _, handle := range []gin.HandlerFunc{h.List, h.Create, h.Update, h.Archive, h.Unarchive, h.Costs, h.Breakdown, h.Suggestions, h.Mine, h.Week, h.SaveWeekSettings} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		handle(c)
		require.Equal(t, http.StatusForbidden, w.Code)
	}
}

type features map[string]bool

func (f features) FeatureEnabled(_ context.Context, _ uint, key string) (bool, error) {
	return f[key], nil
}

func (c *captured) List(context.Context, uint) ([]projectcost.Project, error) {
	budget := decimal.NewFromInt(500)
	return []projectcost.Project{{ID: "used", Name: "Used", MonthlyBudgetUSD: &budget}, {ID: "other", Name: "Other"}}, nil
}

func (c *captured) Cells(_ context.Context, _ uint, _, _, _ time.Time, userID string) ([]projectcost.Cell, error) {
	c.user = userID
	one := decimal.NewFromInt(1)
	return []projectcost.Cell{
		{Scope: projectcost.CellProject, ProjectID: "used", Current: true, Requests: 2, CostUSD: one, OwnRequests: 1, OwnCostUSD: one},
		{Scope: projectcost.CellProject, ProjectID: "other", Current: true, Requests: 2, CostUSD: one},
	}, nil
}

func TestAMemberSeesTheirPartAndTheWholeOnlyWhereUsageIsShared(t *testing.T) {
	gin.SetMode(gin.TestMode)
	read := func(shared bool) (*httptest.ResponseRecorder, string) {
		repo := &captured{}
		h := NewHandler(projectcost.NewService(repo), nil, nil, nil, nil, nil)
		h.features = features{organization.FeatureMemberUsageTransparency: shared}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: 7, OrgID: 3}})
		h.Mine(c)
		return w, repo.user
	}
	w, user := read(true)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "7", user)
	var body projectcost.MemberProjects
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Projects, 1)
	require.NotContains(t, w.Body.String(), "Other")
	require.NotContains(t, w.Body.String(), "500")
	w, user = read(false)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "7", user)
	require.Contains(t, w.Body.String(), `"own_requests":1`)
	require.NotContains(t, w.Body.String(), `"requests"`)
	require.NotContains(t, w.Body.String(), `"cost_usd"`)
}
