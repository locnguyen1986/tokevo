package billingcontract

import "testing"

func TestAdmissionKindIsOrthogonalToLifecycle(t *testing.T) {
	if len(AllAdmissionKinds()) != 3 {
		t.Fatalf("admission kinds = %v, want exactly three", AllAdmissionKinds())
	}
	if len(AllAttemptStates()) != 9 {
		t.Fatalf("attempt states = %v, want exactly nine", AllAttemptStates())
	}
	for _, k := range AllAdmissionKinds() {
		want := k == AdmissionCreditAuthorized
		if k.RequiresChargeEventID() != want {
			t.Errorf("%q.RequiresChargeEventID() = %v, want %v", k, !want, want)
		}
	}
}

func TestProviderContactPivot(t *testing.T) {
	preContact := map[AttemptState]bool{
		AttemptCreated:       true,
		AttemptLimitReserved: true,
		AttemptAdmitted:      true,
	}
	for _, s := range AllAttemptStates() {
		want := !preContact[s]
		if s.ProviderContactPossible() != want {
			t.Errorf("%q.ProviderContactPossible() = %v, want %v", s, !want, want)
		}
	}
}

func TestNoCancellationAfterContactIsPossible(t *testing.T) {
	for _, tr := range AttemptTransitions() {
		if tr.To != AttemptCancelled {
			continue
		}
		if tr.From.ProviderContactPossible() {
			t.Errorf("%q -> CANCELLED exists, but provider contact was possible from %q; "+
				"v1 requires every attempt at or beyond DISPATCHING to strand and resolve through evidence (AT-8)",
				tr.From, tr.From)
		}
	}

	for _, from := range []AttemptState{
		AttemptDispatching, AttemptProviderAccepted, AttemptSettling, AttemptUncertain,
	} {
		if _, ok := AllowAttemptTransition(from, AttemptCancelled); ok {
			t.Errorf("%q -> CANCELLED is legal; v1 forbids it (AT-8, AT-10)", from)
		}
	}

	for _, from := range []AttemptState{AttemptCreated, AttemptLimitReserved, AttemptAdmitted} {
		if _, ok := AllowAttemptTransition(from, AttemptCancelled); !ok {
			t.Errorf("%q -> CANCELLED is missing; a refused admission must be able to compensate", from)
		}
	}

	if _, ok := AllowAttemptTransition(AttemptSettled, AttemptCancelled); ok {
		t.Error("SETTLED is terminal (AT-11)")
	}
}

func TestUncertainResolvesOnlyToSettled(t *testing.T) {
	var exits []AttemptState
	for _, tr := range AttemptTransitions() {
		if tr.From == AttemptUncertain {
			exits = append(exits, tr.To)
		}
	}
	if len(exits) != 1 || exits[0] != AttemptSettled {
		t.Fatalf("UNCERTAIN exits = %v, want exactly [SETTLED]", exits)
	}
}

func TestTerminalStatesHaveNoOutEdges(t *testing.T) {
	for _, tr := range AttemptTransitions() {
		if tr.From.IsTerminal() {
			t.Errorf("terminal state %q has an out edge to %q", tr.From, tr.To)
		}
	}
}

func TestEveryStateIsReachableAndSettles(t *testing.T) {
	inbound := map[AttemptState]int{}
	outbound := map[AttemptState]int{}
	for _, tr := range AttemptTransitions() {
		inbound[tr.To]++
		outbound[tr.From]++
	}
	for _, s := range AllAttemptStates() {
		if inbound[s] == 0 && s != AttemptCreated && s != AttemptLimitReserved {
			t.Errorf("state %q is unreachable", s)
		}
		if outbound[s] == 0 && !s.IsTerminal() {
			t.Errorf("non-terminal state %q has no exit", s)
		}
	}
}

func TestResolutionMatchesAdmissionKind(t *testing.T) {
	cases := []struct {
		kind AdmissionKind
		res  SettlementResolution
		want bool
	}{
		{AdmissionCreditAuthorized, ResolutionCapture, true},
		{AdmissionCreditAuthorized, ResolutionRelease, true},
		{AdmissionCreditAuthorized, ResolutionShadowObservation, false},
		{AdmissionShadow, ResolutionShadowObservation, true},
		{AdmissionShadow, ResolutionCapture, false},
		{AdmissionShadow, ResolutionRelease, false},
		{AdmissionFreeStatusApproved, ResolutionShadowObservation, true},
		{AdmissionFreeStatusApproved, ResolutionCapture, false},
		{AdmissionFreeStatusApproved, ResolutionRelease, false},
	}
	for _, tc := range cases {
		if got := ResolutionAllowedFor(tc.kind, tc.res); got != tc.want {
			t.Errorf("ResolutionAllowedFor(%q, %q) = %v, want %v", tc.kind, tc.res, got, tc.want)
		}
	}
}

func TestLossKindsDoNotAggregate(t *testing.T) {
	eligible := map[LossKind]bool{LossRealized: true}
	for _, k := range []LossKind{LossNone, LossRealized, LossEstimated, LossExposureOnly} {
		if k.FinancialStatementEligible() != eligible[k] {
			t.Errorf("%q.FinancialStatementEligible() = %v, want %v",
				k, k.FinancialStatementEligible(), eligible[k])
		}
	}
}

func TestSettlementMoneyValidate(t *testing.T) {
	cases := []struct {
		name  string
		money SettlementMoney
		res   SettlementResolution
		ok    bool
	}{
		{
			name:  "capture under the ceiling",
			money: SettlementMoney{RatedActualKnown: true, RatedActual: Cents(40), CustomerCharge: Cents(40), AuthorizedAmount: USD(2), LossKind: LossNone},
			res:   ResolutionCapture, ok: true,
		},
		{
			name:  "capture above the ceiling is impossible",
			money: SettlementMoney{RatedActualKnown: true, RatedActual: USD(3), CustomerCharge: USD(3), AuthorizedAmount: USD(2), LossKind: LossRealized, LossAmount: USD(1)},
			res:   ResolutionCapture, ok: false,
		},
		{
			name:  "capped capture records the overage as realized loss",
			money: SettlementMoney{RatedActualKnown: true, RatedActual: USD(3), CustomerCharge: USD(2), AuthorizedAmount: USD(2), LossKind: LossRealized, LossAmount: USD(1)},
			res:   ResolutionCapture, ok: true,
		},
		{
			name:  "release must not charge",
			money: SettlementMoney{RatedActualKnown: true, EvidenceKind: EvidenceAuthoritative, CustomerCharge: Cents(1), AuthorizedAmount: USD(2), LossKind: LossNone},
			res:   ResolutionRelease, ok: false,
		},
		{
			name:  "evidence-free release records exposure only",
			money: SettlementMoney{EvidenceKind: EvidenceAbsent, AuthorizedAmount: USD(2), LossKind: LossExposureOnly, ExposureBound: USD(2)},
			res:   ResolutionRelease, ok: true,
		},
		{
			name:  "exposure_bound must equal the ceiling",
			money: SettlementMoney{EvidenceKind: EvidenceAbsent, AuthorizedAmount: USD(2), LossKind: LossExposureOnly, ExposureBound: USD(1)},
			res:   ResolutionRelease, ok: false,
		},
		{
			name:  "estimated loss must not populate loss_amount",
			money: SettlementMoney{EvidenceKind: EvidencePartial, AuthorizedAmount: USD(2), LossKind: LossEstimated, LossAmount: USD(1)},
			res:   ResolutionRelease, ok: false,
		},
		{
			name:  "capture with an estimated loss inside the rated cost",
			money: SettlementMoney{RatedActualKnown: true, EvidenceKind: EvidencePartial, RatedActual: USD(1), CustomerCharge: USD(1), AuthorizedAmount: USD(2), LossKind: LossEstimated, LossEstimate: Cents(40)},
			res:   ResolutionCapture, ok: true,
		},
		{
			name:  "capture cannot estimate a loss larger than the rated cost",
			money: SettlementMoney{RatedActualKnown: true, EvidenceKind: EvidencePartial, RatedActual: USD(1), CustomerCharge: USD(1), AuthorizedAmount: USD(2), LossKind: LossEstimated, LossEstimate: USD(999)},
			res:   ResolutionCapture, ok: false,
		},
		{
			name:  "capture cannot estimate a loss against a known-zero rated cost",
			money: SettlementMoney{RatedActualKnown: true, EvidenceKind: EvidencePartial, RatedActual: 0, CustomerCharge: 0, AuthorizedAmount: USD(2), LossKind: LossEstimated, LossEstimate: Cents(1)},
			res:   ResolutionCapture, ok: false,
		},
		{
			name:  "loss_kind NONE must leave every loss amount zero",
			money: SettlementMoney{RatedActualKnown: true, EvidenceKind: EvidenceAuthoritative, AuthorizedAmount: USD(2), LossKind: LossNone, ExposureBound: USD(2)},
			res:   ResolutionRelease, ok: false,
		},
		{
			name:  "shadow observation charges nothing",
			money: SettlementMoney{LossKind: LossNone},
			res:   ResolutionShadowObservation, ok: true,
		},
	}
	for _, tc := range cases {
		problem, ok := tc.money.Validate(tc.res)
		if ok != tc.ok {
			t.Errorf("%s: Validate = %v (%s), want %v", tc.name, ok, problem, tc.ok)
		}
	}
}

func TestCompensationLatticeIsComplete(t *testing.T) {
	lattice := CompensationLattice()
	if len(lattice) < 15 {
		t.Fatalf("compensation lattice has %d crash points; ADR-0002 §7 enumerates 15 (K1..K15)", len(lattice))
	}

	seen := map[string]bool{}
	for _, cp := range lattice {
		if seen[cp.ID] {
			t.Errorf("duplicate crash point %s", cp.ID)
		}
		seen[cp.ID] = true

		if len(cp.Actions) == 0 {
			t.Errorf("%s: no recovery action enumerated", cp.ID)
		}
		for _, a := range cp.Actions {
			if len(a.AuthorizationStates) == 0 {
				t.Errorf("%s: action %q enumerates no authorization states", cp.ID, a.Op)
			}
		}
		if cp.Note == "" {
			t.Errorf("%s: no rationale recorded", cp.ID)
		}

		if cp.Recovered != cp.Resolves {
			if _, ok := AllowAttemptTransition(cp.Recovered, cp.Resolves); !ok {
				t.Errorf("%s: %q -> %q is not a legal attempt transition", cp.ID, cp.Recovered, cp.Resolves)
			}
		}

		for _, op := range cp.Compensations() {
			if op == OpCancel && cp.Recovered.ProviderContactPossible() {
				t.Errorf("%s: recovery cancels from %q where provider contact was possible (AT-8)",
					cp.ID, cp.Recovered)
			}
		}

		for _, a := range cp.Actions {
			if a.Op == "" {
				continue
			}
			for _, as := range a.AuthorizationStates {
				out, ok := TransitionAuthorization(as, a.Op, PayloadEqual)
				if !ok {
					t.Errorf("%s: action %q undefined for authorization state %q", cp.ID, a.Op, as)
					continue
				}
				if as.IsTerminal() && out.HTTPStatus >= 400 {
					t.Errorf("%s: redelivering %q against terminal %q answers %d %q; a lost ack must be idempotent",
						cp.ID, a.Op, as, out.HTTPStatus, out.Code)
				}
				if out.MovesMoney && as.IsTerminal() {
					t.Errorf("%s: redelivering %q against terminal %q moved money again", cp.ID, a.Op, as)
				}
			}
		}
	}
}

func TestFencingIsMonotoneAndExclusive(t *testing.T) {
	const now = 1_700_000_000
	held := FenceClaim{HeldToken: 7, LeaseUntilSec: now + 30, OwnerID: "f1"}

	if MayClaimFence(AttemptDispatching, held, 8, now) {
		t.Error("claimed a live lease; AT-23 requires the lease to have expired")
	}
	if MayClaimFence(AttemptDispatching, held, 7, now+31) {
		t.Error("claimed with a non-increasing token; AT-23 requires strict monotonicity")
	}
	if !MayClaimFence(AttemptDispatching, held, 8, now+31) {
		t.Error("could not claim an expired lease with a higher token")
	}
	if !FenceWriteAllowed(held, 7) {
		t.Error("the fence holder cannot write")
	}
	if FenceWriteAllowed(held, 6) {
		t.Error("a stale token was allowed to write; AT-24 requires zero rows")
	}
}

func TestSettlingLeaseIsTakeoverable(t *testing.T) {
	const now = 1_700_000_000

	if !IsFenceClaimable(AttemptSettling) {
		t.Fatal("SETTLING must be claimable, or K11 has no recovery path (AT-23a)")
	}

	for _, cp := range CompensationLattice() {
		if cp.Resolves != AttemptSettled || cp.Recovered == AttemptSettled {
			continue
		}
		if !IsFenceClaimable(cp.Recovered) {
			t.Errorf("%s recovers from %q by settling, but that state is not fence-claimable",
				cp.ID, cp.Recovered)
		}
	}

	f1 := FenceClaim{HeldToken: 0}
	if !MayClaimFence(AttemptProviderAccepted, f1, 1, now) {
		t.Fatal("f1 could not make the initial claim")
	}
	f1 = FenceClaim{HeldToken: 1, LeaseUntilSec: now + 30, OwnerID: "f1"}

	if MayClaimFence(AttemptSettling, f1, 2, now+5) {
		t.Error("took over a SETTLING attempt whose lease was still live")
	}
	if !MayClaimFence(AttemptSettling, f1, 2, now+31) {
		t.Fatal("f2 could not take over an expired SETTLING lease (AT-23a) — K11 is unrecoverable")
	}
	f2 := FenceClaim{HeldToken: 2, LeaseUntilSec: now + 61, OwnerID: "f2"}

	if FenceWriteAllowed(f2, 1) {
		t.Error("the dead owner was allowed to write after takeover")
	}
	if _, ok := MayCommitResolution(f2, 1, false); ok {
		t.Error("the dead owner was allowed to commit a resolution after takeover (AT-19a)")
	}
	if _, ok := MayCommitResolution(f2, 2, false); !ok {
		t.Error("the new owner could not commit its resolution")
	}

	for _, s := range []AttemptState{
		AttemptAbsent, AttemptCreated, AttemptLimitReserved, AttemptAdmitted,
		AttemptSettled, AttemptCancelled,
	} {
		if IsFenceClaimable(s) {
			t.Errorf("%q must not be fence-claimable", s)
		}
	}
}

func TestResolutionEnvelopeValidate(t *testing.T) {
	good := ResolutionEnvelope{
		Version:       1,
		ChargeEventID: "ce-1",
		Resolution:    ResolutionCapture,
		Money: SettlementMoney{
			RatedActualKnown: true,
			RatedActual:      Cents(40), CustomerCharge: Cents(40),
			AuthorizedAmount: USD(2), LossKind: LossNone,
		},
		Currency:                "USD",
		ExecutionID:             "exec-1",
		PricingVersion:          "pv-1",
		SettlementPolicyVersion: "sp-1",
		FenceToken:              3,
	}
	if problem, ok := good.Validate(AdmissionCreditAuthorized); !ok {
		t.Fatalf("valid envelope rejected: %s", problem)
	}

	noExec := good
	noExec.ExecutionID = ""
	if _, ok := noExec.Validate(AdmissionCreditAuthorized); ok {
		t.Error("envelope without execution_id accepted (A0 EX-3)")
	}

	noFence := good
	noFence.FenceToken = 0
	if _, ok := noFence.Validate(AdmissionCreditAuthorized); ok {
		t.Error("CAPTURE without a fence token accepted (AT-19)")
	}

	shadowWithCharge := good
	shadowWithCharge.Resolution = ResolutionShadowObservation
	if _, ok := shadowWithCharge.Validate(AdmissionShadow); ok {
		t.Error("a shadow envelope carrying a charge_event_id was accepted (AT-3)")
	}

	shadow := ResolutionEnvelope{
		Version:     1,
		Resolution:  ResolutionShadowObservation,
		Money:       SettlementMoney{LossKind: LossNone},
		Currency:    "USD",
		ExecutionID: "exec-2",
	}
	if problem, ok := shadow.Validate(AdmissionShadow); !ok {
		t.Fatalf("valid shadow envelope rejected: %s", problem)
	}
	if _, ok := shadow.Validate(AdmissionCreditAuthorized); ok {
		t.Error("a CREDIT_AUTHORIZED envelope without a charge_event_id was accepted (AT-3)")
	}
}

func TestBillabilityMatrixShape(t *testing.T) {
	exposureRows := 0
	for _, row := range BillabilityMatrix() {
		if row.Outcome == "" || row.Charge == "" {
			t.Errorf("incomplete billability row: %+v", row)
		}
		if row.Charge == "0" && row.Resolution != ResolutionRelease {
			t.Errorf("zero-charge outcome %q resolves to %q, want RELEASE (AT-39)", row.Outcome, row.Resolution)
		}
		if row.Loss == LossExposureOnly {
			exposureRows++
			if row.Charge != "0" {
				t.Errorf("EXPOSURE_ONLY row %q charges %q; an evidence-free outcome charges nothing", row.Outcome, row.Charge)
			}
		}
	}
	if exposureRows != 1 {
		t.Errorf("billability matrix has %d EXPOSURE_ONLY rows, want exactly one (the evidence-window expiry)", exposureRows)
	}
}

func TestCompensationStatesAreDerivedNotDeclared(t *testing.T) {
	for _, cp := range CompensationLattice() {
		if cp.SagaStep < 1 || cp.SagaStep > 10 {
			t.Errorf("%s: saga step %d is outside S1..S10", cp.ID, cp.SagaStep)
			continue
		}
		states := ReachableAuthorizationStates(cp.SagaStep, cp.Delivery, cp.Recovered)

		declared := map[AuthorizationState]bool{}
		for _, a := range cp.Actions {
			for _, s := range a.AuthorizationStates {
				declared[s] = true
			}
		}

		if cp.ID == "K13" || cp.ID == "K13-CREATED" {
			if !declared[AuthorizationCancelled] {
				t.Errorf("%s must cover the tombstone state", cp.ID)
			}
			continue
		}

		for _, s := range states {
			if !declared[s] {
				t.Errorf("%s (step S%d, delivery %s, attempt %q): authorization state %q is reachable but no recovery action covers it",
					cp.ID, cp.SagaStep, cp.Delivery, cp.Recovered, s)
			}
		}
		for s := range declared {
			var found bool
			for _, r := range states {
				if r == s {
					found = true
				}
			}
			if !found {
				t.Errorf("%s (step S%d, delivery %s, attempt %q): declares authorization state %q, which the saga cannot reach there",
					cp.ID, cp.SagaStep, cp.Delivery, cp.Recovered, s)
			}
		}
	}
}

func TestSettledCrashPointReachabilityIsPrecise(t *testing.T) {
	byID := map[string]CrashPoint{}
	for _, cp := range CompensationLattice() {
		byID[cp.ID] = cp
	}

	cases := []struct {
		id            string
		wantDelivery  DeliveryPhase
		wantReachable []AuthorizationState
	}{
		{"K8", DeliveryNotStarted, []AuthorizationState{AuthorizationActive, AuthorizationStranded}},
		{"K9", DeliveryAcked, []AuthorizationState{AuthorizationCaptured, AuthorizationReleased}},
		{"K10", DeliveryInFlight, []AuthorizationState{
			AuthorizationActive, AuthorizationStranded,
			AuthorizationCaptured, AuthorizationReleased,
		}},
	}

	for _, tc := range cases {
		cp, ok := byID[tc.id]
		if !ok {
			t.Errorf("%s missing from the lattice", tc.id)
			continue
		}
		if cp.Delivery != tc.wantDelivery {
			t.Errorf("%s delivery phase = %q, want %q", tc.id, cp.Delivery, tc.wantDelivery)
		}
		got := ReachableAuthorizationStates(cp.SagaStep, cp.Delivery, cp.Recovered)
		if len(got) != len(tc.wantReachable) {
			t.Errorf("%s reachable = %v, want %v", tc.id, got, tc.wantReachable)
			continue
		}
		want := map[AuthorizationState]bool{}
		for _, s := range tc.wantReachable {
			want[s] = true
		}
		for _, s := range got {
			if !want[s] {
				t.Errorf("%s: %q is not reachable there", tc.id, s)
			}
		}
	}

	for _, a := range byID["K8"].Actions {
		for _, s := range a.AuthorizationStates {
			if s.IsTerminal() {
				t.Errorf("K8 declares terminal state %q, but the envelope was never sent", s)
			}
		}
	}
	for _, a := range byID["K9"].Actions {
		for _, s := range a.AuthorizationStates {
			if !s.IsTerminal() {
				t.Errorf("K9 declares live state %q, but billing had already acked", s)
			}
		}
		if a.Op == OpCapture && (len(a.AuthorizationStates) != 1 || a.AuthorizationStates[0] != AuthorizationCaptured) {
			t.Errorf("K9's capture branch declares %v, want [CAPTURED] only", a.AuthorizationStates)
		}
		if a.Op == OpRelease && (len(a.AuthorizationStates) != 1 || a.AuthorizationStates[0] != AuthorizationReleased) {
			t.Errorf("K9's release branch declares %v, want [RELEASED] only", a.AuthorizationStates)
		}
	}
	for _, cp := range CompensationLattice() {
		for _, a := range cp.Actions {
			for _, s := range a.AuthorizationStates {
				if a.Op == OpCapture && s == AuthorizationReleased {
					t.Errorf("%s pairs Capture with RELEASED; that is the AZ-26 platform-loss page, not recovery", cp.ID)
				}
				if a.Op == OpRelease && s == AuthorizationCaptured {
					t.Errorf("%s pairs Release with CAPTURED; that is the AZ-15 page, not recovery", cp.ID)
				}
			}
		}
	}
}

func TestLatticeCoversEveryVariant(t *testing.T) {
	seen := map[string]CrashPoint{}
	for _, cp := range CompensationLattice() {
		if _, dup := seen[cp.ID]; dup {
			t.Errorf("duplicate crash point %s", cp.ID)
		}
		seen[cp.ID] = cp
	}

	for _, id := range []string{
		"K0",
		"K1", "K1-CREATED",
		"K2", "K2-CREATED",
		"K3", "K4", "K5", "K6", "K7", "K8", "K9", "K10", "K11",
		"K12", "K12-CREATED",
		"K13", "K13-CREATED",
		"K14",
		"K15", "K15-PROVIDER_ACCEPTED",
	} {
		if _, ok := seen[id]; !ok {
			t.Errorf("crash point %s is missing from the lattice", id)
		}
	}

	k0 := seen["K0"]
	if k0.Recovered != AttemptAbsent || k0.Resolves != AttemptAbsent {
		t.Errorf("K0 should observe and resolve to no row, got %q -> %q", k0.Recovered, k0.Resolves)
	}
	if len(k0.Compensations()) != 0 {
		t.Errorf("K0 needs no billing compensation, got %v", k0.Compensations())
	}

	for _, base := range []string{"K1", "K2", "K12", "K13"} {
		lhs, rhs := seen[base], seen[base+"-CREATED"]
		if rhs.Recovered != AttemptCreated {
			t.Errorf("%s-CREATED observes %q, want CREATED", base, rhs.Recovered)
		}
		if lhs.Recovered != AttemptLimitReserved {
			t.Errorf("%s observes %q, want LIMIT_RESERVED", base, lhs.Recovered)
		}
		if lhs.Resolves != rhs.Resolves {
			t.Errorf("%s and %s-CREATED resolve differently (%q vs %q)",
				base, base, lhs.Resolves, rhs.Resolves)
		}
		if len(lhs.Compensations()) != len(rhs.Compensations()) {
			t.Errorf("%s and %s-CREATED compensate differently", base, base)
		}
	}

	if got := seen["K15-PROVIDER_ACCEPTED"].Recovered; got != AttemptProviderAccepted {
		t.Errorf("K15-PROVIDER_ACCEPTED observes %q, want PROVIDER_ACCEPTED", got)
	}
	if seen["K15"].Resolves != seen["K15-PROVIDER_ACCEPTED"].Resolves {
		t.Error("both K15 shapes must resolve to UNCERTAIN")
	}
}

func TestStrandRaceBeforeResolution(t *testing.T) {
	cases := []struct {
		name         string
		resolution   AuthorizationOp
		wantTerminal AuthorizationState
		wantMoney    int
	}{
		{"K7 mid-stream capture after a strand race", OpCapture, AuthorizationCaptured, 1},
		{"K14 provider rejection release after a strand race", OpRelease, AuthorizationReleased, 0},
	}

	for _, tc := range cases {
		direct, ok := TransitionAuthorization(AuthorizationActive, tc.resolution, PayloadNA)
		if !ok {
			t.Fatalf("%s: no direct outcome", tc.name)
		}

		stranded, ok := TransitionAuthorization(AuthorizationActive, OpStrand, PayloadNA)
		if !ok || stranded.Next != AuthorizationStranded {
			t.Fatalf("%s: strand did not apply", tc.name)
		}
		raced, ok := TransitionAuthorization(stranded.Next, tc.resolution, PayloadNA)
		if !ok {
			t.Fatalf("%s: no outcome after the strand race", tc.name)
		}

		if raced.Next != tc.wantTerminal || direct.Next != tc.wantTerminal {
			t.Errorf("%s: terminal direct=%q raced=%q, want %q",
				tc.name, direct.Next, raced.Next, tc.wantTerminal)
		}
		if raced.HTTPStatus != 200 {
			t.Errorf("%s: the raced resolution was refused (%d %q); a strand must not block settlement",
				tc.name, raced.HTTPStatus, raced.Code)
		}
		money := 0
		if raced.MovesMoney {
			money++
		}
		if money != tc.wantMoney {
			t.Errorf("%s: money moved %d time(s), want %d", tc.name, money, tc.wantMoney)
		}
		if direct.MovesMoney != raced.MovesMoney {
			t.Errorf("%s: the strand race changed whether money moves", tc.name)
		}
		if stranded.MovesMoney || stranded.Next.IsTerminal() {
			t.Errorf("%s: strand moved money or terminated the authorization", tc.name)
		}
	}
}

func TestResolutionIsImmutableAndFenced(t *testing.T) {
	const now = 1_700_000_000
	held := FenceClaim{HeldToken: 7, LeaseUntilSec: now + 30, OwnerID: "f1"}

	if problem, ok := MayCommitResolution(held, 7, false); !ok {
		t.Errorf("the current fence holder could not commit: %s", problem)
	}
	if _, ok := MayCommitResolution(held, 5, false); ok {
		t.Error("a fenced-out worker was allowed to commit a resolution (AT-24)")
	}
	if _, ok := MayCommitResolution(held, 7, true); ok {
		t.Error("a second resolution was allowed; resolutions are immutable (AT-38)")
	}
	if _, ok := MayCommitResolution(held, 5, true); ok {
		t.Error("a fenced-out worker was allowed to overwrite a resolution")
	}
}

func TestShadowObservationNeverTripsTheOverageBreaker(t *testing.T) {
	shadow := SettlementMoney{
		RatedActualKnown: true,
		EvidenceKind:     EvidenceAuthoritative,
		RatedActual:      USD(7),
		CustomerCharge:   0,
		AuthorizedAmount: 0,
		LossKind:         LossNone,
	}
	problem, obligations, ok := shadow.ValidateWithObligations(ResolutionShadowObservation)
	if !ok {
		t.Fatalf("a well-formed shadow observation must validate: %s", problem)
	}
	if obligations.TripOverageBreaker {
		t.Error("a shadow observation tripped the overage breaker; observational traffic " +
			"must never close the breaker against real ENFORCED admissions (AZ-29)")
	}
	if obligations.AlertPlatformLoss {
		t.Error("a shadow observation raised a platform-loss alert; nothing was charged")
	}

	capture := SettlementMoney{
		RatedActualKnown: true,
		EvidenceKind:     EvidenceAuthoritative,
		RatedActual:      USD(7),
		CustomerCharge:   USD(2),
		AuthorizedAmount: USD(2),
		LossKind:         LossRealized,
		LossAmount:       USD(5),
	}
	if _, obligations, ok := capture.ValidateWithObligations(ResolutionCapture); !ok || !obligations.TripOverageBreaker {
		t.Error("a genuine capture overage must still trip the breaker")
	}
}
