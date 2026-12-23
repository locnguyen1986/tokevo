package billing

import (
	"encoding/json"
	"strconv"
	"strings"
)

const RefundOrderMetadataKey = "tokevo_refund_order_id"

const RefundReasonRequestedByCustomer = "requested_by_customer"

type RefundRequestBinding struct {
	RefundOrderID  string
	DepositID      string
	AmountMinor    int64
	Currency       string
	Reason         string
	IdempotencyKey string
}

func DecodeRefundRequest(body []byte, want RefundRequestBinding) (RefundPaymentInput, error) {
	if len(body) == 0 {
		return RefundPaymentInput{}, ErrRefundOrderNeedsOperator(want.RefundOrderID,
			"it has no persisted provider request, so no attempt could present the provider a "+
				"byte-identical body under the same idempotency key")
	}
	var in RefundPaymentInput
	if err := json.Unmarshal(body, &in); err != nil {
		return RefundPaymentInput{}, ErrInternal(
			"decode the persisted provider refund request for order "+want.RefundOrderID, err)
	}
	disagree := func(field, got, expected string) error {
		return ErrInvariant("B4b-request-binding",
			"refund order "+want.RefundOrderID+"'s persisted provider request names "+field+" "+
				got+" while the order names "+expected+
				"; a request and a ledger effect that disagree about the money are two movements")
	}
	if in.RefundOrderID != want.RefundOrderID {
		return RefundPaymentInput{}, disagree("refund order", in.RefundOrderID, want.RefundOrderID)
	}
	if in.DepositID != want.DepositID {
		return RefundPaymentInput{}, disagree("deposit", in.DepositID, want.DepositID)
	}
	if in.AmountMinor != want.AmountMinor {
		return RefundPaymentInput{}, disagree("amount",
			strconv.FormatInt(in.AmountMinor, 10), strconv.FormatInt(want.AmountMinor, 10))
	}
	if !strings.EqualFold(in.Currency, want.Currency) {
		return RefundPaymentInput{}, disagree("currency", in.Currency, want.Currency)
	}
	if in.Reason != want.Reason {
		return RefundPaymentInput{}, disagree("provider reason",
			quoteOrNone(in.Reason), quoteOrNone(want.Reason))
	}
	if in.IdempotencyKey != want.IdempotencyKey {
		return RefundPaymentInput{}, disagree("idempotency key", in.IdempotencyKey, want.IdempotencyKey)
	}
	return in, nil
}

func (in RefundPaymentInput) AgreesWithDeposit(dep Deposit) error {
	disagree := func(field, got, expected string) error {
		return ErrInvariant("B4b-request-binding",
			"refund order "+in.RefundOrderID+"'s provider request names "+field+" "+got+
				" while deposit "+dep.DepositID+" owns "+expected)
	}
	if dep.ProviderChargeID == "" {
		return ErrInvariant("B4b-request-binding",
			"deposit "+dep.DepositID+" has no charge bound and cannot carry a refund request")
	}
	if in.ChargeID != dep.ProviderChargeID {
		return disagree("charge", quoteOrNone(in.ChargeID), dep.ProviderChargeID)
	}
	if in.PaymentIntentID != dep.ProviderPaymentID {
		return disagree("payment intent",
			quoteOrNone(in.PaymentIntentID), quoteOrNone(dep.ProviderPaymentID))
	}
	return nil
}

func quoteOrNone(v string) string {
	if v == "" {
		return "(none)"
	}
	return v
}
