package billingsettle

import (
	"fmt"
	"math"

	"github.com/shopspring/decimal"

	"tokevo/contract/billingcontract"
)

const Scale int32 = 12

var scaleFactor = decimal.New(1, Scale)

var MaxRepresentable = decimal.NewFromInt(math.MaxInt64).Div(scaleFactor)

type Money struct {
	RatedActualKnown bool
	EvidenceKind     billingcontract.EvidenceKind

	RatedActual      decimal.Decimal
	CustomerCharge   decimal.Decimal
	AuthorizedAmount decimal.Decimal

	LossKind      billingcontract.LossKind
	LossAmount    decimal.Decimal
	LossEstimate  decimal.Decimal
	ExposureBound decimal.Decimal
}

type Obligations struct {
	TripOverageBreaker bool

	RecordRealizedLoss decimal.Decimal

	AlertPlatformLoss bool

	Excess decimal.Decimal
}

func (m Money) Validate(res billingcontract.SettlementResolution) (problem string, obligations Obligations, ok bool) {
	cm, err := m.toContract()
	if err != nil {
		return err.Error(), m.overageObligation(res), false
	}
	rawProblem, rawObligations, valid := cm.ValidateWithObligations(res)
	out := Obligations{
		TripOverageBreaker: rawObligations.TripOverageBreaker,
		AlertPlatformLoss:  rawObligations.AlertPlatformLoss,
		RecordRealizedLoss: fromContractAmount(rawObligations.RecordRealizedLoss),
	}
	if out.TripOverageBreaker {
		out.Excess = m.RatedActual.Sub(m.AuthorizedAmount)
	}
	if !valid {
		return rawProblem, out, false
	}
	if rawObligations.ReduceBookedLoss != 0 || rawObligations.IssueCustomerCredit != 0 {
		return fmt.Sprintf(
			"the settlement projection returned a correction obligation (reduce_booked_loss=%d, "+
				"issue_customer_credit=%d, both at the projection's 1e-6 scale) on a FIRST "+
				"settlement; those arise only from late evidence (AT-37) and this path has nowhere "+
				"to discharge them",
			rawObligations.ReduceBookedLoss, rawObligations.IssueCustomerCredit), out, false
	}
	return "", out, true
}

func (m Money) overageObligation(res billingcontract.SettlementResolution) Obligations {
	if res == billingcontract.ResolutionShadowObservation {
		return Obligations{}
	}
	if !m.RatedActual.GreaterThan(m.AuthorizedAmount) {
		return Obligations{}
	}
	return Obligations{
		TripOverageBreaker: true,
		AlertPlatformLoss:  true,
		Excess:             m.RatedActual.Sub(m.AuthorizedAmount),
	}
}

func (m Money) toContract() (billingcontract.SettlementMoney, error) {
	out := billingcontract.SettlementMoney{
		RatedActualKnown: m.RatedActualKnown,
		EvidenceKind:     m.EvidenceKind,
		LossKind:         m.LossKind,
	}
	for _, f := range []struct {
		dst  *billingcontract.Amount
		name string
		v    decimal.Decimal
	}{
		{&out.RatedActual, "rated_actual", m.RatedActual},
		{&out.CustomerCharge, "customer_charge", m.CustomerCharge},
		{&out.AuthorizedAmount, "authorized_amount", m.AuthorizedAmount},
		{&out.LossAmount, "loss_amount", m.LossAmount},
		{&out.LossEstimate, "loss_estimate", m.LossEstimate},
		{&out.ExposureBound, "exposure_bound", m.ExposureBound},
	} {
		a, err := toContractAmount(f.v)
		if err != nil {
			return billingcontract.SettlementMoney{}, fmt.Errorf("%s: %w", f.name, err)
		}
		*f.dst = a
	}
	return out, nil
}

func toContractAmount(v decimal.Decimal) (billingcontract.Amount, error) {
	if v.Exponent() < -Scale {
		return 0, fmt.Errorf(
			"%s carries more precision than the %d-digit scale storage holds, so validating it "+
				"would check a different figure from the one stored", v, Scale)
	}
	scaled := v.Mul(scaleFactor)
	if !scaled.IsInteger() {
		return 0, fmt.Errorf("%s does not scale to an integer at %d digits", v, Scale)
	}
	if scaled.Abs().GreaterThan(decimal.NewFromInt(math.MaxInt64)) {
		return 0, fmt.Errorf(
			"%s is outside the representable money range (±%s); it is refused rather than "+
				"wrapped, because a wrapped total is the one arithmetic failure that makes an "+
				"invariant check report balanced on a corrupt record", v, MaxRepresentable)
	}
	return billingcontract.Amount(scaled.IntPart()), nil
}

func fromContractAmount(a billingcontract.Amount) decimal.Decimal {
	return decimal.New(int64(a), -Scale)
}

func Canonical(v decimal.Decimal) string { return v.StringFixed(Scale) }
