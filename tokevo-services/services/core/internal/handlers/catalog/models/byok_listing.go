package models

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/routing/orgcredential"
	"tokevo/core/internal/handlers/inference/modelroute"
	modelresponses "tokevo/core/internal/responses/model"
)

type byokModelSource interface {
	MemberModels(ctx context.Context, orgID uint) (bool, orgcredential.Settings, []orgcredential.MemberModel, error)
}

func (ModelRoute *ModelRoute) appendBYOKModels(reqCtx *gin.Context, items []modelresponses.ModelResponse, aliases map[string]string) []modelresponses.ModelResponse {
	if ModelRoute.byokModels == nil {
		return items
	}
	orgID := modelroute.OrganizationOf(reqCtx)
	if orgID == 0 {
		return items
	}
	enabled, _, models, err := ModelRoute.byokModels.MemberModels(reqCtx.Request.Context(), orgID)
	if err != nil || !enabled {
		return items
	}
	listed := make(map[string]bool, len(items))
	for _, it := range items {
		listed[it.ID] = true
	}
	now := time.Now().Unix()
	for _, m := range models {
		alias := aliases[m.ModelPublicID]
		if listed[m.ModelPublicID] || (alias != "" && listed[alias]) || m.Status != orgcredential.StatusActive || domainmodel.IsVoiceModelID(m.ModelPublicID) {
			continue
		}
		listed[m.ModelPublicID] = true
		items = append(items, modelresponses.ModelResponse{
			ID:               m.ModelPublicID,
			Object:           "model",
			Created:          now,
			OwnedBy:          "org-key:" + m.Kind,
			ModelDisplayName: m.ModelPublicID,
			DisplayName:      m.ModelPublicID,
		})
	}
	return items
}
