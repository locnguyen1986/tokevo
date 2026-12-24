package adminusers

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/people/persondirectory"
)

type PlatformRoleReader interface {
	PlatformRoleHolders(ctx context.Context, roles []string) (map[uint][]string, error)
	PlatformRoleNames(ctx context.Context) ([]string, error)
}

type orgTeamRefDTO struct {
	ID       uint   `json:"id"`
	PublicID string `json:"public_id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
}

func splitCSV(raw string) []string {
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		v := strings.ToLower(strings.TrimSpace(part))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func validPlatformRoleValue(v string) bool {
	if v == "" || len(v) > 64 {
		return false
	}
	for _, r := range v {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func (h *PersonHandler) applyDirectoryFilters(c *gin.Context, q *persondirectory.ListQuery) (empty bool, ok bool) {
	ctx := c.Request.Context()

	orgRef := strings.TrimSpace(c.Query("org_id"))
	if orgRef != "" {
		id, err := h.directory.ResolveOrganization(ctx, orgRef)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve organization"})
			return false, false
		}
		if id == 0 {
			empty = true
		}
		q.OrgID = id
		q.IncludeDisabled = isTruthy(c.Query("include_disabled"))
	}

	if teamRef := strings.TrimSpace(c.Query("team_id")); teamRef != "" {
		if orgRef == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "team_id requires org_id"})
			return false, false
		}
		var teamID uint
		if q.OrgID > 0 {
			id, err := h.directory.ResolveTeam(ctx, q.OrgID, teamRef)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve team"})
				return false, false
			}
			teamID = id
		}
		if teamID == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "team_id is not a team of org_id"})
			return false, false
		}
		q.TeamID = teamID
		q.IncludeDescendants = isTruthy(c.Query("include_descendants"))
	}

	if raw := strings.TrimSpace(c.Query("org_role")); raw != "" {
		roles := splitCSV(raw)
		for _, r := range roles {
			if !persondirectory.ValidOrgRole(r) {
				c.JSON(http.StatusBadRequest, gin.H{
					"error": "unknown org_role " + r + " (owner, admin, billing_admin, member)",
				})
				return false, false
			}
		}
		q.OrgRoles = roles
	}

	if raw := strings.TrimSpace(c.Query("platform_role")); raw != "" {
		roles := splitCSV(raw)
		for _, r := range roles {
			if !validPlatformRoleValue(r) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid platform_role " + r})
				return false, false
			}
		}
		reader, _ := h.authDir.(PlatformRoleReader)
		if reader == nil {
			c.JSON(http.StatusBadGateway, gin.H{
				"error": "cannot apply the platform_role filter: auth is not configured",
			})
			return false, false
		}
		var ask []string
		for _, r := range roles {
			if r == persondirectory.PlatformRoleNone {
				ask = nil
				break
			}
			ask = append(ask, r)
		}
		holders, err := reader.PlatformRoleHolders(ctx, ask)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{
				"error": "cannot apply the platform_role filter: auth did not answer who holds platform roles",
			})
			return false, false
		}
		f := persondirectory.ResolvePlatformRoleFilter(roles, holders)
		sort.Slice(f.IDs, func(i, j int) bool { return f.IDs[i] < f.IDs[j] })
		q.PlatformRole = &f
	}
	return empty, true
}

// ListOrganizationTeams serves GET /v1/admin/organizations/:id/teams — the
// console's Team picker. :id accepts the numeric id or the org public id.
//
// @Summary      List an organization's teams (names only)
// @Description  Platform console Team filter: id, public id, name, parent, archived and path. No roster or usage.
// @Tags         Admin People
// @Produce      json
// @Param        id   path      string  true  "Organization id or public id"
// @Success      200  {object}  map[string]interface{}
// @Failure      404  {object}  map[string]interface{}
// @Router       /v1/admin/organizations/{id}/teams [get]
func (h *PersonHandler) ListOrganizationTeams(c *gin.Context) {
	if h == nil || h.directory == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "directory unavailable"})
		return
	}
	ctx := c.Request.Context()
	ref := strings.TrimSpace(c.Param("id"))
	orgID, err := h.directory.ResolveOrganization(ctx, ref)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve organization"})
		return
	}
	if orgID == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "organization not found"})
		return
	}
	teams, err := h.directory.OrgTeams(ctx, orgID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list teams"})
		return
	}
	if teams == nil {
		teams = []persondirectory.OrgTeam{}
	}
	c.JSON(http.StatusOK, gin.H{"data": teams, "total": len(teams), "organization_id": orgID})
}

// ListPlatformRoles serves GET /v1/admin/directory/platform-roles — the
// Platform role filter's choices, from auth's catalog rather than a list
// compiled into the console.
//
// @Summary      List platform-scope role names
// @Tags         Admin People
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Failure      502  {object}  map[string]interface{}
// @Router       /v1/admin/directory/platform-roles [get]
func (h *PersonHandler) ListPlatformRoles(c *gin.Context) {
	reader, _ := h.authDir.(PlatformRoleReader)
	if reader == nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "auth is not configured"})
		return
	}
	names, err := reader.PlatformRoleNames(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "auth did not answer the platform role catalog"})
		return
	}
	if names == nil {
		names = []string{}
	}
	c.JSON(http.StatusOK, gin.H{"data": names, "total": len(names)})
}

func toOrgTeamRefDTOs(in []persondirectory.TeamRef) []orgTeamRefDTO {
	out := make([]orgTeamRefDTO, 0, len(in))
	for _, t := range in {
		out = append(out, orgTeamRefDTO{ID: t.ID, PublicID: t.PublicID, Name: t.Name, Path: t.Path})
	}
	return out
}

func filterOrganizations(orgs []organization.Organization, search string, limit int) []organization.Organization {
	needle := strings.ToLower(strings.TrimSpace(search))
	if needle == "" && limit <= 0 {
		return orgs
	}
	out := make([]organization.Organization, 0, len(orgs))
	for _, o := range orgs {
		if needle != "" &&
			!strings.Contains(strings.ToLower(o.Name), needle) &&
			!strings.Contains(strings.ToLower(o.Slug), needle) &&
			!strings.Contains(strings.ToLower(o.PublicID), needle) {
			continue
		}
		out = append(out, o)
	}
	if needle != "" {
		sort.SliceStable(out, func(i, j int) bool { return !out[i].IsPersonal && out[j].IsPersonal })
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
