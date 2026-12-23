package billingsettle

import (
	"testing"

	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
)

func TestShadowNeverTripsTheBreakerOnTheConversionFallback(t *testing.T) {
	unrepresentable := decimal.RequireFromString("0.0000000000005")

	shadow := Money{
		RatedActualKnown: true,
		RatedActual:      unrepresentable,
		AuthorizedAmount: decimal.Zero,
	}
	_, obligations, ok := shadow.Validate(billingcontract.ResolutionShadowObservation)
	if ok {
		t.Fatal("an unrepresentable rated figure must still be refused")
	}
	if obligations.TripOverageBreaker {
		t.Error("a shadow observation tripped the overage breaker through the " +
			"conversion fallback; observational traffic must never close the breaker " +
			"against real ENFORCED admissions (AZ-29)")
	}

	capture := Money{
		RatedActualKnown: true,
		RatedActual:      unrepresentable,
		AuthorizedAmount: decimal.Zero,
	}
	if _, obligations, _ := capture.Validate(billingcontract.ResolutionCapture); !obligations.TripOverageBreaker {
		t.Error("a capture with an unrepresentable rated cost above its ceiling must " +
			"still trip the breaker")
	}
}
