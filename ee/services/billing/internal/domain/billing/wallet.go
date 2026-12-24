package billing

import (
	"errors"
	"time"

	"tokevo/billing/internal/domain/money"
	"tokevo/contract/billingcontract"
)

type ActivationState string

const (
	ActivationDisabled     ActivationState = "DISABLED"
	ActivationShadow       ActivationState = "SHADOW"
	ActivationEnforcing    ActivationState = "ENFORCING"
	ActivationEnforced     ActivationState = "ENFORCED"
	ActivationPausedClosed ActivationState = "PAUSED_CLOSED"
)

func AllActivationStates() []ActivationState {
	return []ActivationState{
		ActivationDisabled, ActivationShadow, ActivationEnforcing,
		ActivationEnforced, ActivationPausedClosed,
	}
}

type Wallet struct {
	WalletID         string
	OrgPublicID      string
	StripeCustomerID string

	ActivationState       ActivationState
	ActivationEpoch       int64
	ActivationEffectiveAt *time.Time

	FrozenAt     *time.Time
	FrozenReason string
	FreezeEpoch  int64

	Version int64

	LedgerBalance          money.Amount
	GrantRemainingTotal    money.Amount
	OutstandingDebt        money.Amount
	ReservedAuthorizations money.Amount
	ReservedRefunds        money.Amount

	LapsedCredit money.Amount

	PurchasedPrincipal   string
	LifetimeSettledSpend string

	TombstonedAt    *time.Time
	TombstoneReason string

	AutoTopupEnabled        bool
	AutoTopupThreshold      money.Amount
	AutoTopupAmount         money.Amount
	AutoTopupFailures       int
	AutoTopupDisabledReason string
	AutoTopupLastAt         *time.Time
	AutoTopupLastDepositID  string

	UpdatedAt time.Time
}

func (w Wallet) Frozen() bool { return w.FrozenAt != nil }

func (w Wallet) InDebt() bool {
	return w.OutstandingDebt.IsPositive() || w.LedgerBalance.IsNegative()
}

func (w Wallet) Tombstoned() bool { return w.TombstonedAt != nil }

func (w Wallet) Reserved() (money.Amount, error) {
	return money.Add(w.ReservedAuthorizations, w.ReservedRefunds)
}

func (w Wallet) Available() (money.Amount, error) {
	reserved, err := w.Reserved()
	if err != nil {
		return 0, err
	}
	net, err := money.Sub(w.LedgerBalance, reserved)
	if err != nil {
		return 0, err
	}
	if net, err = money.Sub(net, w.LapsedCredit); err != nil {
		return 0, err
	}
	return money.Max(0, net), nil
}

func (w Wallet) AdmissionStatus() billingcontract.SubjectStatus {
	switch {
	case w.Frozen():
		return billingcontract.SubjectStatusFrozen
	case w.InDebt():
		return billingcontract.SubjectStatusInDebt
	default:
		return billingcontract.SubjectStatusOK
	}
}

var ErrInvariantViolation = errors.New("billing: wallet invariant violated")

type InvariantFailure struct {
	Rule    string
	Message string
}

func (f InvariantFailure) Error() string { return f.Rule + ": " + f.Message }

func (w Wallet) CheckInvariants() []InvariantFailure {
	var out []InvariantFailure

	for _, f := range []struct {
		rule, name string
		v          money.Amount
	}{
		{"LG-I2", "grant_remaining_total", w.GrantRemainingTotal},
		{"LG-I2", "outstanding_debt", w.OutstandingDebt},
		{"LG-I2", "reserved_authorizations", w.ReservedAuthorizations},
		{"LG-I2", "reserved_refunds", w.ReservedRefunds},
	} {
		if f.v.IsNegative() {
			out = append(out, InvariantFailure{f.rule, f.name + " is negative: " + f.v.String()})
		}
	}

	want, err := money.Sub(w.GrantRemainingTotal, w.OutstandingDebt)
	if err != nil {
		out = append(out, InvariantFailure{"LG-I2", "grant_remaining_total - outstanding_debt overflowed"})
		return out
	}
	if want != w.LedgerBalance {
		out = append(out, InvariantFailure{"LG-1",
			"ledger_balance " + w.LedgerBalance.String() +
				" != grant_remaining_total - outstanding_debt = " + want.String()})
	}

	reserved, err := w.Reserved()
	if err != nil {
		out = append(out, InvariantFailure{"LG-I2", "reserved total overflowed"})
		return out
	}
	if reserved > w.GrantRemainingTotal {
		out = append(out, InvariantFailure{"LG-I3",
			"reserved " + reserved.String() + " exceeds grant_remaining_total " + w.GrantRemainingTotal.String()})
	}

	if _, err := w.Available(); err != nil {
		out = append(out, InvariantFailure{"LG-I4", "available computation overflowed"})
	}
	return out
}
