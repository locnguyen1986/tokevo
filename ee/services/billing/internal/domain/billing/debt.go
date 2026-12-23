package billing

import (
	"errors"
	"sort"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type DebtSource struct {
	DebtSourceID string
	WalletID     string
	OrgPublicID  string
	OriginKind   string
	Outstanding  money.Amount
	IncurredAt   time.Time
}

type DebtMovementKind = billingcontract.DebtMovementKind

const (
	DebtIncrease     = billingcontract.DebtIncrease
	DebtRepayment    = billingcontract.DebtRepayment
	DebtCompensation = billingcontract.DebtCompensation
	DebtMergeOut     = billingcontract.DebtMergeOut
	DebtMergeIn      = billingcontract.DebtMergeIn
)

type DebtMovement struct {
	WalletID     string
	OrgPublicID  string
	DebtSourceID string
	Kind         DebtMovementKind
	Amount       money.Amount
	SourceID     string
	DepositID    string
}

var ErrMalformedDebtMovement = errors.New("billing: malformed debt movement (LG-6a)")

func (m DebtMovement) Validate() error {
	problem, ok := billingcontract.DebtMovement{
		Kind:         m.Kind,
		SourceID:     m.SourceID,
		Amount:       m.Amount.Protocol(),
		DebtSourceID: m.DebtSourceID,
	}.Validate()
	if !ok {
		return &ProtocolError{
			Code: CodeInvalidRequest, Status: 422,
			Message: problem, Rule: "LG-6a", Alert: billingcontract.AlertPage,
			wrapped: ErrMalformedDebtMovement,
		}
	}
	if m.Kind == DebtRepayment && m.DepositID == "" {
		return &ProtocolError{
			Code: CodeInvalidRequest, Status: 422,
			Message: "a debt repayment must name the repaying deposit (LG-11b)",
			Rule:    "LG-11b", Alert: billingcontract.AlertPage,
			wrapped: ErrMalformedDebtMovement,
		}
	}
	if m.Kind != DebtRepayment && m.DepositID != "" {
		return &ProtocolError{
			Code: CodeInvalidRequest, Status: 422,
			Message: "only a repayment names a deposit (LG-11b)",
			Rule:    "LG-11b", Alert: billingcontract.AlertPage,
			wrapped: ErrMalformedDebtMovement,
		}
	}
	return nil
}

func SortRepaymentOrder(sources []DebtSource) []DebtSource {
	out := make([]DebtSource, len(sources))
	copy(out, sources)
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].IncurredAt.Equal(out[j].IncurredAt) {
			return out[i].IncurredAt.Before(out[j].IncurredAt)
		}
		return out[i].DebtSourceID < out[j].DebtSourceID
	})
	return out
}

type RepaymentAllocation struct {
	DebtSourceID string
	Amount       money.Amount
}

type DepositSplit struct {
	DebtRepaid money.Amount
	Spendable  money.Amount
	PerSource  []RepaymentAllocation
}

func SplitDeposit(principal money.Amount, sources []DebtSource) (DepositSplit, error) {
	if principal.IsNegative() {
		return DepositSplit{}, ErrInvalidRequest("deposit principal must be non-negative")
	}
	remaining := principal
	var repaid money.Amount
	var per []RepaymentAllocation
	for _, s := range SortRepaymentOrder(sources) {
		if !remaining.IsPositive() {
			break
		}
		if !s.Outstanding.IsPositive() {
			continue
		}
		take := money.Min(s.Outstanding, remaining)
		per = append(per, RepaymentAllocation{DebtSourceID: s.DebtSourceID, Amount: take})
		var err error
		if repaid, err = money.Add(repaid, take); err != nil {
			return DepositSplit{}, ErrInternal("deposit repayment total overflowed", err)
		}
		if remaining, err = money.Sub(remaining, take); err != nil {
			return DepositSplit{}, ErrInternal("deposit remainder underflowed", err)
		}
	}
	return DepositSplit{DebtRepaid: repaid, Spendable: remaining, PerSource: per}, nil
}

type DebtHistory struct {
	DebtSourceID  string
	Declared      money.Amount
	Increases     money.Amount
	Repayments    money.Amount
	Compensations money.Amount
	MergeOut      money.Amount
	MergeIn       money.Amount
}

func (h DebtHistory) Net() (money.Amount, error) {
	acc, err := money.Add(h.Increases, h.MergeIn)
	if err != nil {
		return 0, err
	}
	for _, sub := range []money.Amount{h.Repayments, h.Compensations, h.MergeOut} {
		if acc, err = money.Sub(acc, sub); err != nil {
			return 0, err
		}
	}
	return acc, nil
}

func CheckDebtReconciliation(walletDebt money.Amount, histories []DebtHistory) []InvariantFailure {
	var out []InvariantFailure
	var total money.Amount
	for _, h := range histories {
		net, err := h.Net()
		if err != nil {
			out = append(out, InvariantFailure{"LG-I7", "debt history for " + h.DebtSourceID + " overflowed"})
			continue
		}
		if net.IsNegative() {
			out = append(out, InvariantFailure{"LG-I7a",
				"obligation " + h.DebtSourceID + " was repaid past zero: net " + net.String()})
		}
		if net != h.Declared {
			out = append(out, InvariantFailure{"LG-I7a",
				"obligation " + h.DebtSourceID + " declares " + h.Declared.String() +
					" but its history nets " + net.String()})
		}
		if !h.Increases.IsPositive() && !h.MergeIn.IsPositive() {
			out = append(out, InvariantFailure{"LG-I6",
				"obligation " + h.DebtSourceID + " has no recorded cause: no increase and no merge_in"})
		}
		if total, err = money.Add(total, h.Declared); err != nil {
			out = append(out, InvariantFailure{"LG-I7", "declared debt total overflowed"})
			return out
		}
	}
	if total != walletDebt {
		out = append(out, InvariantFailure{"LG-I7a",
			"outstanding_debt " + walletDebt.String() + " != sum of per-source balances " + total.String()})
	}
	return out
}

type RevocationPlan struct {
	PerLot      []Allocation
	DebtResidue money.Amount
}

func PlanRevocation(depositLots []Grant, amount money.Amount) (RevocationPlan, error) {
	if amount.IsNegative() {
		return RevocationPlan{}, ErrInvalidRequest("reversal amount must be non-negative")
	}
	ordered := make([]Grant, len(depositLots))
	copy(ordered, depositLots)
	sort.SliceStable(ordered, func(i, j int) bool {
		if !ordered[i].CreatedAt.Equal(ordered[j].CreatedAt) {
			return ordered[i].CreatedAt.After(ordered[j].CreatedAt)
		}
		return ordered[i].GrantID > ordered[j].GrantID
	})
	remaining := amount
	plan := make([]Allocation, 0, len(ordered))
	for i, lot := range ordered {
		if !remaining.IsPositive() {
			break
		}
		if !lot.Remaining.IsPositive() {
			continue
		}
		take := money.Min(lot.Remaining, remaining)
		plan = append(plan, Allocation{GrantID: lot.GrantID, Ordinal: i, Amount: take})
		var err error
		if remaining, err = money.Sub(remaining, take); err != nil {
			return RevocationPlan{}, ErrInternal("revocation remainder underflowed", err)
		}
	}
	return RevocationPlan{PerLot: plan, DebtResidue: remaining}, nil
}
