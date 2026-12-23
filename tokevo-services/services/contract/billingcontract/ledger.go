package billingcontract

import (
	"errors"
	"sort"
)

type EffectType string

const (
	EffectDepositCredit        EffectType = "deposit_credit"
	EffectDebtRepayment        EffectType = "debt_repayment"
	EffectSpendCapture         EffectType = "spend_capture"
	EffectChargeCorrectionCred EffectType = "charge_correction_credit"
	EffectRefundDebit          EffectType = "refund_debit"
	EffectExpiryDebit          EffectType = "expiry_debit"
	EffectReversal             EffectType = "reversal"
	EffectReversalCompensation EffectType = "reversal_compensation"
	EffectManualAdjustment     EffectType = "manual_adjustment"

	EffectMergeValueOut EffectType = "merge_value_out"
	EffectMergeValueIn  EffectType = "merge_value_in"
	EffectMergeDebtOut  EffectType = "merge_debt_out"
	EffectMergeDebtIn   EffectType = "merge_debt_in"
)

func (t EffectType) EffectSign() int {
	switch t {
	case EffectDepositCredit, EffectDebtRepayment, EffectChargeCorrectionCred,
		EffectReversalCompensation, EffectMergeValueIn, EffectMergeDebtOut:
		return +1
	case EffectSpendCapture, EffectRefundDebit, EffectExpiryDebit,
		EffectReversal, EffectMergeValueOut, EffectMergeDebtIn:
		return -1
	default:
		return 0
	}
}

func AllEffectTypes() []EffectType {
	return []EffectType{
		EffectDepositCredit, EffectDebtRepayment, EffectSpendCapture,
		EffectChargeCorrectionCred, EffectRefundDebit, EffectExpiryDebit,
		EffectReversal, EffectReversalCompensation, EffectManualAdjustment,
		EffectMergeValueOut, EffectMergeValueIn,
		EffectMergeDebtOut, EffectMergeDebtIn,
	}
}

func IsKnownEffectType(t EffectType) bool {
	for _, k := range AllEffectTypes() {
		if k == t {
			return true
		}
	}
	return false
}

type Effect struct {
	Type     EffectType
	SourceID string
	Amount   Amount
}

func (e Effect) ValidateSign() bool {
	if e.Amount == 0 {
		return false
	}
	want := e.Type.EffectSign()
	switch {
	case want > 0:
		return e.Amount > 0
	case want < 0:
		return e.Amount < 0
	default:
		return true
	}
}

type GrantLot struct {
	ID       string
	Kind     string
	Original Amount

	SpendAllocations      Amount
	Refunds               Amount
	Expiries              Amount
	RevocationAllocations Amount
	MergeTransfersOut     Amount
	Restorations          Amount

	SpendPriority int
	ExpiresAtUnix int64
	CreatedAtUnix int64

	RefundableUntilUnix int64

	ProvenanceKind string
	ProvenanceRef  string
}

func (g GrantLot) allocationColumns() []struct {
	name string
	v    Amount
} {
	return []struct {
		name string
		v    Amount
	}{
		{"original", g.Original},
		{"spend_allocations", g.SpendAllocations},
		{"refunds", g.Refunds},
		{"expiries", g.Expiries},
		{"revocation_allocations", g.RevocationAllocations},
		{"merge_transfers_out", g.MergeTransfersOut},
		{"restorations", g.Restorations},
	}
}

func (g GrantLot) Remaining() (Amount, error) {
	acc := g.Original
	var err error
	for _, sub := range []Amount{
		g.SpendAllocations, g.Refunds, g.Expiries,
		g.RevocationAllocations, g.MergeTransfersOut,
	} {
		if acc, err = SubAmount(acc, sub); err != nil {
			return 0, err
		}
	}
	return AddAmount(acc, g.Restorations)
}

func (g GrantLot) RemainingOrZero() Amount {
	v, err := g.Remaining()
	if err != nil {
		return 0
	}
	return v
}

func AllocationOrder(lots []GrantLot) []GrantLot {
	out := make([]GrantLot, len(lots))
	copy(out, lots)
	sort.SliceStable(out, func(i, j int) bool {
		return lessInAllocationOrder(out[i], out[j])
	})
	return out
}

func lessInAllocationOrder(a, b GrantLot) bool {
	if a.SpendPriority != b.SpendPriority {
		return a.SpendPriority < b.SpendPriority
	}
	aNull, bNull := a.ExpiresAtUnix == 0, b.ExpiresAtUnix == 0
	if aNull != bNull {
		return bNull
	}
	if !aNull && a.ExpiresAtUnix != b.ExpiresAtUnix {
		return a.ExpiresAtUnix < b.ExpiresAtUnix
	}
	if a.CreatedAtUnix != b.CreatedAtUnix {
		return a.CreatedAtUnix < b.CreatedAtUnix
	}
	return a.ID < b.ID
}

type WalletSnapshot struct {
	BillingSubjectID       string
	Lots                   []GrantLot
	OutstandingDebt        Amount
	DebtBySource           map[string]Amount
	DebtHistory            []DebtMovement
	Effects                []Effect
	ReservedAuthorizations Amount
	ReservedRefunds        Amount
	LapsedCredit           Amount
	FrozenAtUnix           int64
	FreezeEpoch            int64
}

type DebtMovementKind string

const (
	DebtIncrease     DebtMovementKind = "increase"
	DebtRepayment    DebtMovementKind = "repayment"
	DebtCompensation DebtMovementKind = "compensation"
	DebtMergeOut     DebtMovementKind = "merge_out"
	DebtMergeIn      DebtMovementKind = "merge_in"
)

type DebtMovement struct {
	Kind         DebtMovementKind
	SourceID     string
	Amount       Amount
	DebtSourceID string
}

func AllDebtMovementKinds() []DebtMovementKind {
	return []DebtMovementKind{
		DebtIncrease, DebtRepayment, DebtCompensation, DebtMergeOut, DebtMergeIn,
	}
}

func (m DebtMovement) increasesDebt() bool {
	return m.Kind == DebtIncrease || m.Kind == DebtMergeIn
}

func (m DebtMovement) Validate() (problem string, ok bool) {
	known := false
	for _, k := range AllDebtMovementKinds() {
		if k == m.Kind {
			known = true
		}
	}
	if !known {
		return "unknown debt movement kind " + string(m.Kind), false
	}
	if m.Amount <= 0 {
		return "debt movement " + string(m.Kind) + " must have a positive amount, got " + m.Amount.String(), false
	}
	if m.SourceID == "" {
		return "debt movement " + string(m.Kind) + " must name the deposit/dispute/merge that caused it (LG-6)", false
	}
	if m.DebtSourceID == "" {
		return "debt movement " + string(m.Kind) + " must name the obligation it applies to (LG-6, LG-I7)", false
	}
	return "", true
}

func (w WalletSnapshot) LedgerBalance() (Amount, error) {
	amounts := make([]Amount, 0, len(w.Effects))
	for _, e := range w.Effects {
		amounts = append(amounts, e.Amount)
	}
	return SumAmounts(amounts)
}

func (w WalletSnapshot) GrantRemainingTotal() (Amount, error) {
	var total Amount
	for _, g := range w.Lots {
		r, err := g.Remaining()
		if err != nil {
			return 0, err
		}
		if total, err = AddAmount(total, r); err != nil {
			return 0, err
		}
	}
	return total, nil
}

func (w WalletSnapshot) Reserved() (Amount, error) {
	return AddAmount(w.ReservedAuthorizations, w.ReservedRefunds)
}

func (w WalletSnapshot) Available() (Amount, error) {
	balance, err := w.LedgerBalance()
	if err != nil {
		return 0, err
	}
	reserved, err := w.Reserved()
	if err != nil {
		return 0, err
	}
	v, err := SubAmount(balance, reserved)
	if err != nil {
		return 0, err
	}
	if v, err = SubAmount(v, w.LapsedCredit); err != nil {
		return 0, err
	}
	if v < 0 {
		return 0, nil
	}
	return v, nil
}

type InvariantViolation struct {
	Rule    string
	Message string
}

func (w WalletSnapshot) CheckInvariants() []InvariantViolation {
	var out []InvariantViolation
	add := func(rule, msg string) { out = append(out, InvariantViolation{Rule: rule, Message: msg}) }

	seenEffect := map[Effect]bool{}
	seenKey := map[string]bool{}
	for _, e := range w.Effects {
		if !IsKnownEffectType(e.Type) {
			add("LG-I5", "unknown effect type "+string(e.Type))
		}
		if !e.ValidateSign() {
			add("LG-I5", "effect "+string(e.Type)+"/"+e.SourceID+" has an invalid amount: "+e.Amount.String())
		}
		key := string(e.Type) + "\x00" + e.SourceID
		if seenKey[key] {
			add("LG-I5", "duplicate (effect_type, source_id) = ("+string(e.Type)+", "+e.SourceID+"); UNIQUE is violated")
		}
		seenKey[key] = true
		seenEffect[e] = true
	}

	seenLot := map[string]bool{}
	for _, g := range w.Lots {
		if seenLot[g.ID] {
			add("LG-I2", "duplicate grant id "+g.ID)
		}
		seenLot[g.ID] = true
		for _, c := range g.allocationColumns() {
			if c.v < 0 {
				add("LG-I2", "grant "+g.ID+" has negative "+c.name+" = "+c.v.String())
			}
		}
		r, err := g.Remaining()
		if err != nil {
			add("LG-I2", "grant "+g.ID+" remaining overflowed int64")
			continue
		}
		if r < 0 {
			add("LG-I2", "grant "+g.ID+" remaining = "+r.String()+" (< 0)")
		}
	}
	if w.OutstandingDebt < 0 {
		add("LG-I2", "outstanding_debt = "+w.OutstandingDebt.String()+" (< 0)")
	}
	if w.ReservedAuthorizations < 0 || w.ReservedRefunds < 0 {
		add("LG-I2", "a reserved total is negative")
	}

	lhs, errL := w.LedgerBalance()
	grants, errG := w.GrantRemainingTotal()
	switch {
	case errL != nil:
		add("LG-I1", "Σ ledger_effects overflowed int64")
	case errG != nil:
		add("LG-I1", "Σ grant_remaining overflowed int64")
	default:
		rhs, err := SubAmount(grants, w.OutstandingDebt)
		if err != nil {
			add("LG-I1", "Σ grant_remaining − outstanding_debt overflowed int64")
		} else if lhs != rhs {
			add("LG-I1", "Σ ledger_effects = "+lhs.String()+
				" but Σ grant_remaining − outstanding_debt = "+rhs.String())
		}
	}

	if reserved, err := w.Reserved(); err != nil {
		add("LG-I3", "reserved total overflowed int64")
	} else if errG == nil && reserved > grants {
		add("LG-I3", "reserved = "+reserved.String()+
			" exceeds Σ grant_remaining = "+grants.String())
	}

	if len(w.DebtHistory) > 0 || w.OutstandingDebt != 0 || len(w.DebtBySource) > 0 {
		perSource := map[string]Amount{}
		malformed := false
		overflow := false
		for _, m := range w.DebtHistory {
			if problem, ok := m.Validate(); !ok {
				add("LG-I7", problem)
				malformed = true
				continue
			}
			delta := m.Amount
			if !m.increasesDebt() {
				delta = -m.Amount
			}
			sum, err := AddAmount(perSource[m.DebtSourceID], delta)
			if err != nil {
				overflow = true
				break
			}
			perSource[m.DebtSourceID] = sum
		}

		switch {
		case overflow:
			add("LG-I7", "debt history totals overflowed int64")
		case malformed:
		default:
			var total Amount
			for src, want := range perSource {
				if want < 0 {
					add("LG-I7", "obligation "+src+" has been over-repaid: history nets to "+want.String())
				}
				got, declared := w.DebtBySource[src]
				if !declared && want != 0 {
					add("LG-I7", "obligation "+src+" nets to "+want.String()+
						" in the history but is absent from debt_by_source")
				} else if declared && got != want {
					add("LG-I7", "obligation "+src+" is recorded as "+got.String()+
						" but its history nets to "+want.String())
				}
				if sum, err := AddAmount(total, want); err != nil {
					add("LG-I7", "per-source debt totals overflowed int64")
					break
				} else {
					total = sum
				}
			}
			for src, got := range w.DebtBySource {
				if _, seen := perSource[src]; !seen && got != 0 {
					add("LG-I7", "obligation "+src+" is recorded as "+got.String()+
						" but has no debt history")
				}
			}
			if total != w.OutstandingDebt {
				add("LG-I7", "outstanding_debt = "+w.OutstandingDebt.String()+
					" but Σ per-source debt = "+total.String())
			}
		}
	}
	return out
}

type DebtSource struct {
	SourceID       string
	Outstanding    Amount
	IncurredAtUnix int64
}

func DebtRepaymentOrder(sources []DebtSource) []DebtSource {
	out := make([]DebtSource, len(sources))
	copy(out, sources)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IncurredAtUnix != out[j].IncurredAtUnix {
			return out[i].IncurredAtUnix < out[j].IncurredAtUnix
		}
		return out[i].SourceID < out[j].SourceID
	})
	return out
}

type RepaymentAllocation struct {
	DebtSourceID string
	Amount       Amount
}

type DepositSplit struct {
	DebtRepaid Amount
	Repayments []RepaymentAllocation
	Spendable  Amount
}

var ErrNegativeInput = errors.New("billingcontract: negative amount is not a valid input")

func SplitDeposit(principal, outstandingDebt Amount) (DepositSplit, error) {
	if principal < 0 || outstandingDebt < 0 {
		return DepositSplit{}, ErrNegativeInput
	}
	r := principal
	if outstandingDebt < r {
		r = outstandingDebt
	}
	rest, err := SubAmount(principal, r)
	if err != nil {
		return DepositSplit{}, err
	}
	return DepositSplit{DebtRepaid: r, Spendable: rest}, nil
}

func SplitDepositAcrossSources(principal Amount, sources []DebtSource) (DepositSplit, error) {
	if principal < 0 {
		return DepositSplit{}, ErrNegativeInput
	}
	remaining := principal
	var repaid Amount
	var allocs []RepaymentAllocation
	for _, s := range DebtRepaymentOrder(sources) {
		if s.Outstanding < 0 {
			return DepositSplit{}, ErrNegativeInput
		}
		if remaining == 0 || s.Outstanding == 0 {
			continue
		}
		take := s.Outstanding
		if remaining < take {
			take = remaining
		}
		allocs = append(allocs, RepaymentAllocation{DebtSourceID: s.SourceID, Amount: take})
		var err error
		if repaid, err = AddAmount(repaid, take); err != nil {
			return DepositSplit{}, err
		}
		if remaining, err = SubAmount(remaining, take); err != nil {
			return DepositSplit{}, err
		}
	}
	return DepositSplit{DebtRepaid: repaid, Repayments: allocs, Spendable: remaining}, nil
}

func (s DepositSplit) Effects(depositID string) []Effect {
	var out []Effect
	if s.DebtRepaid > 0 {
		out = append(out, Effect{Type: EffectDebtRepayment, SourceID: depositID, Amount: s.DebtRepaid})
	}
	if s.Spendable > 0 {
		out = append(out, Effect{Type: EffectDepositCredit, SourceID: depositID, Amount: s.Spendable})
	}
	return out
}

type DebtRepaymentRecord struct {
	DepositID     string
	Amount        Amount
	ExpiresAtUnix int64
}

type ReversalProvenance struct {
	DisputeID   string
	DepositID   string
	Amount      Amount
	Revoked     map[string]Amount
	DebtCreated Amount
	Repayments  []DebtRepaymentRecord
}

func (p ReversalProvenance) ObligationID() string { return p.DisputeID }

var ErrProvenanceInconsistent = errors.New("billingcontract: reversal provenance is internally inconsistent")

func (p ReversalProvenance) TotalRepaid() (Amount, error) {
	amounts := make([]Amount, 0, len(p.Repayments))
	for _, r := range p.Repayments {
		if r.Amount < 0 {
			return 0, ErrNegativeInput
		}
		amounts = append(amounts, r.Amount)
	}
	return SumAmounts(amounts)
}

func (p ReversalProvenance) TotalRevoked() (Amount, error) {
	amounts := make([]Amount, 0, len(p.Revoked))
	for _, v := range p.Revoked {
		if v < 0 {
			return 0, ErrNegativeInput
		}
		amounts = append(amounts, v)
	}
	return SumAmounts(amounts)
}

func (p ReversalProvenance) Validate() error {
	if p.Amount < 0 || p.DebtCreated < 0 {
		return ErrNegativeInput
	}
	revoked, err := p.TotalRevoked()
	if err != nil {
		return err
	}
	sum, err := AddAmount(revoked, p.DebtCreated)
	if err != nil {
		return err
	}
	if sum != p.Amount {
		return ErrProvenanceInconsistent
	}
	repaid, err := p.TotalRepaid()
	if err != nil {
		return err
	}
	if repaid > p.DebtCreated {
		return ErrProvenanceInconsistent
	}
	return nil
}

func (p ReversalProvenance) StillOutstanding() (Amount, error) {
	repaid, err := p.TotalRepaid()
	if err != nil {
		return 0, err
	}
	if repaid > p.DebtCreated {
		return 0, ErrProvenanceInconsistent
	}
	return SubAmount(p.DebtCreated, repaid)
}

type RestitutionGrant struct {
	Kind                string
	DisputeID           string
	ObligationID        string
	SourceDepositID     string
	Amount              Amount
	ExpiresAtUnix       int64
	RefundableUntilUnix int64
	ExpiryExtended      bool
}

func (g RestitutionGrant) Validate() (problem string, ok bool) {
	if g.Kind == "" {
		return "restitution grant must carry a kind", false
	}
	if g.DisputeID == "" || g.ObligationID == "" || g.SourceDepositID == "" {
		return "restitution grant needs the full provenance triple (dispute, obligation, repaying deposit) (LG-13c)", false
	}
	if g.Amount <= 0 {
		return "restitution grant must have a positive amount", false
	}
	if g.RefundableUntilUnix != 0 {
		return "a restitution is not an unused purchase and MUST NOT be refundable (LG-13)", false
	}
	return "", true
}

type ReplacementGrant struct {
	Kind                string
	OriginalLotID       string
	ProvenanceKind      string
	ProvenanceRef       string
	Amount              Amount
	ExpiresAtUnix       int64
	RefundableUntilUnix int64
}

func (g ReplacementGrant) Validate() (problem string, ok bool) {
	if g.Kind == "" {
		return "replacement grant must carry a kind (LG-14b)", false
	}
	if g.OriginalLotID == "" {
		return "replacement grant must link the original lot it stands in for (LG-14b, LG-I9)", false
	}
	if g.ProvenanceKind == "" || g.ProvenanceRef == "" {
		return "replacement grant must record why it exists (LG-14b)", false
	}
	if g.Amount <= 0 {
		return "replacement grant must have a positive amount", false
	}
	if g.ExpiresAtUnix == 0 {
		return "replacement grant must carry an explicit lifetime (LG-14b)", false
	}
	if g.RefundableUntilUnix != 0 {
		return "a replacement grant is not an unused purchase and MUST NOT be refundable (LG-14)", false
	}
	return "", true
}

type CompensationPlan struct {
	Restorations      map[string]Amount
	ReplacementGrants []ReplacementGrant
	DebtReduction     Amount
	RestitutionGrants []RestitutionGrant
	Effect            Effect
}

func (p CompensationPlan) TotalRestored(lotID string) Amount {
	total := p.Restorations[lotID]
	for _, g := range p.ReplacementGrants {
		if g.OriginalLotID == lotID {
			total += g.Amount
		}
	}
	return total
}

func (p CompensationPlan) Validate() (problem string, ok bool) {
	lots := make([]string, 0, len(p.Restorations))
	for lotID := range p.Restorations {
		lots = append(lots, lotID)
	}
	sort.Strings(lots)
	for _, lotID := range lots {
		if lotID == "" {
			return "a restoration must name the lot it restores (LG-I9): an unkeyed entry belongs to no lot and can be reconciled against no revocation", false
		}
		if p.Restorations[lotID] <= 0 {
			return "restoration for lot " + lotID + " must carry a positive amount (LG-I9)", false
		}
	}
	for _, g := range p.RestitutionGrants {
		if problem, ok := g.Validate(); !ok {
			return problem, false
		}
	}
	for _, g := range p.ReplacementGrants {
		if problem, ok := g.Validate(); !ok {
			return problem, false
		}
	}
	return "", true
}

type CompensationInput struct {
	Provenance                    ReversalProvenance
	UnavailableLots               map[string]bool
	NowUnix                       int64
	RestitutionLifetimeSeconds    int64
	StandardCreditLifetimeSeconds int64
}

func (in CompensationInput) requireLifetimes(needsRestitution, needsReplacement bool) error {
	if needsRestitution && in.RestitutionLifetimeSeconds <= 0 {
		return errors.New("billingcontract: a restitution grant with an elapsed original term needs a positive restitution_lifetime_seconds (LG-13d)")
	}
	if needsReplacement && in.StandardCreditLifetimeSeconds <= 0 {
		return errors.New("billingcontract: a replacement grant needs a positive standard_credit_lifetime_seconds (LG-14c)")
	}
	return nil
}

func expiryAt(nowUnix, lifetimeSeconds int64) (int64, error) {
	if lifetimeSeconds <= 0 {
		return 0, errors.New("billingcontract: lifetime must be positive")
	}
	sum := nowUnix + lifetimeSeconds
	if sum < nowUnix {
		return 0, errors.New("billingcontract: expiry timestamp overflowed int64")
	}
	return sum, nil
}

const (
	GrantKindDebtRepaymentRestoration = "debt_repayment_restoration"
	GrantKindCorrectionCredit         = "correction_credit"
	GrantKindManualCredit             = "manual_credit"
	GrantKindMergeTransfer            = "merge_transfer"
)

func PlanCompensation(in CompensationInput) (CompensationPlan, error) {
	p := in.Provenance
	if err := p.Validate(); err != nil {
		return CompensationPlan{}, err
	}
	outstanding, err := p.StillOutstanding()
	if err != nil {
		return CompensationPlan{}, err
	}

	needsReplacement := false
	for id, amt := range p.Revoked {
		if amt != 0 && in.UnavailableLots[id] {
			needsReplacement = true
		}
	}
	needsRestitution := false
	for _, r := range p.Repayments {
		if r.Amount != 0 && r.ExpiresAtUnix != 0 && r.ExpiresAtUnix <= in.NowUnix {
			needsRestitution = true
		}
	}
	if err := in.requireLifetimes(needsRestitution, needsReplacement); err != nil {
		return CompensationPlan{}, err
	}

	restorations := map[string]Amount{}
	var replacements []ReplacementGrant
	for id, amt := range p.Revoked {
		if amt == 0 {
			continue
		}
		if in.UnavailableLots[id] {
			expires, err := expiryAt(in.NowUnix, in.StandardCreditLifetimeSeconds)
			if err != nil {
				return CompensationPlan{}, err
			}
			replacements = append(replacements, ReplacementGrant{
				Kind:           GrantKindCorrectionCredit,
				OriginalLotID:  id,
				ProvenanceKind: "won_dispute_restoration",
				ProvenanceRef:  p.DisputeID,
				Amount:         amt,
				ExpiresAtUnix:  expires,
			})
			continue
		}
		restorations[id] = amt
	}
	sort.SliceStable(replacements, func(i, j int) bool {
		return replacements[i].OriginalLotID < replacements[j].OriginalLotID
	})

	var restitutions []RestitutionGrant
	for _, r := range p.Repayments {
		if r.Amount == 0 {
			continue
		}
		g := RestitutionGrant{
			Kind:                GrantKindDebtRepaymentRestoration,
			DisputeID:           p.DisputeID,
			ObligationID:        p.ObligationID(),
			SourceDepositID:     r.DepositID,
			Amount:              r.Amount,
			ExpiresAtUnix:       r.ExpiresAtUnix,
			RefundableUntilUnix: 0,
		}
		if r.ExpiresAtUnix != 0 && r.ExpiresAtUnix <= in.NowUnix {
			expires, err := expiryAt(in.NowUnix, in.RestitutionLifetimeSeconds)
			if err != nil {
				return CompensationPlan{}, err
			}
			g.ExpiresAtUnix = expires
			g.ExpiryExtended = true
		}
		restitutions = append(restitutions, g)
	}
	sort.SliceStable(restitutions, func(i, j int) bool {
		return restitutions[i].SourceDepositID < restitutions[j].SourceDepositID
	})

	plan := CompensationPlan{
		Restorations:      restorations,
		ReplacementGrants: replacements,
		DebtReduction:     outstanding,
		RestitutionGrants: restitutions,
		Effect: Effect{
			Type:     EffectReversalCompensation,
			SourceID: p.DisputeID,
			Amount:   p.Amount,
		},
	}
	if problem, ok := plan.Validate(); !ok {
		return CompensationPlan{}, errors.New("billingcontract: " + problem)
	}
	return plan, nil
}

type ManualAdjustmentPlan struct {
	AdjustmentID   string
	SignedAmount   Amount
	GrantCreated   Amount
	LotAllocations map[string]Amount
	DebtIncrease   Amount
	Reason         string
	Actor          string
	Approver       string
}

func (p ManualAdjustmentPlan) Validate() (problem string, ok bool) {
	if p.AdjustmentID == "" {
		return "a manual adjustment requires an idempotency key (LG-20)", false
	}
	if p.Reason == "" || p.Actor == "" || p.Approver == "" {
		return "a manual adjustment requires a reason, an actor and a distinct approver (LG-27)", false
	}
	if p.Actor == p.Approver {
		return "the approver must differ from the actor (LG-27)", false
	}
	if p.SignedAmount == 0 {
		return "a zero-amount manual adjustment asserts nothing (LG-27a)", false
	}
	if p.GrantCreated < 0 || p.DebtIncrease < 0 {
		return "manual adjustment components must be non-negative", false
	}
	for id, v := range p.LotAllocations {
		if v < 0 {
			return "lot allocation for " + id + " must be non-negative (LG-27a)", false
		}
	}

	credit := p.GrantCreated > 0
	debit := p.DebtIncrease > 0 || len(p.LotAllocations) > 0
	if credit && debit {
		return "a manual adjustment is either a credit or a debit, never both (LG-27)", false
	}
	if !credit && !debit {
		return "a manual adjustment must state its balancing lot/debt movement (LG-27)", false
	}

	if p.SignedAmount > 0 {
		if !credit {
			return "a positive adjustment must create a grant lot, not a debit (LG-27a)", false
		}
		if p.SignedAmount != p.GrantCreated {
			return "a positive adjustment's effect (" + p.SignedAmount.String() +
				") must equal the grant it creates (" + p.GrantCreated.String() + ") (LG-27a)", false
		}
		return "", true
	}

	if !debit {
		return "a negative adjustment must allocate against lots or increase debt (LG-27a)", false
	}
	var allocated Amount
	for _, v := range p.LotAllocations {
		sum, err := AddAmount(allocated, v)
		if err != nil {
			return "lot allocations overflowed int64 (LG-27a)", false
		}
		allocated = sum
	}
	balancing, err := AddAmount(allocated, p.DebtIncrease)
	if err != nil {
		return "lot allocations plus debt increase overflowed int64 (LG-27a)", false
	}
	magnitude, err := SubAmount(0, p.SignedAmount)
	if err != nil {
		return "adjustment amount is not negatable (LG-27a)", false
	}
	if magnitude != balancing {
		return "a negative adjustment's magnitude (" + magnitude.String() +
			") must equal Σ lot allocations + debt increase (" + balancing.String() + ") (LG-27a)", false
	}
	return "", true
}

type MergePlan struct {
	MergeID        string
	FromSubject    string
	IntoSubject    string
	ValueTransfers []MergeValueTransfer
	DebtShares     []MergeDebtShare
}

type MergeValueTransfer struct {
	SourceLotID          string
	Amount               Amount
	ExpiresAtUnix        int64
	SpendPriority        int
	SourceProvenanceKind string
	SourceProvenanceRef  string
}

func (t MergeValueTransfer) DestinationLot(mergeID, destLotID string) GrantLot {
	return GrantLot{
		ID:                  destLotID,
		Kind:                GrantKindMergeTransfer,
		Original:            t.Amount,
		ExpiresAtUnix:       t.ExpiresAtUnix,
		SpendPriority:       t.SpendPriority,
		RefundableUntilUnix: 0,
		ProvenanceKind:      GrantKindMergeTransfer,
		ProvenanceRef:       mergeID + ":" + t.SourceLotID,
	}
}

func (p MergePlan) DestinationLots() []GrantLot {
	out := make([]GrantLot, 0, len(p.ValueTransfers))
	for i, t := range p.ValueTransfers {
		out = append(out, t.DestinationLot(p.MergeID, p.MergeID+":lot:"+itoa(i)))
	}
	return out
}

func (p MergePlan) SourceLotDebits() map[string]Amount {
	out := make(map[string]Amount, len(p.ValueTransfers))
	for _, t := range p.ValueTransfers {
		out[t.SourceLotID] += t.Amount
	}
	return out
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

type MergeDebtShare struct {
	DebtSourceID   string
	Amount         Amount
	IncurredAtUnix int64
}

func (p MergePlan) Value() (Amount, error) {
	var total Amount
	for _, t := range p.ValueTransfers {
		if t.Amount <= 0 {
			return 0, ErrNegativeInput
		}
		if t.SourceLotID == "" {
			return 0, ErrProvenanceInconsistent
		}
		sum, err := AddAmount(total, t.Amount)
		if err != nil {
			return 0, err
		}
		total = sum
	}
	return total, nil
}

func (p MergePlan) Debt() (Amount, error) {
	var total Amount
	for _, d := range p.DebtShares {
		if d.Amount <= 0 {
			return 0, ErrNegativeInput
		}
		if d.DebtSourceID == "" {
			return 0, ErrProvenanceInconsistent
		}
		sum, err := AddAmount(total, d.Amount)
		if err != nil {
			return 0, err
		}
		total = sum
	}
	return total, nil
}

func (p MergePlan) Validate() (problem string, ok bool) {
	if p.MergeID == "" {
		return "a merge requires an idempotency key (LG-20)", false
	}
	if p.FromSubject == "" || p.IntoSubject == "" {
		return "a merge needs both subjects (LG-28)", false
	}
	if p.FromSubject == p.IntoSubject {
		return "a subject cannot be merged into itself (LG-28)", false
	}
	value, err := p.Value()
	if err != nil {
		return "merge value transfers are invalid: " + err.Error(), false
	}
	seenLot := map[string]bool{}
	for _, t := range p.ValueTransfers {
		if seenLot[t.SourceLotID] {
			return "source lot " + t.SourceLotID + " appears twice in the merge (LG-28c)", false
		}
		seenLot[t.SourceLotID] = true
	}
	seen := map[string]bool{}
	for _, d := range p.DebtShares {
		if d.DebtSourceID == "" {
			return "every merged obligation must keep its source id (LG-28a)", false
		}
		if seen[d.DebtSourceID] {
			return "obligation " + d.DebtSourceID + " appears twice in the merge (LG-28a)", false
		}
		seen[d.DebtSourceID] = true
		if d.Amount <= 0 {
			return "merged obligation " + d.DebtSourceID + " must carry a positive amount (LG-28a)", false
		}
	}
	debt, err := p.Debt()
	if err != nil {
		return "merge debt shares are invalid: " + err.Error(), false
	}
	if value == 0 && debt == 0 {
		return "a merge that transfers neither value nor debt is a no-op (LG-28)", false
	}
	return "", true
}

func (p MergePlan) EffectsForFrom() ([]Effect, error) {
	v, d, err := p.totals()
	if err != nil {
		return nil, err
	}
	var out []Effect
	if v > 0 {
		out = append(out, Effect{EffectMergeValueOut, p.MergeID, -v})
	}
	if d > 0 {
		out = append(out, Effect{EffectMergeDebtOut, p.MergeID, d})
	}
	return out, nil
}

func (p MergePlan) EffectsForInto() ([]Effect, error) {
	v, d, err := p.totals()
	if err != nil {
		return nil, err
	}
	var out []Effect
	if v > 0 {
		out = append(out, Effect{EffectMergeValueIn, p.MergeID, v})
	}
	if d > 0 {
		out = append(out, Effect{EffectMergeDebtIn, p.MergeID, -d})
	}
	return out, nil
}

func (p MergePlan) totals() (value, debt Amount, err error) {
	if value, err = p.Value(); err != nil {
		return 0, 0, err
	}
	if debt, err = p.Debt(); err != nil {
		return 0, 0, err
	}
	return value, debt, nil
}

func (p MergePlan) DebtMovementsForFrom() []DebtMovement {
	out := make([]DebtMovement, 0, len(p.DebtShares))
	for _, d := range p.DebtShares {
		out = append(out, DebtMovement{
			Kind: DebtMergeOut, SourceID: p.MergeID,
			Amount: d.Amount, DebtSourceID: d.DebtSourceID,
		})
	}
	return out
}

func (p MergePlan) DebtMovementsForInto() []DebtMovement {
	out := make([]DebtMovement, 0, len(p.DebtShares))
	for _, d := range p.DebtShares {
		out = append(out, DebtMovement{
			Kind: DebtMergeIn, SourceID: p.MergeID,
			Amount: d.Amount, DebtSourceID: d.DebtSourceID,
		})
	}
	return out
}

type LedgerOp struct {
	Name              string
	Effects           []EffectType
	IdempotencyKey    string
	BalancingMutation string
}

func LedgerOps() []LedgerOp {
	return []LedgerOp{
		{"CreditDeposit", []EffectType{EffectDebtRepayment, EffectDepositCredit}, "deposit_id",
			"debt repayments in DebtRepaymentOrder, then a new grant lot for the remainder"},
		{"ReserveAuthorization", nil, "charge_event_id",
			"grant allocations only; reservations are not ledger effects"},
		{"CaptureAuthorization", []EffectType{EffectSpendCapture}, "charge_event_id",
			"spend_allocations on the reserved lots; residual hold released"},
		{"ReleaseAuthorization", nil, "charge_event_id",
			"frees allocations; no ledger effect"},
		{"ApplyReversal", []EffectType{EffectReversal}, "dispute_id",
			"revocation_allocations on the reversed deposit's own lots, residue increases debt"},
		{"CompensateReversal", []EffectType{EffectReversalCompensation}, "dispute_id",
			"per-lot restorations (or replacement grants), debt reduction, one restitution grant per repayment"},
		{"ReserveRefund", nil, "refund_order_id",
			"refund reservation only"},
		{"SettleRefund", []EffectType{EffectRefundDebit}, "refund_order_id",
			"refunds column on the refunded lot"},
		{"CancelRefundReservation", nil, "refund_order_id",
			"frees the reservation"},
		{"ExpireGrant", []EffectType{EffectExpiryDebit}, "grant_id",
			"expiries column on the expired lot; debt is untouched"},
		{"ApplyChargeCorrection", []EffectType{EffectChargeCorrectionCred}, "correction_id",
			"restorations on the original lots in reverse allocation order"},
		{"Freeze", nil, "wallet_id+epoch",
			"bumps freeze_epoch; no money movement"},
		{"TransferOnMerge",
			[]EffectType{EffectMergeValueOut, EffectMergeValueIn, EffectMergeDebtOut, EffectMergeDebtIn},
			"merge_id",
			"per-source-lot merge_transfers_out on the loser (never expiries) plus one term-preserving destination lot each on the winner; debt moves per obligation, in the opposite ledger direction"},
		{"ManualAdjustment", []EffectType{EffectManualAdjustment}, "adjustment_id",
			"positive creates a lot; negative allocates against lots in LG-10 order with the residue increasing debt"},
	}
}

type RefundRequest struct {
	NowUnix                  int64
	Lot                      GrantLot
	ActiveAuthorizationHolds Amount
	ActiveRefundReservations Amount
	RequestedAmount          Amount
	WalletFrozen             bool
	OutstandingDebt          Amount
	DepositDebtRepaidAmount  Amount
}

const (
	RefundR1WithinWindow    = "R1_within_refundable_until"
	RefundR2NoSettledSpend  = "R2_zero_settled_allocations"
	RefundR3NoActiveHolds   = "R3_zero_active_authorization_holds"
	RefundR4NoRefundReserve = "R4_zero_active_refund_reservations"
	RefundR5FullOnly        = "R5_full_remaining_principal"
	RefundR6NotFrozen       = "R6_wallet_not_frozen"
	RefundR7NoDebt          = "R7_outstanding_debt_zero"
	RefundR8NoDebtRepayment = "R8_deposit_repaid_no_debt"
	RefundArithmetic        = "R0_lot_arithmetic_invalid"
)

func CheckRefundEligibility(r RefundRequest) []string {
	var failed []string

	remaining, err := r.Lot.Remaining()
	if err != nil {
		return []string{RefundArithmetic}
	}

	if r.Lot.RefundableUntilUnix == 0 || r.NowUnix > r.Lot.RefundableUntilUnix {
		failed = append(failed, RefundR1WithinWindow)
	}
	if r.Lot.SpendAllocations != 0 {
		failed = append(failed, RefundR2NoSettledSpend)
	}
	if r.ActiveAuthorizationHolds != 0 {
		failed = append(failed, RefundR3NoActiveHolds)
	}
	if r.ActiveRefundReservations != 0 {
		failed = append(failed, RefundR4NoRefundReserve)
	}
	if r.RequestedAmount != remaining || r.RequestedAmount <= 0 {
		failed = append(failed, RefundR5FullOnly)
	}
	if r.WalletFrozen {
		failed = append(failed, RefundR6NotFrozen)
	}
	if r.OutstandingDebt != 0 {
		failed = append(failed, RefundR7NoDebt)
	}
	if r.DepositDebtRepaidAmount != 0 {
		failed = append(failed, RefundR8NoDebtRepayment)
	}
	return failed
}

type ChargeAllocation struct {
	GrantID          string
	Amount           Amount
	AlreadyCorrected Amount
}

type CorrectionAllocation struct {
	GrantID            string
	Amount             Amount
	ToReplacementGrant bool
}

var ErrCorrectionExceedsCharge = errors.New("billingcontract: correction exceeds the charge's uncorrected allocations")

func PlanDownwardCorrection(
	originalOrder []ChargeAllocation,
	unavailable map[string]bool,
	correctionAmount Amount,
) (plan []CorrectionAllocation, err error) {
	if correctionAmount < 0 {
		return nil, ErrNegativeInput
	}
	if correctionAmount == 0 {
		return nil, nil
	}

	var correctable Amount
	for _, a := range originalOrder {
		if a.Amount < 0 || a.AlreadyCorrected < 0 {
			return nil, ErrNegativeInput
		}
		if a.AlreadyCorrected > a.Amount {
			return nil, ErrProvenanceInconsistent
		}
		room, subErr := SubAmount(a.Amount, a.AlreadyCorrected)
		if subErr != nil {
			return nil, subErr
		}
		if correctable, subErr = AddAmount(correctable, room); subErr != nil {
			return nil, subErr
		}
	}
	if correctionAmount > correctable {
		return nil, ErrCorrectionExceedsCharge
	}

	remaining := correctionAmount
	for i := len(originalOrder) - 1; i >= 0 && remaining > 0; i-- {
		a := originalOrder[i]
		room, subErr := SubAmount(a.Amount, a.AlreadyCorrected)
		if subErr != nil {
			return nil, subErr
		}
		if room <= 0 {
			continue
		}
		take := room
		if remaining < take {
			take = remaining
		}
		plan = append(plan, CorrectionAllocation{
			GrantID:            a.GrantID,
			Amount:             take,
			ToReplacementGrant: unavailable[a.GrantID],
		})
		if remaining, subErr = SubAmount(remaining, take); subErr != nil {
			return nil, subErr
		}
	}
	if remaining != 0 {
		return nil, ErrCorrectionExceedsCharge
	}
	return plan, nil
}
