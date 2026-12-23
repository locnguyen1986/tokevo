package adminusers

import (
	"context"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"tokevo/contract"
	"tokevo/contract/serviceruntime"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/content/capture"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/people/user"
	"tokevo/core/internal/responses"
)

func activeOrgID(c *gin.Context) uint {
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok && ar.Principal.OrgID > 0 {
		return uint(ar.Principal.OrgID)
	}
	return 0
}

type SuspendedAccounts interface {
	AllDisabledUserIDs(ctx context.Context) (map[uint]bool, error)
}

type AdminOrganizationHandler struct {
	workspaceOrganization string
	organizationService   *organization.Service
	userService           *user.Service
	suspended             SuspendedAccounts
	audit                 *audit.AdminAuditLogger
	capture               *capture.Service
}

func NewAdminOrganizationHandler(organizationService *organization.Service, userService *user.Service, suspended SuspendedAccounts, auditLogger *audit.AdminAuditLogger, captureSvc *capture.Service) *AdminOrganizationHandler {
	return &AdminOrganizationHandler{organizationService: organizationService, userService: userService, suspended: suspended,
		audit: auditLogger, capture: captureSvc, workspaceOrganization: serviceruntime.Env("WORKSPACE_ORGANIZATION", "")}
}

type organizationMemberDTO struct {
	ID             string `json:"id"`
	InternalID     uint   `json:"internal_id"`
	OrganizationID uint   `json:"organization_id"`
	UserID         uint   `json:"user_id"`
	Role           string `json:"role"`
	// IsOwner marks the org's single owner. The roster row still carries role
	// "admin" (organization_members.role is what the CHECK allows and what the
	// service writes) — ownership lives on organizations.owner_id and in the
	// RBAC owner grant, so it has to be reported separately or the UI cannot
	// tell an owner from any other admin.
	IsOwner bool `json:"is_owner,omitempty"`
	// Suspended marks rows from the suspended-members listing; the roster
	// itself leaves suspended accounts out.
	Suspended bool `json:"suspended,omitempty"`
	// DisabledAt is set while the member is disabled in this organization;
	// null otherwise.
	DisabledAt *string `json:"disabled_at"`
	// Teams is present only with ?include=teams: the member's non-archived
	// team places in this org, [] when none.
	Teams *[]memberTeamDTO `json:"teams,omitempty"`
	// LastLoginAt is the member's last sign-in (users.last_login_at), listed
	// only for the owner and admins (People settings' "Never signed in" and
	// "Idle 14d+" filters); omitted for everyone else.
	LastLoginAt *string `json:"last_login_at,omitempty"`
	// IsSelf marks the caller's own row on the active-org roster, so a client
	// never has to compare its own identity token's subject (a Keycloak UUID
	// on real logins) with the numeric user_id.
	IsSelf bool `json:"is_self,omitempty"`
	// SyncState is "pending" while the member's latest membership change has
	// not reached auth yet, "rejected" when auth refused it; omitted when
	// applied. Listed for the owner and admins only.
	SyncState string `json:"sync_state,omitempty"`
	Email     string `json:"email,omitempty"`
	Name      string `json:"name,omitempty"`
	JoinedAt  string `json:"joined_at"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// memberTeamDTO is one team place on the roster (include=teams).
type memberTeamDTO struct {
	ID       uint   `json:"id"`
	PublicID string `json:"public_id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
}

func toOrganizationMemberDTO(m organization.Member) organizationMemberDTO {
	var disabledAt *string
	if m.DisabledAt != nil {
		v := m.DisabledAt.UTC().Format("2006-01-02T15:04:05Z")
		disabledAt = &v
	}
	return organizationMemberDTO{
		DisabledAt:     disabledAt,
		ID:             m.PublicID,
		InternalID:     m.ID,
		OrganizationID: m.OrganizationID,
		UserID:         m.UserID,
		Role:           string(m.Role),
		JoinedAt:       m.JoinedAt.Format("2006-01-02T15:04:05Z"),
		CreatedAt:      m.CreatedAt.Format("2006-01-02T15:04:05Z"),
		UpdatedAt:      m.UpdatedAt.Format("2006-01-02T15:04:05Z"),
	}
}

func (h *AdminOrganizationHandler) enrichMemberDTOs(ctx context.Context, members []organization.Member) []organizationMemberDTO {
	var ownerID uint
	if len(members) > 0 {
		if org, err := h.organizationService.GetOrganizationByID(ctx, members[0].OrganizationID); err == nil && org != nil && org.OwnerID != nil {
			ownerID = *org.OwnerID
		}
	}
	profiles := h.memberProfiles(ctx, members)
	data := make([]organizationMemberDTO, len(members))
	for i := range members {
		dto := toOrganizationMemberDTO(members[i])
		dto.IsOwner = ownerID != 0 && members[i].UserID == ownerID
		if u := profiles[members[i].UserID]; u != nil {
			if u.Email != nil {
				dto.Email = *u.Email
			}
			if u.LastLoginAt != nil {
				v := u.LastLoginAt.UTC().Format("2006-01-02T15:04:05Z")
				dto.LastLoginAt = &v
			}
			switch {
			case u.Name != nil && *u.Name != "":
				dto.Name = *u.Name
			case u.Username != nil:
				dto.Name = *u.Username
			}
		}
		data[i] = dto
	}
	return data
}

func (h *AdminOrganizationHandler) memberProfiles(ctx context.Context, members []organization.Member) map[uint]*user.User {
	if h.userService == nil || len(members) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(members))
	seen := make(map[uint]struct{}, len(members))
	for i := range members {
		if _, dup := seen[members[i].UserID]; dup {
			continue
		}
		seen[members[i].UserID] = struct{}{}
		ids = append(ids, members[i].UserID)
	}
	res, err := h.userService.List(ctx, user.ListParams{IDs: ids})
	if err != nil {
		log.Warn().Err(err).Int("members", len(ids)).Msg("member directory: profile batch failed; rendering the roster without names")
		return nil
	}
	if res == nil {
		return nil
	}
	profiles := make(map[uint]*user.User, len(res.Users))
	for _, u := range res.Users {
		if u != nil {
			profiles[u.ID] = u
		}
	}
	return profiles
}

func (h *AdminOrganizationHandler) ListActiveOrgMembers(c *gin.Context) {
	if activeOrgID(c) == 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "no active organization", "f3c0a180-8288-4782-8d14-c71b009e6f0f")
		return
	}
	ctx := c.Request.Context()
	members, err := h.organizationService.ListMembersForOrg(ctx, activeOrgID(c))
	if err != nil {
		responses.HandleError(c, err, "failed to list organization members")
		return
	}
	administers := h.callerAdministersRoster(ctx, c, members)
	if !administers {
		members = withoutDisabled(members)
	}
	data := h.enrichMemberDTOs(ctx, withoutSuspended(members, h.suspendedMembers(ctx, members)))
	caller := actingUserID(c)
	for i := range data {
		data[i].IsSelf = caller != 0 && data[i].UserID == caller
		if !administers {
			data[i].LastLoginAt = nil
		}
	}
	if administers {
		h.attachSyncStates(ctx, activeOrgID(c), data)
	}
	if includesTeams(c.Query("include")) {
		teams, err := h.organizationService.ListMemberTeamsForOrg(ctx, activeOrgID(c))
		if err != nil {
			responses.HandleError(c, err, "failed to list member teams")
			return
		}
		attachMemberTeams(data, teams)
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (h *AdminOrganizationHandler) ListActiveOrgSuspendedMembers(c *gin.Context) {
	if activeOrgID(c) == 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "no active organization", "5a9d3e71-2c48-4b6f-8e15-7f0c2d9b4a63")
		return
	}
	if h.suspended == nil {
		responses.HandleNewError(c, platformerrors.ErrorTypeExternal, "auth service not configured", "c4f81b2e-9d37-4a05-b6e2-1e8a7d3f5c90")
		return
	}
	ctx := c.Request.Context()
	members, err := h.organizationService.ListMembersForOrg(ctx, activeOrgID(c))
	if err != nil {
		responses.HandleError(c, err, "failed to list organization members")
		return
	}
	disabled, err := h.suspended.AllDisabledUserIDs(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("suspended members: auth did not say which accounts are suspended")
		responses.HandleNewError(c, platformerrors.ErrorTypeExternal, "auth did not answer which accounts are suspended", "e2b7a4c9-6f13-4d80-a5e1-8c3f9b0d7e24")
		return
	}
	kept := make([]organization.Member, 0, len(disabled))
	for i := range members {
		if disabled[members[i].UserID] {
			kept = append(kept, members[i])
		}
	}
	data := h.enrichMemberDTOs(ctx, kept)
	for i := range data {
		data[i].Suspended = true
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

func (h *AdminOrganizationHandler) suspendedMembers(ctx context.Context, members []organization.Member) map[uint]bool {
	if h.suspended == nil || len(members) == 0 {
		return nil
	}
	disabled, err := h.suspended.AllDisabledUserIDs(ctx)
	if err != nil {
		log.Warn().Err(err).Int("members", len(members)).Msg("member directory: auth did not say which accounts are suspended; listing every member")
		return nil
	}
	return disabled
}

func withoutSuspended(members []organization.Member, suspended map[uint]bool) []organization.Member {
	if len(suspended) == 0 {
		return members
	}
	kept := make([]organization.Member, 0, len(members))
	for i := range members {
		if !suspended[members[i].UserID] {
			kept = append(kept, members[i])
		}
	}
	return kept
}

func (h *AdminOrganizationHandler) UpsertActiveOrgMember(c *gin.Context) {
	userID64, err := strconv.ParseUint(c.Param("user_id"), 10, 64)
	if err != nil || userID64 == 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "invalid user_id", "4c1d9e2a-6b70-4f31-8a2e-0d5b7c9e1f20")
		return
	}
	var req struct {
		Role organization.Role `json:"role" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, err.Error(), "5d2e0f3b-7c81-4a42-9b3f-1e6c8da0f231")
		return
	}
	change, err := h.organizationService.ChangeMemberRoleAs(c.Request.Context(), activeOrgID(c), actingUserID(c), uint(userID64), req.Role)
	h.auditMemberAction(c, "org_member_role_change", uint(userID64), gin.H{"role": req.Role}, err)
	if err != nil {
		respondMemberMutationError(c, err, "failed to upsert organization member")
		return
	}
	respondMemberChange(c, change)
}

func (h *AdminOrganizationHandler) RemoveActiveOrgMember(c *gin.Context) {
	userID64, err := strconv.ParseUint(c.Param("user_id"), 10, 64)
	if err != nil || userID64 == 0 {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, "invalid user_id", "6e3f1a4c-8d92-4b53-ac40-2f7d9eb1a342")
		return
	}
	pending, err := h.organizationService.RemoveMemberAs(c.Request.Context(), activeOrgID(c), actingUserID(c), uint(userID64))
	h.auditMemberAction(c, "org_member_remove", uint(userID64), nil, err)
	if err != nil {
		respondMemberMutationError(c, err, "failed to remove organization member")
		return
	}
	if pending {
		c.JSON(http.StatusAccepted, gin.H{"state": organization.FactPending})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AdminOrganizationHandler) GetActiveOrgSettings(c *gin.Context) {
	ctx := c.Request.Context()
	orgID := activeOrgID(c)
	domains, err := h.organizationService.GetAllowedEmailDomainsForOrg(ctx, orgID)
	if err != nil {
		responses.HandleError(c, err, "failed to get organization settings")
		return
	}
	if domains == nil {
		domains = []string{}
	}
	c.JSON(http.StatusOK, gin.H{
		"allowed_email_domains": domains,
	})
}

func (h *AdminOrganizationHandler) UpdateActiveOrgSettings(c *gin.Context) {
	ctx := c.Request.Context()
	orgID := activeOrgID(c)
	var req struct {
		AllowedEmailDomains *[]string `json:"allowed_email_domains"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.HandleNewError(c, platformerrors.ErrorTypeValidation, err.Error(), "7f401b5d-9ea3-4c64-bd51-3a8e0fc2b453")
		return
	}

	var domains []string
	var err error
	if req.AllowedEmailDomains != nil {
		domains, err = h.organizationService.UpdateAllowedEmailDomainsForOrg(ctx, orgID, *req.AllowedEmailDomains)
	} else {
		domains, err = h.organizationService.GetAllowedEmailDomainsForOrg(ctx, orgID)
	}
	if err != nil {
		responses.HandleError(c, err, "failed to update organization settings")
		return
	}
	if domains == nil {
		domains = []string{}
	}

	c.JSON(http.StatusOK, gin.H{
		"allowed_email_domains": domains,
	})
}

func (h *AdminOrganizationHandler) BackfillActiveOrgMembers(c *gin.Context) {
	created, err := h.organizationService.BackfillMembersForOrg(c.Request.Context(), activeOrgID(c))
	if err != nil {
		responses.HandleError(c, err, "failed to backfill organization members")
		return
	}
	c.JSON(http.StatusOK, gin.H{"created": created})
}
