package billingadmission_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/limits/usagelimits"
)

func insufficientCredit() *billingadmission.Refusal {
	for _, r := range billingcontract.AdmissionRefusals() {
		if r.Code == billingadmission.CodeInsufficientCredit {
			return &billingadmission.Refusal{
				HTTPStatus: r.HTTPStatus, Code: r.Code, RetryAfter: r.RetryAfter,
				Detail: "available credit cannot cover the requested ceiling",
			}
		}
	}
	panic("the ADR-0001 §9 table has no insufficient_credit row")
}

func okLease(h *harness, epoch int64) billingadmission.StatusLease {
	now := h.clock.Now()
	return billingadmission.StatusLease{
		StatusLease: billingcontract.StatusLease{
			LeaseID:          "lease_1",
			BillingSubjectID: testSubject,
			Status:           billingcontract.SubjectStatusOK,
			FreezeEpoch:      epoch,
			IssuedAtUnix:     now.Unix(),
			NotAfterUnix:     now.Add(30 * time.Second).Unix(),
		},
		ObservedAt:           now,
		ActivationValidUntil: now.Add(30 * time.Second),
	}
}

func freeRequest(h *harness) billingadmission.AdmitRequest {
	req := h.admitRequest()
	req.FreeModel = true
	req.MaxAmount = decimal.Zero
	return req
}

func TestFreeModel_AdmittedOnAValidLease(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.status.lease = okLease(h, 4)

	dec, err := h.coord.Admit(context.Background(), freeRequest(h))
	require.NoError(t, err)
	require.True(t, dec.Proceed)
	require.NotNil(t, dec.Attempt)
	require.Equal(t, billingcontract.AdmissionFreeStatusApproved, dec.Attempt.AdmissionKind)
	require.Nil(t, dec.Attempt.ChargeEventID,
		"AT-3: a FREE attempt carries no charge event id — it must never be debitable")
	require.Nil(t, dec.Attempt.AuthorizedAmount,
		"AT-12: there is no ceiling to freeze on a free admission")
	require.Empty(t, h.billing.state, "no authorization is requested for a free model")
	require.NotEqual(t, uuid.Nil, dec.ExecutionID)
}

func TestFreeModel_FrozenGetsTheFreezeResponse(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	lease := okLease(h, 4)
	lease.Status = billingcontract.SubjectStatusFrozen
	h.status.lease = lease

	dec, err := h.coord.Admit(context.Background(), freeRequest(h))
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, billingadmission.CodeBillingFrozen, dec.Refusal.Code)
	require.Equal(t, 403, dec.Refusal.HTTPStatus)
	require.False(t, dec.Refusal.RetryAfter, "a freeze is not resolved by retrying")
	require.Empty(t, h.repo.rows)
}

func TestFreeModel_InDebtGets402(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	lease := okLease(h, 4)
	lease.Status = billingcontract.SubjectStatusInDebt
	h.status.lease = lease

	dec, err := h.coord.Admit(context.Background(), freeRequest(h))
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, billingadmission.CodeInsufficientCredit, dec.Refusal.Code)
	require.Equal(t, 402, dec.Refusal.HTTPStatus)
}

func TestFreeModel_UnknownOrExpiredStatusIs503(t *testing.T) {
	for name, mutate := range map[string]func(*harness){
		"no status source configured": func(h *harness) {},
		"the source could not answer": func(h *harness) {
			h.status.err = errors.New("connection reset")
		},
		"status UNKNOWN": func(h *harness) {
			l := okLease(h, 4)
			l.Status = billingcontract.SubjectStatusUnknown
			h.status.lease = l
		},
		"the lease is past its not_after": func(h *harness) {
			l := okLease(h, 4)
			l.NotAfterUnix = h.clock.Now().Add(-time.Second).Unix()
			h.status.lease = l
		},
		"the lease outlives the AZ-35 bound": func(h *harness) {
			l := okLease(h, 4)
			l.NotAfterUnix = h.clock.Now().Add(24 * time.Hour).Unix()
			h.status.lease = l
		},
		"the lease carries no AZ-35 bound at all": func(h *harness) {
			l := okLease(h, 4)
			l.ActivationValidUntil = time.Time{}
			h.status.lease = l
		},
	} {
		h := newHarness(billingattempt.ModeEnforced)
		mutate(h)

		dec, err := h.coord.Admit(context.Background(), freeRequest(h))
		require.NoErrorf(t, err, "%s", name)
		require.Falsef(t, dec.Proceed, "%s", name)
		require.Equalf(t, billingadmission.CodeBillingUnavailable, dec.Refusal.Code, "%s", name)
		require.Equalf(t, 503, dec.Refusal.HTTPStatus, "%s", name)
		require.Truef(t, dec.Refusal.RetryAfter, "%s: 503 carries Retry-After (AZ-30)", name)
		require.Emptyf(t, h.repo.rows, "%s: a refused admission writes no attempt", name)
	}
}

func TestFreeModel_AStaleFreezeEpochIsRefusedForever(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	ctx := context.Background()

	h.status.lease = okLease(h, 7)
	dec, err := h.coord.Admit(ctx, freeRequest(h))
	require.NoError(t, err)
	require.True(t, dec.Proceed)

	h.status.lease = okLease(h, 6)
	dec, err = h.coord.Admit(ctx, freeRequest(h))
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, 503, dec.Refusal.HTTPStatus)

	h.status.lease = okLease(h, 7)
	dec, err = h.coord.Admit(ctx, freeRequest(h))
	require.NoError(t, err)
	require.True(t, dec.Proceed)
}

func TestShadow_AllowsBothColumnsAndWritesAnObservationAttempt(t *testing.T) {
	for name, req := range map[string]func(*harness) billingadmission.AdmitRequest{
		"paid model": (*harness).admitRequest,
		"free model": freeRequest,
	} {
		h := newHarness(billingattempt.ModeShadow)
		dec, err := h.coord.Admit(context.Background(), req(h))
		require.NoErrorf(t, err, "%s", name)
		require.Truef(t, dec.Proceed, "%s", name)
		require.False(t, dec.Bypassed, "%s: SHADOW writes a row; it is not a bypass", name)
		require.NotNilf(t, dec.Attempt, "%s", name)
		require.Equalf(t, billingcontract.AdmissionShadow, dec.Attempt.AdmissionKind, "%s", name)
		require.Nilf(t, dec.Attempt.ChargeEventID,
			"%s: AT-3/AT-I10 — a shadow attempt must carry no money key", name)
		require.Emptyf(t, h.billing.state, "%s: SHADOW contacts no billing peer", name)
		require.Zerof(t, h.status.calls, "%s: SHADOW asks for no status lease", name)
		require.Equalf(t, dec.Attempt.ExecutionID, dec.ExecutionID, "%s", name)
	}
}

func TestDisabled_BypassesButStillMintsTheExecutionID(t *testing.T) {
	h := newHarness(billingattempt.ModeDisabled)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed)
	require.True(t, dec.Bypassed)
	require.Nil(t, dec.Attempt, "DISABLED writes no attempt row")
	require.Empty(t, h.repo.rows)
	require.NotEqual(t, uuid.Nil, dec.ExecutionID,
		"the single minter runs in both modes; the index drop depends on it")
	require.NotNil(t, dec.UsageExecutionID())
}

func TestBreaker_TrippedTripleRefusesAdmissionBeforeAnyRowOrHold(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	req := h.admitRequest()
	h.breaker.trip(billingadmission.BreakerKey{
		Producer:       string(req.Classification.Producer),
		Provider:       req.ProviderKey,
		PricingVersion: req.PricingVersion,
	})

	dec, err := h.coord.Admit(context.Background(), req)
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, billingadmission.CodeBillingUnavailable, dec.Refusal.Code)
	require.Equal(t, 503, dec.Refusal.HTTPStatus)
	require.True(t, dec.Refusal.RetryAfter)
	require.Contains(t, dec.Refusal.Detail, "circuit breaker")
	require.Empty(t, h.repo.rows, "no attempt row")
	require.Empty(t, h.billing.state, "no hold")
}

func TestBreaker_ADifferentPricingVersionIsUnaffected(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	req := h.admitRequest()
	h.breaker.trip(billingadmission.BreakerKey{
		Producer:       string(req.Classification.Producer),
		Provider:       req.ProviderKey,
		PricingVersion: "pv-old",
	})

	dec, err := h.coord.Admit(context.Background(), req)
	require.NoError(t, err)
	require.True(t, dec.Proceed, "pv-1 is a different triple")
}

func TestBreaker_ACreditAdmissionMustNameItsProvider(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	req := h.admitRequest()
	req.ProviderKey = ""

	dec, err := h.coord.Admit(context.Background(), req)
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, 503, dec.Refusal.HTTPStatus)
	require.Contains(t, dec.Refusal.Detail, "provider")
}

func TestExposure_InFlightCountCapRefusesWith503AndNoRow(t *testing.T) {
	h := newHarnessWithConfig(billingattempt.ModeEnforced, billingadmission.Config{
		MaxRequestDuration:    2 * time.Minute,
		ClockSkewAllowance:    30 * time.Second,
		EvidenceWindow:        time.Hour,
		MaxInFlightPerSubject: 3,
	})
	h.exposure.snap = billingadmission.Exposure{Count: 3, Authorized: decimal.RequireFromString("1")}

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, 503, dec.Refusal.HTTPStatus)
	require.True(t, dec.Refusal.RetryAfter)
	require.Contains(t, dec.Refusal.Detail, "in-flight cap")
	require.Empty(t, h.repo.rows)
	require.Empty(t, h.billing.state)

	h.exposure.snap.Count = 2
	dec, err = h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed)
}

func TestExposure_AmountCapCountsTheRequestToo(t *testing.T) {
	h := newHarnessWithConfig(billingattempt.ModeEnforced, billingadmission.Config{
		MaxRequestDuration:    2 * time.Minute,
		ClockSkewAllowance:    30 * time.Second,
		EvidenceWindow:        time.Hour,
		MaxExposurePerSubject: decimal.RequireFromString("10"),
	})
	h.exposure.snap = billingadmission.Exposure{Count: 2, Authorized: decimal.RequireFromString("6")}

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, 503, dec.Refusal.HTTPStatus)
	require.Contains(t, dec.Refusal.Detail, "exposure")

	h.exposure.snap.Authorized = decimal.RequireFromString("4")
	dec, err = h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed)
}

func TestExposure_AnUnreadableExposureFailsClosedWhenACapIsConfigured(t *testing.T) {
	h := newHarnessWithConfig(billingattempt.ModeEnforced, billingadmission.Config{
		MaxRequestDuration:    2 * time.Minute,
		ClockSkewAllowance:    30 * time.Second,
		EvidenceWindow:        time.Hour,
		MaxInFlightPerSubject: 1,
	})
	h.exposure.err = errors.New("statement timeout")

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed, "a configured cap that cannot be evaluated must refuse")
	require.Equal(t, 503, dec.Refusal.HTTPStatus)
	require.True(t, dec.Refusal.RetryAfter)
	require.Empty(t, h.repo.rows)
	require.Empty(t, h.billing.state)

	noCaps := newHarness(billingattempt.ModeEnforced)
	noCaps.exposure.err = errors.New("statement timeout")
	dec, err = noCaps.coord.Admit(context.Background(), noCaps.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed)
}

func TestBreaker_AnUnreadableBreakerFailsClosed(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.breaker.err = errors.New("connection reset")

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, 503, dec.Refusal.HTTPStatus)
	require.Contains(t, dec.Refusal.Detail, "could not be established")
	require.Empty(t, h.repo.rows, "refused before any row")
	require.Empty(t, h.billing.state, "and before any hold")
}

func TestUnboundableAndZeroCeilingsAreRefused422(t *testing.T) {
	for name, mutate := range map[string]func(*billingadmission.AdmitRequest){
		"the request shape cannot be bounded": func(r *billingadmission.AdmitRequest) {
			r.CostIsBoundable = false
		},
		"a zero ceiling bounds nothing": func(r *billingadmission.AdmitRequest) {
			r.MaxAmount = decimal.Zero
		},
		"more precision than the wire carries": func(r *billingadmission.AdmitRequest) {
			r.MaxAmount = decimal.RequireFromString("0.0000000000001")
		},
	} {
		h := newHarness(billingattempt.ModeEnforced)
		req := h.admitRequest()
		mutate(&req)

		dec, err := h.coord.Admit(context.Background(), req)
		require.NoErrorf(t, err, "%s", name)
		require.Falsef(t, dec.Proceed, "%s", name)
		require.Equalf(t, billingcontract.CodeNotSafelyBillable, dec.Refusal.Code, "%s", name)
		require.Equalf(t, 422, dec.Refusal.HTTPStatus, "%s", name)
		require.Falsef(t, dec.Refusal.RetryAfter, "%s: a 422 is not retryable", name)
		require.Emptyf(t, h.repo.rows, "%s", name)
		require.Emptyf(t, h.billing.state, "%s", name)
	}
}

func TestCompensation_ARefusedAuthorizeCancelsAndLeavesNoLiveState(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.billing.refuse = insufficientCredit()

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, billingadmission.CodeInsufficientCredit, dec.Refusal.Code,
		"the peer's differentiated code must reach the client unchanged")
	require.Equal(t, 402, dec.Refusal.HTTPStatus)

	require.Len(t, h.repo.rows, 1)
	for _, row := range h.repo.rows {
		require.Equal(t, billingcontract.AttemptCancelled, row.State,
			"CANCELLED asserts 'compensated', and both compensations succeeded")
	}
	require.Equal(t, []string{"grp-1"}, h.limits.cancelled,
		"the reservation is released too")
}

func TestCompensation_ABillingCancelFailureLeavesTheAttemptNonTerminal(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.billing.refuse = insufficientCredit()
	h.billing.cancelErr = errors.New("billing unreachable")

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)

	require.Len(t, h.repo.rows, 1)
	for _, row := range h.repo.rows {
		require.NotEqual(t, billingcontract.AttemptCancelled, row.State,
			"a failed Cancel must NOT be recorded as compensated")
		require.True(t, billingattempt.IsBornState(row.State),
			"the row keeps its pre-admission state for the reaper (AT-33)")
		require.NotEmpty(t, row.LastError, "the reason travels with the row")
		require.NotNil(t, row.CompensationNextAt, "and so does the backoff")
	}
}

func TestCompensation_AFailedLimitReservationWritesNoRowAndNoHold(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.limits.refuse = &usagelimits.LimitExceededError{Result: &usagelimits.CheckResult{Allowed: false}}

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.True(t, dec.LimitExceeded(),
		"a usage-limit breach is reported as the existing typed 429, not a billing refusal")
	require.Nil(t, dec.Refusal, "it is NOT a billing refusal")
	require.Empty(t, h.repo.rows, "AT-6: the transaction rolled back")
	require.Empty(t, h.billing.state,
		"no Authorize was sent, and no Cancel either — there is nothing to compensate")
}

func TestReorder_AuthorizeArrivingAfterItsOwnCancelIsRefused503(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	ctx := context.Background()

	chargeEvent := uuid.New()
	require.NoError(t, h.billing.Cancel(ctx, billingadmission.CancelRequest{
		ChargeEventID:   chargeEvent,
		Reason:          "speculative compensation of crash point K2",
		NonContactProof: "attempt never left CREATED",
	}))

	res, err := h.billing.Authorize(ctx, billingadmission.AuthorizeRequest{
		ChargeEventID:    chargeEvent,
		BillingSubjectID: testSubject,
		MaxAmount:        decimal.RequireFromString("5.000000000000"),
		Currency:         "USD",
		PricingVersion:   "pv-1",
	})
	require.NoError(t, err, "a refusal is a decision, not a transport failure")
	require.False(t, res.Granted, "AZ-8: authorize never resurrects a tombstone")
	require.NotNil(t, res.Refusal)
	require.Equal(t, billingadmission.CodeBillingUnavailable, res.Refusal.Code,
		"AZ-31: a tombstone is not a 402")
	require.Equal(t, 503, res.Refusal.HTTPStatus)
}

func TestReorder_CancelIsIdempotentAndTotal(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	ctx := context.Background()
	chargeEvent := uuid.New()

	cancel := billingadmission.CancelRequest{
		ChargeEventID:   chargeEvent,
		Reason:          "compensation",
		NonContactProof: "attempt never left CREATED",
	}
	require.NoError(t, h.billing.Cancel(ctx, cancel))
	require.NoError(t, h.billing.Cancel(ctx, cancel))
	require.NoError(t, h.billing.Cancel(ctx, cancel))
}

func TestFreeModel_AMalformedLeaseStillRecordsAFreeze(t *testing.T) {
	for name, breakIt := range map[string]func(*harness, *billingadmission.StatusLease){
		"the lease carries no AZ-35 bound at all": func(h *harness, l *billingadmission.StatusLease) {
			l.ActivationValidUntil = time.Time{}
		},
		"the lease outlives its activation entry": func(h *harness, l *billingadmission.StatusLease) {
			l.NotAfterUnix = h.clock.Now().Add(24 * time.Hour).Unix()
		},
		"the lease outlives the configured lifetime bound": func(h *harness, l *billingadmission.StatusLease) {
			l.ActivationValidUntil = h.clock.Now().Add(24 * time.Hour)
			l.NotAfterUnix = h.clock.Now().Add(23 * time.Hour).Unix()
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(billingattempt.ModeEnforced)

			h.status.lease = okLease(h, 4)
			dec, err := h.coord.Admit(context.Background(), freeRequest(h))
			require.NoError(t, err)
			require.True(t, dec.Proceed, "a well-formed OK lease admits a free model")

			h.clock.advance(time.Second)
			l := okLease(h, 4)
			l.Status = billingcontract.SubjectStatusFrozen
			breakIt(h, &l)
			h.status.lease = l

			dec, err = h.coord.Admit(context.Background(), freeRequest(h))
			require.NoError(t, err)
			require.False(t, dec.Proceed, "a lease that fails AZ-35 cannot admit")

			h.activation.act.Mode = billingattempt.ModePausedClosed
			h.status.err = errors.New("connection reset")
			h.status.lease = billingadmission.StatusLease{}

			dec, err = h.coord.Admit(context.Background(), freeRequest(h))
			require.NoError(t, err)
			require.False(t, dec.Proceed,
				"PAUSED_CLOSED must refuse a subject whose last observed status was FROZEN, "+
					"even though the lease carrying that freeze was structurally invalid")
		})
	}
}

func TestFreeModel_AMalformedLeaseDoesNotRefreshAnOK(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	frozen := okLease(h, 4)
	frozen.Status = billingcontract.SubjectStatusFrozen
	h.status.lease = frozen
	dec, err := h.coord.Admit(context.Background(), freeRequest(h))
	require.NoError(t, err)
	require.False(t, dec.Proceed)

	h.clock.advance(time.Second)
	stale := okLease(h, 4)
	stale.ActivationValidUntil = time.Time{}
	h.status.lease = stale
	dec, err = h.coord.Admit(context.Background(), freeRequest(h))
	require.NoError(t, err)
	require.False(t, dec.Proceed)

	h.activation.act.Mode = billingattempt.ModePausedClosed
	h.status.err = errors.New("connection reset")
	h.status.lease = billingadmission.StatusLease{}

	dec, err = h.coord.Admit(context.Background(), freeRequest(h))
	require.NoError(t, err)
	require.False(t, dec.Proceed,
		"an OK core could not validate must not overwrite a freeze it could")
}
