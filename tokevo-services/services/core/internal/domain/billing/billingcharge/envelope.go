package billingcharge

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"tokevo/contract/billingcontract"
)

var ErrAlreadyQueued = errors.New(
	"billingcharge: this attempt already has a resolution envelope; AT-I11 permits exactly one")

const EnvelopeVersion = 1

var supportedEnvelopeVersions = map[int]bool{1: true}

func SupportedEnvelopeVersion(v int) bool { return supportedEnvelopeVersions[v] }

type Envelope struct {
	Version int `json:"v"`

	ChargeEventID   string `json:"charge_event_id"`
	ExecutionID     string `json:"execution_id"`
	ClientRequestID string `json:"client_request_id"`
	Currency        string `json:"currency"`

	Resolution string `json:"resolution"`

	RatedActualKnown bool   `json:"rated_actual_known"`
	EvidenceKind     string `json:"evidence_kind"`

	RatedActual      string `json:"rated_actual"`
	CustomerCharge   string `json:"customer_charge"`
	AuthorizedAmount string `json:"authorized_amount"`

	LossKind      string `json:"loss_kind"`
	LossAmount    string `json:"loss_amount"`
	LossEstimate  string `json:"loss_estimate"`
	ExposureBound string `json:"exposure_bound"`

	ReleaseReason string `json:"release_reason"`

	PricingVersion          string `json:"pricing_version"`
	SettlementPolicyVersion string `json:"settlement_policy_version"`

	FenceToken int64 `json:"fence_token"`

	OperationEpoch time.Time `json:"operation_epoch"`

	OccurredAt time.Time `json:"occurred_at"`

	OpID string `json:"op_id"`
}

type Row struct {
	ExecutionID      uuid.UUID
	ChargeEventID    uuid.UUID
	BillingSubjectID string
	Resolution       billingcontract.SettlementResolution
	FenceToken       int64
	Envelope         Envelope

	Attempts         int
	NextAttemptAt    time.Time
	LastError        string
	DispatchedAt     *time.Time
	DeadLetteredAt   *time.Time
	DeadLetterReason string
	ClaimedBy        *string
	ClaimUntil       *time.Time
	ClaimGeneration  int64
	CreatedAt        time.Time
}

func (r Row) Terminal() bool { return r.DispatchedAt != nil || r.DeadLetteredAt != nil }

func (r Row) Validate() error {
	if r.ExecutionID == uuid.Nil {
		return fmt.Errorf("billingcharge: an envelope needs its execution_id (A0 EX-3)")
	}
	if r.ChargeEventID == uuid.Nil {
		return fmt.Errorf("billingcharge: an envelope needs its charge_event_id; a SHADOW or " +
			"FREE_STATUS_APPROVED attempt must never reach the authorization endpoints (AT-22)")
	}
	switch r.Resolution {
	case billingcontract.ResolutionCapture, billingcontract.ResolutionRelease:
	default:
		return fmt.Errorf("billingcharge: %q is not a dispatchable resolution; only CAPTURE and "+
			"RELEASE are operations on the authorization surface (AT-22)", r.Resolution)
	}
	if r.FenceToken <= 0 {
		return fmt.Errorf("billingcharge: an envelope needs a positive fence token (AT-19, AZ-22)")
	}
	if r.Envelope.Version != EnvelopeVersion {
		return fmt.Errorf(
			"billingcharge: envelope %s is at version %d and this build speaks %d; an envelope "+
				"from a version this build does not understand is refused rather than sent with "+
				"fields it would drop", r.ExecutionID, r.Envelope.Version, EnvelopeVersion)
	}
	if r.Envelope.Resolution != string(r.Resolution) {
		return fmt.Errorf(
			"billingcharge: envelope %s carries resolution %q while its row says %q; the two are "+
				"the same fact and a disagreement means one of them was written by something "+
				"that did not know about the other",
			r.ExecutionID, r.Envelope.Resolution, r.Resolution)
	}
	if r.Envelope.ExecutionID != r.ExecutionID.String() {
		return fmt.Errorf(
			"billingcharge: envelope %s is stamped for execution %q; a settlement delivered "+
				"under another attempt's id is a charge attributed to the wrong generation "+
				"(A0 EX-3)", r.ExecutionID, r.Envelope.ExecutionID)
	}
	if r.Envelope.ChargeEventID != r.ChargeEventID.String() {
		return fmt.Errorf(
			"billingcharge: envelope %s is stamped for charge event %q and its row says %q",
			r.ExecutionID, r.Envelope.ChargeEventID, r.ChargeEventID)
	}
	if r.Envelope.FenceToken != r.FenceToken {
		return fmt.Errorf(
			"billingcharge: envelope %s carries fence %d and its row says %d; billing evaluates "+
				"fence precedence from the PAYLOAD, so the row's copy is only an index and the "+
				"two must agree", r.ExecutionID, r.Envelope.FenceToken, r.FenceToken)
	}
	if r.Envelope.OccurredAt.IsZero() || r.Envelope.OperationEpoch.IsZero() {
		return fmt.Errorf(
			"billingcharge: envelope %s is missing occurred_at or operation_epoch; billing "+
				"refuses both (AZ-17, AT-19c)", r.ExecutionID)
	}
	if strings.TrimSpace(r.Envelope.Currency) == "" {
		return fmt.Errorf(
			"billingcharge: envelope %s states no currency; an amount without its currency is "+
				"not a money value", r.ExecutionID)
	}
	return nil
}

func DecodeEnvelope(raw []byte) (Envelope, error) {
	var e Envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		return Envelope{}, fmt.Errorf("billingcharge: decode stored envelope: %w", err)
	}
	if e.Version != EnvelopeVersion {
		return Envelope{}, fmt.Errorf(
			"billingcharge: stored envelope is at version %d and this build speaks %d",
			e.Version, EnvelopeVersion)
	}
	return e, nil
}
