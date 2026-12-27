package usage

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestAnalyticsWasteNamesSessionsOnlyWhereRequestsAreListed(t *testing.T) {
	h := NewUsageHandler(tokenusage.NewService(stubTokenUsageRepo{}), nil, nil, stubOrgDirectory{defaultID: 1, features: map[uint]bool{1: true}}, nil, nil, nil, nil, nil, nil)
	for _, tc := range []struct {
		surface analyticsSurface
		want    bool
	}{{h.MeAnalyticsSurface(), true}, {h.OrgAdminAnalyticsSurface(), true}, {h.OrgMemberAnalyticsSurface(), false}, {h.PlatformAnalyticsSurface(), false}} {
		c, rec := analyticsContext("/?start_date=2026-09-01&end_date=2026-09-30", 7, 1, nil)
		h.AnalyticsWaste(tc.surface)(c)
		require.Equal(t, http.StatusOK, rec.Code, tc.surface.name)
		var body tokenusage.AnalyticsWaste
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, tc.want, body.SessionsAvailable, tc.surface.name)
		require.Len(t, body.Reasons, 4)
		require.Nil(t, body.Share, "no spend has no share")
		require.Contains(t, rec.Body.String(), `"sessions":[]`)
	}
	c, rec := analyticsContext("/?start_date=2026-01-01&end_date=2026-09-30", 7, 1, nil)
	h.AnalyticsWaste(h.OrgAdminAnalyticsSurface())(c)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}
