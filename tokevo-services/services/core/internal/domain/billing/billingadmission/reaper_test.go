package billingadmission_test

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
)

func recoveryOpFor(op billingcontract.AuthorizationOp) (billingadmission.RecoveryOp, bool) {
	switch op {
	case billingcontract.OpCancel:
		return billingadmission.RecoveryCancel, true
	case billingcontract.OpStrand:
		return billingadmission.RecoveryStrand, true
	case billingcontract.OpCapture, billingcontract.OpRelease:
		return billingadmission.RecoveryFinalize, true
	default:
		return "", false
	}
}

func allowedRecoveriesByState(t *testing.T) map[billingcontract.AttemptState]map[billingadmission.RecoveryOp]bool {
	t.Helper()
	out := map[billingcontract.AttemptState]map[billingadmission.RecoveryOp]bool{}
	for _, cp := range billingcontract.CompensationLattice() {
		if cp.Recovered == billingcontract.AttemptAbsent {
			continue
		}
		if out[cp.Recovered] == nil {
			out[cp.Recovered] = map[billingadmission.RecoveryOp]bool{}
		}
		ops := cp.Compensations()
		if len(ops) == 0 {
			out[cp.Recovered][billingadmission.RecoveryNone] = true
			if !cp.Recovered.ProviderContactPossible() {
				out[cp.Recovered][billingadmission.RecoveryCancel] = true
			}
			continue
		}
		for _, op := range ops {
			mapped, ok := recoveryOpFor(op)
			require.True(t, ok, "crash point %s declares operation %q, which this test cannot "+
				"project onto a reaper action — the vocabulary has grown", cp.ID, op)
			out[cp.Recovered][mapped] = true
		}
	}
	return out
}

func TestRecoveryFor_MatchesTheContractLattice(t *testing.T) {
	allowed := allowedRecoveriesByState(t)
	require.NotEmpty(t, allowed, "the lattice must be non-empty or this test is vacuous")

	now := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute)
	future := now.Add(time.Minute)

	var checked int
	for _, cp := range billingcontract.CompensationLattice() {
		if cp.Recovered == billingcontract.AttemptAbsent {
			continue
		}
		for _, phase := range []struct {
			name  string
			stale *time.Time
		}{
			{"stale", &past},
			{"in-flight", &future},
		} {
			t.Run(cp.ID+"/"+phase.name, func(t *testing.T) {
				a := &billingattempt.Attempt{
					State:         cp.Recovered,
					AdmissionKind: billingcontract.AdmissionCreditAuthorized,
					ChargeEventID: uuidPtr(),
					StaleAfter:    phase.stale,
				}
				rec, err := billingadmission.RecoveryFor(a, now)
				require.NoError(t, err,
					"every reachable attempt state must have a defined recovery (AT-33)")
				require.NotEmpty(t, rec.Why,
					"the reason is recorded on the row for the next operator")

				permitted := allowed[cp.Recovered]
				if rec.Op == billingadmission.RecoveryNone {
					return
				}
				require.True(t, permitted[rec.Op],
					"crash point %s recovers at %s; the ADR sanctions %v for that state, so the "+
						"reaper must not do %q\n%s",
					cp.ID, cp.Recovered, sortedOps(permitted), rec.Op, cp.Note)
			})
		}
		checked++
	}
	require.GreaterOrEqual(t, checked, 15,
		"the lattice should cover every K-numbered crash point with a durable row; checked %d", checked)
}

func sortedOps(set map[billingadmission.RecoveryOp]bool) []string {
	out := make([]string, 0, len(set))
	for op := range set {
		out = append(out, string(op))
	}
	sort.Strings(out)
	return out
}

func TestRecoveryFor_CoversEveryContractState(t *testing.T) {
	now := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	stale := now.Add(-time.Hour)

	for _, st := range billingcontract.AllAttemptStates() {
		for _, deadline := range []*time.Time{nil, &stale} {
			a := &billingattempt.Attempt{State: st, StaleAfter: deadline}
			rec, err := billingadmission.RecoveryFor(a, now)
			require.NoError(t, err, "state %s has no defined recovery", st)
			require.NotEmpty(t, rec.Op)

			if st.ProviderContactPossible() && !st.IsTerminal() {
				require.NotEqual(t, billingadmission.RecoveryCancel, rec.Op,
					"%s is post-dispatch: cancelling would assert non-contact nobody established", st)
			}
			if st.IsTerminal() {
				require.Equal(t, billingadmission.RecoveryNone, rec.Op,
					"%s is terminal and immutable (AT-I1)", st)
			}
			if !st.ProviderContactPossible() && !st.IsTerminal() {
				require.NotEqual(t, billingadmission.RecoveryStrand, rec.Op,
					"%s is pre-dispatch: stranding would retain a hold that can be released", st)
			}
		}
	}
}

func TestRecoveryFor_LiveRequestsAreLeftAlone(t *testing.T) {
	now := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	future := now.Add(time.Minute)
	past := now.Add(-time.Minute)

	for _, st := range []billingcontract.AttemptState{
		billingcontract.AttemptDispatching,
		billingcontract.AttemptProviderAccepted,
	} {
		live, err := billingadmission.RecoveryFor(
			&billingattempt.Attempt{State: st, StaleAfter: &future}, now)
		require.NoError(t, err)
		require.NotEqual(t, billingadmission.RecoveryStrand, live.Op,
			"%s inside its deadline is a running request, not a crash", st)

		dead, err := billingadmission.RecoveryFor(
			&billingattempt.Attempt{State: st, StaleAfter: &past}, now)
		require.NoError(t, err)
		require.Equal(t, billingadmission.RecoveryStrand, dead.Op,
			"%s past its AT-9 deadline must be stranded so it carries an alarm", st)
		require.Equal(t, billingcontract.AttemptUncertain, dead.Target)
	}

	for _, deadline := range []*time.Time{&past, &future} {
		rec, err := billingadmission.RecoveryFor(
			&billingattempt.Attempt{State: billingcontract.AttemptSettling, StaleAfter: deadline}, now)
		require.NoError(t, err)
		require.Equal(t, billingadmission.RecoveryFinalize, rec.Op,
			"SETTLING recovers by fence takeover on either side of the deadline (AT-23a, K11)")
	}
}

func TestRecoveryFor_UnknownStateFailsClosed(t *testing.T) {
	_, err := billingadmission.RecoveryFor(
		&billingattempt.Attempt{State: "INVENTED"}, time.Now())
	require.Error(t, err)
	require.Contains(t, err.Error(), "AT-33")
}

func TestReaper_CompensatesThePreDispatchBacklog(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.repo.failApplyTo = billingcontract.AttemptAdmitted
	h.billing.cancelErr = errors.New("billing down")
	_, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.Len(t, h.repo.rows, 1)

	h.billing.cancelErr = nil
	h.clock.advance(time.Hour)

	reaper := newTestReaper(h)
	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, res.Cancelled)
	require.Zero(t, res.Failed)

	for _, row := range h.repo.rows {
		require.Equal(t, billingcontract.AttemptCancelled, row.State)
	}
	for _, st := range h.billing.state {
		require.Equal(t, billingcontract.AuthorizationCancelled, st)
	}
	require.Contains(t, h.limits.cancelled, "grp-1")
	require.Len(t, h.limits.cancelled, 2,
		"a retried compensation re-cancels the side that already succeeded; Cancel is idempotent")
}

func TestReaper_RespectsTheStoredBackoff(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.repo.failApplyTo = billingcontract.AttemptAdmitted
	h.billing.cancelErr = errors.New("billing down")
	_, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)

	h.billing.cancelErr = nil
	reaper := newTestReaper(h)

	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Zero(t, res.Cancelled)
	require.Zero(t, res.Failed)

	h.clock.advance(time.Hour)
	res, err = reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, res.Cancelled)
}

func TestReaper_StrandsStaleDispatchingAttempts(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))
	id := *dec.Attempt.ChargeEventID

	h.clock.advance(3 * time.Minute)

	reaper := newTestReaper(h)
	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, res.Stranded)
	require.Zero(t, res.Cancelled, "AT-8: a post-dispatch attempt is never cancelled")

	require.Equal(t, billingcontract.AttemptUncertain, h.repo.rows[dec.Attempt.ExecutionID].State)
	require.Equal(t, billingcontract.AuthorizationStranded, h.billing.stateOf(id),
		"the hold is retained; STRANDED is ACTIVE with an alarm attached (AZ-1)")
}

func TestReaper_LeavesALiveProviderAcceptedAlone(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.NoError(t, h.coord.Dispatch(context.Background(), dec, testPlan(),
		func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			return billingadmission.ProviderContact{ProviderKey: "anthropic", RequestID: ptr("r1")}, nil
		}))

	h.clock.advance(30 * time.Second)

	reaper := newTestReaper(h)
	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Zero(t, res.Stranded)
	require.Zero(t, res.Cancelled)
	require.Equal(t, billingcontract.AttemptProviderAccepted,
		h.repo.rows[dec.Attempt.ExecutionID].State, "the reaper must not move a live request")
}

func TestReaper_StrandsAStaleProviderAccepted(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.NoError(t, h.coord.Dispatch(context.Background(), dec, testPlan(),
		func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			return billingadmission.ProviderContact{ProviderKey: "anthropic", RequestID: ptr("r1")}, nil
		}))
	id := *dec.Attempt.ChargeEventID

	h.clock.advance(3 * time.Minute)

	reaper := newTestReaper(h)
	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, res.Stranded)
	require.Zero(t, res.Cancelled, "AT-8: post-dispatch is never cancelled")
	require.Equal(t, billingcontract.AttemptUncertain, h.repo.rows[dec.Attempt.ExecutionID].State)
	require.Equal(t, billingcontract.AuthorizationStranded, h.billing.stateOf(id))

	kids, err := h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)
	require.NoError(t, err)
	require.Len(t, kids, 1)
	require.Equal(t, "r1", *kids[0].ProviderRequestID)
}

func TestReaper_UncertainIsNotSweptAgain(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))
	require.NoError(t, h.coord.StrandAfterDispatch(context.Background(), dec.Attempt, "timeout"))

	h.clock.advance(time.Hour)
	reaper := newTestReaper(h)
	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Zero(t, res.Stranded)
	require.Zero(t, res.Cancelled)

	rec, err := billingadmission.RecoveryFor(
		&billingattempt.Attempt{State: billingcontract.AttemptUncertain}, h.clock.Now())
	require.NoError(t, err)
	require.Equal(t, billingadmission.RecoveryFinalize, rec.Op)
}

func TestReaper_ReportsTheUncertainBacklogEveryPass(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	reaper := newTestReaper(h)

	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Zero(t, res.Uncertain)

	for i := 0; i < 2; i++ {
		dec, admitErr := h.coord.Admit(context.Background(), h.admitRequest())
		require.NoError(t, admitErr)
		require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))
		require.NoError(t, h.coord.StrandAfterDispatch(context.Background(), dec.Attempt, "timeout"))
	}

	res, err = reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Zero(t, res.Stranded)
	require.Zero(t, res.Cancelled)
	require.Equal(t, int64(2), res.Uncertain,
		"the standing UNCERTAIN backlog must be reported on every pass (AT-11)")
}

func TestStrandAfterDispatch_RefusesATerminalAttempt(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	for _, state := range []billingcontract.AttemptState{
		billingcontract.AttemptSettled,
		billingcontract.AttemptCancelled,
	} {
		require.True(t, state.ProviderContactPossible(),
			"%s is past the dispatch boundary, so a contact check alone would admit it", state)

		a := &billingattempt.Attempt{
			ExecutionID:   uuid.New(),
			State:         state,
			AdmissionKind: billingcontract.AdmissionCreditAuthorized,
			ChargeEventID: uuidPtr(),
		}
		err := h.coord.StrandAfterDispatch(context.Background(), a, "late sweep")
		require.Error(t, err, "%s must be refused", state)
		require.Contains(t, err.Error(), "AT-I1")
		require.Empty(t, h.billing.state, "no Strand may be sent for a terminal attempt")
	}
}

func TestAbandonBeforeDispatch_RefusesATerminalAttempt(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	a := &billingattempt.Attempt{
		ExecutionID:   uuid.New(),
		State:         billingcontract.AttemptSettled,
		AdmissionKind: billingcontract.AdmissionCreditAuthorized,
		ChargeEventID: uuidPtr(),
	}
	err := h.coord.AbandonBeforeDispatch(context.Background(), a,
		billingadmission.LimitReservation{}, "late rejection")
	require.Error(t, err)
	require.Contains(t, err.Error(), "AT-I1")
	require.Empty(t, h.billing.state)
}

func TestReaper_ClaimBlocksTheDispatcherRace(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	chargeEventID := *dec.Attempt.ChargeEventID

	h.clock.advance(20 * time.Minute)

	reaper := newTestReaper(h)
	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, res.Cancelled)
	require.Equal(t, billingcontract.AuthorizationCancelled, h.billing.stateOf(chargeEventID))

	stale := *dec.Attempt
	stale.State = billingcontract.AttemptAdmitted
	staleDec := dec
	staleDec.Attempt = &stale

	called := false
	err = h.coord.Dispatch(context.Background(), staleDec, testPlan(),
		func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			called = true
			return billingadmission.ProviderContact{}, nil
		})
	require.Error(t, err)
	require.False(t, called,
		"the provider MUST NOT be called: its hold was already released, so it would be served "+
			"with nothing reserved behind it")
}

func TestReaper_DoesNotClaimALiveAdmission(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	chargeEventID := *dec.Attempt.ChargeEventID

	reaper := billingadmission.NewReaper(h.coord, 10, "test-reaper", time.Minute, 0)

	h.clock.advance(2 * time.Second)
	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Zero(t, res.Cancelled, "a live in-flight admission must not be compensated")
	require.Equal(t, billingcontract.AuthorizationActive, h.billing.stateOf(chargeEventID))

	require.NoError(t, h.coord.Dispatch(context.Background(), dec, testPlan(),
		func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			return billingadmission.ProviderContact{RequestID: ptr("req_1")}, nil
		}))
	require.Equal(t, billingcontract.AuthorizationActive, h.billing.stateOf(chargeEventID))

	h.clock.advance(20 * time.Minute)
	other, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	h.clock.advance(20 * time.Minute)
	res, err = reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, res.Cancelled)
	require.Equal(t, billingcontract.AuthorizationCancelled,
		h.billing.stateOf(*other.Attempt.ChargeEventID))
}

func TestReaperKeepsFifteenMinuteGenerationLive(t *testing.T) {
	h := newHarnessWithConfig(billingattempt.ModeEnforced, billingadmission.Config{
		MaxRequestDuration: time.Hour,
		ClockSkewAllowance: time.Minute,
		EvidenceWindow:     24 * time.Hour,
	})
	decision := h.admit(t)
	require.NoError(t, h.coord.MarkDispatching(context.Background(), decision.Attempt))
	reaper := billingadmission.NewReaper(h.coord, 10, "long-stream", time.Minute, 0)
	h.clock.advance(15 * time.Minute)
	result, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Zero(t, result.Cancelled)
	require.Equal(t, billingcontract.AttemptDispatching, h.repo.rows[decision.Attempt.ExecutionID].State)
	require.Equal(t, billingcontract.AuthorizationActive, h.billing.stateOf(*decision.Attempt.ChargeEventID))
	h.clock.advance(47 * time.Minute)
	_, err = reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, billingcontract.AttemptUncertain, h.repo.rows[decision.Attempt.ExecutionID].State)
}

func TestReaper_ExpiredClaimIsTakenOver(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.billing.cancelErr = errors.New("billing down")
	_, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	h.clock.advance(20 * time.Minute)

	first := billingadmission.NewReaper(h.coord, 10, "reaper-a", time.Minute, time.Nanosecond)
	res, err := first.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, res.Failed, "the cancel failed, so the compensation is still owed")
	for _, row := range h.repo.rows {
		require.True(t, row.CompensationClaimed(), "the claim survives a failed compensation")
		require.NotEqual(t, billingcontract.AttemptCancelled, row.State)
	}

	h.billing.cancelErr = nil
	h.clock.advance(5 * time.Minute)

	second := billingadmission.NewReaper(h.coord, 10, "reaper-b", time.Minute, time.Nanosecond)
	res, err = second.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, res.Cancelled, "an expired claim must be takeable, or the hold is stuck forever")
	for _, row := range h.repo.rows {
		require.Equal(t, billingcontract.AttemptCancelled, row.State)
	}
}

func TestReaper_RetriesAnUnacknowledgedStrand(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	chargeEventID := *dec.Attempt.ChargeEventID
	require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))

	h.billing.strandErr = errors.New("billing unreachable")
	require.NoError(t, h.coord.StrandAfterDispatch(context.Background(), dec.Attempt, "provider timeout"))

	row := h.repo.rows[dec.Attempt.ExecutionID]
	require.Equal(t, billingcontract.AttemptUncertain, row.State,
		"the local transition still happens: leaving it DISPATCHING would hide it")
	require.True(t, row.StrandPending, "but the obligation is RECORDED, not just logged")
	require.Equal(t, billingcontract.AuthorizationActive, h.billing.stateOf(chargeEventID),
		"billing still thinks this hold is ordinary ACTIVE — that is the gap")

	h.billing.strandErr = nil
	h.clock.advance(time.Minute)

	reaper := newTestReaper(h)
	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, res.StrandsRetried)
	require.Equal(t, billingcontract.AuthorizationStranded, h.billing.stateOf(chargeEventID),
		"the hold now carries the alarm AZ-1 requires")
	require.False(t, h.repo.rows[dec.Attempt.ExecutionID].StrandPending,
		"and the obligation is discharged, so it is not retried forever")
}

func TestReaper_StrandRetryKeepsTryingUntilAcknowledged(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))

	h.billing.strandErr = errors.New("still down")
	require.NoError(t, h.coord.StrandAfterDispatch(context.Background(), dec.Attempt, "timeout"))

	reaper := newTestReaper(h)
	for i := 0; i < 3; i++ {
		h.clock.advance(10 * time.Minute)
		res, sweepErr := reaper.Sweep(context.Background())
		require.NoError(t, sweepErr)
		require.Zero(t, res.StrandsRetried)
		require.GreaterOrEqual(t, res.Failed, 1)
		require.True(t, h.repo.rows[dec.Attempt.ExecutionID].StrandPending,
			"the obligation must survive a failed retry")
	}

	h.billing.strandErr = nil
	h.clock.advance(10 * time.Minute)
	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, res.StrandsRetried)
}

func TestReaper_OneWedgedAttemptDoesNotStopThePass(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.repo.failApplyTo = billingcontract.AttemptAdmitted
	h.billing.cancelErr = errors.New("billing down")
	for i := 0; i < 3; i++ {
		_, err := h.coord.Admit(context.Background(), h.admitRequest())
		require.NoError(t, err)
	}
	require.Len(t, h.repo.rows, 3)

	h.clock.advance(time.Hour)
	reaper := newTestReaper(h)
	res, err := reaper.Sweep(context.Background())
	require.NoError(t, err, "a per-attempt failure must not abort the pass")
	require.Equal(t, 3, res.Failed)
	require.Zero(t, res.Cancelled)

	for _, row := range h.repo.rows {
		require.NotEqual(t, billingcontract.AttemptCancelled, row.State)
		require.GreaterOrEqual(t, row.CompensationAttempts, 1)
	}
}

func uuidPtr() *uuid.UUID {
	v := seqIDs{}
	id := v.NewUUID()
	return &id
}
