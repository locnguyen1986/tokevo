package usage

import (
	"net/http"
	"testing"

	"tokevo/core/internal/domain/insights/insightsummary"
	"tokevo/core/internal/domain/people/organization"
)

func TestMeInsightsSurfacePinsCallerAndActiveOrg(t *testing.T) {
	on := map[uint]map[string]bool{6: {organization.FeatureInsights: true, organization.FeatureInsightsPromptSummaries: true}, 7: {}}
	sum := &fakeSummaryReader{enabled: true}
	reader := &peopleReader{}
	h := insightsHandler(reader, sum, on)

	c, w := analyticsContext("/?"+window+"&tz_offset=420", 23, 6, nil)
	h.ActivityDigest(h.MeInsightsSurface())(c)
	if w.Code != http.StatusOK || sum.req.ScopeKind != insightsummary.ScopeMember || sum.req.ScopeID != 23 || sum.req.OrganizationID != 6 || sum.req.TZOffsetMinutes != 420 {
		t.Fatalf("member digest: %d %+v %s", w.Code, sum.req, w.Body.String())
	}
	c, w = analyticsContext("/?"+window, 23, 6, nil)
	h.SessionsList(h.MeInsightsSurface())(c)
	if w.Code != http.StatusOK || reader.q.Scope.UserID != "23" || reader.q.Scope.OrganizationID == nil || *reader.q.Scope.OrganizationID != 6 {
		t.Fatalf("sessions scope: %d %+v %s", w.Code, reader.q.Scope, w.Body.String())
	}
	for _, bad := range []string{"user_id=99", "team_id=5"} {
		c, w = analyticsContext("/?"+window+"&"+bad, 23, 6, nil)
		h.SessionsList(h.MeInsightsSurface())(c)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s accepted on the me-insights surface: %d %s", bad, w.Code, w.Body.String())
		}
	}
	c, w = analyticsContext("/?"+window, 23, 7, nil)
	h.SessionsList(h.MeInsightsSurface())(c)
	if w.Code != http.StatusForbidden {
		t.Fatalf("insights-off organization answered: %d %s", w.Code, w.Body.String())
	}
	c, w = analyticsContext("/?"+window, 23, 0, nil)
	h.SessionsList(h.MeInsightsSurface())(c)
	if w.Code != http.StatusForbidden {
		t.Fatalf("no active organization answered: %d %s", w.Code, w.Body.String())
	}
	c, w = valueRequest("/?" + window)
	h.SessionsList(h.MeInsightsSurface())(c)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous answered: %d", w.Code)
	}
}
