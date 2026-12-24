package tokenusagerepo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/insights/routinginsights"
	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestEscalationSpendCountsMovedUpRequestsPostgres(t *testing.T) {
	repository := &TokenUsageGormRepository{db: analyticsTestDB(t)}
	now := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	org := int64(930101)
	var rows []*tokenusage.TokenUsage
	for i, doc := range []string{
		`{"model_route":{"tier":"balanced","reason":"tool_failures_escalated"}}`,
		`{"model_route":{"tier":"fast","reason":"classified","escalation_held":"max_turns"}}`,
		`{"model_route":{"tier":"fast","reason":"classified"}}`,
		`{}`,
	} {
		id := fmt.Sprintf("escalation-%d", i)
		rows = append(rows, &tokenusage.TokenUsage{UserID: "930101", OrganizationID: &org, Provider: "synthetic", Model: "mock/x", Source: "proxy",
			RequestID: &id, CostBasis: "catalog_estimate", EstimatedCostUSD: decimal.New(1, 0), CreatedAt: now, RoutingDecision: &doc})
	}
	_, err := repository.CreateBatchWithRollups(context.Background(), rows)
	require.NoError(t, err)

	got, err := repository.EscalationSpend(context.Background(), uint(org), 0, now.Add(-time.Hour))
	require.NoError(t, err)
	require.Equal(t, "3 3 1", fmt.Sprint(got.Requests, " ", got.Total, " ", got.Escalated))
	none, err := repository.EscalationSpend(context.Background(), 0, 930101, now.Add(-time.Hour))
	require.NoError(t, err)
	require.Zero(t, none.Requests)

	report, err := repository.RoutingSnapshot(context.Background(), tokenusage.AnalyticsQuery{
		Scope: tokenusage.AnalyticsScope{UserID: "930101"}, StartDate: now.Add(-time.Hour), EndDate: now.Add(time.Hour),
	}, routinginsights.GranularityHour, routinginsights.Options{})
	require.NoError(t, err)
	require.Equal(t, int64(1), report.ToolFailures.Escalated)
	require.Equal(t, int64(1), report.ToolFailures.Held)
	require.Equal(t, "1", report.ToolFailures.EscalatedSpendUSD.String())
}
