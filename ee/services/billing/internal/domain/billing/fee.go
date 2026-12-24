package billing

import (
	"net/http"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type FeeSchedule struct {
	ID        string
	Version   int
	Currency  string
	AppliesTo string

	EffectiveFrom time.Time
	EffectiveTo   *time.Time

	RateNumerator   int64
	RateDenominator int64

	MinFeeMinor       int64
	MinPrincipalMinor int64
	MaxPrincipalMinor int64
	MinorUnitScale    int
	RoundingMode      money.RoundingMode
	CollectsTax       bool
}

type FeeQuote struct {
	ScheduleID      string
	Currency        string
	PrincipalMinor  int64
	FeeMinor        int64
	TaxMinor        int64
	GrossMinor      int64
	PrincipalAmount money.Amount
	MinorUnitScale  int
	QuotedAt        time.Time
}

const (
	CodeAmountOutOfRange     = "deposit_amount_out_of_range"
	CodeAmountNotCentAligned = "deposit_amount_not_cent_aligned"
	CodeNoFeeSchedule        = "no_fee_schedule"
	CodePurchaseKeyConflict  = "purchase_key_conflict"
	CodePurchaseInProgress   = "purchase_in_progress"
	CodeDepositNotFound      = "deposit_not_found"
	CodeDepositTerminal      = "deposit_already_terminal"
	CodeProviderUnavailable  = "payment_provider_unavailable"
	CodeVerificationFailed   = "provider_payment_verification_failed"
	CodeInvalidCapability    = "invalid_capability_token"
	CodeOperatorReview       = "deposit_requires_operator_review"
)

func (s FeeSchedule) Quote(principalMinor int64, now time.Time) (FeeQuote, error) {
	if err := s.Validate(); err != nil {
		return FeeQuote{}, err
	}
	if principalMinor < s.MinPrincipalMinor || principalMinor > s.MaxPrincipalMinor {
		return FeeQuote{}, &ProtocolError{
			Code: CodeAmountOutOfRange, Status: http.StatusUnprocessableEntity,
			Message: "a purchase must be between " +
				renderMinor(s.MinPrincipalMinor, s.MinorUnitScale) + " and " +
				renderMinor(s.MaxPrincipalMinor, s.MinorUnitScale) + " " + s.Currency,
			Rule: "D4", Alert: billingcontract.AlertNone, NoStore: true,
		}
	}

	principalAmount, err := money.FromMinor(principalMinor, s.MinorUnitScale)
	if err != nil {
		return FeeQuote{}, ErrInvalidRequest("principal " +
			renderMinor(principalMinor, s.MinorUnitScale) + " is not representable: " + err.Error())
	}
	rated, err := mulDiv(principalAmount, s.RateNumerator, s.RateDenominator)
	if err != nil {
		return FeeQuote{}, ErrInternal("fee rate arithmetic overflowed", err)
	}
	percentageFeeMinor, err := money.RoundToMinor(rated, s.MinorUnitScale, s.RoundingMode)
	if err != nil {
		return FeeQuote{}, ErrInternal("round percentage fee", err)
	}

	feeMinor := percentageFeeMinor
	if s.MinFeeMinor > feeMinor {
		feeMinor = s.MinFeeMinor
	}

	if s.CollectsTax {
		return FeeQuote{}, ErrInternal(
			"fee schedule "+s.ID+" declares collects_tax; provider-computed tax is not implemented (plan D4)", nil)
	}
	grossMinor := principalMinor + feeMinor
	if grossMinor < principalMinor {
		return FeeQuote{}, ErrInternal("gross amount overflowed", nil)
	}

	return FeeQuote{
		ScheduleID:      s.ID,
		Currency:        s.Currency,
		PrincipalMinor:  principalMinor,
		FeeMinor:        feeMinor,
		TaxMinor:        0,
		GrossMinor:      grossMinor,
		PrincipalAmount: principalAmount,
		MinorUnitScale:  s.MinorUnitScale,
		QuotedAt:        now,
	}, nil
}

func (s FeeSchedule) Validate() error {
	switch {
	case s.ID == "":
		return ErrInternal("fee schedule has no id", nil)
	case s.RateDenominator <= 0:
		return ErrInternal("fee schedule "+s.ID+" has a non-positive rate denominator", nil)
	case s.RateNumerator < 0 || s.RateNumerator >= s.RateDenominator:
		return ErrInternal("fee schedule "+s.ID+" has a rate outside [0,1)", nil)
	case s.MinFeeMinor < 0:
		return ErrInternal("fee schedule "+s.ID+" has a negative minimum fee", nil)
	case s.MinPrincipalMinor <= 0 || s.MaxPrincipalMinor < s.MinPrincipalMinor:
		return ErrInternal("fee schedule "+s.ID+" has inverted or non-positive principal bounds", nil)
	case s.MinorUnitScale < 0 || s.MinorUnitScale > 6:
		return ErrInternal("fee schedule "+s.ID+" has an unsupported minor-unit scale", nil)
	case !s.RoundingMode.Valid():
		return ErrInternal("fee schedule "+s.ID+" carries unknown rounding mode "+
			string(s.RoundingMode)+"; refusing to price against a policy this binary does not implement", nil)
	case len(s.Currency) != 3:
		return ErrInternal("fee schedule "+s.ID+" has a malformed currency", nil)
	}
	return nil
}

func mulDiv(a money.Amount, num, den int64) (money.Amount, error) {
	if den <= 0 {
		return 0, money.ErrOverflow
	}
	v := int64(a)
	q, r := v/den, v%den
	if num != 0 && (q > maxInt64/num || q < minInt64/num) {
		return 0, money.ErrOverflow
	}
	hi := q * num
	if num != 0 && (r > maxInt64/num || r < minInt64/num) {
		return 0, money.ErrOverflow
	}
	lo := (r * num) / den
	if (lo > 0 && hi > maxInt64-lo) || (lo < 0 && hi < minInt64-lo) {
		return 0, money.ErrOverflow
	}
	return money.Amount(hi + lo), nil
}

const (
	maxInt64 = int64(^uint64(0) >> 1)
	minInt64 = -maxInt64 - 1
)

func renderMinor(minor int64, scale int) string {
	a, err := money.FromMinor(minor, scale)
	if err != nil {
		return "an unrepresentable amount"
	}
	s := a.String()
	if dot := len(s) - money.Scale - 1; dot > 0 && scale >= 0 {
		if scale == 0 {
			return s[:dot]
		}
		return s[:dot+1+scale]
	}
	return s
}
