package billing

import (
	"errors"
	"sort"
	"time"

	"tokevo/billing/internal/domain/money"
)

type GrantKind string

const (
	GrantPurchased                GrantKind = "purchased"
	GrantPromotional              GrantKind = "promotional"
	GrantManualCredit             GrantKind = "manual_credit"
	GrantCorrectionCredit         GrantKind = "correction_credit"
	GrantDebtRepaymentRestoration GrantKind = "debt_repayment_restoration"
	GrantMergeTransfer            GrantKind = "merge_transfer"
)

func (k GrantKind) RefundEligibleKind() bool {
	return k == GrantPurchased || k == GrantPromotional
}

func DefaultSpendPriority(kind GrantKind) int {
	switch kind {
	case GrantPromotional:
		return 10
	case GrantCorrectionCredit:
		return 20
	case GrantDebtRepaymentRestoration:
		return 30
	case GrantManualCredit:
		return 40
	case GrantMergeTransfer:
		return 50
	case GrantPurchased:
		return 100
	default:
		return 1000
	}
}

type RefundReservationState string

const (
	RefundReservationNone    RefundReservationState = "NONE"
	RefundReservationPending RefundReservationState = "REFUND_PENDING"
	RefundReservationDone    RefundReservationState = "REFUNDED"
)

type Grant struct {
	GrantID     string
	WalletID    string
	OrgPublicID string
	Kind        GrantKind
	SourceKey   string

	Original              money.Amount
	SpendAllocations      money.Amount
	Refunds               money.Amount
	Expiries              money.Amount
	RevocationAllocations money.Amount
	MergeTransfersOut     money.Amount
	Restorations          money.Amount
	Remaining             money.Amount

	SpendPriority   int
	ExpiresAt       *time.Time
	RefundableUntil *time.Time

	RefundReservation          RefundReservationState
	Provenance                 map[string]any
	OriginalLotID              string
	ExpiryExtended             bool
	CountsAsPurchasedPrincipal bool

	CreatedAt time.Time
}

var ErrGrantArithmetic = errors.New("billing: grant allocation columns do not reduce")

func (g Grant) ComputeRemaining() (money.Amount, error) {
	if !g.Original.IsPositive() {
		return 0, ErrGrantArithmetic
	}
	for _, col := range []money.Amount{
		g.SpendAllocations, g.Refunds, g.Expiries,
		g.RevocationAllocations, g.MergeTransfersOut, g.Restorations,
	} {
		if col.IsNegative() {
			return 0, ErrGrantArithmetic
		}
	}
	acc := g.Original
	for _, sub := range []money.Amount{
		g.SpendAllocations, g.Refunds, g.Expiries,
		g.RevocationAllocations, g.MergeTransfersOut,
	} {
		var err error
		if acc, err = money.Sub(acc, sub); err != nil {
			return 0, ErrGrantArithmetic
		}
	}
	acc, err := money.Add(acc, g.Restorations)
	if err != nil {
		return 0, ErrGrantArithmetic
	}
	if acc.IsNegative() {
		return 0, ErrGrantArithmetic
	}
	return acc, nil
}

func (g Grant) Expired(now time.Time) bool {
	return g.ExpiresAt != nil && !now.Before(*g.ExpiresAt)
}

func (g Grant) Available(now time.Time) bool {
	if g.Expired(now) {
		return false
	}
	if g.RefundReservation == RefundReservationDone {
		return false
	}
	var disposed money.Amount
	for _, col := range []money.Amount{
		g.Refunds, g.Expiries, g.RevocationAllocations, g.MergeTransfersOut,
	} {
		if col.IsNegative() {
			return false
		}
		sum, err := money.Add(disposed, col)
		if err != nil {
			return false
		}
		disposed = sum
	}
	return disposed < g.Original
}

type Allocation struct {
	GrantID string
	Ordinal int
	Amount  money.Amount
}

var ErrInsufficientCredit = errors.New("billing: insufficient available credit")

func SortAllocationOrder(lots []Grant) []Grant {
	out := make([]Grant, len(lots))
	copy(out, lots)
	sort.SliceStable(out, func(i, j int) bool { return lessInAllocationOrder(out[i], out[j]) })
	return out
}

func lessInAllocationOrder(a, b Grant) bool {
	if a.SpendPriority != b.SpendPriority {
		return a.SpendPriority < b.SpendPriority
	}
	switch {
	case a.ExpiresAt == nil && b.ExpiresAt != nil:
		return false
	case a.ExpiresAt != nil && b.ExpiresAt == nil:
		return true
	case a.ExpiresAt != nil && b.ExpiresAt != nil && !a.ExpiresAt.Equal(*b.ExpiresAt):
		return a.ExpiresAt.Before(*b.ExpiresAt)
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	return a.GrantID < b.GrantID
}

func PlanAllocation(lots []Grant, holds map[string]money.Amount, amount money.Amount) ([]Allocation, error) {
	if amount.IsNegative() {
		return nil, errors.New("billing: allocation amount must be non-negative")
	}
	if amount.IsZero() {
		return nil, nil
	}
	for id, held := range holds {
		if held.IsNegative() {
			return nil, ErrGrantArithmetic
		}
		_ = id
	}
	ordered := SortAllocationOrder(lots)
	remaining := amount
	plan := make([]Allocation, 0, len(ordered))
	for i, lot := range ordered {
		if !remaining.IsPositive() {
			break
		}
		held := holds[lot.GrantID]
		if held > lot.Remaining {
			return nil, ErrGrantArithmetic
		}
		free, err := money.Sub(lot.Remaining, held)
		if err != nil {
			return nil, ErrGrantArithmetic
		}
		if !free.IsPositive() {
			continue
		}
		take := money.Min(free, remaining)
		plan = append(plan, Allocation{GrantID: lot.GrantID, Ordinal: i, Amount: take})
		if remaining, err = money.Sub(remaining, take); err != nil {
			return nil, ErrGrantArithmetic
		}
	}
	if remaining.IsPositive() {
		return nil, ErrInsufficientCredit
	}
	return plan, nil
}

type LapsedGrant struct {
	SubjectID string
	GrantID   string
}

type LapsedCreditTotals struct {
	Lots   int64
	Amount string
}
