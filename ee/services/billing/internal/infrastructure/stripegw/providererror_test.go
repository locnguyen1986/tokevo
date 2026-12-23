package stripegw

import (
	"testing"

	stripe "github.com/stripe/stripe-go/v84"

	"tokevo/billing/internal/domain/billing"
)

func TestAmbiguousStatusesAreRetryable(t *testing.T) {
	for status, retryable := range map[int]bool{400: false, 402: false, 404: false, 408: true, 409: true, 429: true, 500: true} {
		pe := billing.AsProtocolError(providerError("op", &stripe.Error{HTTPStatusCode: status, Type: stripe.ErrorTypeInvalidRequest}))
		if pe.Retryable != retryable || pe.Terminal == retryable {
			t.Errorf("HTTP %d: retryable = %v, terminal = %v", status, pe.Retryable, pe.Terminal)
		}
	}
}
