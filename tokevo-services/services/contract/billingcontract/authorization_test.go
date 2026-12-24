package billingcontract

import "testing"

func TestAuthorizationTableIsTotal(t *testing.T) {
	for _, from := range AllAuthorizationStates() {
		for _, op := range AllAuthorizationOps() {
			for _, rel := range []PayloadRelation{PayloadNA, PayloadEqual, PayloadDivergent} {
				if _, ok := TransitionAuthorization(from, op, rel); !ok {
					t.Errorf("no outcome defined for state=%q op=%q payload=%q", from, op, rel)
				}
			}
		}
	}
}

func TestAuthorizationOutcomeShape(t *testing.T) {
	for _, from := range AllAuthorizationStates() {
		for _, op := range AllAuthorizationOps() {
			for _, rel := range []PayloadRelation{PayloadNA, PayloadEqual, PayloadDivergent} {
				out, ok := TransitionAuthorization(from, op, rel)
				if !ok {
					continue
				}
				ctx := string(from) + "/" + string(op) + "/" + string(rel)

				if out.HTTPStatus >= 400 && out.Next != from {
					t.Errorf("%s: refusal (%d) changed state %q -> %q", ctx, out.HTTPStatus, from, out.Next)
				}
				if out.MovesMoney && (op != OpCapture || out.Next != AuthorizationCaptured) {
					t.Errorf("%s: MovesMoney set on a non-capture transition", ctx)
				}
				if from.IsTerminal() && out.Next != from {
					t.Errorf("%s: mutated terminal state %q -> %q (AZ-I7)", ctx, from, out.Next)
				}
				if out.Rule == "" {
					t.Errorf("%s: outcome cites no ADR rule", ctx)
				}
				if out.Code == "" {
					t.Errorf("%s: outcome carries no stable code", ctx)
				}
			}
		}
	}
}

func TestCancelNeverClearsStranded(t *testing.T) {
	out, ok := TransitionAuthorization(AuthorizationStranded, OpCancel, PayloadNA)
	if !ok {
		t.Fatal("no outcome for STRANDED/cancel")
	}
	if out.HTTPStatus != 409 || out.Code != CodeStrandedNeedsResolution {
		t.Fatalf("STRANDED/cancel = %d %q, want 409 %q", out.HTTPStatus, out.Code, CodeStrandedNeedsResolution)
	}
	if out.Next != AuthorizationStranded {
		t.Fatalf("STRANDED/cancel moved to %q", out.Next)
	}
}

func TestAuthorizeRefusedOverTombstone(t *testing.T) {
	for _, rel := range []PayloadRelation{PayloadNA, PayloadEqual, PayloadDivergent} {
		out, _ := TransitionAuthorization(AuthorizationCancelled, OpAuthorize, rel)
		if out.HTTPStatus != 409 || out.Code != CodeAuthorizationCancelled {
			t.Errorf("CANCELLED/authorize/%s = %d %q, want 409 %q",
				rel, out.HTTPStatus, out.Code, CodeAuthorizationCancelled)
		}
	}
}

func TestOnlyCancelCreatesTombstones(t *testing.T) {
	for _, op := range AllAuthorizationOps() {
		out, _ := TransitionAuthorization(AuthorizationAbsent, op, PayloadNA)
		created := out.Next == AuthorizationCancelled
		if created != (op == OpCancel) {
			t.Errorf("absent/%s created a tombstone = %v, want %v", op, created, op == OpCancel)
		}
	}
}

type orderingCase struct {
	Row          int
	Name         string
	Seq          []step
	WantState    AuthorizationState
	WantStatus   int
	WantCode     string
	WantMoneyOps int
}

type step struct {
	Op      AuthorizationOp
	Payload PayloadRelation
}

func na(ops ...AuthorizationOp) []step {
	out := make([]step, 0, len(ops))
	for _, op := range ops {
		out = append(out, step{op, PayloadNA})
	}
	return out
}

func TestCrashAndOrderingMatrix(t *testing.T) {
	cases := []orderingCase{
		{Row: 1, Name: "authorize", Seq: na(OpAuthorize),
			WantState: AuthorizationActive, WantStatus: 200, WantCode: CodeAuthorized},
		{Row: 2, Name: "duplicate equal authorize", Seq: []step{{OpAuthorize, PayloadNA}, {OpAuthorize, PayloadEqual}},
			WantState: AuthorizationActive, WantStatus: 200, WantCode: CodeStoredResult},
		{Row: 3, Name: "duplicate divergent authorize", Seq: []step{{OpAuthorize, PayloadNA}, {OpAuthorize, PayloadDivergent}},
			WantState: AuthorizationActive, WantStatus: 409, WantCode: CodeSemanticsConflict},
		{Row: 4, Name: "authorize then cancel", Seq: na(OpAuthorize, OpCancel),
			WantState: AuthorizationCancelled, WantStatus: 200, WantCode: CodeCancelled},
		{Row: 5, Name: "REORDERED cancel before authorize", Seq: na(OpCancel, OpAuthorize),
			WantState: AuthorizationCancelled, WantStatus: 409, WantCode: CodeAuthorizationCancelled},
		{Row: 6, Name: "duplicate cancel", Seq: na(OpCancel, OpCancel),
			WantState: AuthorizationCancelled, WantStatus: 200, WantCode: CodeStoredResult},
		{Row: 7, Name: "authorize cancel authorize", Seq: na(OpAuthorize, OpCancel, OpAuthorize),
			WantState: AuthorizationCancelled, WantStatus: 409, WantCode: CodeAuthorizationCancelled},
		{Row: 8, Name: "authorize then capture", Seq: na(OpAuthorize, OpCapture),
			WantState: AuthorizationCaptured, WantStatus: 200, WantCode: CodeCaptured, WantMoneyOps: 1},
		{Row: 9, Name: "duplicate equal capture", Seq: []step{{OpAuthorize, PayloadNA}, {OpCapture, PayloadNA}, {OpCapture, PayloadEqual}},
			WantState: AuthorizationCaptured, WantStatus: 200, WantCode: CodeStoredResult, WantMoneyOps: 1},
		{Row: 10, Name: "duplicate divergent capture", Seq: []step{{OpAuthorize, PayloadNA}, {OpCapture, PayloadNA}, {OpCapture, PayloadDivergent}},
			WantState: AuthorizationCaptured, WantStatus: 409, WantCode: CodeCaptureConflict, WantMoneyOps: 1},
		{Row: 11, Name: "cancel over capture", Seq: na(OpAuthorize, OpCapture, OpCancel),
			WantState: AuthorizationCaptured, WantStatus: 409, WantCode: CodeCancelOverCapture, WantMoneyOps: 1},
		{Row: 12, Name: "release over capture", Seq: na(OpAuthorize, OpCapture, OpRelease),
			WantState: AuthorizationCaptured, WantStatus: 409, WantCode: CodeAlreadyCaptured, WantMoneyOps: 1},
		{Row: 13, Name: "authorize then release", Seq: na(OpAuthorize, OpRelease),
			WantState: AuthorizationReleased, WantStatus: 200, WantCode: CodeReleased},
		{Row: 14, Name: "capture over release is platform loss", Seq: na(OpAuthorize, OpRelease, OpCapture),
			WantState: AuthorizationReleased, WantStatus: 409, WantCode: CodeAlreadyReleased},
		{Row: 15, Name: "cancel over release is money-equivalent", Seq: na(OpAuthorize, OpRelease, OpCancel),
			WantState: AuthorizationReleased, WantStatus: 200, WantCode: CodeStoredResult},
		{Row: 16, Name: "capture over tombstone pages", Seq: na(OpCancel, OpCapture),
			WantState: AuthorizationCancelled, WantStatus: 409, WantCode: CodeAuthorizationCancelled},
		{Row: 17, Name: "release over tombstone is money-equivalent", Seq: na(OpCancel, OpRelease),
			WantState: AuthorizationCancelled, WantStatus: 200, WantCode: CodeStoredResult},
		{Row: 18, Name: "strand", Seq: na(OpAuthorize, OpStrand),
			WantState: AuthorizationStranded, WantStatus: 200, WantCode: CodeStranded},
		{Row: 19, Name: "cancel a stranded hold", Seq: na(OpAuthorize, OpStrand, OpCancel),
			WantState: AuthorizationStranded, WantStatus: 409, WantCode: CodeStrandedNeedsResolution},
		{Row: 20, Name: "resolve stranded to capture", Seq: na(OpAuthorize, OpStrand, OpCapture),
			WantState: AuthorizationCaptured, WantStatus: 200, WantCode: CodeCaptured, WantMoneyOps: 1},
		{Row: 21, Name: "resolve stranded to audited release", Seq: na(OpAuthorize, OpStrand, OpRelease),
			WantState: AuthorizationReleased, WantStatus: 200, WantCode: CodeReleased},
		{Row: 22, Name: "release after stranded capture", Seq: na(OpAuthorize, OpStrand, OpCapture, OpRelease),
			WantState: AuthorizationCaptured, WantStatus: 409, WantCode: CodeAlreadyCaptured, WantMoneyOps: 1},
		{Row: 23, Name: "capture after stranded release", Seq: na(OpAuthorize, OpStrand, OpRelease, OpCapture),
			WantState: AuthorizationReleased, WantStatus: 409, WantCode: CodeAlreadyReleased},
		{Row: 24, Name: "capture with no authorize", Seq: na(OpCapture),
			WantState: AuthorizationAbsent, WantStatus: 409, WantCode: CodeUnknownAuthorization},
		{Row: 25, Name: "release with no authorize", Seq: na(OpRelease),
			WantState: AuthorizationAbsent, WantStatus: 409, WantCode: CodeUnknownAuthorization},
		{Row: 26, Name: "authorize committed, response lost, core cancels", Seq: na(OpAuthorize, OpCancel),
			WantState: AuthorizationCancelled, WantStatus: 200, WantCode: CodeCancelled},
		{Row: 27, Name: "authorize committed, response lost, core retries", Seq: []step{{OpAuthorize, PayloadNA}, {OpAuthorize, PayloadEqual}},
			WantState: AuthorizationActive, WantStatus: 200, WantCode: CodeStoredResult},
		{Row: 28, Name: "authorize never committed, core cancels", Seq: na(OpCancel),
			WantState: AuthorizationCancelled, WantStatus: 200, WantCode: CodeCancelledTombstone},
		{Row: 36, Name: "billing crashed after capture commit, redelivery", Seq: []step{{OpAuthorize, PayloadNA}, {OpCapture, PayloadNA}, {OpCapture, PayloadEqual}},
			WantState: AuthorizationCaptured, WantStatus: 200, WantCode: CodeStoredResult, WantMoneyOps: 1},
	}

	for _, tc := range cases {
		state := AuthorizationAbsent
		var last AuthorizationOutcome
		moneyOps := 0
		for _, s := range tc.Seq {
			out, ok := TransitionAuthorization(state, s.Op, s.Payload)
			if !ok {
				t.Fatalf("row %d (%s): no outcome for %q/%q", tc.Row, tc.Name, state, s.Op)
			}
			if out.MovesMoney {
				moneyOps++
			}
			state = out.Next
			last = out
		}
		if state != tc.WantState {
			t.Errorf("row %d (%s): terminal state = %q, want %q", tc.Row, tc.Name, state, tc.WantState)
		}
		if last.HTTPStatus != tc.WantStatus {
			t.Errorf("row %d (%s): last status = %d, want %d", tc.Row, tc.Name, last.HTTPStatus, tc.WantStatus)
		}
		if last.Code != tc.WantCode {
			t.Errorf("row %d (%s): last code = %q, want %q", tc.Row, tc.Name, last.Code, tc.WantCode)
		}
		if moneyOps != tc.WantMoneyOps {
			t.Errorf("row %d (%s): money moved %d time(s), want %d", tc.Row, tc.Name, moneyOps, tc.WantMoneyOps)
		}
		if moneyOps > 1 {
			t.Errorf("row %d (%s): DOUBLE CHARGE — money moved %d times", tc.Row, tc.Name, moneyOps)
		}
	}
}

func TestNoSequenceMovesMoneyTwice(t *testing.T) {
	ops := AllAuthorizationOps()
	var walk func(state AuthorizationState, depth, money int, trail []AuthorizationOp)
	walk = func(state AuthorizationState, depth, money int, trail []AuthorizationOp) {
		if money > 1 {
			t.Fatalf("money moved %d times over %v", money, trail)
		}
		if depth == 0 {
			return
		}
		for _, op := range ops {
			for _, rel := range []PayloadRelation{PayloadEqual, PayloadDivergent} {
				out, ok := TransitionAuthorization(state, op, rel)
				if !ok {
					t.Fatalf("no outcome for %q/%q", state, op)
				}
				next := money
				if out.MovesMoney {
					next++
				}
				walk(out.Next, depth-1, next, append(trail, op))
			}
		}
	}
	walk(AuthorizationAbsent, 4, 0, nil)
}

func TestNoTerminalStateIsEverReEntered(t *testing.T) {
	for _, from := range AllAuthorizationStates() {
		if !from.IsTerminal() {
			continue
		}
		for _, op := range AllAuthorizationOps() {
			for _, rel := range []PayloadRelation{PayloadNA, PayloadEqual, PayloadDivergent} {
				out, _ := TransitionAuthorization(from, op, rel)
				if out.Next != from {
					t.Errorf("terminal %q + %q/%q moved to %q", from, op, rel, out.Next)
				}
				if out.MovesMoney {
					t.Errorf("terminal %q + %q/%q moved money", from, op, rel)
				}
			}
		}
	}
}

func TestCaptureCeilingIsTheOnlyMoneyGuard(t *testing.T) {
	capture := func(rated, charge, ceiling Amount, kind LossKind, loss Amount) SettlementMoney {
		return SettlementMoney{
			RatedActualKnown: true, EvidenceKind: EvidenceUnspecified,
			RatedActual: rated, CustomerCharge: charge, AuthorizedAmount: ceiling,
			LossKind: kind, LossAmount: loss,
		}
	}
	cases := []struct {
		name        string
		money       SettlementMoney
		wantOK      bool
		wantBreaker bool
	}{
		{"exact", capture(USD(2), USD(2), USD(2), LossNone, 0), true, false},
		{"under the ceiling", capture(Cents(40), Cents(40), USD(2), LossNone, 0), true, false},
		{"a rated zero charges zero", capture(0, 0, USD(2), LossNone, 0), true, false},
		{"over the ceiling, capped and booked", capture(Cents(201), USD(2), USD(2), LossRealized, Cents(1)), true, true},
		{"charge above the ceiling", capture(Cents(201), Cents(201), USD(2), LossRealized, 0), false, true},
		{"negative charge", capture(USD(2), -1, USD(2), LossNone, 0), false, false},
		{"negative rated", capture(-1, 0, USD(2), LossNone, 0), false, false},
		{"under-charge absorbed silently", capture(USD(2), Cents(150), USD(2), LossNone, 0), false, false},
		{"realized loss with nothing to realize", capture(USD(1), USD(1), USD(2), LossRealized, USD(1)), false, false},
	}
	for _, tc := range cases {
		problem, obligations, ok := tc.money.ValidateWithObligations(ResolutionCapture)
		if ok != tc.wantOK {
			t.Errorf("%s: ok = %v (%s), want %v", tc.name, ok, problem, tc.wantOK)
		}
		if obligations.TripOverageBreaker != tc.wantBreaker {
			t.Errorf("%s: breaker = %v, want %v", tc.name, obligations.TripOverageBreaker, tc.wantBreaker)
		}
	}

	over := withMoney(baseRequest(AuthorizationActive, OpCapture),
		capture(Cents(201), Cents(201), USD(2), LossRealized, 0))
	if got := ResolveOperation(over); got.Code != CodeCaptureExceedsAuthorized {
		t.Errorf("a charge above the ceiling = %q, want %q", got.Code, CodeCaptureExceedsAuthorized)
	}
}

func TestCorruptCeilingDoesNotTripTheBreaker(t *testing.T) {
	corrupt := SettlementMoney{
		RatedActualKnown: true, EvidenceKind: EvidenceAuthoritative,
		RatedActual: USD(1), CustomerCharge: 0, AuthorizedAmount: -USD(1),
		LossKind: LossNone,
	}
	problem, obligations, ok := corrupt.ValidateWithObligations(ResolutionCapture)
	if ok {
		t.Fatal("a negative authorized_amount was accepted")
	}
	if obligations.TripOverageBreaker {
		t.Errorf("a corrupt ceiling tripped the pricing breaker (%s)", problem)
	}
	if obligations.AlertPlatformLoss {
		t.Error("a corrupt ceiling raised a platform-loss alert it has no evidence for")
	}

	genuine := SettlementMoney{
		RatedActualKnown: true, EvidenceKind: EvidenceAuthoritative,
		RatedActual: USD(3), CustomerCharge: USD(3), AuthorizedAmount: USD(2),
		LossKind: LossRealized, LossAmount: USD(1),
	}
	if _, obligations, ok := genuine.ValidateWithObligations(ResolutionCapture); ok || !obligations.TripOverageBreaker {
		t.Errorf("a genuine overage on a malformed record: ok=%v breaker=%v, want false/true",
			ok, obligations.TripOverageBreaker)
	}

	for _, tc := range []struct {
		name  string
		money SettlementMoney
	}{
		{"negative loss_amount", SettlementMoney{
			RatedActualKnown: true, EvidenceKind: EvidenceAuthoritative,
			RatedActual: USD(3), CustomerCharge: USD(2), AuthorizedAmount: USD(2),
			LossKind: LossRealized, LossAmount: -USD(1),
		}},
		{"negative customer_charge", SettlementMoney{
			RatedActualKnown: true, EvidenceKind: EvidenceAuthoritative,
			RatedActual: USD(3), CustomerCharge: -USD(1), AuthorizedAmount: USD(2),
			LossKind: LossRealized, LossAmount: USD(1),
		}},
		{"negative exposure_bound", SettlementMoney{
			RatedActualKnown: true, EvidenceKind: EvidenceAuthoritative,
			RatedActual: USD(3), CustomerCharge: USD(2), AuthorizedAmount: USD(2),
			LossKind: LossRealized, LossAmount: USD(1), ExposureBound: -USD(1),
		}},
	} {
		problem, obligations, ok := tc.money.ValidateWithObligations(ResolutionCapture)
		if ok {
			t.Errorf("%s: a negative money field was accepted", tc.name)
		}
		if !obligations.TripOverageBreaker {
			t.Errorf("%s: a GENUINE overage (rated %s > ceiling %s) failed to trip the breaker "+
				"because an unrelated field was malformed (%s) — AZ-28j requires the trip",
				tc.name, tc.money.RatedActual, tc.money.AuthorizedAmount, problem)
		}
	}

	phantom := SettlementMoney{
		RatedActualKnown: false, EvidenceKind: EvidencePartial,
		RatedActual: USD(3), CustomerCharge: 0, AuthorizedAmount: USD(2),
		LossKind: LossNone,
	}
	phantomProblem, phantomObligations, phantomOK := phantom.ValidateWithObligations(ResolutionRelease)
	if phantomOK {
		t.Fatalf("a record with no rated figure but a non-zero rated_actual was accepted")
	}
	if phantomObligations.TripOverageBreaker {
		t.Errorf("a PHANTOM rated figure tripped the pricing breaker (%s); the record itself "+
			"says the number does not exist (AT-28l), so it is not evidence of an overage",
			phantomProblem)
	}
	if phantomObligations.AlertPlatformLoss {
		t.Error("a phantom rated figure raised a platform-loss alert it has no evidence for")
	}
}

func TestReplayHorizonGuardsCreationOnly(t *testing.T) {
	const horizon = 30 * 24 * 3600
	const skew = 300
	staleAge := int64(horizon + 1)

	d := CheckReplayHorizon(staleAge, horizon, skew, RowAbsent)
	if d.Admit || d.HTTPStatus != 410 || d.Code != CodeOutsideReplayHorizon {
		t.Errorf("stale creating operation = %+v, want refused 410 %q", d, CodeOutsideReplayHorizon)
	}
	if !d.CacheControlNoStore {
		t.Error("a 410 refusal must carry Cache-Control: no-store; a cached 410 poisons later operations")
	}

	if d := CheckReplayHorizon(staleAge, horizon, skew, RowTerminal); !d.Admit || d.Code != CodeStoredResult {
		t.Errorf("stale operation against a terminal row = %+v, want the stored result (AZ-19)", d)
	}
	if d := CheckReplayHorizon(staleAge, horizon, skew, RowLive); !d.Admit || d.Code != CodeContinueProcessing {
		t.Errorf("stale operation against a live row = %+v, want admitted with %q (AZ-18a)", d, CodeContinueProcessing)
	}
	if CheckReplayHorizon(staleAge, horizon, skew, RowLive).Code == CodeStoredResult {
		t.Error("a live row must never report a stored result; there is none")
	}

	future := CheckReplayHorizon(-(skew + 1), horizon, skew, RowAbsent)
	if future.Admit || future.HTTPStatus != 422 {
		t.Errorf("far-future epoch = %+v, want refused 422 (AZ-20)", future)
	}
	if !future.CacheControlNoStore {
		t.Error("a 422 epoch refusal must carry Cache-Control: no-store")
	}
	if CheckReplayHorizon(-(skew + 1), horizon, skew, RowTerminal).Admit {
		t.Error("a far-future epoch was admitted because a terminal row existed")
	}

	if d := CheckReplayHorizon(60, horizon, skew, RowAbsent); !d.Admit {
		t.Errorf("fresh operation = %+v, want admitted", d)
	}
	if CheckReplayHorizon(60, horizon, skew, RowAbsent).CacheControlNoStore {
		t.Error("an admitted operation should not force no-store")
	}
}

func TestPresenceOf(t *testing.T) {
	cases := map[AuthorizationState]RowPresence{
		AuthorizationAbsent:    RowAbsent,
		AuthorizationActive:    RowLive,
		AuthorizationStranded:  RowLive,
		AuthorizationCaptured:  RowTerminal,
		AuthorizationReleased:  RowTerminal,
		AuthorizationCancelled: RowTerminal,
	}
	for _, s := range AllAuthorizationStates() {
		if got := PresenceOf(s); got != cases[s] {
			t.Errorf("PresenceOf(%q) = %q, want %q", s, got, cases[s])
		}
	}
}

func TestRetentionPolicyOrdering(t *testing.T) {
	good := RetentionPolicy{
		ReplayHorizonSeconds:     30 * 24 * 3600,
		TombstoneRetentionSecond: 400 * 24 * 3600,
		ClientRetryBudgetSeconds: 3600,
		DispatcherRetentionSec:   14 * 24 * 3600,
		DisasterReplayWindowSec:  30 * 24 * 3600,
	}
	if problem, ok := good.Validate(); !ok {
		t.Errorf("recommended policy rejected: %s", problem)
	}

	bad := good
	bad.TombstoneRetentionSecond = good.ReplayHorizonSeconds - 1
	if _, ok := bad.Validate(); ok {
		t.Error("tombstone_retention < replay_horizon was accepted; AZ-11 requires a boot-time rejection")
	}

	bad = good
	bad.TombstoneRetentionSecond = good.DisasterReplayWindowSec - 1
	if _, ok := bad.Validate(); ok {
		t.Error("tombstone_retention < disaster_replay_window was accepted")
	}

	for _, f := range []func(*RetentionPolicy){
		func(p *RetentionPolicy) { p.ReplayHorizonSeconds = 0 },
		func(p *RetentionPolicy) { p.TombstoneRetentionSecond = -1 },
		func(p *RetentionPolicy) { p.ClientRetryBudgetSeconds = 0 },
		func(p *RetentionPolicy) { p.DispatcherRetentionSec = -5 },
		func(p *RetentionPolicy) { p.DisasterReplayWindowSec = 0 },
	} {
		p := good
		f(&p)
		if _, ok := p.Validate(); ok {
			t.Errorf("a non-positive retention window was accepted: %+v", p)
		}
	}
}

func TestStatusLeaseAdmission(t *testing.T) {
	const now = 1_700_000_000
	base := StatusLease{
		Status:       SubjectStatusOK,
		FreezeEpoch:  7,
		IssuedAtUnix: now - 30,
		NotAfterUnix: now + 30,
	}

	if !base.LeaseAdmits(now, 7) {
		t.Error("fresh OK lease at the observed epoch should admit")
	}
	if base.LeaseAdmits(now, 8) {
		t.Error("a freeze-epoch bump must invalidate an outstanding lease (AZ-34)")
	}
	if base.LeaseAdmits(base.NotAfterUnix, 7) {
		t.Error("an expired lease must not admit (AZ-33)")
	}
	for _, s := range []SubjectStatus{SubjectStatusFrozen, SubjectStatusInDebt, SubjectStatusUnknown} {
		l := base
		l.Status = s
		if l.LeaseAdmits(now, 7) {
			t.Errorf("status %q must not admit a free attempt", s)
		}
	}
}

func TestStatusLeaseBound(t *testing.T) {
	const now = 1_700_000_000
	l := StatusLease{IssuedAtUnix: now, NotAfterUnix: now + 60}

	if problem, ok := l.ValidateLeaseBound(120, 300); !ok {
		t.Errorf("60s lease under a 120s/300s bound rejected: %s", problem)
	}
	if _, ok := l.ValidateLeaseBound(30, 300); ok {
		t.Error("a lease longer than the freeze propagation bound was accepted (AZ-35)")
	}
	if _, ok := l.ValidateLeaseBound(300, 30); ok {
		t.Error("a lease longer than the activation cache bound was accepted (AZ-35)")
	}
}

func TestAdmissionRefusalsAreDistinguishable(t *testing.T) {
	for _, r := range AdmissionRefusals() {
		if r.Code == "" || r.Rule == "" {
			t.Errorf("refusal %q is missing a code or a rule", r.Condition)
		}
		if r.HTTPStatus == 503 && !r.RetryAfter {
			t.Errorf("refusal %q is 503 without Retry-After", r.Condition)
		}
		if r.HTTPStatus == 402 && r.RetryAfter {
			t.Errorf("refusal %q is 402 with Retry-After; 402 is not a transient condition", r.Condition)
		}
	}

	var unavailable, insufficient int
	for _, r := range AdmissionRefusals() {
		switch r.HTTPStatus {
		case 503:
			unavailable++
		case 402:
			insufficient++
		}
	}
	if unavailable == 0 || insufficient == 0 {
		t.Fatal("the refusal table must distinguish 503 unavailability from 402 insufficiency (AZ-31)")
	}
}

func coreFor(op AuthorizationOp) map[string]string {
	m := map[string]string{}
	for _, f := range SemanticCoreFor(op) {
		m[f] = "v:" + f
	}
	return m
}

func diverge(m map[string]string, field string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	out[field] = "DIFFERENT"
	return out
}

func baseCaptureMoney() SettlementMoney {
	return SettlementMoney{
		RatedActualKnown: true,
		RatedActual:      Cents(40), CustomerCharge: Cents(40),
		AuthorizedAmount: USD(2), LossKind: LossNone,
	}
}

func baseReleaseMoney() SettlementMoney {
	return SettlementMoney{
		RatedActualKnown: true, RatedActual: 0,
		EvidenceKind:     EvidenceAuthoritative,
		AuthorizedAmount: USD(2), LossKind: LossNone,
	}
}

func releaseMoney(known bool, rated Amount, ev EvidenceKind, kind LossKind, amounts ...Amount) SettlementMoney {
	m := SettlementMoney{
		RatedActualKnown: known, RatedActual: rated,
		EvidenceKind: ev, AuthorizedAmount: USD(2), LossKind: kind,
	}
	if len(amounts) > 0 {
		switch kind {
		case LossRealized:
			m.LossAmount = amounts[0]
		case LossEstimated:
			m.LossEstimate = amounts[0]
		case LossExposureOnly:
			m.ExposureBound = amounts[0]
		case LossNone:
		}
	}
	return m
}

func resolutionFor(op AuthorizationOp) *ResolutionPayload {
	p := &ResolutionPayload{
		Resolution: ResolutionCapture, ExecutionID: "exec-1",
		ClientRequestID: "cli-1", Currency: "USD",
		Money:          baseCaptureMoney(),
		PricingVersion: "pv-1", SettlementPolicyVersion: "sp-1",
	}
	if op == OpRelease {
		p.Resolution = ResolutionRelease
		p.Money = baseReleaseMoney()
		p.ReleaseReason = "provider_rejected"
	}
	return p
}

func baseRequest(from AuthorizationState, op AuthorizationOp) OperationRequest {
	r := OperationRequest{
		From: from, Op: op,
		AgeSeconds: 60, HorizonSeconds: 30 * 24 * 3600, ClockSkewSeconds: 300,
		FenceToken: 5, HighestFenceSeen: 5,
	}
	if op == OpCapture || op == OpRelease {
		r.StoredResolution = resolutionFor(op)
		r.IncomingResolution = resolutionFor(op)
		return r
	}
	r.StoredCore = coreFor(op)
	r.IncomingCore = coreFor(op)
	return r
}

func withMoney(r OperationRequest, m SettlementMoney) OperationRequest {
	if r.IncomingResolution == nil {
		return r
	}
	in := *r.IncomingResolution
	in.Money = m
	r.IncomingResolution = &in
	if r.StoredResolution != nil {
		st := *r.StoredResolution
		st.Money = m
		r.StoredResolution = &st
	}
	return r
}

func withDivergentPayload(r OperationRequest) OperationRequest {
	if r.IncomingResolution != nil {
		in := *r.IncomingResolution
		in.Money.RatedActual = Cents(41)
		in.Money.CustomerCharge = Cents(41)
		if in.Resolution == ResolutionRelease {
			in.Money = baseReleaseMoney()
			in.ReleaseReason = "different_reason"
		}
		r.IncomingResolution = &in
		return r
	}
	core := SemanticCoreFor(r.Op)
	if len(core) == 0 {
		return r
	}
	r.IncomingCore = diverge(r.IncomingCore, core[0])
	return r
}

func withNoStoredPayload(r OperationRequest) OperationRequest {
	r.StoredCore = nil
	r.StoredResolution = nil
	return r
}

func TestValidationPrecedence(t *testing.T) {
	r := baseRequest(AuthorizationCaptured, OpCapture)
	r.AgeSeconds = -(r.ClockSkewSeconds + 1)
	got := ResolveOperation(r)
	if got.DecidedBy != StepEpochSanity || got.HTTPStatus != 422 {
		t.Errorf("future epoch over a terminal row decided by %s (%d), want %s/422",
			got.DecidedBy, got.HTTPStatus, StepEpochSanity)
	}

	r = baseRequest(AuthorizationCaptured, OpCapture)
	r.AgeSeconds = r.HorizonSeconds + 1
	got = ResolveOperation(r)
	if got.DecidedBy != StepStoredResult || got.HTTPStatus != 200 {
		t.Errorf("stale replay of a stored capture decided by %s (%d), want %s/200",
			got.DecidedBy, got.HTTPStatus, StepStoredResult)
	}

	for _, op := range []AuthorizationOp{OpCapture, OpRelease, OpStrand} {
		r := baseRequest(AuthorizationAbsent, op)
		r.AgeSeconds = r.HorizonSeconds + 1
		r.FenceToken, r.HighestFenceSeen = 0, 0
		got := ResolveOperation(r)
		if got.DecidedBy != StepUnknownRow || got.Code != CodeUnknownAuthorization {
			t.Errorf("stale %s against no row decided by %s (%q), want %s/%q",
				op, got.DecidedBy, got.Code, StepUnknownRow, CodeUnknownAuthorization)
		}
	}

	for _, op := range []AuthorizationOp{OpAuthorize, OpCancel} {
		r := baseRequest(AuthorizationAbsent, op)
		r.AgeSeconds = r.HorizonSeconds + 1
		got := ResolveOperation(r)
		if got.DecidedBy != StepReplayHorizon || got.HTTPStatus != 410 {
			t.Errorf("stale creating %s decided by %s (%d), want %s/410",
				op, got.DecidedBy, got.HTTPStatus, StepReplayHorizon)
		}
		if !got.CacheControlNoStore {
			t.Errorf("the 410 for %s must carry Cache-Control: no-store", op)
		}
	}

	r = withMoney(baseRequest(AuthorizationActive, OpCapture), SettlementMoney{
		RatedActualKnown: true,
		RatedActual:      USD(3), CustomerCharge: USD(3), AuthorizedAmount: USD(2),
	})
	got = ResolveOperation(r)
	if got.DecidedBy != StepAmountGuard || got.Code != CodeCaptureExceedsAuthorized {
		t.Errorf("over-ceiling capture decided by %s (%q), want %s/%q",
			got.DecidedBy, got.Code, StepAmountGuard, CodeCaptureExceedsAuthorized)
	}
	if !got.Obligations.TripOverageBreaker {
		t.Error("an over-ceiling capture must trip the overage circuit breaker (AZ-29)")
	}
	r = withMoney(baseRequest(AuthorizationCancelled, OpCapture), SettlementMoney{
		RatedActual: USD(3), CustomerCharge: USD(3), AuthorizedAmount: USD(2),
	})
	got = ResolveOperation(r)
	if got.Code != CodeAuthorizationCancelled {
		t.Errorf("capture over a tombstone = %q, want %q", got.Code, CodeAuthorizationCancelled)
	}
}

func TestReleaseMoneyIsValidated(t *testing.T) {
	r := withMoney(baseRequest(AuthorizationActive, OpRelease), SettlementMoney{
		RatedActualKnown: true, EvidenceKind: EvidenceAuthoritative,
		CustomerCharge: Cents(40), AuthorizedAmount: USD(2), LossKind: LossNone,
	})
	got := ResolveOperation(r)
	if got.HTTPStatus < 400 {
		t.Errorf("a RELEASE carrying a customer charge was accepted: %+v", got)
	}
	if got.DecidedBy != StepAmountGuard {
		t.Errorf("decided by %s, want the money guard", got.DecidedBy)
	}
	if got.Obligations.TripOverageBreaker {
		t.Error("an under-ceiling release error must not trip the pricing breaker (AT-28f)")
	}

	r = withMoney(baseRequest(AuthorizationActive, OpRelease),
		releaseMoney(true, USD(1), EvidenceAuthoritative, LossNone))
	if got := ResolveOperation(r); got.HTTPStatus < 400 {
		t.Errorf("a RELEASE absorbing an unclassified rated cost was accepted: %+v", got)
	}

	r = withMoney(baseRequest(AuthorizationActive, OpRelease),
		releaseMoney(true, USD(1), EvidenceAuthoritative, LossRealized, USD(1)))
	got = ResolveOperation(r)
	if got.HTTPStatus != 200 {
		t.Fatalf("a well-formed release was refused: %+v", got)
	}
	assertEq(t, "release realized loss obligation", got.Obligations.RecordRealizedLoss, USD(1))
	if !got.Obligations.AlertPlatformLoss {
		t.Error("an absorbed provider cost must be alerted")
	}

	bare := baseRequest(AuthorizationActive, OpRelease)
	bare.IncomingResolution = nil
	if got := ResolveOperation(bare); got.Code != CodeNoncanonicalPayload {
		t.Errorf("a payload-less release = %q, want %q", got.Code, CodeNoncanonicalPayload)
	}

	crossed := baseRequest(AuthorizationActive, OpRelease)
	swapped := *crossed.IncomingResolution
	swapped.Resolution = ResolutionCapture
	crossed.IncomingResolution = &swapped
	if got := ResolveOperation(crossed); got.Code != CodeNoncanonicalPayload {
		t.Errorf("a release bearing a capture payload = %q, want %q", got.Code, CodeNoncanonicalPayload)
	}

	incomplete := baseRequest(AuthorizationActive, OpRelease)
	stripped := *incomplete.IncomingResolution
	stripped.ReleaseReason = ""
	incomplete.IncomingResolution = &stripped
	if got := ResolveOperation(incomplete); got.Code != CodeNoncanonicalPayload {
		t.Errorf("a release without a reason = %q, want %q", got.Code, CodeNoncanonicalPayload)
	}
}

func TestCanonicalityGatesStoredResult(t *testing.T) {
	crossed := baseRequest(AuthorizationCaptured, OpRelease)
	stored := resolutionFor(OpCapture)
	crossed.StoredResolution = stored
	mismatched := *stored
	crossed.IncomingResolution = &mismatched

	got := ResolveOperation(crossed)
	if got.HTTPStatus == 200 {
		t.Fatalf("a Release bearing a Capture payload was answered %d %q — it asserts the opposite outcome (AZ-20h)",
			got.HTTPStatus, got.Code)
	}
	if got.Code != CodeNoncanonicalPayload {
		t.Errorf("code = %q, want %q", got.Code, CodeNoncanonicalPayload)
	}
	if got.DecidedBy != StepCanonicality {
		t.Errorf("decided by %s, want %s — canonicality must precede the stored-result step",
			got.DecidedBy, StepCanonicality)
	}
	if got.Next != AuthorizationCaptured {
		t.Errorf("a noncanonical refusal mutated state to %q", got.Next)
	}

	if !contains(SemanticCoreFor(OpRelease), "resolution") {
		t.Error("the resolution kind must be part of the semantic core (AZ-20g)")
	}
	kindOnly := baseRequest(AuthorizationReleased, OpRelease)
	asCapture := *kindOnly.IncomingResolution
	asCapture.Resolution = ResolutionCapture
	kindOnly.IncomingResolution = &asCapture
	if rel := kindOnly.PayloadRelationOf(); rel != PayloadDivergent {
		t.Errorf("payloads differing only in resolution kind compared %q, want %q (AZ-20g)",
			rel, PayloadDivergent)
	}

	futureAndCrossed := crossed
	futureAndCrossed.AgeSeconds = -(crossed.ClockSkewSeconds + 1)
	if got := ResolveOperation(futureAndCrossed); got.DecidedBy != StepEpochSanity {
		t.Errorf("a future epoch on a noncanonical message decided by %s, want %s",
			got.DecidedBy, StepEpochSanity)
	}

	fenced := baseRequest(AuthorizationActive, OpCapture)
	fenced.FenceToken, fenced.HighestFenceSeen = 3, 9
	if got := ResolveOperation(fenced); got.DecidedBy != StepFence {
		t.Errorf("a fenced-out canonical capture decided by %s, want %s", got.DecidedBy, StepFence)
	}

	replay := baseRequest(AuthorizationCaptured, OpCapture)
	if got := ResolveOperation(replay); got.DecidedBy != StepStoredResult || got.HTTPStatus != 200 {
		t.Errorf("a canonical equal replay decided by %s (%d), want %s/200",
			got.DecidedBy, got.HTTPStatus, StepStoredResult)
	}
}

func TestEstimatedLossBound(t *testing.T) {
	withRated := releaseMoney(true, USD(1), EvidencePartial, LossEstimated, Cents(50))
	if problem, _, ok := withRated.ValidateWithObligations(ResolutionRelease); !ok {
		t.Fatalf("an estimate under the rated cost was rejected: %s", problem)
	}
	over := withRated
	over.LossEstimate = USD(2)
	if _, _, ok := over.ValidateWithObligations(ResolutionRelease); ok {
		t.Error("an estimate exceeding the evidenced rated cost was accepted (AT-28k)")
	}

	noRated := releaseMoney(false, 0, EvidencePartial, LossEstimated, USD(1))
	if problem, _, ok := noRated.ValidateWithObligations(ResolutionRelease); !ok {
		t.Fatalf("a heuristic estimate with no rated figure was rejected: %s — this is the case ESTIMATED exists for (AT-28k)",
			problem)
	}
	atCeiling := noRated
	atCeiling.LossEstimate = USD(2)
	if _, _, ok := atCeiling.ValidateWithObligations(ResolutionRelease); !ok {
		t.Error("an estimate equal to the ceiling was rejected")
	}
	overCeiling := noRated
	overCeiling.LossEstimate = USD(3)
	if _, _, ok := overCeiling.ValidateWithObligations(ResolutionRelease); ok {
		t.Error("an estimate above the ceiling was accepted; we cannot lose more than we would spend (AT-28k)")
	}

	empty := noRated
	empty.LossEstimate = 0
	if _, _, ok := empty.ValidateWithObligations(ResolutionRelease); ok {
		t.Error("loss_kind ESTIMATED with a zero estimate was accepted (AT-28k)")
	}
}

func TestCaptureEstimatedLossIsBounded(t *testing.T) {
	base := SettlementMoney{
		RatedActualKnown: true, EvidenceKind: EvidenceUnspecified,
		RatedActual: USD(1), CustomerCharge: USD(1), AuthorizedAmount: USD(2),
		LossKind: LossEstimated, LossEstimate: Cents(50),
	}
	problem, obligations, ok := base.ValidateWithObligations(ResolutionCapture)
	if !ok {
		t.Fatalf("a well-formed ESTIMATED capture was refused: %s", problem)
	}
	if obligations.TripOverageBreaker {
		t.Error("an under-ceiling capture tripped the pricing breaker (AZ-28j)")
	}
	if obligations.RecordRealizedLoss != 0 {
		t.Error("an ESTIMATED loss must not be booked as realized (AT-28)")
	}

	atBound := base
	atBound.LossEstimate = USD(1)
	if problem, _, ok := atBound.ValidateWithObligations(ResolutionCapture); !ok {
		t.Errorf("an estimate equal to the rated cost was refused: %s", problem)
	}

	for _, estimate := range []Amount{Cents(101), USD(2), USD(1000), USD(1_000_000)} {
		unbounded := base
		unbounded.LossEstimate = estimate
		if _, _, ok := unbounded.ValidateWithObligations(ResolutionCapture); ok {
			t.Errorf("a CAPTURE with loss_estimate %s against a rated cost of %s was accepted; "+
				"AT-28k bounds the estimate by the figure it bounds", estimate, base.RatedActual)
		}
	}

	withKind := base
	withKind.EvidenceKind = EvidencePartial
	if got := ResolveOperation(withMoney(baseRequest(AuthorizationActive, OpCapture), withKind)); got.Code != CodeNoncanonicalPayload {
		t.Errorf("a CAPTURE stating an evidence_kind = %q, want %q (AZ-6b)",
			got.Code, CodeNoncanonicalPayload)
	}

	canonical := base
	if problem, _, ok := canonical.ValidateWithObligations(ResolutionCapture); !ok {
		t.Fatalf("the CANONICAL ESTIMATED capture was refused: %s — AT-28a admits this cell", problem)
	}
	if got := ResolveOperation(withMoney(baseRequest(AuthorizationActive, OpCapture), canonical)); got.HTTPStatus != 200 {
		t.Fatalf("a well-formed ESTIMATED capture was refused end to end: %+v", got)
	}

	unbounded := canonical
	unbounded.LossEstimate = USD(1000)
	got := ResolveOperation(withMoney(baseRequest(AuthorizationActive, OpCapture), unbounded))
	if got.HTTPStatus < 400 {
		t.Fatalf("an unbounded estimate was PERSISTED by ResolveOperation: %+v", got)
	}
	if got.DecidedBy != StepAmountGuard {
		t.Errorf("decided by %s, want the money guard — this shape is canonical, so the "+
			"bound is what has to stop it", got.DecidedBy)
	}
	if got.Code != CodeCaptureConflict {
		t.Errorf("code = %q, want %q: the ceiling was never exceeded, so this is a conflict, "+
			"not an overage", got.Code, CodeCaptureConflict)
	}
	if got.Obligations.TripOverageBreaker {
		t.Error("a malformed under-ceiling capture tripped the pricing breaker (AZ-28j)")
	}

	knownZero := SettlementMoney{
		RatedActualKnown: true, EvidenceKind: EvidenceUnspecified,
		RatedActual: 0, CustomerCharge: 0, AuthorizedAmount: USD(2),
		LossKind: LossEstimated, LossEstimate: USD(1),
	}
	if _, _, ok := knownZero.ValidateWithObligations(ResolutionCapture); ok {
		t.Error("a capture whose rated cost is KNOWN to be zero claimed an estimated loss (AT-28l)")
	}
	zeroEstimate := base
	zeroEstimate.LossEstimate = 0
	if _, _, ok := zeroEstimate.ValidateWithObligations(ResolutionCapture); ok {
		t.Error("loss_kind ESTIMATED with a zero estimate was accepted on a capture (AT-28k)")
	}

	releaseNoKind := SettlementMoney{
		RatedActualKnown: true, EvidenceKind: EvidenceUnspecified,
		RatedActual: USD(1), CustomerCharge: 0, AuthorizedAmount: USD(2),
		LossKind: LossEstimated, LossEstimate: Cents(50),
	}
	if problem, _, ok := releaseNoKind.ValidateWithObligations(ResolutionRelease); ok {
		t.Error("a RELEASE omitting its evidence_kind was accepted (AZ-I3, AT-19c)")
	} else if problem == "" {
		t.Error("the refusal carried no explanation")
	}
	bare := baseRequest(AuthorizationActive, OpRelease)
	stripped := *bare.IncomingResolution
	stripped.Money = releaseNoKind
	bare.IncomingResolution = &stripped
	if got := ResolveOperation(bare); got.Code != CodeNoncanonicalPayload {
		t.Errorf("a RELEASE with no evidence_kind = %q, want %q", got.Code, CodeNoncanonicalPayload)
	}

	shadow := SettlementMoney{
		RatedActualKnown: true, EvidenceKind: EvidenceUnspecified,
		RatedActual: 0, CustomerCharge: 0, AuthorizedAmount: 0,
		LossKind: LossEstimated, LossEstimate: Cents(50),
	}
	if _, _, ok := shadow.ValidateWithObligations(ResolutionShadowObservation); ok {
		t.Error("a SHADOW_OBSERVATION claimed an ESTIMATED loss (AT-28a: only NONE)")
	}
}

func TestReleaseAmountGuardNamesTheRelease(t *testing.T) {
	bad := withMoney(baseRequest(AuthorizationActive, OpRelease),
		releaseMoney(true, USD(1), EvidenceAuthoritative, LossNone))
	got := ResolveOperation(bad)
	if got.HTTPStatus < 400 || got.DecidedBy != StepAmountGuard {
		t.Fatalf("expected a money-guard refusal, got %+v", got)
	}
	if got.Code != CodeReleaseConflict {
		t.Errorf("a malformed RELEASE = %q, want %q", got.Code, CodeReleaseConflict)
	}

	badCapture := withMoney(baseRequest(AuthorizationActive, OpCapture), SettlementMoney{
		RatedActualKnown: true, EvidenceKind: EvidenceUnspecified,
		RatedActual: USD(2), CustomerCharge: USD(1), AuthorizedAmount: USD(2),
		LossKind: LossNone,
	})
	if got := ResolveOperation(badCapture); got.Code != CodeCaptureConflict {
		t.Errorf("a malformed CAPTURE = %q, want %q", got.Code, CodeCaptureConflict)
	}

	overCeiling := withMoney(baseRequest(AuthorizationActive, OpRelease), SettlementMoney{
		RatedActualKnown: true, EvidenceKind: EvidenceAuthoritative,
		RatedActual: USD(3), CustomerCharge: USD(3), AuthorizedAmount: USD(2),
		LossKind: LossRealized, LossAmount: USD(1),
	})
	if got := ResolveOperation(overCeiling); got.Code != CodeCaptureExceedsAuthorized {
		t.Errorf("a charge above the ceiling = %q, want %q", got.Code, CodeCaptureExceedsAuthorized)
	}
}

func TestNonOverageCaptureErrorDoesNotTripBreaker(t *testing.T) {
	cases := []struct {
		name  string
		money SettlementMoney
	}{
		{"loss classification inconsistent with the amounts", SettlementMoney{
			RatedActual: Cents(40), CustomerCharge: Cents(40),
			AuthorizedAmount: USD(2), LossKind: LossRealized, LossAmount: Cents(5),
		}},
		{"under-charge with no loss booked", SettlementMoney{
			RatedActual: Cents(40), CustomerCharge: Cents(10),
			AuthorizedAmount: USD(2), LossKind: LossNone,
		}},
		{"exposure-only on a capture", SettlementMoney{
			RatedActual: Cents(40), CustomerCharge: Cents(40),
			AuthorizedAmount: USD(2), LossKind: LossExposureOnly, ExposureBound: USD(2),
		}},
		{"two loss amounts populated", SettlementMoney{
			RatedActual: Cents(40), CustomerCharge: Cents(40), AuthorizedAmount: USD(2),
			LossKind: LossEstimated, LossEstimate: Cents(1), LossAmount: Cents(1),
		}},
	}
	for _, tc := range cases {
		got := ResolveOperation(withMoney(baseRequest(AuthorizationActive, OpCapture), tc.money))
		if got.HTTPStatus < 400 {
			t.Errorf("%s: accepted (%+v)", tc.name, got)
			continue
		}
		if got.Obligations.TripOverageBreaker {
			t.Errorf("%s: tripped the pricing breaker, but the rated cost (%s) is within the ceiling (%s) (AT-28f)",
				tc.name, tc.money.RatedActual, tc.money.AuthorizedAmount)
		}
	}

	overAndMalformed := SettlementMoney{
		RatedActualKnown: true,
		RatedActual:      USD(5), CustomerCharge: USD(2), AuthorizedAmount: USD(2),
		LossKind: LossRealized, LossAmount: Cents(1),
	}
	got := ResolveOperation(withMoney(baseRequest(AuthorizationActive, OpCapture), overAndMalformed))
	if got.HTTPStatus < 400 {
		t.Fatalf("a malformed capped capture was accepted: %+v", got)
	}
	if !got.Obligations.TripOverageBreaker {
		t.Error("a genuine ceiling overage must trip the breaker even when the record is malformed")
	}
}

func TestExposureBoundEqualsCeiling(t *testing.T) {
	ok := releaseMoney(false, 0, EvidenceAbsent, LossExposureOnly, USD(2))
	if problem, _, valid := ok.ValidateWithObligations(ResolutionRelease); !valid {
		t.Fatalf("a well-formed exposure-only release was rejected: %s", problem)
	}
	if _, obs, _ := ok.ValidateWithObligations(ResolutionRelease); !obs.AlertPlatformLoss {
		t.Error("an evidence-free release must be alerted, not merely counted")
	}
	if _, obs, _ := ok.ValidateWithObligations(ResolutionRelease); obs.RecordRealizedLoss != 0 {
		t.Error("an exposure bound is NOT a realized loss (AT-29)")
	}

	for _, tc := range []struct {
		name  string
		money SettlementMoney
	}{
		{"bound below the ceiling", releaseMoney(false, 0, EvidenceAbsent, LossExposureOnly, USD(1))},
		{"bound above the ceiling", releaseMoney(false, 0, EvidenceAbsent, LossExposureOnly, USD(3))},
		{"zero ceiling cannot bound anything", func() SettlementMoney {
			m := releaseMoney(false, 0, EvidenceAbsent, LossExposureOnly, USD(1))
			m.AuthorizedAmount = 0
			return m
		}()},
		{"evidence-free but rated non-zero", func() SettlementMoney {
			m := releaseMoney(false, 0, EvidenceAbsent, LossExposureOnly, USD(2))
			m.RatedActual = USD(1)
			return m
		}()},
		{"exposure-only with authoritative evidence", releaseMoney(true, 0, EvidenceAuthoritative, LossExposureOnly, USD(2))},
	} {
		if _, _, valid := tc.money.ValidateWithObligations(ResolutionRelease); valid {
			t.Errorf("%s: accepted", tc.name)
		}
	}
}

func TestFencePrecedesPayloadEquality(t *testing.T) {
	for _, op := range []AuthorizationOp{OpCapture, OpRelease} {
		r := baseRequest(AuthorizationActive, op)
		r.FenceToken = 4
		r.HighestFenceSeen = 7
		_ = r
		got := ResolveOperation(r)
		if got.DecidedBy != StepFence || got.Code != CodeFencedOut {
			t.Errorf("equal-payload %s with a lower fence decided by %s (%q), want %s/%q",
				op, got.DecidedBy, got.Code, StepFence, CodeFencedOut)
		}
		if got.Alert != AlertPage {
			t.Errorf("a fenced-out %s must page, got %q", op, got.Alert)
		}
		if got.Next != AuthorizationActive {
			t.Errorf("a fenced-out %s mutated state to %q", op, got.Next)
		}
	}

	r := baseRequest(AuthorizationActive, OpCapture)
	r.FenceToken, r.HighestFenceSeen = 9, 7
	if got := ResolveOperation(r); got.HTTPStatus != 200 {
		t.Errorf("a higher-fenced capture was refused: %+v", got)
	}

	for _, op := range []AuthorizationOp{OpAuthorize, OpCancel, OpStrand} {
		r := baseRequest(AuthorizationActive, op)
		r.FenceToken, r.HighestFenceSeen = 0, 7
		if got := ResolveOperation(r); got.Code == CodeFencedOut {
			t.Errorf("%s was fenced out, but it carries no fence token", op)
		}
	}
}

func TestHighestFenceAdvancesOnRefusedOperations(t *testing.T) {
	first := baseRequest(AuthorizationActive, OpCapture)
	first.FenceToken, first.HighestFenceSeen = 5, 0
	first = withNoStoredPayload(first)
	r1 := ResolveOperation(first)
	if r1.HTTPStatus != 200 {
		t.Fatalf("first capture refused: %+v", r1)
	}
	if r1.HighestFenceAfter != 5 {
		t.Fatalf("highest fence after an accepted capture = %d, want 5", r1.HighestFenceAfter)
	}
	state, highest := r1.Next, r1.HighestFenceAfter

	second := baseRequest(state, OpRelease)
	second.FenceToken, second.HighestFenceSeen = 9, highest
	r2 := ResolveOperation(second)
	if r2.HTTPStatus < 400 {
		t.Fatalf("release over a capture should be refused, got %+v", r2)
	}
	if r2.Code != CodeAlreadyCaptured {
		t.Errorf("refusal code = %q, want %q", r2.Code, CodeAlreadyCaptured)
	}
	if r2.HighestFenceAfter != 9 {
		t.Fatalf("highest fence after a REFUSED higher-fenced operation = %d, want 9 (AZ-22d): "+
			"discarding it lets an intermediate fence be accepted as current",
			r2.HighestFenceAfter)
	}
	if r2.Next != state {
		t.Errorf("a refusal mutated state to %q", r2.Next)
	}
	highest = r2.HighestFenceAfter

	third := baseRequest(state, OpCapture)
	third.FenceToken, third.HighestFenceSeen = 7, highest
	r3 := ResolveOperation(third)
	if r3.DecidedBy != StepFence || r3.Code != CodeFencedOut {
		t.Fatalf("intermediate fence 7 decided by %s (%q), want %s/%q",
			r3.DecidedBy, r3.Code, StepFence, CodeFencedOut)
	}
	if r3.Alert != AlertPage {
		t.Errorf("a fenced-out arrival must page, got %q", r3.Alert)
	}
	if r3.HighestFenceAfter != 9 {
		t.Errorf("a lower fence must not lower the highest-seen value: %d", r3.HighestFenceAfter)
	}

	absent := baseRequest(AuthorizationAbsent, OpCapture)
	absent.FenceToken, absent.HighestFenceSeen = 42, 0
	if got := ResolveOperation(absent).HighestFenceAfter; got != 0 {
		t.Errorf("fence advanced to %d against a nonexistent authorization", got)
	}

	for _, op := range []AuthorizationOp{OpAuthorize, OpCancel, OpStrand} {
		r := baseRequest(AuthorizationActive, op)
		r.FenceToken, r.HighestFenceSeen = 99, 3
		if got := ResolveOperation(r).HighestFenceAfter; got != 3 {
			t.Errorf("%s advanced the fence to %d; it carries no fence token", op, got)
		}
	}

	bad := baseRequest(AuthorizationActive, OpCapture)
	bad.FenceToken, bad.HighestFenceSeen = 50, 4
	bad.AgeSeconds = -(bad.ClockSkewSeconds + 1)
	got := ResolveOperation(bad)
	if got.HTTPStatus != 422 {
		t.Fatalf("expected an epoch refusal, got %+v", got)
	}
	if got.HighestFenceAfter != 4 {
		t.Errorf("an invalid-epoch operation advanced the fence to %d", got.HighestFenceAfter)
	}
}

func TestCrossKindFencedRaces(t *testing.T) {
	cases := []struct {
		name           string
		firstOp        AuthorizationOp
		firstFence     int64
		secondOp       AuthorizationOp
		secondFence    int64
		wantTerminal   AuthorizationState
		wantSecondCode string
	}{
		{"higher fence captures, lower fence captures after", OpCapture, 7, OpCapture, 5,
			AuthorizationCaptured, CodeFencedOut},
		{"higher fence captures, lower fence releases after", OpCapture, 7, OpRelease, 5,
			AuthorizationCaptured, CodeFencedOut},
		{"higher fence releases, lower fence captures after", OpRelease, 7, OpCapture, 5,
			AuthorizationReleased, CodeFencedOut},
		{"lower fence captures first, higher fence captures after", OpCapture, 5, OpCapture, 7,
			AuthorizationCaptured, CodeCaptureConflict},
		{"lower fence captures first, higher fence releases after", OpCapture, 5, OpRelease, 7,
			AuthorizationCaptured, CodeAlreadyCaptured},
		{"lower fence releases first, higher fence captures after", OpRelease, 5, OpCapture, 7,
			AuthorizationReleased, CodeAlreadyReleased},
	}

	for _, tc := range cases {
		state := AuthorizationActive
		highest := int64(0)
		moneyOps := 0

		first := baseRequest(state, tc.firstOp)
		first.FenceToken, first.HighestFenceSeen = tc.firstFence, highest
		out := ResolveOperation(first)
		if out.HTTPStatus != 200 {
			t.Fatalf("%s: the first resolution was refused: %+v", tc.name, out)
		}
		if out.MovesMoney {
			moneyOps++
		}
		state = out.Next
		if tc.firstFence > highest {
			highest = tc.firstFence
		}

		second := baseRequest(state, tc.secondOp)
		second.FenceToken, second.HighestFenceSeen = tc.secondFence, highest
		second = withDivergentPayload(second)
		out = ResolveOperation(second)
		if out.MovesMoney {
			moneyOps++
		}

		if state != tc.wantTerminal {
			t.Errorf("%s: terminal = %q, want %q", tc.name, state, tc.wantTerminal)
		}
		if out.Code != tc.wantSecondCode {
			t.Errorf("%s: loser answered %q, want %q", tc.name, out.Code, tc.wantSecondCode)
		}
		if out.HTTPStatus < 400 {
			t.Errorf("%s: the losing resolution was accepted (%d)", tc.name, out.HTTPStatus)
		}
		if out.Next != tc.wantTerminal {
			t.Errorf("%s: the losing resolution mutated state to %q", tc.name, out.Next)
		}
		if moneyOps > 1 {
			t.Errorf("%s: DOUBLE CHARGE — money moved %d times", tc.name, moneyOps)
		}
		if out.Alert != AlertPage {
			t.Errorf("%s: a money-divergent loser must page, got %q", tc.name, out.Alert)
		}
	}
}

func TestDelayedOperationsAfterTerminalSettlement(t *testing.T) {
	for _, terminal := range []AuthorizationState{
		AuthorizationCaptured, AuthorizationReleased, AuthorizationCancelled,
	} {
		r := baseRequest(terminal, OpStrand)
		r.FenceToken, r.HighestFenceSeen = 0, 0
		got := ResolveOperation(r)
		if got.Next != terminal {
			t.Errorf("delayed strand over %q moved to %q", terminal, got.Next)
		}
		if got.HTTPStatus != 409 {
			t.Errorf("delayed strand over %q = %d, want 409", terminal, got.HTTPStatus)
		}

		r = baseRequest(terminal, OpAuthorize)
		r.FenceToken, r.HighestFenceSeen = 0, 0
		got = ResolveOperation(r)
		if got.Next != terminal {
			t.Errorf("delayed authorize over %q moved to %q", terminal, got.Next)
		}
		if terminal == AuthorizationCancelled {
			if got.Code != CodeAuthorizationCancelled {
				t.Errorf("delayed authorize over a tombstone = %q, want %q",
					got.Code, CodeAuthorizationCancelled)
			}
		} else if got.HTTPStatus != 200 {
			t.Errorf("delayed equal authorize over %q = %d, want 200 stored", terminal, got.HTTPStatus)
		}

		r = withDivergentPayload(r)
		if got := ResolveOperation(r); got.HTTPStatus < 400 {
			t.Errorf("divergent delayed authorize over %q was accepted (%d)", terminal, got.HTTPStatus)
		}
	}
}

func TestCommitBeforeResponseCrash(t *testing.T) {
	for _, op := range []AuthorizationOp{OpCapture, OpRelease, OpCancel} {
		first := baseRequest(AuthorizationActive, op)
		first = withNoStoredPayload(first)
		committed := ResolveOperation(first)
		if committed.HTTPStatus != 200 {
			t.Fatalf("%s did not commit: %+v", op, committed)
		}
		moneyOps := 0
		if committed.MovesMoney {
			moneyOps++
		}

		retry := baseRequest(committed.Next, op)
		_ = payloadEqualFor(op)
		again := ResolveOperation(retry)
		if again.MovesMoney {
			moneyOps++
		}
		if again.HTTPStatus != 200 {
			t.Errorf("retry of a committed %s = %d %q, want 200 stored",
				op, again.HTTPStatus, again.Code)
		}
		if again.Next != committed.Next {
			t.Errorf("retry of %s changed state %q -> %q", op, committed.Next, again.Next)
		}
		if moneyOps > 1 {
			t.Errorf("retry of %s moved money twice", op)
		}
	}
}

func payloadEqualFor(AuthorizationOp) PayloadRelation { return PayloadEqual }

func TestAuthorizationIdempotencySpecs(t *testing.T) {
	specs := AuthorizationIdempotency()
	if len(specs) != len(AllAuthorizationOps()) {
		t.Fatalf("idempotency table covers %d ops, want %d", len(specs), len(AllAuthorizationOps()))
	}
	for _, s := range specs {
		if s.Key == "" {
			t.Errorf("op %q has no idempotency key", s.Op)
		}
		if s.EnforcedBy == "" {
			t.Errorf("op %q names no enforcing storage", s.Op)
		}
	}
	for _, s := range specs {
		if s.Op == OpCancel && len(s.SemanticCore) != 0 {
			t.Errorf("cancel should have an empty semantic core, got %v", s.SemanticCore)
		}
	}

	required := map[AuthorizationOp][]string{
		OpAuthorize: {"billing_subject_id", "max_amount", "currency", "pricing_version"},
		OpCapture: {
			"customer_charge", "rated_actual", "currency", "execution_id",
			"pricing_version", "settlement_policy_version", "loss_kind",
		},
		OpRelease: {
			"execution_id", "release_reason", "evidence_kind",
			"settlement_policy_version", "loss_kind",
		},
	}
	for op, want := range required {
		core := SemanticCoreFor(op)
		for _, f := range want {
			if !contains(core, f) {
				t.Errorf("%s's semantic core omits %q; a retry differing only in that field would be accepted as equal",
					op, f)
			}
		}
	}
}

func TestExclusionListAndSemanticCoresAreDisjoint(t *testing.T) {
	excluded := map[string]bool{}
	for _, f := range NonSemanticFields() {
		if f.Field == "" {
			t.Error("an exclusion-list entry with no field name excludes nothing")
		}
		if f.Reason == "" {
			t.Errorf("%s is excluded with no reason; an unexplained exclusion is the "+
				"oversight AZ-20d exists to make visible", f.Field)
		}
		if excluded[f.Field] {
			t.Errorf("%s appears twice on the exclusion list", f.Field)
		}
		excluded[f.Field] = true
	}

	cores := map[string]map[string]string{
		"resolution": resolutionFor(OpCapture).SemanticCore(),
		"authorize":  coreFor(OpAuthorize),
	}
	for name, core := range cores {
		for field := range core {
			if excluded[field] {
				t.Errorf("%s is in the %s semantic core AND on the exclusion list: one says it "+
					"changes the financial statement, the other says the protocol promises not "+
					"to notice it (AZ-20d)", field, name)
			}
		}
	}

	if !IsDeclaredNonSemantic("deadline_at") {
		t.Error("deadline_at is on neither a semantic core nor the exclusion list, which " +
			"AZ-20d says is indistinguishable from an oversight. It belongs on the " +
			"EXCLUSION list: AZ-23 makes its expiry non-financial and billing has no timer")
	}
	for name, core := range cores {
		if _, ok := core["deadline_at"]; ok {
			t.Errorf("deadline_at is in the %s semantic core; AZ-23 makes it informational, "+
				"so two authorizations differing only in deadline assert the same money", name)
		}
	}
}

func TestComparePayloadsIsDerived(t *testing.T) {
	core := SemanticCoreFor(OpCapture)
	stored := map[string]string{}
	for _, f := range core {
		stored[f] = "v:" + f
	}
	if len(stored) == 0 {
		t.Fatal("capture's semantic core is empty")
	}

	same := map[string]string{}
	for k, v := range stored {
		same[k] = v
	}
	if got := ComparePayloads(core, stored, same); got != PayloadEqual {
		t.Errorf("identical cores compared as %q, want %q", got, PayloadEqual)
	}

	for _, field := range []string{
		"customer_charge", "rated_actual", "currency", "execution_id",
		"pricing_version", "settlement_policy_version", "loss_kind",
	} {
		diff := map[string]string{}
		for k, v := range stored {
			diff[k] = v
		}
		diff[field] = "different"
		if got := ComparePayloads(core, stored, diff); got != PayloadDivergent {
			t.Errorf("a retry differing in %q compared as %q, want %q", field, got, PayloadDivergent)
		}
	}

	missing := map[string]string{}
	for k, v := range stored {
		if k == "currency" {
			continue
		}
		missing[k] = v
	}
	if got := ComparePayloads(core, stored, missing); got != PayloadDivergent {
		t.Errorf("a retry missing a core field compared as %q, want %q", got, PayloadDivergent)
	}

	if got := ComparePayloads(core, nil, stored); got != PayloadNA {
		t.Errorf("comparison with no stored payload = %q, want %q", got, PayloadNA)
	}

	extra := map[string]string{}
	for k, v := range stored {
		extra[k] = v
	}
	extra["op_id"] = "a-different-uuid"
	extra["received_at"] = "later"
	if got := ComparePayloads(core, stored, extra); got != PayloadEqual {
		t.Errorf("a retry differing only outside the core compared as %q, want %q", got, PayloadEqual)
	}

	if got := ComparePayloads(SemanticCoreFor(OpCancel), map[string]string{}, map[string]string{"x": "y"}); got != PayloadEqual {
		t.Errorf("cancel retry compared as %q, want %q", got, PayloadEqual)
	}
}
