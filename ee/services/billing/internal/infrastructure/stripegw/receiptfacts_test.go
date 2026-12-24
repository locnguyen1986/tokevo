package stripegw

import (
	"testing"

	stripe "github.com/stripe/stripe-go/v84"

	"tokevo/billing/internal/domain/billing"
)

func TestReceiptFactsComeOnlyFromAnExpandedCharge(t *testing.T) {
	var f billing.ProviderPaymentFacts
	applyChargeReceiptFacts(&f, &stripe.Charge{ID: "ch_stub", ReceiptURL: "https://r/1"})
	if f.ReceiptURL != "" || f.CardBrand != "" || f.CardLast4 != "" {
		t.Fatalf("a stub with Created == 0 must contribute no facts, got %+v", f)
	}

	applyChargeReceiptFacts(&f, &stripe.Charge{
		ID: "ch_full", Created: 1_700_000_000, ReceiptURL: "https://r/2",
		PaymentMethodDetails: &stripe.ChargePaymentMethodDetails{
			Card: &stripe.ChargePaymentMethodDetailsCard{Brand: "visa", Last4: "4242"},
		},
	})
	if f.ReceiptURL != "https://r/2" || f.CardBrand != "visa" || f.CardLast4 != "4242" {
		t.Fatalf("an expanded charge must contribute its facts, got %+v", f)
	}
}
