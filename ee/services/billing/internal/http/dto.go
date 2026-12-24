package httpapi

import (
	"time"

	"tokevo/billing/internal/domain/billing"
	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type authorizeRequest struct {
	ChargeEventID  string     `json:"charge_event_id"`
	SubjectID      string     `json:"billing_subject_id"`
	MaxAmount      string     `json:"max_amount"`
	Currency       string     `json:"currency"`
	PricingVersion string     `json:"pricing_version"`
	OperationEpoch time.Time  `json:"operation_epoch"`
	OpID           string     `json:"op_id"`
	DeadlineAt     *time.Time `json:"deadline_at,omitempty"`
}

type resolveRequest struct {
	Resolution              string    `json:"resolution"`
	ExecutionID             string    `json:"execution_id"`
	ClientRequestID         string    `json:"client_request_id"`
	Currency                string    `json:"currency"`
	RatedActualKnown        bool      `json:"rated_actual_known"`
	RatedActual             string    `json:"rated_actual"`
	CustomerCharge          string    `json:"customer_charge"`
	AuthorizedAmount        string    `json:"authorized_amount"`
	LossKind                string    `json:"loss_kind"`
	LossAmount              string    `json:"loss_amount"`
	LossEstimate            string    `json:"loss_estimate"`
	ExposureBound           string    `json:"exposure_bound"`
	ReleaseReason           string    `json:"release_reason"`
	EvidenceKind            string    `json:"evidence_kind"`
	PricingVersion          string    `json:"pricing_version"`
	SettlementPolicyVersion string    `json:"settlement_policy_version"`
	FenceToken              int64     `json:"fence_token"`
	OperationEpoch          time.Time `json:"operation_epoch"`
	OccurredAt              time.Time `json:"occurred_at"`
	OpID                    string    `json:"op_id"`
}

type cancelRequest struct {
	CancelReason    string    `json:"cancel_reason"`
	NonContactProof string    `json:"non_contact_proof"`
	OperationEpoch  time.Time `json:"operation_epoch"`
	OpID            string    `json:"op_id"`
}

type strandRequest struct {
	StrandReason   string    `json:"strand_reason"`
	OperationEpoch time.Time `json:"operation_epoch"`
	OpID           string    `json:"op_id"`
}

type lateEvidenceRequest struct {
	EvidenceID   string `json:"evidence_id"`
	ExecutionID  string `json:"execution_id"`
	RevisedRated string `json:"revised_rated"`
	LossKind     string `json:"loss_kind"`
	LossAmount   string `json:"loss_amount"`
}

type obligationsDTO struct {
	TripOverageBreaker  bool   `json:"trip_overage_breaker"`
	AlertPlatformLoss   bool   `json:"alert_platform_loss"`
	RecordRealizedLoss  string `json:"record_realized_loss"`
	ReduceBookedLoss    string `json:"reduce_booked_loss"`
	IssueCustomerCredit string `json:"issue_customer_credit"`
}

func obligationsToDTO(o billing.Obligations) obligationsDTO {
	return obligationsDTO{
		TripOverageBreaker:  o.TripOverageBreaker,
		AlertPlatformLoss:   o.AlertPlatformLoss,
		RecordRealizedLoss:  o.RecordRealizedLoss.String(),
		ReduceBookedLoss:    o.ReduceBookedLoss.String(),
		IssueCustomerCredit: o.IssueCustomerCredit.String(),
	}
}

type allocationDTO struct {
	GrantID string `json:"grant_id"`
	Ordinal int    `json:"ordinal"`
	Amount  string `json:"amount"`
}

type operationResponse struct {
	ChargeEventID  string           `json:"charge_event_id"`
	State          string           `json:"state"`
	Code           string           `json:"code"`
	DecidedBy      string           `json:"decided_by"`
	StoredResult   bool             `json:"stored_result"`
	Reserved       string           `json:"reserved"`
	Currency       string           `json:"currency,omitempty"`
	CustomerCharge string           `json:"customer_charge"`
	Allocations    []allocationDTO  `json:"allocations"`
	Obligations    obligationsDTO   `json:"obligations"`
	Wallet         *creditsResponse `json:"wallet,omitempty"`
}

func operationToDTO(res billing.OperationResult, wallet *creditsResponse) operationResponse {
	allocs := make([]allocationDTO, 0, len(res.Allocations))
	for _, a := range res.Allocations {
		allocs = append(allocs, allocationDTO{GrantID: a.GrantID, Ordinal: a.Ordinal, Amount: a.Amount.String()})
	}
	return operationResponse{
		ChargeEventID:  res.ChargeEventID,
		State:          string(res.State),
		Code:           res.Code,
		DecidedBy:      res.DecidedBy,
		StoredResult:   res.StoredResult,
		Reserved:       res.Reserved.String(),
		Currency:       res.Currency,
		CustomerCharge: res.CustomerCharge.String(),
		Allocations:    allocs,
		Obligations:    obligationsToDTO(res.Obligations),
		Wallet:         wallet,
	}
}

type subjectStatusResponse struct {
	BillingSubjectID string           `json:"billing_subject_id"`
	Activation       activationDTO    `json:"activation"`
	Status           *statusLeaseDTO  `json:"status,omitempty"`
	Credits          statusCreditsDTO `json:"credits"`
}

type activationDTO struct {
	Mode       string    `json:"mode"`
	Epoch      int64     `json:"epoch"`
	ValidUntil time.Time `json:"valid_until"`
}

type statusLeaseDTO struct {
	LeaseID          string    `json:"lease_id"`
	BillingSubjectID string    `json:"billing_subject_id"`
	Status           string    `json:"status"`
	FreezeEpoch      int64     `json:"freeze_epoch"`
	IssuedAt         time.Time `json:"issued_at"`
	NotAfter         time.Time `json:"not_after"`
}

type statusCreditsDTO struct {
	LedgerBalance   string `json:"ledger_balance"`
	Available       string `json:"available"`
	Reserved        string `json:"reserved"`
	OutstandingDebt string `json:"outstanding_debt"`
}

func subjectStatusToDTO(a billing.SubjectStatusAnswer) subjectStatusResponse {
	out := subjectStatusResponse{
		BillingSubjectID: a.BillingSubjectID,
		Activation: activationDTO{
			Mode:       string(a.Activation.Mode),
			Epoch:      a.Activation.Epoch,
			ValidUntil: a.Activation.ValidUntil.UTC(),
		},
		Credits: statusCreditsDTO{
			LedgerBalance:   a.LedgerBalance.String(),
			Available:       a.Available.String(),
			Reserved:        a.Reserved.String(),
			OutstandingDebt: a.OutstandingDebt.String(),
		},
	}
	if a.Lease != nil {
		out.Status = &statusLeaseDTO{
			LeaseID:          a.Lease.LeaseID,
			BillingSubjectID: a.Lease.BillingSubjectID,
			Status:           string(a.Lease.Status),
			FreezeEpoch:      a.Lease.FreezeEpoch,
			IssuedAt:         a.LeaseIssuedAt.UTC(),
			NotAfter:         a.LeaseNotAfter.UTC(),
		}
	}
	return out
}

type creditsResponse struct {
	LedgerBalance        string     `json:"ledger_balance"`
	Available            string     `json:"available"`
	Reserved             string     `json:"reserved"`
	OutstandingDebt      string     `json:"outstanding_debt"`
	PurchasedPrincipal   string     `json:"purchased_principal"`
	LifetimeSettledSpend string     `json:"lifetime_settled_spend"`
	Version              int64      `json:"version"`
	AsOf                 time.Time  `json:"as_of"`
	ActivationState      string     `json:"activation_state"`
	Frozen               bool       `json:"frozen"`
	FrozenAt             *time.Time `json:"frozen_at,omitempty"`
	FrozenReason         string     `json:"frozen_reason,omitempty"`

	Currency string `json:"currency"`

	Purchase *purchaseBoundsResponse `json:"purchase,omitempty"`
}

type purchaseBoundsResponse struct {
	FeeScheduleID      string `json:"fee_schedule_id"`
	FeeScheduleVersion int    `json:"fee_schedule_version"`
	Currency           string `json:"currency"`
	MinAmount          string `json:"min_amount"`
	MaxAmount          string `json:"max_amount"`
	MinAmountMinor     int64  `json:"min_amount_minor"`
	MaxAmountMinor     int64  `json:"max_amount_minor"`
	MinorUnitScale     int    `json:"minor_unit_scale"`
	FeeRateNumerator   int64  `json:"fee_rate_numerator"`
	FeeRateDenominator int64  `json:"fee_rate_denominator"`
	RoundingMode       string `json:"rounding_mode"`
	MinFee             string `json:"min_fee"`
	MinFeeMinor        int64  `json:"min_fee_minor"`
	CollectsTax        bool   `json:"collects_tax"`
}

func feeScheduleToBounds(fs billing.FeeSchedule) (*purchaseBoundsResponse, error) {
	minAmount, err := money.FromMinor(fs.MinPrincipalMinor, fs.MinorUnitScale)
	if err != nil {
		return nil, billing.ErrInternal("render fee schedule min", err)
	}
	maxAmount, err := money.FromMinor(fs.MaxPrincipalMinor, fs.MinorUnitScale)
	if err != nil {
		return nil, billing.ErrInternal("render fee schedule max", err)
	}
	minFee, err := money.FromMinor(fs.MinFeeMinor, fs.MinorUnitScale)
	if err != nil {
		return nil, billing.ErrInternal("render fee schedule min fee", err)
	}
	return &purchaseBoundsResponse{
		FeeScheduleID:      fs.ID,
		FeeScheduleVersion: fs.Version,
		Currency:           fs.Currency,
		MinAmount:          minAmount.String(),
		MaxAmount:          maxAmount.String(),
		MinAmountMinor:     fs.MinPrincipalMinor,
		MaxAmountMinor:     fs.MaxPrincipalMinor,
		MinorUnitScale:     fs.MinorUnitScale,
		FeeRateNumerator:   fs.RateNumerator,
		FeeRateDenominator: fs.RateDenominator,
		RoundingMode:       string(fs.RoundingMode),
		MinFee:             minFee.String(),
		MinFeeMinor:        fs.MinFeeMinor,
		CollectsTax:        fs.CollectsTax,
	}, nil
}

func walletToCredits(w billing.Wallet, asOf time.Time) (*creditsResponse, error) {
	reserved, err := w.Reserved()
	if err != nil {
		return nil, billing.ErrInternal("compute reserved", err)
	}
	available, err := w.Available()
	if err != nil {
		return nil, billing.ErrInternal("compute available", err)
	}
	return &creditsResponse{
		LedgerBalance:        w.LedgerBalance.String(),
		Available:            available.String(),
		Reserved:             reserved.String(),
		OutstandingDebt:      w.OutstandingDebt.String(),
		PurchasedPrincipal:   orZeroDecimal(w.PurchasedPrincipal),
		LifetimeSettledSpend: orZeroDecimal(w.LifetimeSettledSpend),
		Version:              w.Version,
		AsOf:                 asOf,
		ActivationState:      string(w.ActivationState),
		Frozen:               w.Frozen(),
		FrozenAt:             w.FrozenAt,
		FrozenReason:         w.FrozenReason,
	}, nil
}

func orZeroDecimal(s string) string {
	if s == "" {
		return money.Zero.String()
	}
	return s
}

func parseAmount(field, raw string) (money.Amount, error) {
	if raw == "" {
		return 0, billing.ErrInvalidRequest(field + " must be present as a decimal string (an absent amount is not zero)")
	}
	v, err := money.Parse(raw)
	if err != nil {
		return 0, billing.ErrInvalidRequest(field + ": " + err.Error())
	}
	return v, nil
}

func (r resolveRequest) toResolution(now time.Time) (billing.Resolution, error) {
	kind := billingcontract.SettlementResolution(r.Resolution)
	if kind != billingcontract.ResolutionCapture && kind != billingcontract.ResolutionRelease {
		return billing.Resolution{}, &billing.ProtocolError{
			Code: billingcontract.CodeNoncanonicalPayload, Status: 422,
			Message: "resolution must be CAPTURE or RELEASE",
			Rule:    "AZ-20f", Alert: billingcontract.AlertPage, NoStore: true,
		}
	}
	res := billing.Resolution{
		Kind:                    kind,
		ExecutionID:             r.ExecutionID,
		ClientRequestID:         r.ClientRequestID,
		Currency:                r.Currency,
		PricingVersion:          r.PricingVersion,
		SettlementPolicyVersion: r.SettlementPolicyVersion,
		ReleaseReason:           r.ReleaseReason,
		EvidenceKind:            billingcontract.EvidenceKind(r.EvidenceKind),
		RatedActualKnown:        r.RatedActualKnown,
		LossKind:                billingcontract.LossKind(r.LossKind),
		FenceToken:              r.FenceToken,
		OccurredAt:              r.OccurredAt,
		ResolvedAt:              now,
	}
	for _, f := range []struct {
		dst  *money.Amount
		name string
		raw  string
	}{
		{&res.RatedActual, "rated_actual", r.RatedActual},
		{&res.CustomerCharge, "customer_charge", r.CustomerCharge},
		{&res.AuthorizedAmount, "authorized_amount", r.AuthorizedAmount},
		{&res.LossAmount, "loss_amount", r.LossAmount},
		{&res.LossEstimate, "loss_estimate", r.LossEstimate},
		{&res.ExposureBound, "exposure_bound", r.ExposureBound},
	} {
		v, err := parseAmount(f.name, f.raw)
		if err != nil {
			return billing.Resolution{}, err
		}
		*f.dst = v
	}
	return res, nil
}
