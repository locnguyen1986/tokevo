package billing

import (
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type Authorization struct {
	ChargeEventID string
	WalletID      string
	OrgPublicID   string
	State         billingcontract.AuthorizationState
	IsTombstone   bool

	MaxAmount      money.Amount
	Currency       string
	PricingVersion string

	ExecutionID     string
	ClientRequestID string

	OperationEpoch   time.Time
	HighestFenceSeen int64
	DeadlineAt       *time.Time

	StoredResolution *Resolution

	StrandReason    string
	StrandedAt      *time.Time
	CancelReason    string
	NonContactProof string
	CancelledAt     *time.Time

	Obligations Obligations

	Allocations []Allocation
}

func (a Authorization) HoldTotal() (money.Amount, error) {
	amounts := make([]money.Amount, 0, len(a.Allocations))
	for _, al := range a.Allocations {
		amounts = append(amounts, al.Amount)
	}
	return money.Sum(amounts...)
}

type Obligations struct {
	TripOverageBreaker  bool
	AlertPlatformLoss   bool
	RecordRealizedLoss  money.Amount
	ReduceBookedLoss    money.Amount
	IssueCustomerCredit money.Amount
}

func (o Obligations) Any() bool {
	return o.TripOverageBreaker || o.AlertPlatformLoss ||
		!o.RecordRealizedLoss.IsZero() || !o.ReduceBookedLoss.IsZero() ||
		!o.IssueCustomerCredit.IsZero()
}

func obligationsFrom(o billingcontract.SettlementObligations) Obligations {
	return Obligations{
		TripOverageBreaker:  o.TripOverageBreaker,
		AlertPlatformLoss:   o.AlertPlatformLoss,
		RecordRealizedLoss:  money.FromProtocol(o.RecordRealizedLoss),
		ReduceBookedLoss:    money.FromProtocol(o.ReduceBookedLoss),
		IssueCustomerCredit: money.FromProtocol(o.IssueCustomerCredit),
	}
}

type Resolution struct {
	Kind                    billingcontract.SettlementResolution
	ExecutionID             string
	ClientRequestID         string
	Currency                string
	PricingVersion          string
	SettlementPolicyVersion string
	ReleaseReason           string
	EvidenceKind            billingcontract.EvidenceKind

	RatedActualKnown bool
	RatedActual      money.Amount
	CustomerCharge   money.Amount
	AuthorizedAmount money.Amount
	LossKind         billingcontract.LossKind
	LossAmount       money.Amount
	LossEstimate     money.Amount
	ExposureBound    money.Amount

	FenceToken int64
	OccurredAt time.Time
	ResolvedAt time.Time
}

func (r Resolution) payload() billingcontract.ResolutionPayload {
	return billingcontract.ResolutionPayload{
		Resolution:              r.Kind,
		ExecutionID:             r.ExecutionID,
		ClientRequestID:         r.ClientRequestID,
		Currency:                r.Currency,
		PricingVersion:          r.PricingVersion,
		SettlementPolicyVersion: r.SettlementPolicyVersion,
		ReleaseReason:           r.ReleaseReason,
		Money: billingcontract.SettlementMoney{
			RatedActualKnown: r.RatedActualKnown,
			EvidenceKind:     r.EvidenceKind,
			RatedActual:      r.RatedActual.Protocol(),
			CustomerCharge:   r.CustomerCharge.Protocol(),
			AuthorizedAmount: r.AuthorizedAmount.Protocol(),
			LossKind:         r.LossKind,
			LossAmount:       r.LossAmount.Protocol(),
			LossEstimate:     r.LossEstimate.Protocol(),
			ExposureBound:    r.ExposureBound.Protocol(),
		},
	}
}

func (r Resolution) SemanticCore() map[string]string { return r.payload().SemanticCore() }

type OperationInput struct {
	Op billingcontract.AuthorizationOp

	Existing *Authorization

	Incoming *Resolution

	AuthorizeCore map[string]string

	Now            time.Time
	OperationEpoch time.Time
	ReplayHorizon  time.Duration
	ClockSkew      time.Duration
	IncomingFence  int64
}

type Verdict struct {
	billingcontract.ResolvedOperation
}

func AuthorizeSemanticCore(subjectID string, maxAmount money.Amount, currency, pricingVersion string) map[string]string {
	return map[string]string{
		"billing_subject_id": subjectID,
		"max_amount":         maxAmount.String(),
		"currency":           currency,
		"pricing_version":    pricingVersion,
	}
}

func storedAuthorizeCore(a *Authorization) map[string]string {
	if a == nil || a.IsTombstone {
		return nil
	}
	return AuthorizeSemanticCore(a.OrgPublicID, a.MaxAmount, a.Currency, a.PricingVersion)
}

func EvaluateOperation(in OperationInput) Verdict {
	from := billingcontract.AuthorizationAbsent
	var storedResolution *billingcontract.ResolutionPayload
	var highestFence int64
	if in.Existing != nil {
		from = in.Existing.State
		highestFence = in.Existing.HighestFenceSeen
		if in.Existing.StoredResolution != nil {
			p := in.Existing.StoredResolution.payload()
			storedResolution = &p
		}
	}
	var incoming *billingcontract.ResolutionPayload
	if in.Incoming != nil {
		p := in.Incoming.payload()
		incoming = &p
	}

	req := billingcontract.OperationRequest{
		From:               from,
		Op:                 in.Op,
		StoredResolution:   storedResolution,
		IncomingResolution: incoming,
		StoredCore:         storedAuthorizeCore(in.Existing),
		IncomingCore:       in.AuthorizeCore,
		AgeSeconds:         int64(in.Now.Sub(in.OperationEpoch) / time.Second),
		HorizonSeconds:     int64(in.ReplayHorizon / time.Second),
		ClockSkewSeconds:   int64(in.ClockSkew / time.Second),
		FenceToken:         in.IncomingFence,
		HighestFenceSeen:   highestFence,
	}
	return Verdict{ResolveOperation(req)}
}

func ResolveOperation(req billingcontract.OperationRequest) billingcontract.ResolvedOperation {
	return billingcontract.ResolveOperation(req)
}

func (v Verdict) Obligations() Obligations { return obligationsFrom(v.ResolvedOperation.Obligations) }

func (v Verdict) Refused() bool { return v.HTTPStatus >= 400 }

type RetentionPolicy struct {
	ReplayHorizon        time.Duration
	TombstoneRetention   time.Duration
	ClientRetryBudget    time.Duration
	DispatcherRetention  time.Duration
	DisasterReplayWindow time.Duration
	ClockSkew            time.Duration
}

func DefaultRetentionPolicy() RetentionPolicy {
	return RetentionPolicy{
		ReplayHorizon:        30 * 24 * time.Hour,
		TombstoneRetention:   400 * 24 * time.Hour,
		ClientRetryBudget:    1 * time.Hour,
		DispatcherRetention:  7 * 24 * time.Hour,
		DisasterReplayWindow: 30 * 24 * time.Hour,
		ClockSkew:            2 * time.Minute,
	}
}

func (p RetentionPolicy) Validate() error {
	problem, ok := billingcontract.RetentionPolicy{
		ReplayHorizonSeconds:     int64(p.ReplayHorizon / time.Second),
		TombstoneRetentionSecond: int64(p.TombstoneRetention / time.Second),
		ClientRetryBudgetSeconds: int64(p.ClientRetryBudget / time.Second),
		DispatcherRetentionSec:   int64(p.DispatcherRetention / time.Second),
		DisasterReplayWindowSec:  int64(p.DisasterReplayWindow / time.Second),
	}.Validate()
	if !ok {
		return &ProtocolError{
			Code:    "invalid_retention_policy",
			Status:  500,
			Message: problem,
			Rule:    "AZ-I10",
		}
	}
	return nil
}
