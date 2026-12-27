package usage

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/responses"
)

// AnalyticsForecast serves GET {surface}/forecast.
// @Summary What this month will cost at the current pace
// @Description The calendar month in UTC, forecast by repeating the weekdays of the last 28 days, and the days that cost far more than usual. The window of the query is not used; the filters are.
// @Tags Usage
// @Produce json
// @Security BearerAuth
// @Param model query string false "Exact public model id"
// @Param provider query string false "Exact provider"
// @Param api_key_id query string false "API key UUID or 'none'"
// @Param user_id query string false "Member user id"
// @Param team_id query string false "Team id or 'none' (org surface)"
// @Param tag query string false "Request tag or 'none'"
// @Success 200 {object} tokenusage.SpendForecast
// @Failure 400 {object} object "Invalid query or window too large"
// @Router /v1/usage/me/analytics/forecast [get]
// @Router /v1/usage/teams/{teamId}/analytics/forecast [get]
// @Router /v1/usage/active-org/analytics/forecast [get]
// @Router /v1/admin/active-org/usage/analytics/forecast [get]
// @Router /v1/admin/analytics/forecast [get]
func (h *UsageHandler) AnalyticsForecast(s analyticsSurface) gin.HandlerFunc {
	return func(c *gin.Context) {
		q, ok := h.parseAnalyticsQuery(c, s)
		if !ok {
			return
		}
		out, err := h.usageService.GetSpendForecast(c.Request.Context(), q.Scope, time.Now())
		if err != nil {
			responses.HandleError(c, err, "failed to get forecast")
			return
		}
		c.JSON(http.StatusOK, out)
	}
}
