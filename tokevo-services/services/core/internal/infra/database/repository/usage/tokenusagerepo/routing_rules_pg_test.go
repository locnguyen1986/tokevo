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

func TestRoutingSnapshotComparesEachRulePostgres(test *testing.T) {
	db := analyticsTestDB(test)
	repository := &TokenUsageGormRepository{db: db}
	now := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	failed := int16(502)
	var rows []*tokenusage.TokenUsage
	for i, route := range []string{
		`{"tier":"fast","reason":"rule","rule":"small","rule_mode":"canary"}`,
		`{"tier":"fast","reason":"rule","rule":"small","rule_mode":"canary"}`,
		`{"tier":"frontier","reason":"classified","rule_trials":[{"rule":"small","outcome":"control","model":"mock/small","cost_usd":"0.25"},{"rule":"next","outcome":"shadow"}]}`,
		`{"tier":"frontier","reason":"classified","rule_trials":[{"rule":"small","outcome":"control","model":"mock/small"}]}`,
		`{"tier":"frontier","reason":"classified","rule_trials":{"rule":"not a list"}}`,
	} {
		id, doc := fmt.Sprintf("routing-rule-%d", i), `{"model_route":`+route+`}`
		row := &tokenusage.TokenUsage{UserID: "930001", Provider: "synthetic", Model: "mock/x", Source: "proxy", RequestID: &id,
			CostBasis: "catalog_estimate", EstimatedCostUSD: decimal.New(1, 0), TotalTokens: 10, PromptTokens: 5, CompletionTokens: 5,
			CreatedAt: now, RoutingDecision: &doc}
		if i == 1 {
			row.Status = &failed
		}
		rows = append(rows, row)
	}
	_, err := repository.CreateBatchWithRollups(context.Background(), rows)
	require.NoError(test, err)

	got, err := repository.RoutingSnapshot(context.Background(), tokenusage.AnalyticsQuery{
		Scope: tokenusage.AnalyticsScope{UserID: "930001"}, StartDate: now.Add(-time.Hour), EndDate: now.Add(time.Hour),
	}, routinginsights.GranularityHour, routinginsights.Options{})
	require.NoError(test, err)
	require.Equal(test, int64(5), got.Totals.Requests)
	byKey := map[string]string{}
	for _, r := range got.ByRule {
		byKey[r.Rule+" "+r.Outcome] = fmt.Sprintf("%d requests $%s, %d failed; %d priced $%s against $%s",
			r.Requests, r.SpendUSD, r.Errors, r.PricedRequests, r.PricedSpendUSD, r.RuleCostUSD)
	}
	require.Equal(test, map[string]string{
		"small canary":  "2 requests $2, 1 failed; 0 priced $0 against $0",
		"small control": "2 requests $2, 0 failed; 1 priced $1 against $0.25",
		"next shadow":   "1 requests $1, 0 failed; 0 priced $0 against $0",
	}, byKey)
}
