package billing

import (
	"strings"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type RefundRequest struct {
	Now                      time.Time
	Lot                      Grant
	ActiveAuthorizationHolds money.Amount
	ActiveRefundReservations money.Amount
	RequestedAmount          money.Amount
	WalletFrozen             bool
	OutstandingDebt          money.Amount
	DepositDebtRepaidAmount  money.Amount
}

func CheckRefundEligibility(r RefundRequest) []string {
	if _, err := r.Lot.ComputeRemaining(); err != nil {
		return []string{"grant_totals_uncomputable"}
	}
	var expiresAt, refundableUntil int64
	if r.Lot.ExpiresAt != nil {
		expiresAt = r.Lot.ExpiresAt.Unix()
	}
	if r.Lot.RefundableUntil != nil {
		refundableUntil = r.Lot.RefundableUntil.Unix()
	}
	return billingcontract.CheckRefundEligibility(billingcontract.RefundRequest{
		NowUnix: r.Now.Unix(),
		Lot: billingcontract.GrantLot{
			ID:                    r.Lot.GrantID,
			Kind:                  string(r.Lot.Kind),
			Original:              r.Lot.Original.Protocol(),
			SpendAllocations:      r.Lot.SpendAllocations.Protocol(),
			Refunds:               r.Lot.Refunds.Protocol(),
			Expiries:              r.Lot.Expiries.Protocol(),
			RevocationAllocations: r.Lot.RevocationAllocations.Protocol(),
			MergeTransfersOut:     r.Lot.MergeTransfersOut.Protocol(),
			Restorations:          r.Lot.Restorations.Protocol(),
			SpendPriority:         r.Lot.SpendPriority,
			ExpiresAtUnix:         expiresAt,
			CreatedAtUnix:         r.Lot.CreatedAt.Unix(),
			RefundableUntilUnix:   refundableUntil,
		},
		ActiveAuthorizationHolds: r.ActiveAuthorizationHolds.Protocol(),
		ActiveRefundReservations: r.ActiveRefundReservations.Protocol(),
		RequestedAmount:          r.RequestedAmount.Protocol(),
		WalletFrozen:             r.WalletFrozen,
		OutstandingDebt:          r.OutstandingDebt.Protocol(),
		DepositDebtRepaidAmount:  r.DepositDebtRepaidAmount.Protocol(),
	})
}

type RefundAdmission struct {
	Deposit                  Deposit
	Lot                      Grant
	ActiveAuthorizationHolds money.Amount
	ActiveRefundReservations money.Amount
	RequestedAmount          money.Amount
	RequestedAmountMinor     int64
	WalletFrozen             bool
	OutstandingDebt          money.Amount
	Now                      time.Time
}

func CheckRefundAdmission(a RefundAdmission) []string {
	failed := CheckRefundEligibility(RefundRequest{
		Now:                      a.Now,
		Lot:                      a.Lot,
		ActiveAuthorizationHolds: a.ActiveAuthorizationHolds,
		ActiveRefundReservations: a.ActiveRefundReservations,
		RequestedAmount:          a.RequestedAmount,
		WalletFrozen:             a.WalletFrozen,
		OutstandingDebt:          a.OutstandingDebt,
		DepositDebtRepaidAmount:  a.Deposit.DebtRepaidAmount,
	})
	failed = append(failed,
		CheckRefundDepositConditions(a.Deposit, a.RequestedAmount, a.RequestedAmountMinor)...)

	if a.Lot.SourceKey != a.Deposit.DepositID || a.Lot.Kind != GrantPurchased {
		failed = append(failed, RefundB4bGrantBelongsDeposit)
	}
	return failed
}

func CheckRefundWalletConditions(frozen bool, outstandingDebt, depositDebtRepaid money.Amount) []string {
	var failed []string
	if frozen {
		failed = append(failed, billingcontract.RefundR6NotFrozen)
	}
	if !outstandingDebt.IsZero() {
		failed = append(failed, billingcontract.RefundR7NoDebt)
	}
	if !depositDebtRepaid.IsZero() {
		failed = append(failed, billingcontract.RefundR8NoDebtRepayment)
	}
	return failed
}

func CheckRefundDepositConditions(dep Deposit, requested money.Amount, requestedMinor int64) []string {
	var failed []string
	if !dep.CreditedPrincipal.IsPositive() {
		failed = append(failed, RefundB4bDepositCredited)
	}
	if dep.ReversibleExposure != dep.CreditedPrincipal {
		failed = append(failed, RefundB4bDepositNotReversed)
	}
	if requested != dep.Quote.PrincipalAmount ||
		requestedMinor != dep.Quote.PrincipalMinor ||
		requestedMinor <= 0 {
		failed = append(failed, RefundB4bAmountEqualsQuote)
	}
	if strings.TrimSpace(dep.ProviderChargeID) == "" {
		failed = append(failed, RefundB4bDepositHasCharge)
	}
	return failed
}
