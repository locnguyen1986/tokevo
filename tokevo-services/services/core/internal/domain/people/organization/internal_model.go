package organization

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"tokevo/contract/utils/platformerrors"
)

const maxInternalModelLen = 128

var internalModelPattern = regexp.MustCompile(`^[A-Za-z0-9._:/\-]+$`)

func (s *Service) ResolveInternalModel(ctx context.Context, orgID *uint) string {
	if s == nil || orgID == nil || *orgID == 0 {
		return ""
	}
	org, err := s.store.GetOrganizationByID(ctx, *orgID)
	if err != nil || org == nil {
		return ""
	}
	return strings.TrimSpace(org.InternalModel)
}

func (s *Service) UpdateOrganizationInternalModel(ctx context.Context, orgID uint, model string) (string, error) {
	model = strings.TrimSpace(model)
	if len(model) > maxInternalModelLen {
		return "", platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			fmt.Sprintf("model id too long (max %d)", maxInternalModelLen), nil, "c61f0a83-2d5e-4b97-8e34-71a9d6f2b058")
	}
	if model != "" && !internalModelPattern.MatchString(model) {
		return "", platformerrors.NewError(ctx, platformerrors.LayerDomain, platformerrors.ErrorTypeValidation,
			fmt.Sprintf("invalid model id %q", model), nil, "0e9b47d2-86f1-4c3a-a5d0-3b7e18c4f926")
	}

	org, err := s.requireOrg(ctx, orgID)
	if err != nil {
		return "", err
	}
	if err := s.store.SetOrganizationInternalModel(ctx, org.ID, model); err != nil {
		return "", err
	}
	updated, err := s.store.GetOrganizationByID(ctx, org.ID)
	if err != nil || updated == nil {
		return model, nil
	}
	return updated.InternalModel, nil
}
