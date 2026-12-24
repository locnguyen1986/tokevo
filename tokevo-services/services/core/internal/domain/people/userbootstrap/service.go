package userbootstrap

import (
	"context"
	"strings"

	"tokevo/core/internal/domain/people/organization"
)

type Input struct {
	UserID             uint
	Email              string
	Username           string
	EmailVerified      bool
	OnboardingEligible bool
}

type Result struct {
	UserID          uint
	OrgAutoEnrolled bool
}

type Service struct {
	orgs *organization.Service
}

func NewService(orgs *organization.Service) *Service {
	return &Service{orgs: orgs}
}

func (s *Service) Materialize(ctx context.Context, in Input) (Result, error) {
	result := Result{UserID: in.UserID}
	if s == nil || in.UserID == 0 {
		return result, nil
	}
	email := strings.TrimSpace(in.Email)

	if s.orgs != nil && email != "" && in.EmailVerified && in.OnboardingEligible {
		enrolled, err := s.orgs.AutoEnrollIfAllowed(ctx, in.UserID, email)
		if err != nil {
			return result, err
		}
		result.OrgAutoEnrolled = enrolled
	}

	return result, nil
}
