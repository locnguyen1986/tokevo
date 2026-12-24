package adminusers

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/application/audit"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/responses"
)

func lifecycleCtx(c *gin.Context) context.Context {
	ctx := c.Request.Context()
	user, ok := contract.AppUserFromContext(c)
	if !ok {
		return ctx
	}
	return organization.WithActor(ctx, strconv.FormatUint(uint64(user.ID), 10))
}

type organizationDTO struct {
	ID              uint            `json:"id"`
	PublicID        string          `json:"public_id"`
	Name            string          `json:"name"`
	Slug            string          `json:"slug"`
	IsDefault       bool            `json:"is_default"`
	Archived        bool            `json:"archived"`
	ArchivedAt      *string         `json:"archived_at,omitempty"`
	EnabledFeatures map[string]bool `json:"enabled_features"`
	InternalModel   string          `json:"internal_model"`
	OwnerID         *uint           `json:"owner_id,omitempty"`
	CreatedAt       string          `json:"created_at"`
	UpdatedAt       string          `json:"updated_at"`
}

func toOrganizationDTO(o organization.Organization) organizationDTO {
	dto := organizationDTO{
		ID:              o.ID,
		PublicID:        o.PublicID,
		Name:            o.Name,
		Slug:            o.Slug,
		IsDefault:       o.IsDefault,
		Archived:        o.ArchivedAt != nil,
		EnabledFeatures: o.ResolvedFeatures(),
		InternalModel:   o.InternalModel,
		OwnerID:         o.OwnerID,
		CreatedAt:       o.CreatedAt.Format("2006-01-02T15:04:05Z"),
		UpdatedAt:       o.UpdatedAt.Format("2006-01-02T15:04:05Z"),
	}
	if o.ArchivedAt != nil {
		s := o.ArchivedAt.Format("2006-01-02T15:04:05Z")
		dto.ArchivedAt = &s
	}
	return dto
}

func (h *AdminOrganizationHandler) ListOrganizations(c *gin.Context) {
	includeArchived := c.DefaultQuery("include_archived", "true") != "false"
	orgs, err := h.organizationService.ListOrganizations(c.Request.Context(), includeArchived)
	if err != nil {
		responses.HandleError(c, err, "failed to list organizations")
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	orgs = filterOrganizations(orgs, c.Query("search"), limit)
	data := make([]organizationDTO, len(orgs))
	for i := range orgs {
		data[i] = toOrganizationDTO(orgs[i])
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

type createOrganizationRequest struct {
	Name       string `json:"name"`
	Template   string `json:"template"`
	OwnerEmail string `json:"owner_email"`
}

func (h *AdminOrganizationHandler) CreateOrganization(c *gin.Context) {
	var req createOrganizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeValidation, "invalid request body", err, "92369254-17c5-434e-ab19-7168007f8bef"), "invalid request body")
		return
	}
	if strings.TrimSpace(req.OwnerEmail) == "" {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeValidation,
			"owner_email is required: an organization with no owner cannot be administered by anyone",
			nil, "428ad9f2-7bf0-488c-9bef-6644e5679dee"), "owner_email is required")
		return
	}
	org, err := h.organizationService.CreateOrganization(lifecycleCtx(c), req.Name, req.Template, req.OwnerEmail)
	if err != nil {
		responses.HandleError(c, err, "failed to create organization")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": toOrganizationDTO(*org)})
}

type organizationMembershipDTO struct {
	organizationDTO
	Role string `json:"role"`
}

func toOrganizationMembershipDTO(m organization.OrganizationMembershipView) organizationMembershipDTO {
	return organizationMembershipDTO{
		organizationDTO: toOrganizationDTO(m.Organization),
		Role:            string(m.Role),
	}
}

func (h *AdminOrganizationHandler) ListOrganizationsSelfServe(c *gin.Context) {
	user, ok := contract.AppUserFromContext(c)
	if !ok || user == nil {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeUnauthorized, "authenticated user is required", nil, "34f9f7fd-4153-42e6-b8ba-f9d18562eaa1"),
			"authenticated user is required")
		return
	}
	memberships, err := h.organizationService.ListOrganizationsForUser(c.Request.Context(), user.ID)
	if err != nil {
		responses.HandleError(c, err, "failed to list organizations")
		return
	}
	data := make([]organizationMembershipDTO, 0, len(memberships))
	for _, membership := range memberships {
		if h.workspaceOrganization == "" || membership.Organization.PublicID == h.workspaceOrganization {
			data = append(data, toOrganizationMembershipDTO(membership))
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": data})
}

type createOrganizationSelfServeRequest struct {
	Name     string `json:"name"`
	Template string `json:"template"`
}

func (h *AdminOrganizationHandler) CreateOrganizationSelfServe(c *gin.Context) {
	user, ok := contract.AppUserFromContext(c)
	if !ok || user == nil {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeUnauthorized, "authenticated user is required", nil, "3a659940-2ead-4350-a355-927c4394c1e8"),
			"authenticated user is required")
		return
	}
	if h.workspaceOrganization != "" {
		responses.HandleNewError(c, platformerrors.ErrorTypeForbidden, "workspace creation is disabled", "fa138d49-91db-4eb3-9582-6357faaad220")
		return
	}
	var req createOrganizationSelfServeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeValidation, "invalid request body", err, "ba5f7ce3-4a00-4604-b089-b92f1364fa8b"), "invalid request body")
		return
	}
	org, err := h.organizationService.CreateOrganizationForUser(c.Request.Context(), req.Name, req.Template, user.ID)
	if err != nil {
		responses.HandleError(c, err, "failed to create organization")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": toOrganizationDTO(*org)})
}

func (h *AdminOrganizationHandler) GetOrganizationFeatures(c *gin.Context) {
	id, ok := parseOrgID(c)
	if !ok {
		return
	}
	features, err := h.organizationService.GetOrganizationFeatures(c.Request.Context(), id)
	if err != nil {
		responses.HandleError(c, err, "failed to get organization features")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"features": features}})
}

type updateOrganizationFeaturesRequest struct {
	Features map[string]bool `json:"features"`
}

func (h *AdminOrganizationHandler) UpdateOrganizationFeatures(c *gin.Context) {
	id, ok := parseOrgID(c)
	if !ok {
		return
	}
	var req updateOrganizationFeaturesRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Features) == 0 {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeValidation, "request body must carry a non-empty features map", err,
			"8433bc7c-c523-4c4c-bda6-d1056dc48366"), "invalid request body")
		return
	}
	before, _ := h.organizationService.GetOrganizationFeatures(c.Request.Context(), id)
	features, err := h.organizationService.UpdateOrganizationFeatures(c.Request.Context(), id, req.Features)
	h.auditFeatureToggle(c, id, req.Features, before, err)
	if err != nil {
		responses.HandleError(c, err, "failed to update organization features")
		return
	}
	h.capture.Invalidate(id)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"features": features}})
}

func (h *AdminOrganizationHandler) GetOrganizationInternalModel(c *gin.Context) {
	id, ok := parseOrgID(c)
	if !ok {
		return
	}
	model := h.organizationService.ResolveInternalModel(c.Request.Context(), &id)
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"internal_model": model}})
}

type updateOrganizationInternalModelRequest struct {
	InternalModel string `json:"internal_model"`
}

func (h *AdminOrganizationHandler) UpdateOrganizationInternalModel(c *gin.Context) {
	id, ok := parseOrgID(c)
	if !ok {
		return
	}
	var req updateOrganizationInternalModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeValidation, "invalid request body", err, "6c686491-68ba-4354-a29b-6e5bb8bd3a1d"), "invalid request body")
		return
	}
	model, err := h.organizationService.UpdateOrganizationInternalModel(c.Request.Context(), id, req.InternalModel)
	if err != nil {
		responses.HandleError(c, err, "failed to update organization internal model")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"internal_model": model}})
}

type updateOrganizationRequest struct {
	Name string `json:"name"`
}

func (h *AdminOrganizationHandler) UpdateOrganization(c *gin.Context) {
	id, ok := parseOrgID(c)
	if !ok {
		return
	}
	var req updateOrganizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeValidation, "invalid request body", err, "4a5d8fed-85d3-4adb-8d2a-61705b0008a7"), "invalid request body")
		return
	}
	org, err := h.organizationService.UpdateOrganization(lifecycleCtx(c), id, req.Name)
	if err != nil {
		responses.HandleError(c, err, "failed to update organization")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": toOrganizationDTO(*org)})
}

func (h *AdminOrganizationHandler) ArchiveOrganization(c *gin.Context) {
	id, ok := parseOrgID(c)
	if !ok {
		return
	}
	org, err := h.organizationService.ArchiveOrganization(lifecycleCtx(c), id)
	if err != nil {
		responses.HandleError(c, err, "failed to archive organization")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": toOrganizationDTO(*org)})
}

func (h *AdminOrganizationHandler) UnarchiveOrganization(c *gin.Context) {
	id, ok := parseOrgID(c)
	if !ok {
		return
	}
	org, err := h.organizationService.UnarchiveOrganization(lifecycleCtx(c), id)
	if err != nil {
		responses.HandleError(c, err, "failed to unarchive organization")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": toOrganizationDTO(*org)})
}

type addOrganizationAdminRequest struct {
	Email string `json:"email"`
}

func (h *AdminOrganizationHandler) AddOrganizationAdmin(c *gin.Context) {
	id, ok := parseOrgID(c)
	if !ok {
		return
	}
	var req addOrganizationAdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeValidation, "invalid request body", err, "2f52c39c-6f3b-40fc-a756-caf9779a872b"), "invalid request body")
		return
	}
	var actingUserID uint
	if u, ok := contract.AppUserFromContext(c); ok && u != nil {
		actingUserID = u.ID
	}
	member, err := h.organizationService.AddOrganizationAdmin(c.Request.Context(), id, req.Email, actingUserID)
	if err != nil {
		responses.HandleError(c, err, "failed to add organization admin")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": h.memberDTOWithOwnership(c.Request.Context(), id, *member)})
}

type setOrganizationOwnerRequest struct {
	Email string `json:"email"`
}

func (h *AdminOrganizationHandler) SetOrganizationOwner(c *gin.Context) {
	id, ok := parseOrgID(c)
	if !ok {
		return
	}
	var req setOrganizationOwnerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeValidation, "invalid request body", err, "38b3f084-c52e-4d68-aa04-a31ce8cfc474"), "invalid request body")
		return
	}
	var actingUserID uint
	if u, ok := contract.AppUserFromContext(c); ok && u != nil {
		actingUserID = u.ID
	}
	member, err := h.organizationService.SetOrganizationOwner(c.Request.Context(), id, req.Email, actingUserID)
	if err != nil {
		responses.HandleError(c, err, "failed to set organization owner")
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": h.memberDTOWithOwnership(c.Request.Context(), id, *member)})
}

func (h *AdminOrganizationHandler) memberDTOWithOwnership(ctx context.Context, orgID uint, member organization.Member) organizationMemberDTO {
	dto := toOrganizationMemberDTO(member)
	if org, err := h.organizationService.GetOrganizationByID(ctx, orgID); err == nil && org != nil {
		dto.IsOwner = org.OwnerID != nil && *org.OwnerID == member.UserID
	}
	return dto
}

func parseOrgID(c *gin.Context) (uint, bool) {
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id64 == 0 {
		responses.HandleError(c, platformerrors.NewError(c.Request.Context(), platformerrors.LayerHandler,
			platformerrors.ErrorTypeValidation, "invalid organization id", err, "c201bd57-e069-4925-ba31-658e8c03e820"), "invalid organization id")
		return 0, false
	}
	return uint(id64), true
}

func (h *AdminOrganizationHandler) auditFeatureToggle(c *gin.Context, orgID uint, requested map[string]bool, before map[string]bool, err error) {
	if h.audit == nil {
		return
	}
	prior := map[string]bool{}
	for k := range requested {
		prior[k] = before[k]
	}
	entry := audit.AdminAuditEntry{Action: "organization.features.update", Resource: "organization",
		ResourceID: strconv.FormatUint(uint64(orgID), 10), Payload: gin.H{"before": prior, "after": requested},
		StatusCode: http.StatusOK, IPAddress: c.ClientIP(), UserAgent: c.Request.UserAgent(), Error: err}
	if err != nil {
		entry.StatusCode = http.StatusBadRequest
	}
	if ar, ok := contract.AuthorizedRequestFromContext(c); ok {
		entry.AdminUserID, entry.AdminEmail = strconv.FormatInt(ar.Principal.ID, 10), ar.Principal.Email
	}
	h.audit.Log(c.Request.Context(), entry)
}
