package migrationtest

import (
	"context"
	"testing"

	"github.com/rs/zerolog"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingsettle"
)

// The final report replaces what was kept while the answer was running, and
// nothing that arrives late replaces the final report.
func TestSettlementProgressIsReplacedByTheFinalReportOnly(t *testing.T) {
	s := newSettlementStack(t)
	ctx := context.Background()
	settler := billingsettle.NewSettler(billingsettle.Deps{Attempts: s.attempts, UOW: s.uow, Resolutions: s.settle,
		Observations: s.settle, Evidence: s.settle, Limits: &noopLimits{}, Outbox: s.outbox,
		Breaker: breakerTripper{b: s.breaker}, Clock: s.clock}, zerolog.Nop())
	a := s.admit(t, billingcontract.AdmissionCreditAuthorized, "1")
	kept := func() *billingsettle.SettleRequest {
		req, err := s.settle.Recall(ctx, a.ExecutionID)
		require.NoError(t, err)
		require.NotNil(t, req)
		return req
	}

	require.NoError(t, settler.RememberProgress(ctx, a, e2eObserved("0.1"), "openai", "pv-1"))
	require.NoError(t, settler.RememberProgress(ctx, a, e2eObserved("0.2"), "openai", "pv-1"))
	require.True(t, kept().Provisional)
	require.True(t, kept().Observed.RatedActual.Equal(decimal.RequireFromString("0.2")))

	saved, err := settler.Remember(ctx, billingsettle.SettleRequest{Attempt: a, Outcome: billingsettle.OutcomeProviderSuccess,
		Observed: e2eObserved("0.5"), ServingProvider: "openai", Now: s.clock.Now()})
	require.NoError(t, err)
	require.False(t, saved.Provisional)
	require.True(t, saved.Observed.RatedActual.Equal(decimal.RequireFromString("0.5")))

	require.NoError(t, settler.RememberProgress(ctx, a, e2eObserved("0.3"), "openai", "pv-1"))
	require.False(t, kept().Provisional)
	require.True(t, kept().Observed.RatedActual.Equal(decimal.RequireFromString("0.5")))
}
