package billing

import (
	"context"
	"errors"
	"fmt"

	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/usagetracking"
)

type LimitReserver struct {
	svc *usagelimits.Service
}

var _ billingadmission.LimitReserver = (*LimitReserver)(nil)

func NewLimitReserver(svc *usagelimits.Service) *LimitReserver {
	return &LimitReserver{svc: svc}
}

func (r *LimitReserver) Reserve(ctx context.Context, req billingadmission.LimitReserveRequest) (billingadmission.LimitReservation, error) {
	if r == nil || r.svc == nil {
		return billingadmission.LimitReservation{Allowed: true}, nil
	}

	subject := usagelimits.Subject{UserID: req.UserID, TeamID: req.TeamID, Agent: req.Agent, Tags: req.Tags, MalformedTagKeys: req.MalformedTagKeys}
	if req.OrganizationID != nil {
		subject.OrganizationID = req.OrganizationID
	}

	amount := usagelimits.Amount{
		Requests:    1,
		TotalTokens: req.EstimatedInputToks + req.EstimatedOutputToks,
	}

	if req.EstimatedCostUSD != nil {
		amount.CostUSD = *req.EstimatedCostUSD
	} else {
		amount.CostUSD = usagetracking.EstimateCost(usagetracking.UsageEvent{Model: req.Model, Provider: req.Provider, InputTokens: int(req.EstimatedInputToks), OutputTokens: int(req.EstimatedOutputToks), TotalTokens: int(amount.TotalTokens)})
	}
	result, err := r.svc.CheckAndReserve(ctx, usagelimits.CheckRequest{
		Subject: subject,
		Match: usagelimits.Match{
			Provider: req.Provider,
			Model:    req.Model,
			Source:   req.Source,
			OrgKey:   req.OrgKey,
		},
		Amount: amount,
	})
	if err != nil {
		var breach *usagelimits.LimitExceededError
		if errors.As(err, &breach) {
			return billingadmission.LimitReservation{Allowed: false, Err: err}, nil
		}
		return billingadmission.LimitReservation{}, fmt.Errorf("usage-limit reservation failed: %w", err)
	}
	if result == nil {
		return billingadmission.LimitReservation{Allowed: true}, nil
	}
	if !result.Allowed {
		return billingadmission.LimitReservation{
			Allowed: false,
			Err:     &usagelimits.LimitExceededError{Result: result},
		}, nil
	}
	reservation := billingadmission.LimitReservation{
		Allowed: true,
		GroupID: result.ReservationGroupID,
	}
	if h := usagelimits.HeadroomAfter(result, amount); h != nil {
		reservation.Headroom = &billingadmission.BudgetHeadroom{RemainingUSD: h.RemainingUSD, ResetAt: h.ResetAt}
	}
	return reservation, nil
}

func (r *LimitReserver) Cancel(ctx context.Context, groupID string) error {
	if r == nil || r.svc == nil || groupID == "" {
		return nil
	}
	if err := r.svc.CancelReservationGroup(ctx, groupID); err != nil {
		return fmt.Errorf("cancel usage-limit reservation %s: %w", groupID, err)
	}
	return nil
}
