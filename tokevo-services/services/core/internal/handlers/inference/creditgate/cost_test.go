package creditgate_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/billing"
	"tokevo/core/internal/responses/usagecost"
)

func costDetails(t *testing.T, c usagecost.Cost) map[string]any {
	t.Helper()
	raw, err := json.Marshal(c)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func statusOf(t *testing.T, c usagecost.Cost) string {
	t.Helper()
	out := costDetails(t, c)
	details, ok := out["cost_details"].(map[string]any)
	require.True(t, ok, "every reported cost carries its interpretation: %v", out)
	return details["billing_status"].(string)
}

func TestASettledCaptureReportsTheCustomerCharge(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	ticket := admitAndDispatch(t, r, gate)

	report, err := gate.Settle(context.Background(), ticket, settleOutcome())
	require.NoError(t, err)
	require.Equal(t, billingcontract.ResolutionCapture, report.Resolution)
	require.Equal(t, "final", statusOf(t, report.Cost))

	stored := stubs.resolutions[ticket.ExecutionID]
	require.Equal(t, usagecost.Amount(stored.Money.CustomerCharge), report.Cost.Cost,
		"AT-30: usage.cost is the customer charge and nothing else")
	require.True(t, stored.Money.CustomerCharge.IsPositive(),
		"the fixture must actually charge something, or this test proves nothing")

	require.NotContains(t, string(mustJSON(t, report.Cost)), "estimated_cost")
}

func TestAFailedSettlementReportsPendingWithNoFigure(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	ticket := admitAndDispatch(t, r, gate)

	fenceOut(t, r, &ticket, 99)

	report, err := gate.Settle(context.Background(), ticket, settleOutcome())
	require.Error(t, err, "an unrecorded settlement must be reported as one")
	require.False(t, report.Settled)
	require.Equal(t, "pending", statusOf(t, report.Cost))

	out := costDetails(t, report.Cost)
	require.NotContains(t, out, "cost",
		"an undecided charge publishes no figure; a zero here would be a lie the "+
			"finalizer is about to contradict")
}

func TestAShadowAttemptIsNotBilledAndCarriesItsRatedEstimate(t *testing.T) {
	peer := newPeer()
	peer.mode = billingattempt.ModeEnforced
	r := buildRig(t, peer, billing.CeilingShadow)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
	setPrincipal(c)

	ticket, err := gate.Admit(c.Request.Context(), c, chatRequest(paidModel)(c))
	require.NoError(t, err)
	require.False(t, ticket.Bypassed(), "a SHADOW org still opens an observation attempt")
	require.Equal(t, billingcontract.AdmissionShadow,
		ticket.Decision.Attempt.AdmissionKind)
	require.NoError(t, gate.Dispatch(c.Request.Context(), ticket,
		func(context.Context, uuid.UUID) error { return nil }))

	report, err := gate.Settle(context.Background(), ticket, settleOutcome())
	require.NoError(t, err)
	require.Equal(t, billingcontract.ResolutionShadowObservation, report.Resolution)
	require.Equal(t, "not_billed", statusOf(t, report.Cost))

	out := costDetails(t, report.Cost)
	require.Equal(t, float64(0), out["cost"], "the charge is zero, permanently (AT-4)")

	details := out["cost_details"].(map[string]any)
	require.Contains(t, details, "estimated_cost",
		"a shadow org's whole question is what this would have cost")
	require.Greater(t, details["estimated_cost"], float64(0))
}

func TestABypassedRequestReportsTheAnalyticsEstimate(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingDisabled)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
	setPrincipal(c)

	ticket, err := gate.Admit(c.Request.Context(), c, chatRequest(paidModel)(c))
	require.NoError(t, err)
	require.True(t, ticket.Bypassed())

	report, err := gate.Settle(context.Background(), ticket, settleOutcome())
	require.NoError(t, err)
	require.Equal(t, "not_billed", statusOf(t, report.Cost))
	require.Equal(t, float64(0), costDetails(t, report.Cost)["cost"])
}

func TestAnUnmeasuredBypassedRequestPublishesNoEstimate(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingDisabled)
	gate := settlingGate(t, r, newSettleStubs())

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
	setPrincipal(c)

	ticket, err := gate.Admit(c.Request.Context(), c, chatRequest(paidModel)(c))
	require.NoError(t, err)

	obs := settleOutcome()
	obs.UsageKnown = false
	obs.PromptTokens, obs.CompletionTokens = 0, 0

	report, err := gate.Settle(context.Background(), ticket, obs)
	require.NoError(t, err)
	require.Equal(t, "not_billed", statusOf(t, report.Cost))
	require.NotContains(t, string(mustJSON(t, report.Cost)), "estimated_cost")
}

func TestTheGenerationIDIsPublishedOnAdmission(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	gate := settlingGate(t, r, newSettleStubs())

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
	setPrincipal(c)

	ticket, err := gate.Admit(c.Request.Context(), c, chatRequest(paidModel)(c))
	require.NoError(t, err)

	require.Equal(t, ticket.ExecutionID.String(), ticket.GenerationID())
	require.Equal(t, ticket.GenerationID(), rec.Header().Get(creditgate.GenerationIDHeader),
		"the header is set before any byte of the body, so a stream carries it from "+
			"the first frame and a passthrough forward carries it at all")
}

func TestAZeroTicketPublishesNoGenerationID(t *testing.T) {
	require.Empty(t, creditgate.Ticket{}.GenerationID())
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}

func TestReservationSettledByBillingFollowsAdmission(t *testing.T) {
	require.False(t, creditgate.Ticket{}.ReservationSettledByBilling(),
		"a ticket with no attempt is bypassed; the producer owns its reservation")
	admitted := creditgate.Ticket{Decision: billingadmission.Decision{Attempt: &billingattempt.Attempt{}}}
	require.True(t, admitted.ReservationSettledByBilling(),
		"an admitted attempt's reservation is finalized by whichever settlement commits it")
	bypassed := creditgate.Ticket{Decision: billingadmission.Decision{Bypassed: true, Attempt: &billingattempt.Attempt{}}}
	require.False(t, bypassed.ReservationSettledByBilling(),
		"an explicitly bypassed decision is the producer's even with an attempt on it")
}
