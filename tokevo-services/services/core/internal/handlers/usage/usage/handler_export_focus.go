package usage

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/usage/focus"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/responses"
)

// AnalyticsExportFocus serves GET {surface}/export/focus: the surface's usage
// for the window as a FOCUS 1.5 Cost and Usage dataset, CSV by default or JSON
// with ?format=json. Same scope resolution as the surface's other analytics
// routes, so what a caller may export is exactly what they may view.
// @Summary Export usage as a FOCUS 1.5 dataset
// @Description One row a day for each kind of token (input, cache read, cache write, output) per organization, team, API key, model and provider. Usage whose price is not known is one row at its recorded cost. Costs are usage costs, not wallet debits. CSV is the default; format=json or Accept: application/json selects a JSON envelope. The platform export carries no team, API key or tags. X-Focus-Truncated: true marks an export cut at the limit. Limited to 92 days.
// @Tags Usage
// @Produce text/csv,json
// @Security BearerAuth
// @Param start_date query string false "Start (YYYY-MM-DD or RFC3339), default 7 days ago"
// @Param end_date query string false "End (YYYY-MM-DD or RFC3339), default now"
// @Param format query string false "Export format" Enums(csv,json)
// @Param model query string false "Exact public model id"
// @Param provider query string false "Exact provider"
// @Param api_key_id query string false "API key UUID or 'none'"
// @Param user_id query string false "Member user id (org, team and platform surfaces)"
// @Param team_id query string false "Team id or 'none' (org surfaces)"
// @Param organization_id query string false "Organization id or 'none' (platform surface)"
// @Success 200 {object} object "CSV text or JSON envelope with rows, count, truncated, generated_at and period"
// @Failure 400 {object} object "Invalid query or export format"
// @Router /v1/usage/me/analytics/export/focus [get]
// @Router /v1/usage/teams/{teamId}/analytics/export/focus [get]
// @Router /v1/usage/active-org/analytics/export/focus [get]
// @Router /v1/admin/active-org/usage/analytics/export/focus [get]
// @Router /v1/admin/analytics/export/focus [get]
func (h *UsageHandler) AnalyticsExportFocus(s analyticsSurface) gin.HandlerFunc {
	return func(c *gin.Context) {
		q, ok := h.parseAnalyticsQuery(c, s)
		if !ok {
			return
		}
		if !tokenusage.ReliabilityAvailable(q.StartDate, q.EndDate) {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf(
				"the FOCUS export is read per request and is available for windows up to %d days; narrow the window",
				int(tokenusage.MaxReliabilitySpan.Hours()/24))})
			return
		}
		q.ExportByOrganization = !s.dimensions[tokenusage.BreakdownAPIKey]
		rows, err := h.usageService.GetDailyExportRows(c.Request.Context(), q)
		if err != nil {
			responses.HandleError(c, err, "failed to read usage for export")
			return
		}
		truncated := len(rows) >= tokenusage.MaxExportRows
		inputs := h.focusInputs(c, rows)
		out := focus.Build(inputs)

		format := strings.ToLower(strings.TrimSpace(c.Query("format")))
		if format == "" && strings.Contains(c.GetHeader("Accept"), "application/json") {
			format = "json"
		}
		switch format {
		case "", "csv":
			c.Header("Content-Type", "text/csv; charset=utf-8")
			c.Header("Content-Disposition", `attachment; filename="`+focus.Filename(q.StartDate, q.EndDate, "csv")+`"`)
			c.Header("X-Focus-Version", focus.Version)
			if truncated {
				c.Header("X-Focus-Truncated", "true")
			}
			c.Status(http.StatusOK)
			if err := focus.WriteCSV(c.Writer, out); err != nil {
				_ = c.Error(err)
			}
		case "json":
			c.Header("X-Focus-Version", focus.Version)
			c.JSON(http.StatusOK, gin.H{
				"rows": out, "count": len(out), "truncated": truncated,
				"generated_at": time.Now().UTC(), "period": tokenusage.Period{StartDate: q.StartDate, EndDate: q.EndDate},
			})
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "format must be csv or json"})
		}
	}
}

func (h *UsageHandler) focusInputs(c *gin.Context, rows []tokenusage.DailyExportRow) []focus.Input {
	ctx := c.Request.Context()
	orgs := map[int64][2]string{}
	teams := map[int64]string{}
	for _, r := range rows {
		if r.OrganizationID > 0 {
			if _, seen := orgs[r.OrganizationID]; !seen {
				orgs[r.OrganizationID] = [2]string{"", ""}
				if h.orgDirectory != nil {
					if org, err := h.orgDirectory.GetOrganizationByID(ctx, uint(r.OrganizationID)); err == nil && org != nil {
						orgs[r.OrganizationID] = [2]string{org.PublicID, org.Name}
					}
				}
			}
			if r.TeamID > 0 {
				if _, seen := teams[r.TeamID]; !seen && h.teamService != nil {
					teams[r.TeamID] = ""
					if list, err := h.teamService.ListTeams(ctx, uint(r.OrganizationID), true); err == nil {
						for _, t := range list {
							teams[int64(t.ID)] = t.Name //nolint:gosec // G115: database-issued positive id; the conversion cannot overflow
						}
					}
				}
			}
		}
	}
	out := make([]focus.Input, 0, len(rows))
	for _, r := range rows {
		in := focus.Input{
			Day:            r.Day,
			TeamID:         r.TeamID,
			APIKeyID:       r.APIKeyID,
			Model:          r.Model,
			Provider:       r.Provider,
			OwnProviderKey: r.OwnProviderKey,
			Labels:         r.Tags,
			Tokens: tokenusage.Tokens{
				Prompt: int(r.PromptTokens), Completion: int(r.CompletionTokens),
				CacheRead: int(r.CacheReadTokens), CacheCreation: int(r.CacheWriteTokens), CacheCreation1h: int(r.CacheWrite1h),
			},
			RequestCount: r.RequestCount,
			Cost:         r.EstimatedCostUSD,
			Price:        r.Price,
		}
		if names, ok := orgs[r.OrganizationID]; ok {
			in.OrganizationPublicID, in.OrganizationName = names[0], names[1]
		}
		if name, ok := teams[r.TeamID]; ok {
			in.TeamName = name
		}
		out = append(out, in)
	}
	return out
}
