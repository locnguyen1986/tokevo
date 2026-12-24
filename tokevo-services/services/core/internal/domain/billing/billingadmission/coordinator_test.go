package billingadmission_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingroute"
)

func billingRouteChat() billingroute.Classification {
	return billingroute.MustLookup("POST", "/v1/chat/completions")
}

func TestAdmit_DisabledModeTouchesNothing(t *testing.T) {
	h := newHarness(billingattempt.ModeDisabled)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed)
	require.True(t, dec.Bypassed, "DISABLED must be distinguishable from 'billing said yes'")
	require.Nil(t, dec.Attempt)
	require.Empty(t, h.log.all(), "DISABLED mode must write nothing and contact nobody, got %v", h.log.all())
}

func TestAdmit_ShadowNeverAuthorizes(t *testing.T) {
	h := newHarness(billingattempt.ModeShadow)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed)
	require.False(t, dec.Bypassed)
	require.NotNil(t, dec.Attempt)

	require.Equal(t, billingcontract.AdmissionShadow, dec.Attempt.AdmissionKind)
	require.Nil(t, dec.Attempt.ChargeEventID,
		"AT-3: charge_event_id is NULL unless CREDIT_AUTHORIZED")
	require.Nil(t, dec.Attempt.AuthorizedAmount,
		"a shadow attempt has no authorization, so it has no ceiling (AT-12)")
	require.Equal(t, billingcontract.AttemptAdmitted, dec.Attempt.State)

	for _, e := range h.log.all() {
		require.False(t, strings.HasPrefix(e, "billing:"),
			"a SHADOW admission must not reach the authorization endpoints (AT-22); log: %v", h.log.all())
	}
}

func TestAdmit_EnforcedHappyPath(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed)
	require.NotNil(t, dec.Attempt)

	a := dec.Attempt
	require.Equal(t, billingcontract.AdmissionCreditAuthorized, a.AdmissionKind)
	require.NotNil(t, a.ChargeEventID)
	require.Equal(t, billingcontract.AttemptAdmitted, a.State)
	require.Equal(t, billingattempt.ModeEnforced, a.BillingMode)
	require.Equal(t, int64(7), a.ActivationEpoch, "the activation epoch is frozen on the row (AT-2)")

	require.NotNil(t, a.AuthorizedAmount)
	require.True(t, a.AuthorizedAmount.Equal(decimal.RequireFromString("5.000000000000")),
		"the ceiling every settlement is validated against (AT-20) is frozen on the row; got %s",
		a.AuthorizedAmount)

	events := h.log.all()
	require.Equal(t, []string{
		"tx:begin",
		`limits:reserve "grp-1"`,
		"attempt:insert LIMIT_RESERVED",
		"tx:commit",
		"billing:authorize ->ACTIVE 200 authorized",
		"attempt:ADMITTED",
	}, events)
}

func TestAdmit_NoLimitPolicyIsBornCREATED(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.limits.group = ""

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed)
	require.Contains(t, h.log.all(), "attempt:insert CREATED")
	require.Nil(t, dec.Attempt.UsageLimitReservationGroupID)
}

func TestAdmit_RefusesAnUnusableGrant(t *testing.T) {
	for _, tc := range []struct {
		name       string
		granted    string
		currency   string
		wantDetail string
		why        string
	}{
		{
			name: "granted below the request", granted: "3.250000000000", currency: "USD",
			wantDetail: "partial authorization",
			why: "the ceiling no longer covers the route plan, so AT-28d caps the charge and " +
				"books the excess as platform loss on every such request",
		},
		{
			name: "granted above the request", granted: "7.000000000000", currency: "USD",
			wantDetail: "partial authorization",
			why: "more of the customer's credit is reserved than the request could consume, and " +
				"AT-36's exposure bound is inflated with it",
		},
		{
			name: "a zero ceiling", granted: "0", currency: "USD",
			wantDetail: "bounds nothing",
			why: "a zero ceiling can never lawfully capture, so whatever the provider costs " +
				"becomes platform loss (AZ-27, AT-28h). Numeric equality alone accepted it " +
				"whenever the request was zero too",
		},
		{
			name: "a negative ceiling", granted: "-1.000000000000", currency: "USD",
			wantDetail: "bounds nothing",
			why:        "a negative reservation is a sign error, not a credit",
		},
		{
			name: "a ceiling finer than the canonical scale", granted: "5.0000000000001", currency: "USD",
			wantDetail: "canonical scale",
			why: "numeric(24,12) on both sides cannot hold it, so core and billing would disagree " +
				"about the figure every settlement is validated against",
		},
		{
			name: "another currency", granted: "5.000000000000", currency: "EUR",
			wantDetail: "does not bound this request",
			why: "an amount without its own currency is not a money value: every comparison " +
				"against this ceiling would be arithmetic between two units",
		},
		{
			name: "no currency at all", granted: "5.000000000000", currency: "",
			wantDetail: "states no currency",
			why:        "a ceiling that cannot be checked cannot be relied on",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(billingattempt.ModeEnforced)
			h.billing.granted = decimal.RequireFromString(tc.granted)
			h.billing.currency = tc.currency

			dec, err := h.coord.Admit(context.Background(), h.admitRequest())
			require.NoError(t, err)
			require.False(t, dec.Proceed, "must not be dispatched against: %s", tc.why)
			require.Equal(t, 503, dec.Refusal.HTTPStatus,
				"a protocol violation is unavailability, not a statement about the balance (AZ-31)")
			require.Contains(t, dec.Refusal.Detail, tc.wantDetail, "why: %s", tc.why)

			for _, st := range h.billing.state {
				require.Equal(t, billingcontract.AuthorizationCancelled, st,
					"the hold obtained under an unusable ceiling must be released")
			}
			for _, row := range h.repo.rows {
				require.Equal(t, billingcontract.AttemptCancelled, row.State)
			}
		})
	}
}

func TestAdmit_RefusesACeilingThatIsNotAUsableBound(t *testing.T) {
	for _, tc := range []struct {
		name       string
		max        string
		wantDetail string
	}{
		{"zero bounds nothing", "0", "positive ceiling"},
		{"finer than the canonical scale", "5.0000000000001", "canonical scale"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(billingattempt.ModeEnforced)
			req := h.admitRequest()
			req.MaxAmount = decimal.RequireFromString(tc.max)

			dec, err := h.coord.Admit(context.Background(), req)
			require.NoError(t, err)
			require.False(t, dec.Proceed)
			require.Equal(t, billingadmission.CodeNotSafelyBillable, dec.Refusal.Code,
				"the request shape is what is wrong, which is AZ-27's 422, not a 503")
			require.Contains(t, dec.Refusal.Detail, tc.wantDetail)
			require.Empty(t, h.repo.rows, "refused before any row (AZ-27's ordering)")
			require.Empty(t, h.billing.state, "and before any hold")
		})
	}
}

func TestAdmit_UnboundableIsRefusedBeforeAnyHold(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	req := h.admitRequest()
	req.CostIsBoundable = false

	dec, err := h.coord.Admit(context.Background(), req)
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.NotNil(t, dec.Refusal)
	require.Equal(t, 422, dec.Refusal.HTTPStatus)
	require.Equal(t, billingadmission.CodeNotSafelyBillable, dec.Refusal.Code)
	require.Empty(t, h.log.all(),
		"a 422 must happen before the row, the reservation and any hold; got %v", h.log.all())
}

func TestAdmit_BillingUnavailableIs503AndCompensates(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.billing.authorizeErr = fmt.Errorf("dial billing: %w", billingadmission.ErrBillingUnavailable)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.NotNil(t, dec.Refusal)
	require.Equal(t, 503, dec.Refusal.HTTPStatus, "unavailability is 503, never 402 (AZ-31)")
	require.Equal(t, billingadmission.CodeBillingUnavailable, dec.Refusal.Code)
	require.True(t, dec.Refusal.RetryAfter, "a 503 carries Retry-After (AZ-31)")

	require.Contains(t, h.log.all(), `limits:cancel "grp-1"`)
	require.Contains(t, h.log.all(), "attempt:CANCELLED")
	require.Equal(t, []string{"grp-1"}, h.limits.cancelled)
}

func TestAdmit_LostAuthorizeResponseStillCancelsTheHold(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.billing.authorizeErr = billingadmission.ErrBillingUnavailable
	h.billing.landsAnyway = true

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)

	require.Len(t, h.billing.state, 1)
	for id, st := range h.billing.state {
		require.Equal(t, billingcontract.AuthorizationCancelled, st,
			"the hold for %s must be cancelled, not left holding credit", id)
	}
	require.Contains(t, h.log.all(), "attempt:CANCELLED")
}

func TestAdmit_RefusalPassesItsCodeThroughUnchanged(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.billing.refuse = &billingadmission.Refusal{
		HTTPStatus: 402,
		Code:       billingadmission.CodeInsufficientCredit,
		Detail:     "confirmed insufficient available credit",
	}

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, 402, dec.Refusal.HTTPStatus)
	require.Equal(t, billingadmission.CodeInsufficientCredit, dec.Refusal.Code)
	require.Contains(t, h.log.all(), "attempt:CANCELLED")
}

func TestAdmit_LimitRefusalLeavesNoAttemptRow(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.limits.refuse = errors.New("usage limit exceeded for org policy 3")

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Nil(t, dec.Refusal, "a limit refusal is not a billing refusal")
	require.True(t, dec.LimitExceeded())
	require.Error(t, dec.Limit.Err)

	require.Equal(t, []string{"tx:begin", "limits:refused", "tx:rollback"}, h.log.all())
	require.Empty(t, h.repo.rows)
	require.Empty(t, h.billing.state, "no hold may be requested for a request that was never admitted")
}

func TestAdmit_ActivationFailuresFailClosed(t *testing.T) {
	t.Run("unresolvable", func(t *testing.T) {
		h := newHarness(billingattempt.ModeEnforced)
		h.activation.err = errors.New("billing unreachable")

		dec, err := h.coord.Admit(context.Background(), h.admitRequest())
		require.NoError(t, err)
		require.False(t, dec.Proceed)
		require.False(t, dec.Bypassed, "an unresolvable state must NOT fall back to DISABLED")
		require.Equal(t, 503, dec.Refusal.HTTPStatus)
		require.Empty(t, h.log.all())
	})

	t.Run("expired cache entry", func(t *testing.T) {
		h := newHarness(billingattempt.ModeEnforced)
		h.activation.act.ValidUntil = h.clock.Now().Add(-time.Second)

		dec, err := h.coord.Admit(context.Background(), h.admitRequest())
		require.NoError(t, err)
		require.False(t, dec.Proceed)
		require.Equal(t, 503, dec.Refusal.HTTPStatus)
		require.Contains(t, dec.Refusal.Detail, "valid_until")
	})

	t.Run("no valid_until at all", func(t *testing.T) {
		h := newHarness(billingattempt.ModeShadow)
		h.activation.act.ValidUntil = time.Time{}

		dec, err := h.coord.Admit(context.Background(), h.admitRequest())
		require.NoError(t, err)
		require.False(t, dec.Proceed,
			"a cache entry with no authority-issued expiry is what lets a partitioned replica "+
				"treat stale SHADOW as authoritative after a cutover (r4-1)")
	})
}

func TestAdmit_PausedClosedGrantsNoNewPaidAdmission(t *testing.T) {
	h := newHarness(billingattempt.ModePausedClosed)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, 503, dec.Refusal.HTTPStatus)
	require.Contains(t, dec.Refusal.Detail, "PAUSED_CLOSED")
	require.Empty(t, h.repo.rows, "a refused admission writes no attempt")
}

func TestAdmit_FreeModelWithoutAStatusLeaseIs503(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	req := h.admitRequest()
	req.FreeModel = true

	dec, err := h.coord.Admit(context.Background(), req)
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, 503, dec.Refusal.HTTPStatus)
	require.Equal(t, billingadmission.CodeBillingUnavailable, dec.Refusal.Code)
	require.Empty(t, h.billing.state)
	require.Empty(t, h.repo.rows, "a refused free admission writes no attempt either")
}

func TestCompensationFailureLeavesTheAttemptNonTerminal(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.billing.refuse = &billingadmission.Refusal{
		HTTPStatus: 402, Code: billingadmission.CodeInsufficientCredit,
	}
	h.billing.cancelErr = errors.New("billing unreachable during compensation")

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, 402, dec.Refusal.HTTPStatus, "the client still gets its answer")

	require.Len(t, h.repo.rows, 1)
	for _, row := range h.repo.rows {
		require.NotEqual(t, billingcontract.AttemptCancelled, row.State,
			"CANCELLED must not be written while the hold may still be live")
		require.Equal(t, billingcontract.AttemptLimitReserved, row.State)
		require.Equal(t, 1, row.CompensationAttempts)
		require.NotNil(t, row.CompensationNextAt, "a failed compensation must be scheduled to retry")
		require.Contains(t, row.LastError, "cancel authorization")
	}
	require.NotContains(t, h.log.all(), "attempt:CANCELLED")
}

func TestCompensationFailureOnLimitsAlsoDefers(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.billing.refuse = &billingadmission.Refusal{HTTPStatus: 402, Code: billingadmission.CodeInsufficientCredit}
	h.limits.cancelErr = errors.New("db down")

	_, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	for _, row := range h.repo.rows {
		require.NotEqual(t, billingcontract.AttemptCancelled, row.State)
		require.Contains(t, row.LastError, "cancel usage-limit reservation")
	}
}

func TestAdmit_AdmittedWriteFailureCompensates(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.repo.failApplyTo = billingcontract.AttemptAdmitted

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed)
	require.Equal(t, 503, dec.Refusal.HTTPStatus)

	for _, st := range h.billing.state {
		require.Equal(t, billingcontract.AuthorizationCancelled, st,
			"the hold must not be orphaned when the ADMITTED write fails")
	}
}

func TestAdmit_OpeningTransactionFailureLeavesNothing(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	h.uow.failCommit = true

	_, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.Error(t, err, "an infrastructure failure is an error, not a refusal")
	require.Empty(t, h.billing.state)
}

func TestReorder_CancelArrivingBeforeAuthorize(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	ids := &seqIDs{}
	_ = ids.NewUUID()
	chargeEventID := ids.NewUUID()

	require.NoError(t, h.billing.Cancel(context.Background(), billingadmission.CancelRequest{
		ChargeEventID: chargeEventID,
		Reason:        "reaper compensating a previous attempt",
	}))
	require.Equal(t, billingcontract.AuthorizationCancelled, h.billing.stateOf(chargeEventID))

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.False(t, dec.Proceed, "AT-32 K13: core MUST NOT dispatch over a cancellation tombstone")
	require.Equal(t, 503, dec.Refusal.HTTPStatus)
	require.Equal(t, billingcontract.AuthorizationCancelled, h.billing.stateOf(chargeEventID),
		"the tombstone must survive: a fresh ACTIVE hold here would double-reserve credit")

	for _, row := range h.repo.rows {
		require.Equal(t, billingcontract.AttemptCancelled, row.State)
	}
}

func TestReorder_DuplicateAuthorizeIsIdempotent(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed)
	chargeEventID := *dec.Attempt.ChargeEventID

	res, err := h.billing.Authorize(context.Background(), billingadmission.AuthorizeRequest{
		ChargeEventID:    chargeEventID,
		BillingSubjectID: testSubject,
		MaxAmount:        decimal.RequireFromString("5"),
		Currency:         "USD",
		PricingVersion:   "pv-1",
	})
	require.NoError(t, err)
	require.True(t, res.Granted)
	require.Len(t, h.billing.state, 1, "a retry must not create a second authorization")
	require.Equal(t, billingcontract.AuthorizationActive, h.billing.stateOf(chargeEventID))
}

func TestReorder_StrandThenCancelIsRefused(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	id := *dec.Attempt.ChargeEventID

	require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))
	require.NoError(t, h.coord.StrandAfterDispatch(context.Background(), dec.Attempt, "provider timeout"))
	require.Equal(t, billingcontract.AuthorizationStranded, h.billing.stateOf(id))

	out, ok := billingcontract.TransitionAuthorization(
		billingcontract.AuthorizationStranded, billingcontract.OpCancel, billingcontract.PayloadNA)
	require.True(t, ok)
	require.Equal(t, 409, out.HTTPStatus)
	require.Equal(t, billingcontract.CodeStrandedNeedsResolution, out.Code)
	require.Equal(t, billingcontract.AuthorizationStranded, out.Next,
		"a refused Cancel must not mutate the state")
}

func TestDispatch_CommitsDispatchingBeforeTheProviderCall(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)

	err = h.coord.Dispatch(context.Background(), dec, testPlan(), func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
		h.log.add("provider:call")
		return billingadmission.ProviderContact{
			ProviderKey: "anthropic",
			RequestID:   ptr("req_abc"),
		}, nil
	})
	require.NoError(t, err)

	dispatching := h.log.indexOf("attempt:DISPATCHING")
	call := h.log.indexOf("provider:call")
	accepted := h.log.indexOf("attempt:PROVIDER_ACCEPTED")
	require.NotEqual(t, -1, dispatching)
	require.NotEqual(t, -1, call)
	require.Less(t, dispatching, call,
		"DISPATCHING must be committed BEFORE the outbound call (AT-7); log: %v", h.log.all())
	require.Less(t, call, accepted)

	require.NotNil(t, dec.Attempt.StaleAfter)
	require.Equal(t, h.clock.Now().Add(2*time.Minute+30*time.Second), *dec.Attempt.StaleAfter)
	require.NotNil(t, dec.Attempt.EvidenceWindowUntil)
	require.Equal(t, h.clock.Now().Add(time.Hour), *dec.Attempt.EvidenceWindowUntil)
}

func TestDispatch_CommitsTheProviderChildBeforeTheCall(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, _ := h.coord.Admit(context.Background(), h.admitRequest())

	var childAtCallTime []billingattempt.ProviderAttempt
	var keyAtCallTime billingadmission.ProviderRequestKey
	require.NoError(t, h.coord.Dispatch(context.Background(), dec, testPlan(),
		func(ctx context.Context, key billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			childAtCallTime, _ = h.repo.ListProviders(ctx, dec.Attempt.ExecutionID)
			keyAtCallTime = key
			h.log.add("provider:call")
			return billingadmission.ProviderContact{RequestID: ptr("req_1")}, nil
		}))

	require.Len(t, childAtCallTime, 1,
		"the child must be durable BEFORE the provider is called, or a crash here leaves the "+
			"finalizer an attempt it must resolve and no handle to query")
	require.Equal(t, billingattempt.ProviderDispatching, childAtCallTime[0].State)
	require.NotNil(t, childAtCallTime[0].RequestKey,
		"core mints the request key before the call, as AZ-6 does for charge_event_id")
	require.Equal(t, *childAtCallTime[0].RequestKey, keyAtCallTime.Key,
		"the key handed to the caller is the one committed, so a crash-retry presents the same "+
			"value and a provider honouring request idempotency cannot bill twice")
	require.False(t, childAtCallTime[0].Billable,
		"a DISPATCHING child has no evidence yet, so it cannot be billable (AT-39)")

	kids, err := h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)
	require.NoError(t, err)
	require.Len(t, kids, 1, "acceptance annotates the existing child; it does not append a second")
	require.Equal(t, billingattempt.ProviderAccepted, kids[0].State)
	require.Equal(t, "req_1", *kids[0].ProviderRequestID)
	require.Equal(t, "pv-1", kids[0].PricingVersion,
		"a child inherits the attempt's version when it declares none")
	require.Equal(t, billingcontract.EvidenceUnspecified, kids[0].EvidenceKind,
		"acceptance is not a usage report; claiming an evidence kind here would let a settlement "+
			"rest on a figure nobody has (AT-28l)")

	key2, err := h.coord.OpenProviderCall(context.Background(), dec.Attempt,
		billingadmission.ProviderPlan{ProviderKey: "openai", Fallback: true})
	require.NoError(t, err)
	require.Equal(t, 1, key2.ChildSeq)
	require.NoError(t, h.coord.MarkProviderAccepted(context.Background(), dec.Attempt, key2,
		billingadmission.ProviderContact{RequestID: ptr("req_2")}))

	kids, err = h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)
	require.NoError(t, err)
	require.Len(t, kids, 2)
	require.Equal(t, "openai", kids[1].ProviderKey)
	require.NotEqual(t, *kids[0].RequestKey, *kids[1].RequestKey,
		"each provider interaction gets its own key, or two would be one interaction recorded twice")
	require.Len(t, h.repo.rows, 1, "a fallback must not create a second attempt")
}

func TestDispatch_MarksAFailedChildRatherThanDeletingIt(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, _ := h.coord.Admit(context.Background(), h.admitRequest())

	callErr := errors.New("connection reset by peer")
	err := h.coord.Dispatch(context.Background(), dec, testPlan(),
		func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			return billingadmission.ProviderContact{}, callErr
		})
	require.ErrorIs(t, err, callErr)

	kids, listErr := h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)
	require.NoError(t, listErr)
	require.Len(t, kids, 1, "the child survives a failed call: it is evidence, not litter")
	require.Equal(t, billingattempt.ProviderFailed, kids[0].State)
	require.NotEmpty(t, kids[0].Outcome, "the reason is recorded")
}

func TestDispatch_OnlyTheCallerThatAppliedDispatchingCallsTheProvider(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, _ := h.coord.Admit(context.Background(), h.admitRequest())

	require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))

	stale := *dec.Attempt
	stale.State = billingcontract.AttemptAdmitted
	loserDec := dec
	loserDec.Attempt = &stale

	called := false
	err := h.coord.Dispatch(context.Background(), loserDec, testPlan(),
		func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			called = true
			return billingadmission.ProviderContact{}, nil
		})
	require.ErrorIs(t, err, billingadmission.ErrAlreadyDispatching)
	require.False(t, called,
		"the loser must not call the provider: one authorization would then cover two provider "+
			"interactions the customer is charged for once")

	require.Equal(t, billingcontract.AuthorizationActive,
		h.billing.stateOf(*dec.Attempt.ChargeEventID),
		"the winner's hold must survive the loser's refusal")
}

func TestDispatch_ARetryResumesTheCommittedRequestKey(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec := h.admit(t)

	first, err := h.coord.OpenProviderCall(context.Background(), dec.Attempt, testPlan())
	require.NoError(t, err)
	require.Equal(t, billingcontract.AttemptDispatching,
		h.repo.rows[dec.Attempt.ExecutionID].State)

	h.clock.advance(3 * time.Minute)

	var keyAtCallTime billingadmission.ProviderRequestKey
	require.NoError(t, h.coord.Dispatch(context.Background(), dec, testPlan(),
		func(_ context.Context, key billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			keyAtCallTime = key
			return billingadmission.ProviderContact{RequestID: ptr("req_1")}, nil
		}))

	require.Equal(t, first.Key, keyAtCallTime.Key,
		"a retry MUST present the key that was committed before the first call, or a provider "+
			"honouring request idempotency bills the generation twice")
	require.Equal(t, first.ChildSeq, keyAtCallTime.ChildSeq)

	kids, err := h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)
	require.NoError(t, err)
	require.Len(t, kids, 1,
		"and it must resume the existing child rather than record a second interaction, which a "+
			"settlement summing the children would double-count")
	require.Equal(t, billingattempt.ProviderAccepted, kids[0].State)
	require.Equal(t, first.Key, *kids[0].RequestKey)
}

func TestDispatch_TwoStaleRetriersRaceAndOnlyOneResumes(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec := h.admit(t)

	opened, err := h.coord.OpenProviderCall(context.Background(), dec.Attempt, testPlan())
	require.NoError(t, err)

	h.clock.advance(3 * time.Minute)

	const retriers = 2
	var barrier sync.WaitGroup
	barrier.Add(retriers)
	h.repo.beforeClaimProviderCall = func() {
		barrier.Done()
		barrier.Wait()
	}

	var (
		providerCalls atomic.Int64
		mu            sync.Mutex
		keys          []billingadmission.ProviderRequestKey
		errs          = make([]error, retriers)
		wg            sync.WaitGroup
	)
	for i := 0; i < retriers; i++ {
		own := *dec.Attempt
		ownDec := dec
		ownDec.Attempt = &own

		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = h.coord.Dispatch(context.Background(), ownDec, testPlan(),
				func(_ context.Context, key billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
					providerCalls.Add(1)
					mu.Lock()
					keys = append(keys, key)
					mu.Unlock()
					return billingadmission.ProviderContact{RequestID: ptr("req_1")}, nil
				})
		}(i)
	}
	wg.Wait()

	won, lost := 0, 0
	for _, err := range errs {
		if err == nil {
			won++
			continue
		}
		lost++
		require.ErrorIs(t, err, billingadmission.ErrProviderCallInFlight,
			"the loser must be told the call is not its to issue, and it must be able to tell "+
				"that from a write failure: got %v", err)
	}
	require.Equal(t, 1, won, "exactly one retrier may resume the call")
	require.Equal(t, 1, lost)

	require.Equal(t, int64(1), providerCalls.Load(),
		"THE ASSERTION THAT MATTERS: one interaction, one outbound call. Two would be two "+
			"generations at any provider without request idempotency, billed against one hold")
	require.Len(t, keys, 1)
	require.Equal(t, opened.Key, keys[0].Key,
		"and the winner presents the key committed before the FIRST call, so a provider that "+
			"honours request idempotency cannot bill the generation twice")

	require.Equal(t, billingcontract.AttemptProviderAccepted,
		h.repo.rows[dec.Attempt.ExecutionID].State,
		"a successful request must not be stranded by a duplicate retrier's failed annotation")

	kids, listErr := h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)
	require.NoError(t, listErr)
	require.Len(t, kids, 1, "still one interaction, one child")
	require.Equal(t, billingattempt.ProviderAccepted, kids[0].State)

	require.NotNil(t, kids[0].CallLeaseUntil)
	require.True(t, kids[0].CallLeaseUntil.After(h.clock.Now()),
		"the takeover must refresh the lease, or the call is immediately takeable again and "+
			"the exclusion means nothing")
	require.NotNil(t, kids[0].CallOwner)
}

func TestDispatch_ADuplicateWhileTheCallIsLiveIsRefused(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec := h.admit(t)

	first, err := h.coord.OpenProviderCall(context.Background(), dec.Attempt, testPlan())
	require.NoError(t, err)

	called := false
	err = h.coord.Dispatch(context.Background(), dec, testPlan(),
		func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			called = true
			return billingadmission.ProviderContact{}, nil
		})
	require.ErrorIs(t, err, billingadmission.ErrProviderCallInFlight)
	require.False(t, called, "only the caller that opened the call may issue it")

	kids, listErr := h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)
	require.NoError(t, listErr)
	require.Len(t, kids, 1, "no second identity may be minted for one interaction")
	require.Equal(t, first.Key, *kids[0].RequestKey)

	require.Equal(t, billingcontract.AuthorizationActive,
		h.billing.stateOf(*dec.Attempt.ChargeEventID))
}

func TestOpenProviderCall_RefusesEveryStateThatOwesNoProviderCall(t *testing.T) {
	for _, state := range []billingcontract.AttemptState{
		billingcontract.AttemptUncertain,
		billingcontract.AttemptSettling,
		billingcontract.AttemptSettled,
		billingcontract.AttemptCancelled,
		billingcontract.AttemptLimitReserved,
	} {
		t.Run(string(state), func(t *testing.T) {
			h := newHarness(billingattempt.ModeEnforced)
			dec := h.admit(t)
			h.repo.forceState(dec.Attempt.ExecutionID, state)

			stale := *dec.Attempt
			stale.State = billingcontract.AttemptAdmitted

			_, err := h.coord.OpenProviderCall(context.Background(), &stale, testPlan())
			require.ErrorIs(t, err, billingadmission.ErrProviderCallNotOpenable)
			require.Contains(t, err.Error(), string(state))

			kids, listErr := h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)
			require.NoError(t, listErr)
			require.Empty(t, kids, "no child may be recorded for a call that may not be made")
		})
	}
}

func TestOpenProviderCall_FallbackMustBeDeclaredAndEarned(t *testing.T) {
	ctx := context.Background()

	t.Run("a resolved interaction refuses an undeclared second call", func(t *testing.T) {
		h := newHarness(billingattempt.ModeEnforced)
		dec := h.admit(t)
		require.NoError(t, h.coord.Dispatch(ctx, dec, testPlan(),
			func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
				return billingadmission.ProviderContact{RequestID: ptr("req_1")}, nil
			}))

		_, err := h.coord.OpenProviderCall(ctx, dec.Attempt, testPlan())
		require.ErrorIs(t, err, billingadmission.ErrProviderCallResolved,
			"a further call needs a NEW key, so it must declare itself a fallback rather than "+
				"silently become one")
	})

	t.Run("a fallback while the call is in flight is refused", func(t *testing.T) {
		h := newHarness(billingattempt.ModeEnforced)
		dec := h.admit(t)
		_, err := h.coord.OpenProviderCall(ctx, dec.Attempt, testPlan())
		require.NoError(t, err)

		_, err = h.coord.OpenProviderCall(ctx, dec.Attempt,
			billingadmission.ProviderPlan{ProviderKey: "openai", Fallback: true})
		require.ErrorIs(t, err, billingadmission.ErrProviderCallInFlight,
			"a fallback SUCCEEDS a finished interaction; alongside an unfinished one it is a "+
				"second simultaneous call under one authorization")
	})

	t.Run("a fallback with nothing to fall back from is refused", func(t *testing.T) {
		h := newHarness(billingattempt.ModeEnforced)
		dec := h.admit(t)

		_, err := h.coord.OpenProviderCall(ctx, dec.Attempt,
			billingadmission.ProviderPlan{ProviderKey: "openai", Fallback: true})
		require.ErrorIs(t, err, billingadmission.ErrProviderCallNotOpenable)
		require.Equal(t, billingcontract.AttemptAdmitted,
			h.repo.rows[dec.Attempt.ExecutionID].State,
			"and it must not have moved the attempt: a fallback that skipped the DISPATCHING "+
				"transition would issue the call with no durable record that it was issued")
	})

	t.Run("a resume that names a different provider is refused", func(t *testing.T) {
		h := newHarness(billingattempt.ModeEnforced)
		dec := h.admit(t)
		first, err := h.coord.OpenProviderCall(ctx, dec.Attempt, testPlan())
		require.NoError(t, err)
		h.clock.advance(3 * time.Minute)

		_, err = h.coord.OpenProviderCall(ctx, dec.Attempt,
			billingadmission.ProviderPlan{ProviderKey: "openai"})
		require.ErrorIs(t, err, billingadmission.ErrProviderCallInFlight,
			"resuming would hand the caller a key committed for anthropic, and the annotation "+
				"afterwards would file openai's request id against anthropic's evidence")

		kids, listErr := h.repo.ListProviders(ctx, dec.Attempt.ExecutionID)
		require.NoError(t, listErr)
		require.Len(t, kids, 1)
		require.Equal(t, first.Key, *kids[0].RequestKey)
	})
}

func TestOpenProviderCall_ADispatchingAttemptWithNoChildBelongsToItsWinner(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec := h.admit(t)
	require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))

	stale := *dec.Attempt
	stale.State = billingcontract.AttemptAdmitted
	_, err := h.coord.OpenProviderCall(context.Background(), &stale, testPlan())
	require.ErrorIs(t, err, billingadmission.ErrAlreadyDispatching)

	kids, listErr := h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)
	require.NoError(t, listErr)
	require.Empty(t, kids)
}

func TestDispatch_ProviderFailureStrandsAndNeverCancels(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, _ := h.coord.Admit(context.Background(), h.admitRequest())
	id := *dec.Attempt.ChargeEventID

	callErr := errors.New("connection reset by peer")
	err := h.coord.Dispatch(context.Background(), dec, testPlan(),
		func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			return billingadmission.ProviderContact{}, callErr
		})
	require.ErrorIs(t, err, callErr, "the caller must see the provider's own error")

	require.Equal(t, billingcontract.AttemptUncertain, h.repo.rows[dec.Attempt.ExecutionID].State)
	require.Equal(t, billingcontract.AuthorizationStranded, h.billing.stateOf(id),
		"the hold is RETAINED: STRANDED is ACTIVE with an alarm attached (AZ-1)")
	for _, e := range h.log.all() {
		require.NotContains(t, e, "billing:cancel",
			"AT-8: there is no cancellation path past DISPATCHING; log: %v", h.log.all())
	}
}

func TestDispatch_MarkDispatchingFailureDoesNotCallTheProvider(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, _ := h.coord.Admit(context.Background(), h.admitRequest())
	h.repo.failApplyTo = billingcontract.AttemptDispatching

	called := false
	err := h.coord.Dispatch(context.Background(), dec, testPlan(),
		func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			called = true
			return billingadmission.ProviderContact{ProviderKey: "x"}, nil
		})
	require.Error(t, err)
	require.False(t, called, "the provider must not be contacted without a durable DISPATCHING record")
	require.Equal(t, billingcontract.AttemptCancelled, h.repo.rows[dec.Attempt.ExecutionID].State)
}

func TestAbandonBeforeDispatch_RefusesPastTheDispatchBoundary(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, _ := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))

	err := h.coord.AbandonBeforeDispatch(context.Background(), dec.Attempt, dec.Limit, "late policy rejection")
	require.Error(t, err)
	require.Contains(t, err.Error(), "AT-8")
	require.Equal(t, billingcontract.AttemptDispatching, h.repo.rows[dec.Attempt.ExecutionID].State)
}

func TestAbandonBeforeDispatch_CompensatesALocalRejection(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)
	dec, _ := h.coord.Admit(context.Background(), h.admitRequest())
	id := *dec.Attempt.ChargeEventID

	require.NoError(t, h.coord.AbandonBeforeDispatch(context.Background(), dec.Attempt, dec.Limit, "model deny-list"))
	require.Equal(t, billingcontract.AttemptCancelled, h.repo.rows[dec.Attempt.ExecutionID].State)
	require.Equal(t, billingcontract.AuthorizationCancelled, h.billing.stateOf(id))
	require.Equal(t, []string{"grp-1"}, h.limits.cancelled)
}

func TestCompensationRefusesToReleaseALiveHoldPastDispatch(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	require.True(t, dec.Proceed)
	chargeEventID := *dec.Attempt.ChargeEventID

	require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))
	require.Equal(t, billingcontract.AttemptDispatching, h.repo.rows[dec.Attempt.ExecutionID].State)
	require.Equal(t, billingcontract.AuthorizationActive, h.billing.stateOf(chargeEventID),
		"the hold is live, which is what makes a Cancel here actually release money")

	stale := *dec.Attempt
	stale.State = billingcontract.AttemptAdmitted

	err = h.coord.AbandonBeforeDispatch(context.Background(), &stale, dec.Limit, "late policy rejection")
	require.Error(t, err, "compensation must refuse an attempt that is durably past DISPATCHING")
	require.Contains(t, err.Error(), "AT-8")

	require.Equal(t, billingcontract.AuthorizationActive, h.billing.stateOf(chargeEventID),
		"the hold must still be ACTIVE: releasing it would give away a request the provider "+
			"may be serving right now, and the later settlement would land on a released "+
			"authorization (ADR-0001 §11 platform-loss page)")
	require.Equal(t, billingcontract.AttemptDispatching, h.repo.rows[dec.Attempt.ExecutionID].State,
		"and the row must be left for the staleness sweeper to strand")
	for _, e := range h.log.all() {
		require.NotContains(t, e, "billing:cancel",
			"no Cancel may be sent at all; log: %v", h.log.all())
	}
}

func TestCompensationRefusesToReleaseAStrandedHold(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	chargeEventID := *dec.Attempt.ChargeEventID

	callErr := errors.New("connection reset by peer")
	_ = h.coord.Dispatch(context.Background(), dec, testPlan(),
		func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
			return billingadmission.ProviderContact{}, callErr
		})
	require.Equal(t, billingcontract.AttemptUncertain, h.repo.rows[dec.Attempt.ExecutionID].State)
	require.Equal(t, billingcontract.AuthorizationStranded, h.billing.stateOf(chargeEventID))

	stale := *dec.Attempt
	stale.State = billingcontract.AttemptAdmitted
	err = h.coord.AbandonBeforeDispatch(context.Background(), &stale, dec.Limit, "retry loop")
	require.Error(t, err)

	require.Equal(t, billingcontract.AuthorizationStranded, h.billing.stateOf(chargeEventID),
		"the hold stays retained for a single evidence-based resolution (AT-34)")
	for _, e := range h.log.all() {
		require.NotContains(t, e, "billing:cancel",
			"core must not send a Cancel it knows is unlawful, even though the peer would refuse it")
	}
}

func TestCompensationNeverCancelsWithoutItsClaim(t *testing.T) {
	t.Run("a refusal on a row the predicate should have granted", func(t *testing.T) {
		h := newHarness(billingattempt.ModeEnforced)
		dec := h.admit(t)
		h.repo.claimOneOverride = func(row *billingattempt.Attempt) (*billingattempt.Attempt, bool, error) {
			return row, false, nil
		}

		err := h.coord.AbandonBeforeDispatch(context.Background(), dec.Attempt, dec.Limit, "policy rejection")
		require.Error(t, err)
		require.Contains(t, err.Error(), "without a claim")
		require.Equal(t, billingcontract.AuthorizationActive,
			h.billing.stateOf(*dec.Attempt.ChargeEventID),
			"no hold may be released without the claim that makes releasing it safe")
		require.Empty(t, h.limits.cancelled)
	})

	t.Run("no claim, no row and no error", func(t *testing.T) {
		h := newHarness(billingattempt.ModeEnforced)
		dec := h.admit(t)
		h.repo.claimOneOverride = func(*billingattempt.Attempt) (*billingattempt.Attempt, bool, error) {
			return nil, false, nil
		}

		err := h.coord.AbandonBeforeDispatch(context.Background(), dec.Attempt, dec.Limit, "policy rejection")
		require.Error(t, err, "an answer that says nothing is not a state to compensate from")
		require.Contains(t, err.Error(), "no state to decide from")
		require.Equal(t, billingcontract.AuthorizationActive,
			h.billing.stateOf(*dec.Attempt.ChargeEventID))
		require.NotEqual(t, billingcontract.AttemptCancelled,
			h.repo.rows[dec.Attempt.ExecutionID].State)
	})
}

func TestAbandonVersusDispatchRace(t *testing.T) {
	t.Run("the claim lands first: the dispatcher is refused", func(t *testing.T) {
		h := newHarness(billingattempt.ModeEnforced)
		dec := h.admit(t)
		chargeEventID := *dec.Attempt.ChargeEventID

		claimCommitted := make(chan struct{})
		dispatcherDone := make(chan struct{})
		var dispatchErr error
		providerCalled := false

		stale := *dec.Attempt
		stale.State = billingcontract.AttemptAdmitted
		staleDec := dec
		staleDec.Attempt = &stale

		h.billing.beforeCancel = func() {
			close(claimCommitted)
			<-dispatcherDone
		}

		go func() {
			defer close(dispatcherDone)
			<-claimCommitted
			dispatchErr = h.coord.Dispatch(context.Background(), staleDec, testPlan(),
				func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
					providerCalled = true
					return billingadmission.ProviderContact{}, nil
				})
		}()

		require.NoError(t, h.coord.AbandonBeforeDispatch(context.Background(),
			dec.Attempt, dec.Limit, "late policy rejection"))

		require.Error(t, dispatchErr)
		require.ErrorIs(t, dispatchErr, billingattempt.ErrStateConflict)
		require.Contains(t, dispatchErr.Error(), "claimed for compensation")
		require.False(t, providerCalled,
			"THE ASSERTION THAT MATTERS: the provider must not be served a request whose hold "+
				"this compensation has already decided to release")
		require.Equal(t, billingcontract.AuthorizationCancelled, h.billing.stateOf(chargeEventID))
		require.Equal(t, billingcontract.AttemptCancelled, h.repo.rows[dec.Attempt.ExecutionID].State)
	})

	t.Run("the dispatch lands first: the compensation is refused", func(t *testing.T) {
		h := newHarness(billingattempt.ModeEnforced)
		dec := h.admit(t)
		chargeEventID := *dec.Attempt.ChargeEventID

		dispatched := make(chan struct{})
		providerCalled := false
		var dispatchErr error

		stale := *dec.Attempt
		stale.State = billingcontract.AttemptAdmitted

		h.repo.beforeClaimOne = func() { <-dispatched }

		go func() {
			defer close(dispatched)
			dispatchErr = h.coord.Dispatch(context.Background(), dec, testPlan(),
				func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
					providerCalled = true
					return billingadmission.ProviderContact{RequestID: ptr("req_1")}, nil
				})
		}()

		err := h.coord.AbandonBeforeDispatch(context.Background(), &stale, dec.Limit, "late policy rejection")

		require.NoError(t, dispatchErr)
		require.True(t, providerCalled, "the dispatcher won, so the request was served")
		require.Error(t, err, "the compensation must be refused once the row has moved")
		require.Contains(t, err.Error(), "AT-8")

		require.Equal(t, billingcontract.AuthorizationActive, h.billing.stateOf(chargeEventID),
			"the hold must survive: releasing it would give away a request the provider served")
		for _, e := range h.log.all() {
			require.NotContains(t, e, "billing:cancel",
				"and no Cancel may be attempted at all; log: %v", h.log.all())
		}
	})
}

func TestCompensationIgnoresAStaleCopyOfATerminalAttempt(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	chargeEventID := *dec.Attempt.ChargeEventID

	require.NoError(t, h.coord.AbandonBeforeDispatch(context.Background(),
		dec.Attempt, dec.Limit, "policy rejection"))
	require.Equal(t, billingcontract.AttemptCancelled, h.repo.rows[dec.Attempt.ExecutionID].State)
	require.Equal(t, billingcontract.AuthorizationCancelled, h.billing.stateOf(chargeEventID))
	cancelledOnce := len(h.limits.cancelled)

	stale := *dec.Attempt
	stale.State = billingcontract.AttemptAdmitted
	err = h.coord.AbandonBeforeDispatch(context.Background(), &stale, dec.Limit, "again")
	require.NoError(t, err, "a terminal attempt owes nothing; this is a no-op, not a failure")
	require.Len(t, h.limits.cancelled, cancelledOnce,
		"no second reservation release for an already-compensated attempt")
}

func TestCompensationDefersWhenTheDurableStateCannotBeRead(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	dec, err := h.coord.Admit(context.Background(), h.admitRequest())
	require.NoError(t, err)
	chargeEventID := *dec.Attempt.ChargeEventID

	h.repo.failGet = errors.New("db down")
	err = h.coord.AbandonBeforeDispatch(context.Background(), dec.Attempt, dec.Limit, "policy rejection")
	require.Error(t, err)
	require.Contains(t, err.Error(), "durable state")

	require.Equal(t, billingcontract.AuthorizationActive, h.billing.stateOf(chargeEventID),
		"no Cancel may be issued on a guess")
	require.NotEqual(t, billingcontract.AttemptCancelled,
		h.repo.rows[dec.Attempt.ExecutionID].State,
		"and CANCELLED must not be written without knowing the hold was released")
}

func TestAdmit_RefusesToRunInsideATransaction(t *testing.T) {
	h := newHarness(billingattempt.ModeEnforced)

	var inner error
	require.NoError(t, h.uow.Within(context.Background(), func(txCtx context.Context) error {
		_, inner = h.coord.Admit(txCtx, h.admitRequest())
		return nil
	}))

	require.Error(t, inner)
	require.ErrorIs(t, inner, billingadmission.ErrAmbientTransaction,
		"the refusal must be recognisable mechanically, not by matching an error string")
	require.Contains(t, inner.Error(), "AT-31")
	require.Empty(t, h.repo.rows, "no attempt row may be written")
	require.Empty(t, h.billing.state,
		"and above all no authorization may be requested: an ACTIVE hold with no committed "+
			"attempt row is orphaned credit nothing can release")
}

func TestAmbientTransactionIsRefusedAtEveryExternalBoundary(t *testing.T) {
	admitted := func(t *testing.T) *harness {
		t.Helper()
		h := newHarness(billingattempt.ModeEnforced)
		h.admit(t)
		return h
	}

	for _, tc := range []struct {
		name string
		run  func(t *testing.T, h *harness, txCtx context.Context) error
		harn func(t *testing.T) *harness
	}{
		{
			name: "Admit",
			harn: func(*testing.T) *harness { return newHarness(billingattempt.ModeEnforced) },
			run: func(_ *testing.T, h *harness, txCtx context.Context) error {
				_, err := h.coord.Admit(txCtx, h.admitRequest())
				return err
			},
		},
		{
			name: "Dispatch",
			harn: admitted,
			run: func(t *testing.T, h *harness, txCtx context.Context) error {
				dec := h.decisionFor(t)
				return h.coord.Dispatch(txCtx, dec, testPlan(),
					func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
						t.Error("the provider must not be contacted from inside a caller's transaction")
						return billingadmission.ProviderContact{}, nil
					})
			},
		},
		{
			name: "Dispatch in DISABLED mode",
			harn: func(*testing.T) *harness { return newHarness(billingattempt.ModeDisabled) },
			run: func(t *testing.T, h *harness, txCtx context.Context) error {
				return h.coord.Dispatch(txCtx, billingadmission.Decision{Proceed: true, Bypassed: true},
					testPlan(),
					func(context.Context, billingadmission.ProviderRequestKey) (billingadmission.ProviderContact, error) {
						t.Error("even the bypass path must not call a provider inside a transaction")
						return billingadmission.ProviderContact{}, nil
					})
			},
		},
		{
			name: "OpenProviderCall",
			harn: admitted,
			run: func(t *testing.T, h *harness, txCtx context.Context) error {
				_, err := h.coord.OpenProviderCall(txCtx, h.decisionFor(t).Attempt, testPlan())
				return err
			},
		},
		{
			name: "AbandonBeforeDispatch",
			harn: admitted,
			run: func(t *testing.T, h *harness, txCtx context.Context) error {
				dec := h.decisionFor(t)
				return h.coord.AbandonBeforeDispatch(txCtx, dec.Attempt, dec.Limit, "policy rejection")
			},
		},
		{
			name: "StrandAfterDispatch",
			harn: func(t *testing.T) *harness {
				h := admitted(t)
				require.NoError(t, h.coord.MarkDispatching(context.Background(), h.decisionFor(t).Attempt))
				return h
			},
			run: func(t *testing.T, h *harness, txCtx context.Context) error {
				return h.coord.StrandAfterDispatch(txCtx, h.decisionFor(t).Attempt, "lost the response")
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := tc.harn(t)
			holdsBefore := len(h.billing.state)
			billingCallsBefore := len(h.log.all())

			var inner error
			require.NoError(t, h.uow.Within(context.Background(), func(txCtx context.Context) error {
				inner = tc.run(t, h, txCtx)
				return nil
			}))

			require.Error(t, inner)
			require.ErrorIs(t, inner, billingadmission.ErrAmbientTransaction)
			require.Contains(t, inner.Error(), "AT-31")
			require.Len(t, h.billing.state, holdsBefore,
				"no authorization state may change from inside a caller's transaction")
			for _, e := range h.log.all()[billingCallsBefore:] {
				require.NotContains(t, e, "billing:", "log: %v", h.log.all())
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }
