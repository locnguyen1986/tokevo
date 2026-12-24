package creditgate_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"errors"
	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingceiling"
	"tokevo/core/internal/domain/billing/billingroute"
	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/usage/analytics/pricing"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/billing"
)

func TestRow_EnforcedAuthorizationGranted(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	contacted := false
	r.mount("/chat", chatRequest(paidModel), &contacted)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	require.True(t, contacted)
	require.Equal(t, 1, r.peer.authorizes)
	require.Zero(t, r.peer.cancels)

	rows := r.attempts.all()
	require.Len(t, rows, 1)
	require.Equal(t, billingcontract.AdmissionCreditAuthorized, rows[0].AdmissionKind)
	require.NotNil(t, rows[0].ChargeEventID)
	require.NotNil(t, rows[0].AuthorizedAmount)
	require.Equal(t, "0.064440000000", rows[0].AuthorizedAmount.StringFixed(12))
	require.Equal(t, billingattempt.ModeEnforced, rows[0].BillingMode)
	require.Equal(t, int64(7), rows[0].ActivationEpoch, "AT-2: the epoch is frozen on the row")
}

func TestRow_EnforcedInsufficientCreditIs402WithTheTopUpPointer(t *testing.T) {
	peer := newPeer()
	peer.refuseStatus = http.StatusPaymentRequired
	peer.refuseCode = billingadmission.CodeInsufficientCredit
	r := buildRig(t, peer, billing.CeilingAuthority)
	contacted := false
	r.mount("/chat", chatRequest(paidModel), &contacted)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusPaymentRequired, rec.Code, "body: %s", rec.Body.String())
	require.False(t, contacted, "the provider must not be contacted on a refusal")

	env := decode(t, rec)
	require.Equal(t, billingadmission.CodeInsufficientCredit, env.Error)
	require.Equal(t, billingadmission.CodeInsufficientCredit, env.Billing.Code)
	require.False(t, env.Billing.Retryable, "402 is retryable only AFTER funding")
	require.Equal(t, "/v1/billing/credits", env.Billing.BalanceURL)
	require.Equal(t, "/v1/billing/deposits", env.Billing.TopUpURL)
	require.Empty(t, rec.Header().Get("Retry-After"),
		"a 402 must not advertise a retry: retrying without funding cannot succeed")

	rows := r.attempts.all()
	require.Len(t, rows, 1)
	require.Equal(t, billingcontract.AttemptCancelled, rows[0].State)
	require.Equal(t, 1, r.peer.cancels)
}

func TestRow_EnforcedFrozenGetsTheFreezeResponse(t *testing.T) {
	peer := newPeer()
	peer.refuseStatus = http.StatusForbidden
	peer.refuseCode = billingadmission.CodeBillingFrozen
	r := buildRig(t, peer, billing.CeilingAuthority)
	r.mount("/chat", chatRequest(paidModel), nil)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusForbidden, rec.Code, "body: %s", rec.Body.String())

	env := decode(t, rec)
	require.Equal(t, billingadmission.CodeBillingFrozen, env.Billing.Code)
	require.False(t, env.Billing.Retryable)
	require.Empty(t, env.Billing.TopUpURL,
		"a freeze is not fixed by adding funds, so it must not point at the top-up flow")
	require.Contains(t, env.Message, "frozen")
	require.Contains(t, env.Message, "deposits are accepted",
		"the documented freeze response says what IS still possible")
}

func TestRow_BillingUnreachableIs503WithRetryAfterAndNeverA402(t *testing.T) {
	for name, script := range map[string]func(*billingPeer){
		"the status read fails":   func(p *billingPeer) { p.statusFails = true },
		"the authorize call dies": func(p *billingPeer) { p.authorizeFails = true },
	} {
		peer := newPeer()
		script(peer)
		r := buildRig(t, peer, billing.CeilingAuthority)
		contacted := false
		r.mount("/chat", chatRequest(paidModel), &contacted)

		rec := r.post(t, "/chat")
		require.Equalf(t, http.StatusServiceUnavailable, rec.Code, "%s: body %s", name, rec.Body.String())
		require.Falsef(t, contacted, "%s", name)

		env := decode(t, rec)
		require.Equalf(t, billingadmission.CodeBillingUnavailable, env.Billing.Code, "%s", name)
		require.Truef(t, env.Billing.Retryable, "%s", name)
		require.Equalf(t, "5", rec.Header().Get("Retry-After"), "%s", name)
		require.NotContainsf(t, strings.ToLower(env.Message), "add funds",
			"%s: a 503 must not tell a funded customer to buy credits", name)
		require.Containsf(t, env.Message, "not a statement about your balance", "%s", name)
	}
}

func TestRow_ActivationPastItsValidUntilFailsClosed(t *testing.T) {
	peer := newPeer()
	peer.validFor = 10 * time.Millisecond
	r := buildRig(t, peer, billing.CeilingAuthority)
	r.mount("/chat", chatRequest(paidModel), nil)

	require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)

	peer.statusFails = true
	time.Sleep(20 * time.Millisecond)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code,
		"past valid_until a replica verifies synchronously or fails closed; there is no serve-stale")
}

func TestRow_ActivationWithNoValidUntilIsRefused(t *testing.T) {
	peer := newPeer()
	peer.omitValid = true
	r := buildRig(t, peer, billing.CeilingAuthority)
	r.mount("/chat", chatRequest(paidModel), nil)

	require.Equal(t, http.StatusServiceUnavailable, r.post(t, "/chat").Code)
}

func TestRow_FreeModelAtZeroIsAllowedAndDeniedUnderDebt(t *testing.T) {
	{
		r := buildRig(t, newPeer(), billing.CeilingAuthority)
		contacted := false
		r.mount("/chat", chatRequest(freeModel), &contacted)

		rec := r.post(t, "/chat")
		require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
		require.True(t, contacted)
		require.Zero(t, r.peer.authorizes, "a free model takes no hold")

		rows := r.attempts.all()
		require.Len(t, rows, 1)
		require.Equal(t, billingcontract.AdmissionFreeStatusApproved, rows[0].AdmissionKind)
		require.Nil(t, rows[0].ChargeEventID, "AT-3/AT-I10: never debitable")
	}

	{
		peer := newPeer()
		peer.statusCode = billingcontract.SubjectStatusInDebt
		r := buildRig(t, peer, billing.CeilingAuthority)
		contacted := false
		r.mount("/chat", chatRequest(freeModel), &contacted)

		rec := r.post(t, "/chat")
		require.Equal(t, http.StatusPaymentRequired, rec.Code, "body: %s", rec.Body.String())
		require.False(t, contacted)
		require.Equal(t, billingadmission.CodeInsufficientCredit, decode(t, rec).Billing.Code)
		require.Empty(t, r.attempts.all(), "a refused free admission writes no row")
	}

	{
		peer := newPeer()
		peer.statusCode = billingcontract.SubjectStatusFrozen
		r := buildRig(t, peer, billing.CeilingAuthority)
		r.mount("/chat", chatRequest(freeModel), nil)

		rec := r.post(t, "/chat")
		require.Equal(t, http.StatusForbidden, rec.Code)
		require.Equal(t, billingadmission.CodeBillingFrozen, decode(t, rec).Billing.Code)
	}

	{
		peer := newPeer()
		peer.omitLease = true
		r := buildRig(t, peer, billing.CeilingAuthority)
		r.mount("/chat", chatRequest(freeModel), nil)

		rec := r.post(t, "/chat")
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	}
}

func TestRow_UnenrolledIsLegacyBehaviourAndWritesAShadowAttempt(t *testing.T) {
	peer := newPeer()
	peer.mode = billingattempt.ModeDisabled
	r := buildRig(t, peer, billing.CeilingShadow)
	contacted := false
	r.mount("/chat", chatRequest(paidModel), &contacted)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	require.True(t, contacted)
	require.Zero(t, r.peer.authorizes)
	require.Empty(t, r.attempts.all(),
		"a DISABLED org writes no attempt at all — the ceiling never PROMOTES an org billing has not enrolled")

	peer.mode = billingattempt.ModeEnforced
	r2 := buildRig(t, peer, billing.CeilingShadow)
	contacted2 := false
	r2.mount("/chat", chatRequest(paidModel), &contacted2)

	rec2 := r2.post(t, "/chat")
	require.Equal(t, http.StatusOK, rec2.Code, "body: %s", rec2.Body.String())
	require.True(t, contacted2)
	require.Zero(t, r2.peer.authorizes, "SHADOW never takes a hold")

	rows := r2.attempts.all()
	require.Len(t, rows, 1, "SHADOW writes the observation attempt")
	require.Equal(t, billingcontract.AdmissionShadow, rows[0].AdmissionKind)
	require.Nil(t, rows[0].ChargeEventID)
	require.Equal(t, billingattempt.ModeShadow, rows[0].BillingMode,
		"the row records the mode it was ADMITTED under, not the one billing reported")
}

func TestRow_DisabledCeilingContactsNothingAtAll(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingDisabled)
	contacted := false
	r.mount("/chat", chatRequest(paidModel), &contacted)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, contacted)
	require.Zero(t, r.peer.statuses, "no status read")
	require.Zero(t, r.peer.authorizes, "no authorize")
	require.Empty(t, r.attempts.all(), "no attempt row")

	var body struct {
		ExecutionID string `json:"execution_id"`
	}
	require.NoError(t, decodeInto(rec.Body.Bytes(), &body))
	require.NotEmpty(t, body.ExecutionID)
	require.NotEqual(t, "00000000-0000-0000-0000-000000000000", body.ExecutionID)
}

func TestRow_UnbillableShapeIs422(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	contacted := false
	r.mount("/chat", chatRequest(unpricedModel), &contacted)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "body: %s", rec.Body.String())
	require.False(t, contacted)
	require.Zero(t, r.peer.authorizes, "refused before any hold (AZ-27)")
	require.Empty(t, r.attempts.all(), "and before any row")

	env := decode(t, rec)
	require.Equal(t, billingcontract.CodeNotSafelyBillable, env.Billing.Code)
	require.False(t, env.Billing.Retryable)
	require.Empty(t, env.Billing.TopUpURL, "a 422 is not fixed by adding funds")
	require.Contains(t, env.Message, "cannot be safely priced")
	require.Contains(t, env.Message, "no usable price",
		"the 422 detail IS returned for this code: an unactionable 422 is a support ticket")
}

func TestRow_UnboundPrincipal(t *testing.T) {
	for name, tc := range map[string]struct {
		ceiling    billing.ModeCeiling
		model      string
		wantStatus int
		wantCode   string
	}{
		"AUTHORITY: a paid model is refused 503 principal_provisioning": {
			billing.CeilingAuthority, paidModel, http.StatusServiceUnavailable, "principal_provisioning",
		},
		"AUTHORITY: a free model is served, unbilled": {
			billing.CeilingAuthority, freeModel, http.StatusOK, "",
		},
		"SHADOW: a paid model is served, unbilled — the soak is not an outage": {
			billing.CeilingShadow, paidModel, http.StatusOK, "",
		},
		"SHADOW: a free model is served, unbilled": {
			billing.CeilingShadow, freeModel, http.StatusOK, "",
		},
	} {
		r := buildRigUnbound(t, newPeer(), tc.ceiling)
		contacted := false
		r.mount("/chat", chatRequest(tc.model), &contacted)

		rec := r.post(t, "/chat")
		require.Equalf(t, tc.wantStatus, rec.Code, "%s: body %s", name, rec.Body.String())
		if tc.wantCode == "" {
			require.Truef(t, contacted, "%s", name)
			require.Emptyf(t, r.attempts.all(),
				"%s: there is no subject to attribute an attempt to", name)
			require.Zerof(t, r.peer.authorizes,
				"%s: unbilled means no hold was taken on the billing side either", name)
			continue
		}
		require.Falsef(t, contacted, "%s", name)
		require.Equalf(t, tc.wantCode, decode(t, rec).Billing.Code, "%s", name)
	}
}

func TestC1_ThePayerIsTheSignedClaimNeverTheNumericOrg(t *testing.T) {
	for name, tc := range map[string]struct {
		subjectClaim string
		model        string
		wantStatus   int
		wantCode     string
		wantContact  bool
		wantAttempt  bool
	}{
		"an org id with no payer claim refuses a paid request": {
			subjectClaim: "", model: paidModel,
			wantStatus: http.StatusServiceUnavailable, wantCode: "principal_provisioning",
		},
		"a whitespace payer claim refuses a paid request": {
			subjectClaim: "   ", model: paidModel,
			wantStatus: http.StatusServiceUnavailable, wantCode: "principal_provisioning",
		},
		"an org id with no payer claim still serves a free request, unbilled": {
			subjectClaim: "", model: freeModel,
			wantStatus: http.StatusOK, wantContact: true,
		},
		"a signed payer claim is charged": {
			subjectClaim: testSubject, model: paidModel,
			wantStatus: http.StatusOK, wantContact: true, wantAttempt: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := buildRig(t, newPeer(), billing.CeilingAuthority)
			contacted := false
			r.subjectClaim = tc.subjectClaim
			r.mount("/chat", chatRequest(tc.model), &contacted)

			rec := r.post(t, "/chat")
			require.Equal(t, tc.wantStatus, rec.Code, "body: %s", rec.Body.String())
			require.Equal(t, tc.wantContact, contacted,
				"whether the provider was contacted")
			if tc.wantCode != "" {
				require.Equal(t, tc.wantCode, decode(t, rec).Billing.Code,
					"503 principal_provisioning is the answer billing's own resolver already "+
						"gives this credential; it is deliberately not a 402 (AZ-31) — the "+
						"customer has no balance problem")
			}

			rows := r.attempts.all()
			if !tc.wantAttempt {
				require.Empty(t, rows,
					"there is no subject to attribute an attempt to, and Attempt.Validate "+
						"would refuse one without it")
				require.Zero(t, r.peer.authorizes,
					"NO WALLET IS TOUCHED. An unattributable request must not reach billing "+
						"under a subject core invented for it")
				return
			}
			require.Len(t, rows, 1)
			require.Equal(t, testSubject, rows[0].BillingSubjectID,
				"the attempt is keyed on the signed claim")
			require.NotEqual(t, resolverSubject, rows[0].BillingSubjectID,
				"the org-id -> subject translation decided the payer; that is the C1 defect")
		})
	}
}

func TestC1_AnUnboundPrincipalStillTakesItsUsageLimitReservation(t *testing.T) {
	limits := &countingLimits{}
	r := buildRigWith(t, newPeer(), billing.CeilingAuthority,
		rigOpts{Unbound: true, Limits: limits})
	contacted := false
	r.mount("/chat", chatRequest(freeModel), &contacted)

	require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)
	require.True(t, contacted)
	require.Equal(t, 1, limits.reserves,
		"an unbound principal is exempt from BILLING, not from usage limits")
	require.Empty(t, r.attempts.all(), "and still writes no attempt row")
}

func TestReview_AnInjectedOutputBoundIsAppliedToTheOutboundRequest(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	var applied int64
	var mustApply bool
	r.engine.POST("/chat", func(c *gin.Context) {
		setPrincipal(c)
		req := chatRequest(paidModel)(c)
		req.Units.MaxOutputTokens = nil
		ticket, err := r.gate.Admit(c.Request.Context(), c, req)
		require.NoError(t, err)
		applied, mustApply = ticket.ClampMaxOutputTokens()
		c.Status(http.StatusOK)
	})

	require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)
	require.True(t, mustApply,
		"an INJECTED bound must be applied to the outbound request; the ceiling was computed "+
			"for it, so not sending it lets the provider exceed the hold")
	require.Equal(t, int64(4096), applied)
}

func TestReview_ChoiceMultiplicityIsPricedAndClamped(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	r.engine.POST("/chat", func(c *gin.Context) {
		setPrincipal(c)
		req := chatRequest(paidModel)(c)
		req.Units.Choices = 4
		_, err := r.gate.Admit(c.Request.Context(), c, req)
		require.NoError(t, err)
		c.Status(http.StatusOK)
	})
	require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)

	rows := r.attempts.all()
	require.Len(t, rows, 1)
	require.Equal(t, "0.248760000000", rows[0].AuthorizedAmount.StringFixed(12))
}

func TestReview_AnAbsentPriceLineIsUnboundableNotFree(t *testing.T) {
	r := buildRigWith(t, newPeer(), billing.CeilingAuthority, rigOpts{})
	r.gate = rebuildGateWithCatalog(t, r, memCatalog{entries: map[string]pricing.Catalog{
		paidModel: {
			Lines:               []domainmodel.PriceLine{line(domainmodel.Per1KCompletionTokens, 15000)},
			MaxCompletionTokens: 8192,
		},
	}})
	r.mount("/chat", chatRequest(paidModel), nil)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "body: %s", rec.Body.String())
	require.Contains(t, decode(t, rec).Message, "per_1k_prompt_tokens")
	require.Empty(t, r.attempts.all())
}

func TestReview_ACatalogReadFailureIsRetryableNotA422(t *testing.T) {
	r := buildRigWith(t, newPeer(), billing.CeilingAuthority, rigOpts{})
	r.gate = rebuildGateWithCatalog(t, r, memCatalog{err: errors.New("statement timeout")})
	r.mount("/chat", chatRequest(paidModel), nil)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code, "body: %s", rec.Body.String())
	env := decode(t, rec)
	require.Equal(t, billingadmission.CodeBillingUnavailable, env.Billing.Code)
	require.True(t, env.Billing.Retryable)
}

func TestReview_AnUnenrolledOrgStillReservesItsUsageLimit(t *testing.T) {
	peer := newPeer()
	peer.mode = billingattempt.ModeDisabled
	limits := &countingLimits{}
	r := buildRigWith(t, peer, billing.CeilingAuthority, rigOpts{Limits: limits})
	r.mount("/chat", chatRequest(paidModel), nil)

	require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)
	require.Equal(t, 1, limits.reserves,
		"an org billing has not enrolled is exempt from BILLING, not from usage limits")
	require.Empty(t, r.attempts.all(), "and still writes no attempt row")
}

func TestReview_AMissingIdentityIsNotAnUnboundPrincipal(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	contacted := false
	r.engine.POST("/chat", func(c *gin.Context) {
		_, err := r.gate.Admit(c.Request.Context(), c, chatRequest(freeModel)(c))
		require.Error(t, err)
		if creditgate.WriteAdmissionRefusal(c, err) {
			return
		}
		contacted = true
		c.Status(http.StatusOK)
	})

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code, "body: %s", rec.Body.String())
	require.False(t, contacted,
		"a free request with no verified principal must not be served: the caller may be "+
			"bound to a frozen or indebted subject")
	require.Equal(t, billingadmission.CodeBillingUnavailable, decode(t, rec).Billing.Code,
		"a missing identity is an unknown, and an unknown is never the PB-3 exemption")
}

func TestReview_AGateInfrastructureFailureIs503NotASyntheticSuccess(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	r.engine.POST("/chat", func(c *gin.Context) {
		setPrincipal(c)
		req := chatRequest(paidModel)(c)
		req.Classification = billingroute.Classification{}
		_, err := r.gate.Admit(c.Request.Context(), c, req)
		require.Error(t, err)
		refusal, ok := creditgate.Refused(err)
		require.True(t, ok,
			"every error leaving Admit must be renderable, or a producer's ladder turns it "+
				"into a fabricated success")
		require.Equal(t, http.StatusServiceUnavailable, refusal.HTTPStatus)
		creditgate.WriteAdmissionRefusal(c, err)
	})

	require.Equal(t, http.StatusServiceUnavailable, r.post(t, "/chat").Code)
}

func TestReview_PausedClosedIsNotPromotedToShadowByTheCeiling(t *testing.T) {
	peer := newPeer()
	peer.mode = billingattempt.ModePausedClosed
	r := buildRig(t, peer, billing.CeilingShadow)
	contacted := false
	r.mount("/chat", chatRequest(paidModel), &contacted)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code, "body: %s", rec.Body.String())
	require.False(t, contacted, "the rollback state refuses new paid admission in every ceiling")
}

func TestReview_AStatusAnswerAboutAnotherSubjectIsRefused(t *testing.T) {
	peer := newPeer()
	peer.answerAboutSubject = "org_00000000000000ff"
	r := buildRig(t, peer, billing.CeilingAuthority)
	contacted := false
	r.mount("/chat", chatRequest(freeModel), &contacted)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code, "body: %s", rec.Body.String())
	require.False(t, contacted)
}

func TestRow_PausedClosedDrainsRatherThanServes(t *testing.T) {
	peer := newPeer()
	peer.mode = billingattempt.ModePausedClosed
	r := buildRig(t, peer, billing.CeilingAuthority)
	r.mount("/chat", chatRequest(paidModel), nil)
	r.mount("/chat-free", chatRequest(freeModel), nil)

	paid := r.post(t, "/chat")
	require.Equal(t, http.StatusServiceUnavailable, paid.Code,
		"no new paid admission while draining, and 503 rather than 402 because the balance is not the reason")
	require.Contains(t, decode(t, paid).Billing.Code, "billing_unavailable")

	free := r.post(t, "/chat-free")
	require.Equal(t, http.StatusOK, free.Code,
		"free traffic keeps flowing on a valid lease")
}

func TestRow_BreakerTrippedRefusesAdmission(t *testing.T) {
	r := buildRigWithBreaker(t, newPeer(), billing.CeilingAuthority)
	contacted := false
	r.mount("/chat", chatRequest(paidModel), &contacted)

	require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)
	require.True(t, contacted)

	pricingVersion := r.attempts.all()[0].PricingVersion
	_, err := r.breaker.Trip(context.Background(), breakerKeyFor(pricingVersion),
		mustDecimal("0.25"), "rated 0.31 against a 0.06 ceiling")
	require.NoError(t, err)

	contacted = false
	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code, "body: %s", rec.Body.String())
	require.False(t, contacted, "a tripped pricing version must fail closed")
	require.Contains(t, decode(t, rec).Message, "not a statement about your balance")

	cleared, err := r.breaker.Clear(context.Background(), breakerKeyFor(pricingVersion), "ops@example.com")
	require.NoError(t, err)
	require.True(t, cleared)
	r.breaker.Invalidate()

	require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)
}

func TestRow_ExposureCapsRefuseWith503(t *testing.T) {
	r := buildRigWithCaps(t, newPeer(), billingadmission.Config{
		MaxRequestDuration:     2 * time.Minute,
		ClockSkewAllowance:     30 * time.Second,
		EvidenceWindow:         time.Hour,
		StatusLeaseMaxLifetime: time.Minute,
		MaxInFlightPerSubject:  2,
	})
	r.mount("/chat", chatRequest(paidModel), nil)

	require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)
	require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code, "body: %s", rec.Body.String())
	require.Contains(t, decode(t, rec).Billing.Code, "billing_unavailable")
	require.Equal(t, "5", rec.Header().Get("Retry-After"),
		"the cap clears by itself as attempts settle, so the client is told to retry")
}

func TestRow_TheGrantMustBeUsableOrTheAdmissionFailsClosed(t *testing.T) {
	for name, script := range map[string]func(*billingPeer){
		"no currency on the grant": func(p *billingPeer) { p.omitCurrency = true },
	} {
		peer := newPeer()
		script(peer)
		r := buildRig(t, peer, billing.CeilingAuthority)
		contacted := false
		r.mount("/chat", chatRequest(paidModel), &contacted)

		rec := r.post(t, "/chat")
		require.Equalf(t, http.StatusServiceUnavailable, rec.Code, "%s: body %s", name, rec.Body.String())
		require.Falsef(t, contacted, "%s", name)
		require.Equalf(t, 1, r.peer.cancels,
			"%s: the hold this answer may have created is released", name)
	}
}

func TestRow_TheGrantMayArriveAsReservedRatherThanAuthorizedAmount(t *testing.T) {
	peer := newPeer()
	peer.reserveOnly = true
	r := buildRig(t, peer, billing.CeilingAuthority)
	contacted := false
	r.mount("/chat", chatRequest(paidModel), &contacted)

	rec := r.post(t, "/chat")
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	require.True(t, contacted)
	require.Zero(t, r.peer.cancels)
}

func TestEveryProducerIsClassifiedAndGatesUnderItsOwnProducerKey(t *testing.T) {
	type producer struct {
		name  string
		build func(*gin.Context) creditgate.Request
		want  billingroute.Producer
	}
	producers := []producer{
		{"chat", chatRequest(paidModel), billingroute.ProducerChatCompletions},
		{"messages", dialectRequest("POST", "/v1/messages",
			billingceiling.DialectAnthropicMessages, paidModel), billingroute.ProducerMessages},
		{"responses", dialectRequest("POST", "/v1/responses",
			billingceiling.DialectOpenAIResponses, paidModel), billingroute.ProducerResponses},
		{"passthrough", producerRequest(billingroute.ProducerPassthrough,
			billingceiling.DialectPassthrough, paidModel), billingroute.ProducerPassthrough},
		{"image generations", imageRequest(billingroute.ProducerImageGeneration),
			billingroute.ProducerImageGeneration},
		{"image edits", imageRequest(billingroute.ProducerImageEdit),
			billingroute.ProducerImageEdit},
	}

	for _, p := range producers {
		r := buildRig(t, newPeer(), billing.CeilingAuthority)
		contacted := false
		r.mount("/p", p.build, &contacted)

		rec := r.post(t, "/p")
		require.Equalf(t, http.StatusOK, rec.Code, "%s: body %s", p.name, rec.Body.String())
		require.Truef(t, contacted, "%s", p.name)

		rows := r.attempts.all()
		require.Lenf(t, rows, 1, "%s", p.name)
		require.Equalf(t, p.want, rows[0].RouteProducer,
			"%s must admit under its own producer key, not another's", p.name)
		require.Equalf(t, billingcontract.AdmissionCreditAuthorized, rows[0].AdmissionKind, "%s", p.name)
		require.NotNilf(t, rows[0].AuthorizedAmount, "%s", p.name)
		require.Truef(t, rows[0].AuthorizedAmount.IsPositive(),
			"%s: a ceiling that bounds nothing must never be frozen", p.name)
	}
}

func TestPassthroughCannotBeAdmittedWithoutACatalogCap(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	r.mount("/p", func(*gin.Context) creditgate.Request {
		req := producerRequest(billingroute.ProducerPassthrough,
			billingceiling.DialectPassthrough, imageModel)(nil)
		return req
	}, nil)

	rec := r.post(t, "/p")
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "body: %s", rec.Body.String())
}

func TestChoicesAreClampedWhereTheRequestCanBeRewritten(t *testing.T) {
	r := buildRigWith(t, newPeer(), billing.CeilingAuthority, rigOpts{MaxChoices: 2})

	var applied int64
	r.engine.POST("/chat", func(c *gin.Context) {
		setPrincipal(c)
		req := chatRequest(paidModel)(c)
		req.Units.Choices = 40
		ticket, err := r.gate.Admit(c.Request.Context(), c, req)
		require.NoError(t, err)
		clamped, ok := ticket.ClampChoices()
		require.True(t, ok, "an ENFORCED admission must report the count it priced")
		applied = clamped
		c.Status(http.StatusOK)
	})
	require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)

	require.Equal(t, int64(2), applied)

	rows := r.attempts.all()
	require.Len(t, rows, 1)
	require.Equal(t, "0.125880000000", rows[0].AuthorizedAmount.StringFixed(12))
}

func TestPassthroughChoicesOverTheCapAreRefusedRatherThanClamped(t *testing.T) {
	r := buildRigWith(t, newPeer(), billing.CeilingAuthority, rigOpts{MaxChoices: 2})
	contacted := false
	r.mount("/p", func(*gin.Context) creditgate.Request {
		req := producerRequest(billingroute.ProducerPassthrough,
			billingceiling.DialectPassthrough, paidModel)(nil)
		req.Units.Choices = 40
		req.RefuseChoicesAboveCap = true
		return req
	}, &contacted)

	rec := r.post(t, "/p")
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "body: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), billingcontract.CodeNotSafelyBillable)
	require.False(t, contacted, "a refused request must never reach the provider")
	require.Empty(t, r.attempts.all())
	require.Zero(t, r.peer.authorizes)
}

func TestPassthroughChoicesOverTheCapStillServeAnUnchargedOrg(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mode    billingattempt.Mode
		ceiling billing.ModeCeiling
	}{
		{"unenrolled", billingattempt.ModeDisabled, billing.CeilingShadow},
		{"shadow", billingattempt.ModeEnforced, billing.CeilingShadow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer := newPeer()
			peer.mode = tc.mode
			r := buildRigWith(t, peer, tc.ceiling, rigOpts{MaxChoices: 2})
			contacted := false
			r.mount("/p", func(*gin.Context) creditgate.Request {
				req := producerRequest(billingroute.ProducerPassthrough,
					billingceiling.DialectPassthrough, paidModel)(nil)
				req.Units.Choices = 40
				req.RefuseChoicesAboveCap = true
				return req
			}, &contacted)

			rec := r.post(t, "/p")
			require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
			require.True(t, contacted)
			require.Zero(t, r.peer.authorizes, "an unbounded shape must never take a hold")
		})
	}
}

func TestPassthroughChoicesAtOrUnderTheCapAreAdmittedAndPricedInFull(t *testing.T) {
	r := buildRigWith(t, newPeer(), billing.CeilingAuthority, rigOpts{MaxChoices: 2})
	contacted := false
	r.mount("/p", func(*gin.Context) creditgate.Request {
		req := producerRequest(billingroute.ProducerPassthrough,
			billingceiling.DialectPassthrough, paidModel)(nil)
		req.Units.Choices = 2
		req.RefuseChoicesAboveCap = true
		return req
	}, &contacted)

	rec := r.post(t, "/p")
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	require.True(t, contacted)

	rows := r.attempts.all()
	require.Len(t, rows, 1)
	require.Equal(t, "0.248760000000", rows[0].AuthorizedAmount.StringFixed(12))

	r2 := buildRigWith(t, newPeer(), billing.CeilingAuthority, rigOpts{MaxChoices: 2})
	r2.mount("/p", func(*gin.Context) creditgate.Request {
		req := producerRequest(billingroute.ProducerPassthrough,
			billingceiling.DialectPassthrough, paidModel)(nil)
		req.Units.Choices = 1
		req.RefuseChoicesAboveCap = true
		return req
	}, nil)
	require.Equal(t, http.StatusOK, r2.post(t, "/p").Code)
	require.Equal(t, "0.125880000000", r2.attempts.all()[0].AuthorizedAmount.StringFixed(12))
}

func TestPassthroughUnboundableReasonRefusesACreditAuthorizedAdmission(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	contacted := false
	r.mount("/p", func(*gin.Context) creditgate.Request {
		req := producerRequest(billingroute.ProducerPassthrough,
			billingceiling.DialectPassthrough, paidModel)(nil)
		req.UnboundableReason = "the request's \"max_tokens\" field could not be read as a number"
		return req
	}, &contacted)

	rec := r.post(t, "/p")
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "body: %s", rec.Body.String())
	require.Contains(t, rec.Body.String(), billingcontract.CodeNotSafelyBillable)
	require.False(t, contacted)
	require.Zero(t, r.peer.authorizes)

	peer := newPeer()
	peer.mode = billingattempt.ModeShadow
	shadow := buildRig(t, peer, billing.CeilingShadow)
	shadowContacted := false
	shadow.mount("/p", func(*gin.Context) creditgate.Request {
		req := producerRequest(billingroute.ProducerPassthrough,
			billingceiling.DialectPassthrough, paidModel)(nil)
		req.UnboundableReason = "the request's \"n\" field could not be read as a number"
		return req
	}, &shadowContacted)
	require.Equal(t, http.StatusOK, shadow.post(t, "/p").Code)
	require.True(t, shadowContacted)
}

func TestAFreeCatalogIsNotMadeUnboundableByACap(t *testing.T) {
	r := buildRigWith(t, newPeer(), billing.CeilingAuthority, rigOpts{MaxChoices: 2})
	contacted := false
	r.mount("/p", func(*gin.Context) creditgate.Request {
		req := producerRequest(billingroute.ProducerPassthrough,
			billingceiling.DialectPassthrough, freeModel)(nil)
		req.Units.Choices = 40
		req.RefuseChoicesAboveCap = true
		return req
	}, &contacted)

	rec := r.post(t, "/p")
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())
	require.True(t, contacted)

	rows := r.attempts.all()
	require.Len(t, rows, 1)
	require.Equal(t, billingcontract.AdmissionFreeStatusApproved, rows[0].AdmissionKind,
		"a catalog that prices every consumed unit at zero admits free, cap or no cap")
	require.Nil(t, rows[0].AuthorizedAmount, "AT-12: a free admission freezes no ceiling")
	require.Zero(t, r.peer.authorizes, "AT-4: a free admission is never debited")
}

func TestImageCountIsClampedRatherThanRefused(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	r.mount("/img", func(*gin.Context) creditgate.Request {
		req := imageRequest(billingroute.ProducerImageGeneration)(nil)
		req.Units.Images = 500
		return req
	}, nil)

	rec := r.post(t, "/img")
	require.Equal(t, http.StatusOK, rec.Code, "body: %s", rec.Body.String())

	rows := r.attempts.all()
	require.Len(t, rows, 1)
	require.Equal(t, "0.400000000000", rows[0].AuthorizedAmount.StringFixed(12))
}

func TestStreamingRefusalIsWrittenBeforeTheFirstByte(t *testing.T) {
	peer := newPeer()
	peer.refuseStatus = http.StatusPaymentRequired
	peer.refuseCode = billingadmission.CodeInsufficientCredit
	r := buildRig(t, peer, billing.CeilingAuthority)

	streamStarted := false
	r.engine.POST("/responses-stream", func(c *gin.Context) {
		setPrincipal(c)
		ticket, err := r.gate.Admit(c.Request.Context(), c,
			dialectRequest("POST", "/v1/responses",
				billingceiling.DialectOpenAIResponses, paidModel)(c))
		if err != nil {
			if creditgate.WriteAdmissionRefusal(c, err) {
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		streamStarted = true
		c.Header("Content-Type", "text/event-stream")
		c.Status(http.StatusOK)
		_, _ = c.Writer.WriteString("event: response.created\ndata: {}\n\n")
		c.Writer.Flush()
		_ = ticket
	})

	rec := r.post(t, "/responses-stream")
	require.Equal(t, http.StatusPaymentRequired, rec.Code)
	require.False(t, streamStarted, "the refusal must precede the first byte")
	require.NotContains(t, rec.Body.String(), "event:", "no stream frames were emitted")
	require.NotContains(t, rec.Header().Get("Content-Type"), "event-stream")
	require.Equal(t, billingadmission.CodeInsufficientCredit, decode(t, rec).Billing.Code)
}
