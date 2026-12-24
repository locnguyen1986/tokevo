package mebootstrap

import (
	"context"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/responses"
)

type orgFeatureReader interface {
	IsOrgMember(ctx context.Context, organizationID, userID uint) (bool, error)
	GetOrganizationFeatures(ctx context.Context, orgID uint) (map[string]bool, error)
}

// OrgFeaturesHandler serves the current user's resolved per-org feature map
// so the frontend can gate navigation and routes. Kept separate from the
// bootstrap Handler so wiring stays additive.
type OrgFeaturesHandler struct {
	organizations orgFeatureReader
}

func NewOrgFeaturesHandler(organizations *organization.Service) *OrgFeaturesHandler {
	return &OrgFeaturesHandler{organizations: organizations}
}

// OrgFeatures returns the active organization's resolved feature map. The
// org is pinned in the gin context by the auth middleware; a missing/zero
// org resolves to the default org inside the service.
//
// The organization in the token can be one the caller named in the request
// when they have none of their own, so a person must be a member of it.
func (h *OrgFeaturesHandler) OrgFeatures(c *gin.Context) {
	orgID := uint(0)
	if v, ok := c.Get("organization_id"); ok {
		if id, ok := v.(uint); ok {
			orgID = id
		}
	}
	if ar, ok := contract.AuthorizedRequestFromContext(c); orgID != 0 && (!ok || ar.Principal.ServiceAccountID == "") {
		userID, _ := strconv.ParseUint(c.GetString("user_id"), 10, 64)
		member, err := h.organizations.IsOrgMember(c.Request.Context(), orgID, uint(userID))
		if err != nil {
			responses.HandleError(c, err, "failed to verify organization access")
			return
		}
		if !member {
			responses.HandleNewError(c, platformerrors.ErrorTypeForbidden, "organization is outside your access", "0924ea70-e387-4ea4-a6f7-9a24c528f3ab")
			return
		}
	}
	features, err := h.organizations.GetOrganizationFeatures(c.Request.Context(), orgID)
	if err != nil {
		responses.HandleError(c, err, "failed to resolve organization features")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"organization_id": orgID,
		"features":        features,
	})
}
