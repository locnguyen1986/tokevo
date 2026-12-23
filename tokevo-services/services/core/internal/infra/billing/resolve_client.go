package billing

import (
	"context"
	"fmt"
	"net/url"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingcharge"
)

func resolvePathFor(chargeEventID string) string {
	return fmt.Sprintf("%s/%s/resolve", authorizationsPath, url.PathEscape(chargeEventID))
}

type resolveBody struct {
	Version int `json:"v"`

	Resolution      string `json:"resolution"`
	ExecutionID     string `json:"execution_id"`
	ClientRequestID string `json:"client_request_id"`
	Currency        string `json:"currency"`

	RatedActualKnown bool   `json:"rated_actual_known"`
	RatedActual      string `json:"rated_actual"`
	CustomerCharge   string `json:"customer_charge"`
	AuthorizedAmount string `json:"authorized_amount"`

	LossKind      string `json:"loss_kind"`
	LossAmount    string `json:"loss_amount"`
	LossEstimate  string `json:"loss_estimate"`
	ExposureBound string `json:"exposure_bound"`

	ReleaseReason string `json:"release_reason"`
	EvidenceKind  string `json:"evidence_kind"`

	PricingVersion          string `json:"pricing_version"`
	SettlementPolicyVersion string `json:"settlement_policy_version"`

	FenceToken     int64  `json:"fence_token"`
	OperationEpoch string `json:"operation_epoch"`
	OccurredAt     string `json:"occurred_at"`
	OpID           string `json:"op_id"`
}

type ResolutionRefusal struct {
	Code      string
	Status    int
	Detail    string
	permanent bool
}

func (e *ResolutionRefusal) Error() string {
	return fmt.Sprintf("billing refused the resolution: %d code=%q: %s", e.Status, e.Code, e.Detail)
}

func (e *ResolutionRefusal) Permanent() bool { return e.permanent }

var _ billingcharge.PermanentRefusal = (*ResolutionRefusal)(nil)

var permanentResolutionCodes = map[string]bool{
	billingcontract.CodeNoncanonicalPayload:    true,
	billingcontract.CodeSemanticsConflict:      true,
	billingcontract.CodeCaptureConflict:        true,
	billingcontract.CodeReleaseConflict:        true,
	billingcontract.CodeAlreadyCaptured:        true,
	billingcontract.CodeAlreadyReleased:        true,
	billingcontract.CodeCancelOverCapture:      true,
	billingcontract.CodeAuthorizationCancelled: true,
	billingcontract.CodeAlreadyTerminal:        true,
	billingcontract.CodeUnknownAuthorization:   true,
	billingcontract.CodeOutsideReplayHorizon:   true,
}

func (c *AuthorizationClient) DeliveryEnabled() bool { return c.Configured() }

var _ billingcharge.DeliveryGate = (*AuthorizationClient)(nil)

func (c *AuthorizationClient) Resolve(ctx context.Context, e billingcharge.Envelope) error {
	if !c.Configured() {
		return fmt.Errorf("%w: billing client is not configured", errBillingUnavailableForResolve)
	}
	if e.Version != billingcharge.EnvelopeVersion {
		return &ResolutionRefusal{
			Code:      billingcontract.CodeNoncanonicalPayload,
			Status:    0,
			Detail:    fmt.Sprintf("stored envelope is at version %d, this build speaks %d", e.Version, billingcharge.EnvelopeVersion),
			permanent: true,
		}
	}
	body := resolveBody{
		Version:         e.Version,
		Resolution:      e.Resolution,
		ExecutionID:     e.ExecutionID,
		ClientRequestID: e.ClientRequestID,
		Currency:        e.Currency,

		RatedActualKnown: e.RatedActualKnown,
		RatedActual:      e.RatedActual,
		CustomerCharge:   e.CustomerCharge,
		AuthorizedAmount: e.AuthorizedAmount,

		LossKind:      e.LossKind,
		LossAmount:    e.LossAmount,
		LossEstimate:  e.LossEstimate,
		ExposureBound: e.ExposureBound,

		ReleaseReason: e.ReleaseReason,
		EvidenceKind:  e.EvidenceKind,

		PricingVersion:          e.PricingVersion,
		SettlementPolicyVersion: e.SettlementPolicyVersion,

		FenceToken:     e.FenceToken,
		OperationEpoch: e.OperationEpoch.UTC().Format(rfc3339Nano),
		OccurredAt:     e.OccurredAt.UTC().Format(rfc3339Nano),
		OpID:           e.OpID,
	}

	status, resp, err := c.post(ctx, resolvePathFor(e.ChargeEventID), body)
	if err != nil {
		return err
	}

	op := billingcontract.OpCapture
	if e.Resolution == string(billingcontract.ResolutionRelease) {
		op = billingcontract.OpRelease
	}
	if resolutionAcknowledged(op, status, resp.Code) {
		return nil
	}
	if status >= 200 && status < 300 {
		c.alertProtocolMismatch(op, status, resp.Code,
			"a 2xx that is not one of the protocol's acknowledgements for this resolution")
	}
	return &ResolutionRefusal{
		Code:      resp.Code,
		Status:    status,
		Detail:    resp.detail(),
		permanent: permanentResolutionCodes[resp.Code],
	}
}

func resolutionAcknowledged(op billingcontract.AuthorizationOp, status int, code string) bool {
	want := billingcontract.AuthorizationCaptured
	if op == billingcontract.OpRelease {
		want = billingcontract.AuthorizationReleased
	}
	for _, from := range billingcontract.AllAuthorizationStates() {
		for _, rel := range []billingcontract.PayloadRelation{
			billingcontract.PayloadNA, billingcontract.PayloadEqual,
		} {
			out, ok := billingcontract.TransitionAuthorization(from, op, rel)
			if !ok || out.HTTPStatus != status || out.Code != code {
				continue
			}
			if out.HTTPStatus < 400 && out.Next == want {
				return true
			}
		}
	}
	return false
}

const rfc3339Nano = "2006-01-02T15:04:05.999999999Z07:00"

var errBillingUnavailableForResolve = fmt.Errorf(
	"billing: no billing peer is configured, so committed resolutions cannot be delivered")
