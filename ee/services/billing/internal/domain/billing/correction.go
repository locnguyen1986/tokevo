package billing

import (
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type CorrectionState struct {
	ChargeEventID string
	ExecutionID   string
	Version       int64

	SettledRated     money.Amount
	SettledCharge    money.Amount
	AuthorizedAmount money.Amount

	BookedLoss   money.Amount
	IssuedCredit money.Amount

	Applied map[string]CorrectionResult
}

type CorrectionResult struct {
	ChargeEventID string
	EvidenceID    string
	RevisedRated  money.Amount
	StateVersion  int64

	CumulativeCredit    money.Amount
	EffectiveNetPayment money.Amount
	CumulativeLoss      money.Amount
	Obligations         Obligations

	AppliedAt time.Time
}

type LateEvidence struct {
	EvidenceID    string
	ExecutionID   string
	ChargeEventID string
	RevisedRated  money.Amount
	LossKind      billingcontract.LossKind
	LossAmount    money.Amount
}

type CorrectionOutcome struct {
	HTTPStatus int
	Code       string
	Alert      billingcontract.AlertLevel
	Problem    string
	Stored     bool
}

func (st CorrectionState) projection() billingcontract.ChargeCorrectionState {
	applied := make(map[string]billingcontract.LateEvidenceResult, len(st.Applied))
	for k, v := range st.Applied {
		applied[k] = v.projection()
	}
	return billingcontract.ChargeCorrectionState{
		ChargeEventID:    st.ChargeEventID,
		ExecutionID:      st.ExecutionID,
		Version:          st.Version,
		SettledRated:     st.SettledRated.Protocol(),
		SettledCharge:    st.SettledCharge.Protocol(),
		AuthorizedAmount: st.AuthorizedAmount.Protocol(),
		BookedLoss:       st.BookedLoss.Protocol(),
		IssuedCredit:     st.IssuedCredit.Protocol(),
		Applied:          applied,
	}
}

func (r CorrectionResult) projection() billingcontract.LateEvidenceResult {
	return billingcontract.LateEvidenceResult{
		ChargeEventID:       r.ChargeEventID,
		EvidenceID:          r.EvidenceID,
		RevisedRated:        r.RevisedRated.Protocol(),
		StateVersion:        r.StateVersion,
		CumulativeCredit:    r.CumulativeCredit.Protocol(),
		EffectiveNetPayment: r.EffectiveNetPayment.Protocol(),
		CumulativeLoss:      r.CumulativeLoss.Protocol(),
		Obligations: billingcontract.SettlementObligations{
			TripOverageBreaker:  r.Obligations.TripOverageBreaker,
			AlertPlatformLoss:   r.Obligations.AlertPlatformLoss,
			RecordRealizedLoss:  r.Obligations.RecordRealizedLoss.Protocol(),
			ReduceBookedLoss:    r.Obligations.ReduceBookedLoss.Protocol(),
			IssueCustomerCredit: r.Obligations.IssueCustomerCredit.Protocol(),
		},
	}
}

func correctionResultFrom(r billingcontract.LateEvidenceResult) CorrectionResult {
	return CorrectionResult{
		ChargeEventID:       r.ChargeEventID,
		EvidenceID:          r.EvidenceID,
		RevisedRated:        money.FromProtocol(r.RevisedRated),
		StateVersion:        r.StateVersion,
		CumulativeCredit:    money.FromProtocol(r.CumulativeCredit),
		EffectiveNetPayment: money.FromProtocol(r.EffectiveNetPayment),
		CumulativeLoss:      money.FromProtocol(r.CumulativeLoss),
		Obligations:         obligationsFrom(r.Obligations),
	}
}

func ApplyLateEvidence(st CorrectionState, ev LateEvidence) (CorrectionState, CorrectionResult, CorrectionOutcome) {
	next, res, outcome := billingcontract.ApplyLateEvidence(st.projection(), billingcontract.LateEvidenceRecord{
		EvidenceID:    ev.EvidenceID,
		ExecutionID:   ev.ExecutionID,
		ChargeEventID: ev.ChargeEventID,
		RevisedRated:  ev.RevisedRated.Protocol(),
		LossKind:      ev.LossKind,
		LossAmount:    ev.LossAmount.Protocol(),
	})

	out := CorrectionOutcome{
		HTTPStatus: outcome.HTTPStatus,
		Code:       outcome.Code,
		Alert:      outcome.Alert,
		Problem:    outcome.Problem,
		Stored:     outcome.Stored,
	}
	applied := make(map[string]CorrectionResult, len(next.Applied))
	for k, v := range next.Applied {
		applied[k] = correctionResultFrom(v)
	}
	committed := CorrectionState{
		ChargeEventID:    next.ChargeEventID,
		ExecutionID:      next.ExecutionID,
		Version:          next.Version,
		SettledRated:     money.FromProtocol(next.SettledRated),
		SettledCharge:    money.FromProtocol(next.SettledCharge),
		AuthorizedAmount: money.FromProtocol(next.AuthorizedAmount),
		BookedLoss:       money.FromProtocol(next.BookedLoss),
		IssuedCredit:     money.FromProtocol(next.IssuedCredit),
		Applied:          applied,
	}
	return committed, correctionResultFrom(res), out
}

func PlanDownwardCorrection(stored []ChargeAllocation, unavailable map[string]bool, amount money.Amount) ([]CorrectionAllocation, error) {
	order := make([]billingcontract.ChargeAllocation, 0, len(stored))
	for _, a := range stored {
		order = append(order, billingcontract.ChargeAllocation{
			GrantID:          a.GrantID,
			Amount:           a.Amount.Protocol(),
			AlreadyCorrected: a.AlreadyCorrected.Protocol(),
		})
	}
	plan, err := billingcontract.PlanDownwardCorrection(order, unavailable, amount.Protocol())
	if err != nil {
		return nil, &ProtocolError{
			Code: CodeInvalidRequest, Status: 422,
			Message: err.Error(), Rule: "LG-18/LG-19",
			Alert: billingcontract.AlertPage, wrapped: err,
		}
	}
	out := make([]CorrectionAllocation, 0, len(plan))
	for _, p := range plan {
		out = append(out, CorrectionAllocation{
			GrantID:            p.GrantID,
			Amount:             money.FromProtocol(p.Amount),
			ToReplacementGrant: p.ToReplacementGrant,
		})
	}
	return out, nil
}

type ChargeAllocation struct {
	GrantID          string
	Amount           money.Amount
	AlreadyCorrected money.Amount
}

type CorrectionAllocation struct {
	GrantID            string
	Amount             money.Amount
	ToReplacementGrant bool
}
