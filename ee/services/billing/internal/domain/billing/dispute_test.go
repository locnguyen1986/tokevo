package billing

import (
	"math/rand"
	"testing"
	"time"

	"tokevo/billing/internal/domain/money"
)

func TestDisputeTransitionTable(t *testing.T) {
	legal := map[DisputeState][]DisputeState{
		DisputeWarning: {
			DisputeWarningClosed, DisputeNeedsResponse, DisputeUnderReview,
			DisputeWon, DisputeLost, DisputePrevented,
		},
		DisputeWarningClosed: {
			DisputeNeedsResponse, DisputeUnderReview,
			DisputeWon, DisputeLost, DisputePrevented,
		},
		DisputeNeedsResponse: {
			DisputeUnderReview, DisputeWon, DisputeLost, DisputePrevented,
		},
		DisputeUnderReview: {
			DisputeNeedsResponse, DisputeWon, DisputeLost, DisputePrevented,
		},
		DisputeWon:       {},
		DisputeLost:      {},
		DisputePrevented: {},
	}
	for _, from := range AllDisputeStates() {
		allowed := map[DisputeState]bool{from: true}
		for _, to := range legal[from] {
			allowed[to] = true
		}
		for _, to := range AllDisputeStates() {
			if got := CanTransitionDispute(from, to); got != allowed[to] {
				t.Errorf("CanTransitionDispute(%s, %s) = %v, want %v", from, to, got, allowed[to])
			}
		}
	}
}

func TestDisputeRanksAreMonotoneUnderAnyEventOrder(t *testing.T) {
	states := AllDisputeStates()
	rng := rand.New(rand.NewSource(20260829))
	for trial := 0; trial < 4000; trial++ {
		current := states[rng.Intn(len(states))]
		reachedTerminal := current.Terminal()
		for step := 0; step < 12; step++ {
			proposed := states[rng.Intn(len(states))]
			before := current
			beforeRank, okBefore := DisputeStateRank(before)
			if !okBefore {
				t.Fatalf("%s is in AllDisputeStates but has no rank", before)
			}

			if !CanTransitionDispute(before, proposed) {
				if current != before {
					t.Fatalf("a refused transition %s -> %s changed the state to %s",
						before, proposed, current)
				}
				continue
			}
			current = proposed
			afterRank, _ := DisputeStateRank(current)

			if afterRank < beforeRank {
				t.Fatalf("rank decreased: %s (%d) -> %s (%d)",
					before, beforeRank, current, afterRank)
			}
			if afterRank == beforeRank && current != before && afterRank != 2 {
				t.Fatalf("a rank-preserving move outside the live-dispute pair: %s -> %s",
					before, current)
			}
			if reachedTerminal && current != before {
				t.Fatalf("terminal %s was moved to %s", before, current)
			}
			if current.Terminal() {
				reachedTerminal = true
			}
		}
	}
}

func TestUnknownDisputeStateIsNeverTransitionable(t *testing.T) {
	unknown := DisputeState("WARNING_UNDER_REVIEW_PENDING_EVIDENCE")
	if unknown.Valid() {
		t.Fatal("an unknown dispute state must not validate")
	}
	if _, ok := DisputeStateRank(unknown); ok {
		t.Fatal("an unknown dispute state must have no rank")
	}
	for _, known := range AllDisputeStates() {
		if CanTransitionDispute(known, unknown) {
			t.Errorf("CanTransitionDispute(%s, unknown) must be false", known)
		}
		if CanTransitionDispute(unknown, known) {
			t.Errorf("CanTransitionDispute(unknown, %s) must be false", known)
		}
	}
	if CanTransitionDispute(unknown, unknown) {
		t.Error("an unknown state must not even be able to re-assert itself")
	}
}

func TestDisputePredicatesAgreeOnEveryState(t *testing.T) {
	type predicates struct{ open, terminal, withdrawn, compensationDue bool }
	want := map[DisputeState]predicates{
		DisputeWarning:       {open: true},
		DisputeWarningClosed: {},
		DisputeNeedsResponse: {open: true, withdrawn: true},
		DisputeUnderReview:   {open: true, withdrawn: true},
		DisputeWon:           {terminal: true, withdrawn: true, compensationDue: true},
		DisputeLost:          {terminal: true, withdrawn: true},
		DisputePrevented:     {terminal: true, compensationDue: true},
	}
	for _, s := range AllDisputeStates() {
		w := want[s]
		if got := s.Open(); got != w.open {
			t.Errorf("%s.Open() = %v, want %v", s, got, w.open)
		}
		if got := s.Terminal(); got != w.terminal {
			t.Errorf("%s.Terminal() = %v, want %v", s, got, w.terminal)
		}
		if got := s.FundsWithdrawn(); got != w.withdrawn {
			t.Errorf("%s.FundsWithdrawn() = %v, want %v", s, got, w.withdrawn)
		}
		if got := s.CompensationDue(); got != w.compensationDue {
			t.Errorf("%s.CompensationDue() = %v, want %v", s, got, w.compensationDue)
		}
		if s.CompensationDue() && !s.Terminal() {
			t.Errorf("%s is compensation-due without being terminal", s)
		}
		if s.Open() && s.Terminal() {
			t.Errorf("%s is both open and terminal", s)
		}
	}
}

func TestHoldsWalletCoversTheUnaccountedWithdrawal(t *testing.T) {
	settled := time.Date(2026, 8, 29, 12, 0, 0, 0, time.UTC)
	want := map[DisputeState]struct{ undecided, decided bool }{
		DisputeWarning:       {undecided: true, decided: true},
		DisputeNeedsResponse: {undecided: true, decided: true},
		DisputeUnderReview:   {undecided: true, decided: true},
		DisputeWarningClosed: {},
		DisputeWon:           {undecided: true},
		DisputeLost:          {undecided: true},
		DisputePrevented:     {},
	}
	for _, s := range AllDisputeStates() {
		w := want[s]
		undecided := Dispute{State: s}
		if got := undecided.HoldsWallet(); got != w.undecided {
			t.Errorf("%s with no debit decision: HoldsWallet() = %v, want %v", s, got, w.undecided)
		}
		if undecided.DebitApplied() {
			t.Errorf("%s with a nil debit stamp must not report the debit applied", s)
		}
		decided := Dispute{State: s, DebitSettledAt: &settled}
		if got := decided.HoldsWallet(); got != w.decided {
			t.Errorf("%s with a settled debit: HoldsWallet() = %v, want %v", s, got, w.decided)
		}
		if s.FundsWithdrawn() && !undecided.HoldsWallet() {
			t.Errorf("%s withdrew money and released the wallet with no debit decision", s)
		}
	}
	if (Dispute{State: DisputeState("SOMETHING_NEW")}).HoldsWallet() {
		t.Error("an unrankable state must not be able to assert a hold")
	}
}

func TestPlanDisputeReversalSplitsTheWithdrawal(t *testing.T) {
	cases := []struct {
		name                   string
		withdrawn, exposure    string
		wantReversal, wantLoss string
	}{
		{"fully covered", "100", "100", "100", "0"},
		{"the fee is platform loss", "105.50", "100", "100", "5.50"},
		{"exposure already taken", "100", "0", "0", "100"},
		{"partially taken", "100", "40", "40", "60"},
		{"partial dispute", "60", "100", "60", "0"},
		{"nothing withdrawn", "0", "100", "0", "0"},
	}
	for _, tc := range cases {
		plan, err := PlanDisputeReversal(money.MustParse(tc.withdrawn), money.MustParse(tc.exposure))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if plan.Reversal != money.MustParse(tc.wantReversal) {
			t.Errorf("%s: reversal = %s, want %s", tc.name, plan.Reversal, tc.wantReversal)
		}
		if plan.PlatformLoss != money.MustParse(tc.wantLoss) {
			t.Errorf("%s: platform loss = %s, want %s", tc.name, plan.PlatformLoss, tc.wantLoss)
		}
	}
	for _, tc := range []struct{ withdrawn, exposure string }{
		{"-1", "100"}, {"100", "-1"}, {"-1", "-1"},
	} {
		if _, err := PlanDisputeReversal(
			money.MustParse(tc.withdrawn), money.MustParse(tc.exposure)); err == nil {
			t.Errorf("PlanDisputeReversal(%s, %s) must be refused", tc.withdrawn, tc.exposure)
		}
	}
}

func TestPlanDisputeReversalConservesTheWithdrawal(t *testing.T) {
	rng := rand.New(rand.NewSource(20260829))
	for i := 0; i < 20000; i++ {
		withdrawn := money.Amount(rng.Int63n(1 << 40))
		exposure := money.Amount(rng.Int63n(1 << 40))
		plan, err := PlanDisputeReversal(withdrawn, exposure)
		if err != nil {
			t.Fatalf("PlanDisputeReversal(%s, %s): %v", withdrawn, exposure, err)
		}
		total, aerr := money.Add(plan.Reversal, plan.PlatformLoss)
		if aerr != nil {
			t.Fatalf("the split overflowed on (%s, %s)", withdrawn, exposure)
		}
		if total != withdrawn {
			t.Fatalf("reversal %s + loss %s = %s, want the withdrawal %s",
				plan.Reversal, plan.PlatformLoss, total, withdrawn)
		}
		if plan.Reversal > exposure {
			t.Fatalf("reversal %s exceeds exposure %s", plan.Reversal, exposure)
		}
		if plan.Reversal.IsNegative() || plan.PlatformLoss.IsNegative() {
			t.Fatalf("a negative half: reversal %s, loss %s", plan.Reversal, plan.PlatformLoss)
		}
	}
}

func TestDisputeCommandKeysNameTheEconomicEffect(t *testing.T) {
	if DisputeDebitCommand("du_1") == DisputeReversalCommand("du_1") {
		t.Error("a dispute's debit and the reversal of that debit must not share a key")
	}
	if DisputeDebitCommand("du_1") == DisputeDebitCommand("du_2") {
		t.Error("two disputes must not share a settlement command")
	}
	if ExternalRefundSource("re_1") == ExternalRefundSource("re_2") {
		t.Error("two refund objects must not share a ledger source key")
	}
	if got := ExternalRefundSource("re_1"); got[:len(ExternalRefundSourcePrefix)] != ExternalRefundSourcePrefix {
		t.Errorf("refund source %q does not carry the prefix that tells it from a dispute id", got)
	}
	if ExternalRefundCommand("ch_1") == ExternalRefundSource("ch_1") {
		t.Error("the inbox command and the ledger source key must not collide")
	}
}

func TestDisputeRefusalsCarryDistinctCodes(t *testing.T) {
	transition := ErrDisputeTransition("du_1", DisputeWon, DisputeNeedsResponse)
	notFound := ErrDisputeNotFound("du_1")
	if transition.Code == notFound.Code {
		t.Errorf("a refused transition and an unknown dispute share the code %q", transition.Code)
	}
	if transition.Code != CodeDisputeTransition {
		t.Errorf("transition refusal code = %q, want %q", transition.Code, CodeDisputeTransition)
	}
	if transition.Status != 409 {
		t.Errorf("a refused transition is a 409, got %d", transition.Status)
	}
	if notFound.Status != 404 {
		t.Errorf("an unknown dispute is a 404, got %d", notFound.Status)
	}
	seen := map[string]string{}
	for name, code := range map[string]string{
		"not found":      CodeDisputeNotFound,
		"transition":     CodeDisputeTransition,
		"unattributable": CodeDisputeUnattributable,
		"not terminal":   CodeDisputeNotTerminal,
		"freeze held":    CodeFreezeHoldHeld,
		"awaits dispute": CodeRefundAwaitsDispute,
	} {
		if other, dup := seen[code]; dup {
			t.Errorf("%q is used by both %s and %s", code, other, name)
		}
		seen[code] = name
	}
}
