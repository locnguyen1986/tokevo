package billingsettle

import (
	"fmt"

	"github.com/google/uuid"

	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingcharge"
)

func envelopeRowFor(a *billingattempt.Attempt, res Resolution) (billingcharge.Row, error) {
	if res.ChargeEventID == nil || *res.ChargeEventID == uuid.Nil {
		return billingcharge.Row{}, fmt.Errorf(
			"billingsettle: attempt %s has no charge_event_id, so it has no authorization to "+
				"resolve; only a CREDIT_AUTHORIZED attempt produces a CAPTURE or RELEASE (AT-22)",
			a.ExecutionID)
	}
	if res.FenceToken <= 0 {
		return billingcharge.Row{}, fmt.Errorf(
			"billingsettle: attempt %s would emit an envelope with fence token %d; AT-19 requires "+
				"a positive token on a CAPTURE or RELEASE so billing can refuse a lower one (AZ-22)",
			a.ExecutionID, res.FenceToken)
	}

	clientReq := ""
	if a.ClientRequestID != nil {
		clientReq = *a.ClientRequestID
	}
	env := billingcharge.Envelope{
		Version:         billingcharge.EnvelopeVersion,
		ChargeEventID:   res.ChargeEventID.String(),
		ExecutionID:     a.ExecutionID.String(),
		ClientRequestID: clientReq,
		Currency:        res.Currency,
		Resolution:      string(res.Kind),

		RatedActualKnown: res.Money.RatedActualKnown,
		EvidenceKind:     string(res.Money.EvidenceKind),

		RatedActual:      Canonical(res.Money.RatedActual),
		CustomerCharge:   Canonical(res.Money.CustomerCharge),
		AuthorizedAmount: Canonical(res.Money.AuthorizedAmount),

		LossKind:      string(res.Money.LossKind),
		LossAmount:    Canonical(res.Money.LossAmount),
		LossEstimate:  Canonical(res.Money.LossEstimate),
		ExposureBound: Canonical(res.Money.ExposureBound),

		ReleaseReason: res.ReleaseReason,

		PricingVersion:          res.PricingVersion,
		SettlementPolicyVersion: res.SettlementPolicyVersion,

		FenceToken:     res.FenceToken,
		OperationEpoch: res.OperationEpoch,
		OccurredAt:     res.OccurredAt,
		OpID:           uuid.NewString(),
	}
	row := billingcharge.Row{
		ExecutionID:      a.ExecutionID,
		ChargeEventID:    *res.ChargeEventID,
		BillingSubjectID: a.BillingSubjectID,
		Resolution:       res.Kind,
		FenceToken:       res.FenceToken,
		Envelope:         env,
		NextAttemptAt:    res.OccurredAt,
		CreatedAt:        res.OccurredAt,
	}
	if err := row.Validate(); err != nil {
		return billingcharge.Row{}, fmt.Errorf(
			"billingsettle: refusing to store an envelope that could never be delivered: %w", err)
	}
	return row, nil
}
