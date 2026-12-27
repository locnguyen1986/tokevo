package usage

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/responses"
)

// AnalyticsWaste serves GET {surface}/waste.
// @Summary Spend worth a look
// @Description The cost of requests that failed, were stopped by the client, look like the same request sent again within 10 minutes, or were cut off at the output limit. Each request is in one reason only. It shows where to look and does not prove that the money was lost. Sessions are listed only on the caller's own and the organization admin's surface. Limited to 92 days.
// @Tags Usage
// @Produce json
// @Security BearerAuth
// @Param start_date query string false "Start (YYYY-MM-DD or RFC3339), default 7 days ago"
// @Param end_date query string false "End (YYYY-MM-DD or RFC3339), default now"
// @Param model query string false "Exact public model id"
// @Param provider query string false "Exact provider"
// @Param api_key_id query string false "API key UUID or 'none'"
// @Param user_id query string false "Member user id"
// @Param team_id query string false "Team id or 'none' (org surface)"
// @Param tag query string false "Request tag or 'none'"
// @Success 200 {object} tokenusage.AnalyticsWaste
// @Failure 400 {object} object "Invalid query or window too large"
// @Router /v1/usage/me/analytics/waste [get]
// @Router /v1/usage/teams/{teamId}/analytics/waste [get]
// @Router /v1/usage/active-org/analytics/waste [get]
// @Router /v1/admin/active-org/usage/analytics/waste [get]
// @Router /v1/admin/analytics/waste [get]
func (h *UsageHandler) AnalyticsWaste(s analyticsSurface) gin.HandlerFunc {
	return func(c *gin.Context) {
		q, ok := h.parseAnalyticsQuery(c, s)
		if !ok {
			return
		}
		if !tokenusage.ReliabilityAvailable(q.StartDate, q.EndDate) {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf(
				"waste is read per request and is available for windows up to %d days; narrow the window",
				int(tokenusage.MaxReliabilitySpan.Hours()/24))})
			return
		}
		out, err := h.usageService.GetAnalyticsWaste(c.Request.Context(), q, s.requests)
		if err != nil {
			responses.HandleError(c, err, "failed to get waste")
			return
		}
		c.JSON(http.StatusOK, out)
	}
}
