package billingsettle

import (
	"testing"

	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingceiling"
)

type caseRow struct {
	name string
	res  billingcontract.SettlementResolution

	ratedKnown bool
	evidence   billingcontract.EvidenceKind

	rated      int64
	charge     int64
	authorized int64

	lossKind      billingcontract.LossKind
	lossAmount    int64
	lossEstimate  int64
	exposureBound int64
}

func (c caseRow) contract() billingcontract.SettlementMoney {
	return billingcontract.SettlementMoney{
		RatedActualKnown: c.ratedKnown,
		EvidenceKind:     c.evidence,
		RatedActual:      billingcontract.Amount(c.rated),
		CustomerCharge:   billingcontract.Amount(c.charge),
		AuthorizedAmount: billingcontract.Amount(c.authorized),
		LossKind:         c.lossKind,
		LossAmount:       billingcontract.Amount(c.lossAmount),
		LossEstimate:     billingcontract.Amount(c.lossEstimate),
		ExposureBound:    billingcontract.Amount(c.exposureBound),
	}
}

func (c caseRow) production() Money {
	usd := func(micro int64) decimal.Decimal { return decimal.New(micro, -6) }
	return Money{
		RatedActualKnown: c.ratedKnown,
		EvidenceKind:     c.evidence,
		RatedActual:      usd(c.rated),
		CustomerCharge:   usd(c.charge),
		AuthorizedAmount: usd(c.authorized),
		LossKind:         c.lossKind,
		LossAmount:       usd(c.lossAmount),
		LossEstimate:     usd(c.lossEstimate),
		ExposureBound:    usd(c.exposureBound),
	}
}

func conformanceCases() []caseRow {
	return []caseRow{
		{
			name:       "an ordinary capture under its ceiling",
			res:        billingcontract.ResolutionCapture,
			ratedKnown: true, evidence: billingcontract.EvidenceUnspecified,
			rated: 1_500_000, charge: 1_500_000, authorized: 2_000_000,
			lossKind: billingcontract.LossNone,
		},
		{
			name:       "a capture at exactly the ceiling",
			res:        billingcontract.ResolutionCapture,
			ratedKnown: true, evidence: billingcontract.EvidenceUnspecified,
			rated: 2_000_000, charge: 2_000_000, authorized: 2_000_000,
			lossKind: billingcontract.LossNone,
		},
		{
			name:       "a CAPPED capture: the excess is realized loss and trips the breaker",
			res:        billingcontract.ResolutionCapture,
			ratedKnown: true, evidence: billingcontract.EvidenceUnspecified,
			rated: 3_250_000, charge: 2_000_000, authorized: 2_000_000,
			lossKind: billingcontract.LossRealized, lossAmount: 1_250_000,
		},
		{
			name:       "a release with an evidenced non-zero cost is realized loss",
			res:        billingcontract.ResolutionRelease,
			ratedKnown: true, evidence: billingcontract.EvidenceAuthoritative,
			rated: 750_000, charge: 0, authorized: 2_000_000,
			lossKind: billingcontract.LossRealized, lossAmount: 750_000,
		},
		{
			name:       "a release with an evidenced ZERO cost is loss NONE",
			res:        billingcontract.ResolutionRelease,
			ratedKnown: true, evidence: billingcontract.EvidenceAuthoritative,
			rated: 0, charge: 0, authorized: 2_000_000,
			lossKind: billingcontract.LossNone,
		},
		{
			name:       "a release with NO rated figure is EXPOSURE_ONLY at the ceiling",
			res:        billingcontract.ResolutionRelease,
			ratedKnown: false, evidence: billingcontract.EvidenceAbsent,
			rated: 0, charge: 0, authorized: 2_000_000,
			lossKind: billingcontract.LossExposureOnly, exposureBound: 2_000_000,
		},
		{
			name:       "a release with partial evidence is ESTIMATED, bounded by the ceiling",
			res:        billingcontract.ResolutionRelease,
			ratedKnown: false, evidence: billingcontract.EvidencePartial,
			rated: 0, charge: 0, authorized: 2_000_000,
			lossKind: billingcontract.LossEstimated, lossEstimate: 2_000_000,
		},
		{
			name:       "a shadow observation charges nothing and holds no ceiling",
			res:        billingcontract.ResolutionShadowObservation,
			ratedKnown: true, evidence: billingcontract.EvidenceAuthoritative,
			rated: 1_000_000, charge: 0, authorized: 0,
			lossKind: billingcontract.LossNone,
		},

		{
			name:       "a capture over the ceiling that under-books its loss",
			res:        billingcontract.ResolutionCapture,
			ratedKnown: true, evidence: billingcontract.EvidenceUnspecified,
			rated: 3_000_000, charge: 2_000_000, authorized: 2_000_000,
			lossKind: billingcontract.LossNone,
		},
		{
			name:       "a capture charging more than the ceiling",
			res:        billingcontract.ResolutionCapture,
			ratedKnown: true, evidence: billingcontract.EvidenceUnspecified,
			rated: 3_000_000, charge: 3_000_000, authorized: 2_000_000,
			lossKind: billingcontract.LossRealized, lossAmount: 0,
		},
		{
			name:       "a release that charges the customer",
			res:        billingcontract.ResolutionRelease,
			ratedKnown: true, evidence: billingcontract.EvidenceAuthoritative,
			rated: 500_000, charge: 500_000, authorized: 2_000_000,
			lossKind: billingcontract.LossNone,
		},
		{
			name:       "an unknown rated figure carrying a non-zero rated amount",
			res:        billingcontract.ResolutionRelease,
			ratedKnown: false, evidence: billingcontract.EvidenceAbsent,
			rated: 900_000, charge: 0, authorized: 2_000_000,
			lossKind: billingcontract.LossExposureOnly, exposureBound: 2_000_000,
		},
		{
			name:       "EXPOSURE_ONLY whose bound is not the ceiling",
			res:        billingcontract.ResolutionRelease,
			ratedKnown: false, evidence: billingcontract.EvidenceAbsent,
			rated: 0, charge: 0, authorized: 2_000_000,
			lossKind: billingcontract.LossExposureOnly, exposureBound: 1_000_000,
		},
		{
			name:       "a negative charge",
			res:        billingcontract.ResolutionCapture,
			ratedKnown: true, evidence: billingcontract.EvidenceUnspecified,
			rated: 1_000_000, charge: -1_000_000, authorized: 2_000_000,
			lossKind: billingcontract.LossNone,
		},
	}
}

func TestMoneyAgreesWithTheContractProjection(t *testing.T) {
	for _, tc := range conformanceCases() {
		t.Run(tc.name, func(t *testing.T) {
			wantProblem, wantObl, wantOK := tc.contract().ValidateWithObligations(tc.res)
			_, gotObl, gotOK := tc.production().Validate(tc.res)

			if gotOK != wantOK {
				t.Fatalf("verdict diverged: contract ok=%v (%s), production ok=%v — the AT-28 "+
					"rules are homogeneous relations, so a divergence under a change of scale "+
					"means one implementation is not applying them",
					wantOK, wantProblem, gotOK)
			}
			if gotObl.TripOverageBreaker != wantObl.TripOverageBreaker {
				t.Errorf("TripOverageBreaker diverged: contract=%v production=%v",
					wantObl.TripOverageBreaker, gotObl.TripOverageBreaker)
			}
			if gotObl.AlertPlatformLoss != wantObl.AlertPlatformLoss {
				t.Errorf("AlertPlatformLoss diverged: contract=%v production=%v",
					wantObl.AlertPlatformLoss, gotObl.AlertPlatformLoss)
			}
			wantLoss := decimal.New(int64(wantObl.RecordRealizedLoss), -6)
			if !gotObl.RecordRealizedLoss.Equal(wantLoss) {
				t.Errorf("RecordRealizedLoss diverged: contract=%s production=%s",
					wantLoss, gotObl.RecordRealizedLoss)
			}
		})
	}
}

func TestTheBreakerObligationSurvivesARefusal(t *testing.T) {
	malformed := Money{
		RatedActualKnown: true,
		EvidenceKind:     billingcontract.EvidenceUnspecified,
		RatedActual:      decimal.RequireFromString("3.000000000000"),
		CustomerCharge:   decimal.RequireFromString("2.000000000000"),
		AuthorizedAmount: decimal.RequireFromString("2.000000000000"),
		LossKind:         billingcontract.LossNone,
	}
	_, obl, ok := malformed.Validate(billingcontract.ResolutionCapture)
	if ok {
		t.Fatal("a capped capture that books no loss must be refused (AT-28d)")
	}
	if !obl.TripOverageBreaker {
		t.Fatal("the refused record still owes its AZ-29 trip (AT-28f); dropping it leaves a " +
			"mispriced route serving with the evidence of the mispricing already banked")
	}
	if got := obl.Excess.String(); got != "1" {
		t.Fatalf("the excess recorded against the breaker is %s, want 1 — rated minus "+
			"authorized, derived under the same predicate that decided to trip", got)
	}
}

func TestAnUnderCeilingErrorTripsNothing(t *testing.T) {
	malformed := Money{
		RatedActualKnown: true,
		EvidenceKind:     billingcontract.EvidenceUnspecified,
		RatedActual:      decimal.RequireFromString("1.000000000000"),
		CustomerCharge:   decimal.RequireFromString("1.000000000000"),
		AuthorizedAmount: decimal.RequireFromString("5.000000000000"),
		LossKind:         billingcontract.LossNone,
	}
	_, obl, ok := malformed.Validate(billingcontract.ResolutionRelease)
	if ok {
		t.Fatal("a release that debits the customer must be refused")
	}
	if obl.TripOverageBreaker {
		t.Fatal("an under-ceiling formatting error must trip NOTHING (AT-28f): the breaker " +
			"exists to stop a mispriced route, and firing it here fails every subsequent " +
			"ENFORCED admission for a reason unrelated to pricing")
	}
}

func TestAmountsFinerThanStorageAreRefusedRatherThanRounded(t *testing.T) {
	m := Money{
		RatedActualKnown: true,
		EvidenceKind:     billingcontract.EvidenceUnspecified,
		RatedActual:      decimal.RequireFromString("0.0000000000005"),
		CustomerCharge:   decimal.RequireFromString("0.0000000000005"),
		AuthorizedAmount: decimal.RequireFromString("1"),
		LossKind:         billingcontract.LossNone,
	}
	problem, obl, ok := m.Validate(billingcontract.ResolutionCapture)
	if ok {
		t.Fatal("an amount finer than the 12-digit storage scale must be refused")
	}
	if problem == "" {
		t.Fatal("the refusal must say why")
	}
	if obl.TripOverageBreaker || !obl.RecordRealizedLoss.IsZero() {
		t.Fatal("an under-ceiling conversion failure must trip NOTHING; AZ-28j keys the trip " +
			"on a genuine overage")
	}
}

func TestAnUnrepresentableOverageStillTripsTheBreaker(t *testing.T) {
	huge := MaxRepresentable.Mul(decimal.NewFromInt(3))
	m := Money{
		RatedActualKnown: true,
		EvidenceKind:     billingcontract.EvidenceUnspecified,
		RatedActual:      huge,
		CustomerCharge:   decimal.RequireFromString("2"),
		AuthorizedAmount: decimal.RequireFromString("2"),
		LossKind:         billingcontract.LossRealized,
		LossAmount:       huge.Sub(decimal.RequireFromString("2")),
	}
	problem, obl, ok := m.Validate(billingcontract.ResolutionCapture)
	if ok {
		t.Fatal("an amount beyond the representable range must be refused")
	}
	if problem == "" {
		t.Fatal("the refusal must say why")
	}
	if !obl.TripOverageBreaker || !obl.AlertPlatformLoss {
		t.Fatal("a rated cost that overflows the money type is an enormous ceiling overage " +
			"and still owes its AZ-29 trip (AT-28f)")
	}
	if !obl.Excess.Equal(huge.Sub(decimal.RequireFromString("2"))) {
		t.Errorf("the excess is %s, want rated minus authorized computed in decimal", obl.Excess)
	}
}

func TestAmountsBeyondTheRepresentableRangeAreRefusedRatherThanWrapped(t *testing.T) {
	over := MaxRepresentable.Add(decimal.NewFromInt(1))
	m := Money{
		RatedActualKnown: true,
		EvidenceKind:     billingcontract.EvidenceUnspecified,
		RatedActual:      over,
		CustomerCharge:   over,
		AuthorizedAmount: over,
		LossKind:         billingcontract.LossNone,
	}
	if _, _, ok := m.Validate(billingcontract.ResolutionCapture); ok {
		t.Fatalf("an amount above %s must be refused rather than wrapped", MaxRepresentable)
	}
}

func TestCanonicalRendersAtTheProtocolScale(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"5", "5.000000000000"},
		{"0", "0.000000000000"},
		{"0.5", "0.500000000000"},
		{"1.000000000001", "1.000000000001"},
	} {
		if got := Canonical(decimal.RequireFromString(tc.in)); got != tc.want {
			t.Errorf("Canonical(%s) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTheAdmissionBoundMatchesTheSettlementBound(t *testing.T) {
	if !billingceiling.MaxSettleableAmount().Equal(MaxRepresentable) {
		t.Fatalf("admission refuses above %s and settlement refuses above %s; the gap is a "+
			"range of authorizations that can be created and never resolved",
			billingceiling.MaxSettleableAmount(), MaxRepresentable)
	}
}
