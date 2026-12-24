package creditgate_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingattempt"
	"tokevo/core/internal/domain/billing/billingceiling"
	"tokevo/core/internal/domain/billing/billingcharge"
	"tokevo/core/internal/domain/billing/billingroute"
	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/billing"
)

type settleStubs struct {
	resolutions    map[uuid.UUID]billingsettle.Resolution
	usage          int
	lastUsage      billingsettle.UsageRow
	finalized      int
	envelopes      int
	settleDeadline time.Time
}

func newSettleStubs() *settleStubs {
	return &settleStubs{resolutions: map[uuid.UUID]billingsettle.Resolution{}}
}

func (s *settleStubs) Insert(_ context.Context, r billingsettle.Resolution) error {
	if _, ok := s.resolutions[r.ExecutionID]; ok {
		return billingsettle.ErrAlreadySettled
	}
	s.resolutions[r.ExecutionID] = r
	return nil
}

func (s *settleStubs) Get(_ context.Context, id uuid.UUID) (*billingsettle.Resolution, error) {
	r, ok := s.resolutions[id]
	if !ok {
		return nil, nil
	}
	return &r, nil
}

func (s *settleStubs) Record(_ context.Context, _ billingsettle.Observation) error { return nil }

func (s *settleStubs) Append(_ context.Context, _ billingcharge.Row) error {
	s.envelopes++
	return nil
}

func (s *settleStubs) Trip(context.Context, billingroute.Producer, string, string,
	decimal.Decimal, string) error {
	return nil
}

type settleUsageWriter struct{ s *settleStubs }

func (w settleUsageWriter) Record(ctx context.Context, u billingsettle.UsageRow) error {
	w.s.settleDeadline, _ = ctx.Deadline()
	w.s.usage++
	w.s.lastUsage = u
	return nil
}

type settleLimits struct{ s *settleStubs }

func (l settleLimits) Finalize(context.Context, string, int, decimal.Decimal) error {
	l.s.finalized++
	return nil
}

type settleClock struct{ at time.Time }

func (c settleClock) Now() time.Time { return c.at }

func settlingGate(t *testing.T, r *rig, stubs *settleStubs, evidence ...billingsettle.SettlementEvidence) *creditgate.Gate {
	t.Helper()
	var store billingsettle.SettlementEvidence
	if len(evidence) > 0 {
		store = evidence[0]
	}
	settler := billingsettle.NewSettler(billingsettle.Deps{
		Evidence:     store,
		Attempts:     r.attempts,
		UOW:          r.attempts,
		Resolutions:  stubs,
		Observations: stubs,
		Usage:        settleUsageWriter{s: stubs},
		Limits:       settleLimits{s: stubs},
		Outbox:       stubs,
		Breaker:      stubs,
		Clock:        settleClock{at: time.Now().UTC()},
	}, zerolog.Nop())

	return creditgate.New(creditgate.Deps{
		Coordinator: r.coordinator,
		Subjects:    fixedSubject{},
		Catalog:     testCatalog(),
		Reserver:    allowAllLimits{},
		Enabled:     r.cache.DeliveryEnabled,
		Authority:   func() bool { return true },
		Ceiling:     billingceiling.Config{InputSafetyBasisPoints: billingceiling.NoInputSafetyMargin},
		MaxImages:   10,
		WebSearches: 5,
		Settler:     settler,
	}, zerolog.Nop())
}

func admitAndDispatch(t *testing.T, r *rig, gate *creditgate.Gate) creditgate.Ticket {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader("{}"))
	setPrincipal(c)

	ticket, err := gate.Admit(c.Request.Context(), c, chatRequest(paidModel)(c))
	require.NoError(t, err)
	require.False(t, ticket.Bypassed(), "the rig is an enforcing deployment")

	require.NoError(t, gate.Dispatch(c.Request.Context(), ticket,
		func(context.Context, uuid.UUID) error { return nil }))
	return ticket
}

func fenceOut(t *testing.T, r *rig, ticket *creditgate.Ticket, token int64) {
	t.Helper()
	held := ticket.Decision.Attempt.SettlementFenceToken
	claimed, err := r.attempts.ClaimFence(context.Background(), billingattempt.FenceClaim{
		ExecutionID: ticket.ExecutionID,
		NewToken:    token,
		OwnerID:     "finalizer-1",
		LeaseUntil:  time.Now().Add(time.Minute),
		Now:         time.Now(),
	})
	require.NoError(t, err)
	require.True(t, claimed)
	ticket.Decision.Attempt.SettlementFenceToken = held
}

func settleOutcome() creditgate.SettleOutcome {
	return creditgate.SettleOutcome{
		Outcome:          billingsettle.OutcomeProviderSuccess,
		ServingProvider:  "openai",
		UsageKnown:       true,
		PromptTokens:     100,
		CompletionTokens: 50,
	}
}

func TestSettleCommitsAndReportsTheReservationSettled(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	ticket := admitAndDispatch(t, r, gate)

	report, err := gate.Settle(context.Background(), ticket, settleOutcome())
	require.NoError(t, err)
	require.True(t, report.Settled)
	require.True(t, report.LimitSettled)
	require.Equal(t, billingcontract.ResolutionCapture, report.Resolution)
	require.Len(t, stubs.resolutions, 1)
	require.Equal(t, 1, stubs.usage, "AT-17 makes the usage row part of the settlement")
	require.Equal(t, 1, stubs.envelopes, "billing must be told")
}

func TestSettleIsNotCancelledByAClientDisconnect(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	ticket := admitAndDispatch(t, r, gate)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.Error(t, ctx.Err(), "the test needs a cancelled context to be meaningful")

	report, err := gate.Settle(ctx, ticket, creditgate.SettleOutcome{
		Outcome:          billingsettle.OutcomeClientDisconnect,
		ServingProvider:  "openai",
		UsageKnown:       true,
		PromptTokens:     100,
		CompletionTokens: 12,
	})
	require.NoError(t, err, "a client disconnect must not cancel the settlement (AT-21)")
	require.True(t, report.Settled)
	require.Len(t, stubs.resolutions, 1)
	require.Equal(t, 1, stubs.envelopes)
}

func TestAFencedOutHandlerWithNoStoredResolutionReportsFailure(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	ticket := admitAndDispatch(t, r, gate)

	fenceOut(t, r, &ticket, 9)

	report, err := gate.Settle(context.Background(), ticket, settleOutcome())
	require.Error(t, err, "a fenced-out handler whose winner recorded nothing must say so")
	require.False(t, report.Settled)
	require.True(t, report.LimitSettled)
	require.Empty(t, stubs.resolutions, "a fenced-out worker writes nothing (AT-19a)")
	require.Zero(t, stubs.envelopes)
}

func TestAFencedOutHandlerWithAStoredResolutionReportsSuccess(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	ticket := admitAndDispatch(t, r, gate)

	fenceOut(t, r, &ticket, 9)
	require.NoError(t, stubs.Insert(context.Background(), billingsettle.Resolution{
		ExecutionID: ticket.ExecutionID,
		Kind:        billingcontract.ResolutionRelease,
		FenceToken:  10,
	}))

	report, err := gate.Settle(context.Background(), ticket, settleOutcome())
	require.NoError(t, err)
	require.True(t, report.Settled)
	require.True(t, report.LimitSettled)
	require.Equal(t, billingcontract.ResolutionRelease, report.Resolution,
		"AT-38 makes the STORED resolution the answer")
}

func TestASettlementFailureLeavesTheReservationWithTheSettlement(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	ticket := admitAndDispatch(t, r, gate)

	report, err := gate.Settle(context.Background(), ticket, creditgate.SettleOutcome{
		Outcome:         billingsettle.Outcome("something_new"),
		ServingProvider: "openai",
		UsageKnown:      true,
	})
	require.Error(t, err)
	require.False(t, report.Settled)
	require.True(t, report.LimitSettled,
		"the finalizer owns the reservation of an admitted attempt, whatever happened here")
	require.Empty(t, stubs.resolutions)
}

func TestAnUnevidencedSuccessStillSettles(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	ticket := admitAndDispatch(t, r, gate)

	report, err := gate.Settle(context.Background(), ticket, creditgate.SettleOutcome{
		Outcome:         billingsettle.OutcomeProviderSuccess,
		ServingProvider: "openai",
		UsageKnown:      false,
	})
	require.NoError(t, err)
	require.True(t, report.Settled)
	require.Equal(t, billingcontract.ResolutionRelease, report.Resolution,
		"AT-39's default rule: a charge requires evidence, so an unevidenced success "+
			"is downgraded to a conservative release")
	stored := stubs.resolutions[ticket.ExecutionID]
	require.True(t, stored.Money.CustomerCharge.IsZero())
	require.Equal(t, billingcontract.LossExposureOnly, stored.Money.LossKind)
}

func TestSettleRatesFromTheAttemptsOwnSnapshot(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	ticket := admitAndDispatch(t, r, gate)

	snapshot, version := ticket.RatingSnapshot()
	require.NotEmpty(t, snapshot, "the ticket must carry the snapshot the ceiling froze")
	require.NotEmpty(t, version)

	report, err := gate.Settle(context.Background(), ticket, settleOutcome())
	require.NoError(t, err)
	require.True(t, report.Settled)

	want, err := billingceiling.RateFromSnapshot(snapshot, billingceiling.Observed{
		PromptTokens: 100, CompletionTokens: 50, Requests: 1,
	})
	require.NoError(t, err)
	stored := stubs.resolutions[ticket.ExecutionID]
	require.True(t, stored.Money.RatedActual.Equal(want),
		"rated %s, want the snapshot's own figure %s", stored.Money.RatedActual, want)
}

func TestSettleRatesTheCacheClassesThroughARealGate(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader("{}"))
	setPrincipal(c)
	ticket, err := gate.Admit(c.Request.Context(), c, chatRequest(cachedModel)(c))
	require.NoError(t, err)
	require.False(t, ticket.Bypassed(), "the rig is an enforcing deployment")
	require.NoError(t, gate.Dispatch(c.Request.Context(), ticket,
		func(context.Context, uuid.UUID) error { return nil }))

	report, err := gate.Settle(context.Background(), ticket, creditgate.SettleOutcome{
		Outcome:          billingsettle.OutcomeProviderSuccess,
		ServingProvider:  "anthropic",
		UsageKnown:       true,
		PromptTokens:     4,
		CompletionTokens: 91,
		CacheReadTokens:  120000,
		CacheWriteTokens: 8000,
	})
	require.NoError(t, err)
	require.True(t, report.Settled)
	require.True(t, report.LimitSettled)
	require.Equal(t, billingcontract.ResolutionCapture, report.Resolution)

	snapshot, _ := ticket.RatingSnapshot()
	wantAll, err := billingceiling.RateFromSnapshot(snapshot, billingceiling.Observed{
		PromptTokens: 4, CompletionTokens: 91, CacheReadTokens: 120000, CacheWriteTokens: 8000, Requests: 1,
	})
	require.NoError(t, err)
	headlineOnly, err := billingceiling.RateFromSnapshot(snapshot, billingceiling.Observed{
		PromptTokens: 4, CompletionTokens: 91, Requests: 1,
	})
	require.NoError(t, err)
	require.True(t, wantAll.GreaterThan(headlineOnly),
		"the test catalog must price the cache classes, or this test proves nothing")

	stored := stubs.resolutions[ticket.ExecutionID]
	require.True(t, stored.Money.RatedActual.Equal(wantAll),
		"rated %s, want %s: the cache classes must be priced on their own catalog lines, "+
			"not dropped (headline-only would be %s)", stored.Money.RatedActual, wantAll, headlineOnly)
	require.True(t, stored.Money.CustomerCharge.GreaterThan(headlineOnly),
		"the customer charge %s must exceed the headline-only rate %s", stored.Money.CustomerCharge, headlineOnly)
	require.Equal(t, 1, stubs.usage)
	require.Equal(t, 120000, stubs.lastUsage.CacheReadTokens)
	require.Equal(t, 8000, stubs.lastUsage.CacheWriteTokens)
}

func TestSettleOnANilGateIsInert(t *testing.T) {
	var gate *creditgate.Gate
	report, err := gate.Settle(context.Background(), creditgate.Ticket{}, settleOutcome())
	require.NoError(t, err)
	require.False(t, report.Settled)
	require.False(t, report.LimitSettled)
	require.False(t, errors.Is(err, context.Canceled))
}

func TestSettleCarriesTheCredentialAttribution(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	gate := settlingGate(t, r, stubs)
	ticket := admitAndDispatch(t, r, gate)

	poolRow := int64(41)
	out := settleOutcome()
	out.Usage = usagetracking.UsageEvent{Model: "claude-sonnet-4-5", Provider: "anthropic",
		CredentialSource: "pool", PoolCredentialID: &poolRow}
	_, err := gate.Settle(context.Background(), ticket, out)
	require.NoError(t, err)
	require.NotNil(t, stubs.lastUsage.CredentialSource)
	require.Equal(t, "pool", *stubs.lastUsage.CredentialSource)
	require.NotNil(t, stubs.lastUsage.PoolCredentialID)
	require.Equal(t, poolRow, *stubs.lastUsage.PoolCredentialID)

	ticket2 := admitAndDispatch(t, r, gate)
	_, err = gate.Settle(context.Background(), ticket2, settleOutcome())
	require.NoError(t, err)
	require.Nil(t, stubs.lastUsage.CredentialSource)
	require.Nil(t, stubs.lastUsage.PoolCredentialID)
}

type unavailableSettlementEvidence struct {
	writes   int
	deadline time.Time
}

func (e *unavailableSettlementEvidence) Remember(ctx context.Context, _ uuid.UUID, _ billingsettle.SettleRequest) (*billingsettle.SettleRequest, error) {
	e.writes++
	e.deadline, _ = ctx.Deadline()
	return nil, context.DeadlineExceeded
}
func (*unavailableSettlementEvidence) Recall(context.Context, uuid.UUID) (*billingsettle.SettleRequest, error) {
	return nil, nil
}

func TestEvidenceStorageFailureStillAttemptsAtomicSettlement(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	evidence := &unavailableSettlementEvidence{}
	gate := settlingGate(t, r, stubs, evidence)
	ticket := admitAndDispatch(t, r, gate)
	started := time.Now()
	report, err := gate.Settle(context.Background(), ticket, settleOutcome())
	require.NoError(t, err)
	require.True(t, report.Settled)
	require.Equal(t, 1, evidence.writes)
	require.Equal(t, 1, stubs.usage)
	require.Equal(t, 1, stubs.envelopes)
	require.True(t, evidence.deadline.Before(stubs.settleDeadline))
	require.WithinDuration(t, started.Add(30*time.Second), stubs.settleDeadline, time.Second)
}
func TestInvalidEvidenceDoesNotFallThroughToSettlement(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	stubs := newSettleStubs()
	evidence := &unavailableSettlementEvidence{}
	gate := settlingGate(t, r, stubs, evidence)
	ticket := admitAndDispatch(t, r, gate)
	obs := settleOutcome()
	obs.Outcome = billingsettle.Outcome("invalid")
	report, err := gate.Settle(context.Background(), ticket, obs)
	require.Error(t, err)
	require.False(t, report.Settled)
	require.Zero(t, evidence.writes)
	require.Zero(t, stubs.usage)
	require.Zero(t, stubs.envelopes)
}

type progressEvidence struct {
	kept chan billingsettle.SettleRequest
}

func (e progressEvidence) Remember(_ context.Context, _ uuid.UUID, req billingsettle.SettleRequest) (*billingsettle.SettleRequest, error) {
	e.kept <- req
	return &req, nil
}
func (progressEvidence) Recall(context.Context, uuid.UUID) (*billingsettle.SettleRequest, error) {
	return nil, nil
}

func TestRecordProgressKeepsTheUsageReportedSoFar(t *testing.T) {
	r := buildRig(t, newPeer(), billing.CeilingAuthority)
	evidence := progressEvidence{kept: make(chan billingsettle.SettleRequest, 2)}
	gate := settlingGate(t, r, newSettleStubs(), evidence)
	ticket := admitAndDispatch(t, r, gate)

	gate.RecordProgress(context.Background(), ticket, settleOutcome())
	progress := <-evidence.kept
	require.True(t, progress.Provisional)
	require.Equal(t, billingcontract.EvidencePartial, progress.Observed.EvidenceKind)
	require.Equal(t, 100, progress.Observed.PromptTokens)

	_, err := gate.Settle(context.Background(), ticket, settleOutcome())
	require.NoError(t, err)
	final := <-evidence.kept
	require.False(t, final.Provisional)
	require.True(t, final.Observed.RatedActual.Equal(progress.Observed.RatedActual), "both are rated from the same snapshot")

	gate.RecordProgress(context.Background(), creditgate.Ticket{}, settleOutcome())
	require.Empty(t, evidence.kept, "a request billing never admitted keeps nothing")
}
