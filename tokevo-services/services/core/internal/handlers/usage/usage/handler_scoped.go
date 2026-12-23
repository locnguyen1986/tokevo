package usage

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/responses"
)

func (h *UsageHandler) getScopedUsage(c *gin.Context, scope tokenusage.ScopeFilter) {
	startDate, endDate := parseDateRange(c)
	usage, err := h.usageService.GetScopedUsage(c.Request.Context(), scope, startDate, endDate)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to get usage")
		return
	}
	c.JSON(http.StatusOK, toAdminPlatformUsageResponse(usage))
}

func (h *UsageHandler) getScopedTrends(c *gin.Context, scope tokenusage.ScopeFilter) {
	startDate, endDate := parseDateRange(c)
	granularity := tokenusage.ParseGranularity(c.DefaultQuery("granularity", "days"))
	trends, err := h.usageService.GetScopedTrends(c.Request.Context(), scope, startDate, endDate, granularity)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to get usage trends")
		return
	}
	c.JSON(http.StatusOK, toAdminPlatformDailyTrendsWithGranularity(trends, granularity))
}

func (h *UsageHandler) getScopedMembers(c *gin.Context, scope tokenusage.ScopeFilter) {
	startDate, endDate := parseDateRange(c)
	limit := parsePositiveIntQuery(c, "limit", 50)
	offset := parsePositiveIntQuery(c, "offset", 0)
	members, err := h.usageService.GetScopedMemberUsage(c.Request.Context(), scope, startDate, endDate, limit, offset)
	if err != nil {
		responses.HandleInternalError(c, err, "failed to get member usage")
		return
	}
	c.JSON(http.StatusOK, toAdminAllUsersUsageResponse(members))
}

func parsePositiveIntQuery(c *gin.Context, name string, fallback int) int {
	raw := c.Query(name)
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func (h *UsageHandler) GetOrgUsage(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	h.getScopedUsage(c, tokenusage.ScopeFilter{OrganizationID: &orgID})
}

func (h *UsageHandler) GetOrgUsageTrends(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	h.getScopedTrends(c, tokenusage.ScopeFilter{OrganizationID: &orgID})
}

func (h *UsageHandler) GetOrgUsageMembers(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	h.getScopedMembers(c, tokenusage.ScopeFilter{OrganizationID: &orgID})
}

func (h *UsageHandler) requirePathOrg(c *gin.Context) (uint, bool) {
	raw := c.Param("orgId")
	if organization.IsPublicID(raw) {
		if h.orgDirectory == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "organization resolver unavailable"})
			return 0, false
		}
		org, err := h.orgDirectory.GetOrganizationByPublicID(c.Request.Context(), raw)
		if err != nil {
			responses.HandleInternalError(c, err, "failed to resolve organization")
			return 0, false
		}
		if org == nil || org.ID == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "organization not found"})
			return 0, false
		}
		return org.ID, true
	}
	parsed, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || parsed == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid orgId"})
		return 0, false
	}
	return uint(parsed), true
}

func (h *UsageHandler) GetOrganizationUsageByID(c *gin.Context) {
	orgID, ok := h.requirePathOrg(c)
	if !ok {
		return
	}
	h.getScopedUsage(c, tokenusage.ScopeFilter{OrganizationID: &orgID})
}

func (h *UsageHandler) GetOrganizationUsageTrendsByID(c *gin.Context) {
	orgID, ok := h.requirePathOrg(c)
	if !ok {
		return
	}
	h.getScopedTrends(c, tokenusage.ScopeFilter{OrganizationID: &orgID})
}

func (h *UsageHandler) GetOrganizationUsageMembersByID(c *gin.Context) {
	orgID, ok := h.requirePathOrg(c)
	if !ok {
		return
	}
	h.getScopedMembers(c, tokenusage.ScopeFilter{OrganizationID: &orgID})
}

func (h *UsageHandler) requireMemberOrgUsageAccess(c *gin.Context) (uint, bool) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return 0, false
	}
	if h.orgDirectory == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "organization usage is restricted to administrators"})
		return 0, false
	}
	enabled, err := h.orgDirectory.FeatureEnabled(c.Request.Context(), orgID, organization.FeatureMemberUsageTransparency)
	if err != nil {
		responses.HandleError(c, err, "failed to resolve organization")
		return 0, false
	}
	if !enabled {
		c.JSON(http.StatusForbidden, gin.H{"error": "organization usage is restricted to administrators"})
		return 0, false
	}
	return orgID, true
}

func (h *UsageHandler) GetActiveOrgMemberUsage(c *gin.Context) {
	orgID, ok := h.requireMemberOrgUsageAccess(c)
	if !ok {
		return
	}
	h.getScopedUsage(c, tokenusage.ScopeFilter{OrganizationID: &orgID})
}

func (h *UsageHandler) GetActiveOrgMemberUsageTrends(c *gin.Context) {
	orgID, ok := h.requireMemberOrgUsageAccess(c)
	if !ok {
		return
	}
	h.getScopedTrends(c, tokenusage.ScopeFilter{OrganizationID: &orgID})
}

func (h *UsageHandler) GetActiveOrgMemberUsageMembers(c *gin.Context) {
	orgID, ok := h.requireMemberOrgUsageAccess(c)
	if !ok {
		return
	}
	h.getScopedMembers(c, tokenusage.ScopeFilter{OrganizationID: &orgID})
}
