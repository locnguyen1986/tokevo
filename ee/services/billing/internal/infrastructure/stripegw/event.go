package stripegw

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	stripe "github.com/stripe/stripe-go/v84"
	"github.com/stripe/stripe-go/v84/webhook"

	"tokevo/billing/internal/domain/billing"
)

const MaxWebhookBody = 1 << 20

const ignoreAPIVersionMismatch = true

func VerifyEvent(rawBody []byte, signatureHeader, signingSecret string) (stripe.Event, error) {
	if strings.TrimSpace(signingSecret) == "" {
		return stripe.Event{}, errors.New("stripegw: refusing to verify a webhook with an empty signing secret")
	}
	ev, err := webhook.ConstructEventWithOptions(rawBody, signatureHeader, signingSecret,
		webhook.ConstructEventOptions{IgnoreAPIVersionMismatch: ignoreAPIVersionMismatch})
	if err != nil {
		return stripe.Event{}, err
	}
	return ev, nil
}

func (g *Gateway) VerifyWebhook(env billing.WebhookEnvelope) (billing.ProviderEvent, error) {
	if g.webhookSecret == "" {
		return billing.ProviderEvent{}, errors.New("stripegw: no webhook signing secret is configured")
	}
	ev, err := VerifyEvent(env.Body, env.Header("Stripe-Signature"), g.webhookSecret)
	if err != nil {
		return billing.ProviderEvent{}, err
	}
	if ev.Livemode != g.Livemode() {
		return billing.ProviderEvent{}, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: http.StatusBadRequest,
			Message: "stripegw: event " + ev.ID + " is livemode=" + strconv.FormatBool(ev.Livemode) +
				" but this credential is livemode=" + strconv.FormatBool(g.Livemode()),
			Rule: "B3-band", Terminal: true,
		}
	}
	return billing.ProviderEvent{
		Provider:   billing.ProviderStripe,
		ID:         ev.ID,
		Type:       string(ev.Type),
		Livemode:   ev.Livemode,
		APIVersion: ev.APIVersion,
		Payload:    append(json.RawMessage(nil), env.Body...),
		ReceivedAt: env.ReceivedAt,
	}, nil
}

func (g *Gateway) Classify(ev billing.ProviderEvent) (billing.EventClassification, error) {
	parsed, err := parseStoredEvent(ev)
	if err != nil {
		return billing.EventClassification{}, err
	}
	return classifyEvent(parsed)
}

func parseStoredEvent(ev billing.ProviderEvent) (stripe.Event, error) {
	var out stripe.Event
	if err := json.Unmarshal(ev.Payload, &out); err != nil {
		return stripe.Event{}, &billing.ProtocolError{
			Code: billing.CodeVerificationFailed, Status: 409,
			Message:  "inbox event " + ev.ID + " payload no longer parses: " + err.Error(),
			Terminal: true,
		}
	}
	if out.ID == "" {
		out.ID = ev.ID
	}
	if out.Type == "" {
		out.Type = stripe.EventType(ev.Type)
	}
	return out, nil
}

const (
	EventCheckoutCompleted       = "checkout.session.completed"
	EventCheckoutAsyncSucceeded  = "checkout.session.async_payment_succeeded"
	EventCheckoutAsyncFailed     = "checkout.session.async_payment_failed"
	EventCheckoutExpired         = "checkout.session.expired"
	EventPaymentIntentSucceeded  = "payment_intent.succeeded"
	EventPaymentIntentFailed     = "payment_intent.payment_failed"
	EventPaymentIntentCanceled   = "payment_intent.canceled"
	EventPaymentIntentProcessing = "payment_intent.processing"
	EventPaymentIntentAction     = "payment_intent.requires_action"

	EventDisputeCreated         = "charge.dispute.created"
	EventDisputeUpdated         = "charge.dispute.updated"
	EventDisputeClosed          = "charge.dispute.closed"
	EventDisputeFundsWithdrawn  = "charge.dispute.funds_withdrawn"
	EventDisputeFundsReinstated = "charge.dispute.funds_reinstated"
	EventChargeRefunded         = "charge.refunded"
	EventChargeRefundUpdated    = "charge.refund.updated"

	EventSetupIntentSucceeded  = "setup_intent.succeeded"
	EventPaymentMethodDetached = "payment_method.detached"
)

type eventSession struct {
	ID            string            `json:"id"`
	Object        string            `json:"object"`
	Status        string            `json:"status"`
	PaymentStatus string            `json:"payment_status"`
	AmountTotal   int64             `json:"amount_total"`
	Currency      string            `json:"currency"`
	Livemode      bool              `json:"livemode"`
	Metadata      map[string]string `json:"metadata"`
	Customer      json.RawMessage   `json:"customer"`
	PaymentIntent json.RawMessage   `json:"payment_intent"`
}

type eventPaymentIntent struct {
	ID             string            `json:"id"`
	Object         string            `json:"object"`
	Status         string            `json:"status"`
	Amount         int64             `json:"amount"`
	AmountReceived int64             `json:"amount_received"`
	Currency       string            `json:"currency"`
	Livemode       bool              `json:"livemode"`
	Metadata       map[string]string `json:"metadata"`
	Customer       json.RawMessage   `json:"customer"`
	LatestCharge   json.RawMessage   `json:"latest_charge"`
	LastPaymentErr *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"last_payment_error"`
	CancellationReason string `json:"cancellation_reason"`
}

func classifyEvent(ev stripe.Event) (billing.EventClassification, error) {
	if ev.Data == nil || len(ev.Data.Raw) == 0 {
		return billing.EventClassification{}, errors.New("stripegw: event carries no data object")
	}
	switch string(ev.Type) {
	case EventCheckoutCompleted, EventCheckoutAsyncSucceeded, EventCheckoutAsyncFailed, EventCheckoutExpired:
		return classifySession(ev)
	case EventPaymentIntentSucceeded, EventPaymentIntentFailed, EventPaymentIntentCanceled,
		EventPaymentIntentProcessing, EventPaymentIntentAction:
		return classifyPaymentIntent(ev)
	case EventDisputeCreated, EventDisputeUpdated, EventDisputeClosed,
		EventDisputeFundsWithdrawn, EventDisputeFundsReinstated:
		return classifyDispute(ev)
	case EventChargeRefunded:
		return classifyChargeRefunded(ev)
	case EventChargeRefundUpdated:
		return classifyRefundUpdated(ev)
	case EventSetupIntentSucceeded:
		return classifySetupIntent(ev)
	case EventPaymentMethodDetached:
		return classifyPaymentMethodDetached(ev)
	}
	return billing.EventClassification{Actionable: false}, nil
}

type eventSetupIntent struct {
	ID            string          `json:"id"`
	Status        string          `json:"status"`
	Customer      json.RawMessage `json:"customer"`
	PaymentMethod json.RawMessage `json:"payment_method"`
}

type eventPaymentMethod struct {
	ID       string          `json:"id"`
	Customer json.RawMessage `json:"customer"`
}

func classifySetupIntent(ev stripe.Event) (billing.EventClassification, error) {
	var si eventSetupIntent
	if err := json.Unmarshal(ev.Data.Raw, &si); err != nil {
		return billing.EventClassification{}, errors.New("stripegw: cannot decode setup intent from event " + ev.ID)
	}
	if si.ID == "" {
		return billing.EventClassification{}, errors.New("stripegw: setup intent event " + ev.ID + " carries no id")
	}
	return billing.EventClassification{
		Actionable:          true,
		Kind:                billing.EventKindPaymentMethod,
		PaymentMethodAction: billing.PaymentMethodAttach,
		SetupIntentID:       si.ID,
		PaymentMethodID:     expandableID(si.PaymentMethod),
		CustomerID:          expandableID(si.Customer),
	}, nil
}

func classifyPaymentMethodDetached(ev stripe.Event) (billing.EventClassification, error) {
	var pm eventPaymentMethod
	if err := json.Unmarshal(ev.Data.Raw, &pm); err != nil {
		return billing.EventClassification{}, errors.New("stripegw: cannot decode payment method from event " + ev.ID)
	}
	if pm.ID == "" {
		return billing.EventClassification{}, errors.New("stripegw: payment method event " + ev.ID + " carries no id")
	}
	return billing.EventClassification{
		Actionable:          true,
		Kind:                billing.EventKindPaymentMethod,
		PaymentMethodAction: billing.PaymentMethodDetach,
		PaymentMethodID:     pm.ID,
		CustomerID:          expandableID(pm.Customer),
	}, nil
}

type eventDispute struct {
	ID            string          `json:"id"`
	Object        string          `json:"object"`
	Status        string          `json:"status"`
	Charge        json.RawMessage `json:"charge"`
	PaymentIntent json.RawMessage `json:"payment_intent"`
}

type eventCharge struct {
	ID            string            `json:"id"`
	Object        string            `json:"object"`
	Metadata      map[string]string `json:"metadata"`
	PaymentIntent json.RawMessage   `json:"payment_intent"`
}

type eventRefund struct {
	ID            string          `json:"id"`
	Object        string          `json:"object"`
	Status        string          `json:"status"`
	Charge        json.RawMessage `json:"charge"`
	PaymentIntent json.RawMessage `json:"payment_intent"`
}

func classifyDispute(ev stripe.Event) (billing.EventClassification, error) {
	var d eventDispute
	if err := json.Unmarshal(ev.Data.Raw, &d); err != nil {
		return billing.EventClassification{}, errors.New("stripegw: cannot decode dispute from event " + ev.ID)
	}
	if d.ID == "" {
		return billing.EventClassification{}, errors.New("stripegw: dispute event " + ev.ID + " carries no dispute id")
	}
	return billing.EventClassification{
		Actionable:        true,
		Kind:              billing.EventKindDispute,
		DisputeID:         d.ID,
		DisputeStatusHint: d.Status,
		ChargeID:          expandableID(d.Charge),
		PaymentIntentID:   expandableID(d.PaymentIntent),
	}, nil
}

func classifyChargeRefunded(ev stripe.Event) (billing.EventClassification, error) {
	var ch eventCharge
	if err := json.Unmarshal(ev.Data.Raw, &ch); err != nil {
		return billing.EventClassification{}, errors.New("stripegw: cannot decode charge from event " + ev.ID)
	}
	if ch.ID == "" {
		return billing.EventClassification{}, errors.New("stripegw: charge event " + ev.ID + " carries no charge id")
	}
	return billing.EventClassification{
		Actionable:      true,
		Kind:            billing.EventKindRefund,
		ChargeID:        ch.ID,
		PaymentIntentID: expandableID(ch.PaymentIntent),
		DepositID:       ch.Metadata["tokevo_deposit_id"],
		SubjectID:       ch.Metadata["tokevo_billing_subject_id"],
		Binding:         ch.Metadata[billing.BindingMetadataKey],
	}, nil
}

func classifyRefundUpdated(ev stripe.Event) (billing.EventClassification, error) {
	var r eventRefund
	if err := json.Unmarshal(ev.Data.Raw, &r); err != nil {
		return billing.EventClassification{}, errors.New("stripegw: cannot decode refund from event " + ev.ID)
	}
	return billing.EventClassification{
		Actionable:      true,
		Kind:            billing.EventKindRefund,
		RefundID:        r.ID,
		ChargeID:        expandableID(r.Charge),
		PaymentIntentID: expandableID(r.PaymentIntent),
	}, nil
}

func classifySession(ev stripe.Event) (billing.EventClassification, error) {
	var s eventSession
	if err := json.Unmarshal(ev.Data.Raw, &s); err != nil {
		return billing.EventClassification{}, errors.New("stripegw: cannot decode checkout session from event " + ev.ID)
	}
	out := billing.EventClassification{
		Actionable:      true,
		Kind:            billing.EventKindPayment,
		DepositID:       s.Metadata["tokevo_deposit_id"],
		SubjectID:       s.Metadata["tokevo_billing_subject_id"],
		Binding:         s.Metadata[billing.BindingMetadataKey],
		SessionID:       s.ID,
		PaymentIntentID: expandableID(s.PaymentIntent),
		StatusHint:      SessionStatusToPayment(s.Status, s.PaymentStatus),
	}
	paid := s.PaymentStatus == "paid" || s.PaymentStatus == "no_payment_required"

	switch string(ev.Type) {
	case EventCheckoutExpired:
		out.StatusHint = SessionStatusToPayment(s.Status, s.PaymentStatus)
	case EventCheckoutAsyncFailed:
		out.StatusHint = billing.PaymentFailed
		out.FailureCode = "async_payment_failed"
		out.FailureMsg = "the customer's asynchronous payment did not settle"
	}

	if paid {
		out.PaidClaim = true
		out.SettlementCommand = billing.DepositCreditCommand(out.DepositID)
	}
	return out, nil
}

func classifyPaymentIntent(ev stripe.Event) (billing.EventClassification, error) {
	var pi eventPaymentIntent
	if err := json.Unmarshal(ev.Data.Raw, &pi); err != nil {
		return billing.EventClassification{}, errors.New("stripegw: cannot decode payment intent from event " + ev.ID)
	}
	out := billing.EventClassification{
		Actionable:      true,
		Kind:            billing.EventKindPayment,
		DepositID:       pi.Metadata["tokevo_deposit_id"],
		SubjectID:       pi.Metadata["tokevo_billing_subject_id"],
		Binding:         pi.Metadata[billing.BindingMetadataKey],
		PaymentIntentID: pi.ID,
		ChargeID:        expandableID(pi.LatestCharge),
	}
	switch string(ev.Type) {
	case EventPaymentIntentSucceeded:
		out.StatusHint = billing.PaymentSucceeded
		out.PaidClaim = true
		out.SettlementCommand = billing.DepositCreditCommand(out.DepositID)
	case EventPaymentIntentFailed:
		out.StatusHint = billing.PaymentFailed
		if pi.LastPaymentErr != nil {
			out.FailureCode, out.FailureMsg = pi.LastPaymentErr.Code, pi.LastPaymentErr.Message
		} else {
			out.FailureCode = "payment_failed"
		}
	case EventPaymentIntentCanceled:
		out.StatusHint = billing.PaymentCancelled
		out.FailureCode = "canceled"
		out.FailureMsg = pi.CancellationReason
	case EventPaymentIntentProcessing:
		out.StatusHint = billing.PaymentProcessing
	case EventPaymentIntentAction:
		out.StatusHint = billing.PaymentRequiresAction
	}
	return out, nil
}

func expandableID(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var obj struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return obj.ID
	}
	return ""
}
