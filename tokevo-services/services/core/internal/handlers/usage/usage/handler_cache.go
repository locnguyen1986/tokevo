package usage

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/responses"
)

// AnalyticsCache serves GET {surface}/cache.
// @Summary What prompt caching saved
// @Description Savings on cache reads less the extra cost of cache writes, at the price each request was recorded with. Spend whose price is not known is left out of the savings and reported. Limited to 92 days.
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
// @Success 200 {object} tokenusage.AnalyticsCache
// @Failure 400 {object} object "Invalid query or window too large"
// @Router /v1/usage/me/analytics/cache [get]
// @Router /v1/usage/teams/{teamId}/analytics/cache [get]
// @Router /v1/usage/active-org/analytics/cache [get]
// @Router /v1/admin/active-org/usage/analytics/cache [get]
// @Router /v1/admin/analytics/cache [get]
func (h *UsageHandler) AnalyticsCache(s analyticsSurface) gin.HandlerFunc {
	return func(c *gin.Context) {
		q, ok := h.parseAnalyticsQuery(c, s)
		if !ok {
			return
		}
		if !tokenusage.ReliabilityAvailable(q.StartDate, q.EndDate) {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf(
				"cache savings are read per request and are available for windows up to %d days; narrow the window",
				int(tokenusage.MaxReliabilitySpan.Hours()/24))})
			return
		}
		out, err := h.usageService.GetAnalyticsCache(c.Request.Context(), q)
		if err != nil {
			responses.HandleError(c, err, "failed to get cache savings")
			return
		}
		c.JSON(http.StatusOK, out)
	}
}
