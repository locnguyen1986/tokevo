package billing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
)

type PurchaseQuoteReader interface {
	ReadPurchaseQuote(context.Context, string, string) (*Deposit, error)
}

func QuoteReviewID(subjectID string, q FeeQuote) string {
	raw, _ := json.Marshal([]any{"customer-quote-v1", subjectID, q.ScheduleID,
		q.Currency, q.PrincipalMinor, q.FeeMinor, q.TaxMinor, q.GrossMinor,
		q.PrincipalAmount.String(), q.MinorUnitScale})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func ValidateQuoteReview(subjectID string, q FeeQuote, reviewedID string) error {
	if reviewedID == "" || reviewedID == QuoteReviewID(subjectID, q) {
		return nil
	}
	return &ProtocolError{
		Code: "reviewed_quote_changed", Status: http.StatusUnprocessableEntity,
		Message: "The payer or price changed. Review the current quote before paying. This attempt created no purchase.",
		Rule:    "customer-quote-review", NoStore: true,
	}
}
