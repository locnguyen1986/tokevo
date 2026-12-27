package tokenusagerepo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestWasteGivesEachRequestOneReasonPostgres(t *testing.T) {
	db := analyticsTestDB(t)
	require.NoError(t, db.Exec(`INSERT INTO organizations(id, public_id, name, slug) VALUES (1,'org_one','One','one'),(2,'org_two','Two','two')`).Error)
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	n := 0
	add := func(org int64, user, session, model string, minute, input int, cost string, set func(*tokenusage.TokenUsage)) {
		n++
		id, client := fmt.Sprintf("waste-%d", n), "claude-code"
		row := &tokenusage.TokenUsage{UserID: user, OrganizationID: &org, Model: model, Provider: "p", Source: "proxy", RequestID: &id, ClientName: &client, CostBasis: "catalog_estimate",
			EstimatedCostUSD: decimal.RequireFromString(cost), PromptTokens: input - 500, CacheReadTokens: 500, CreatedAt: start.Add(time.Duration(minute) * time.Minute)}
		if session != "" {
			row.ClientSessionID = &session
		}
		if set != nil {
			set(row)
		}
		require.NoError(t, db.Create(row).Error)
	}
	class := func(name string) func(*tokenusage.TokenUsage) {
		return func(r *tokenusage.TokenUsage) { r.ErrorClass = &name }
	}
	finish := func(name string) func(*tokenusage.TokenUsage) {
		return func(r *tokenusage.TokenUsage) { r.FinishReason = &name }
	}
	add(1, "7", "s1", "large", 0, 2000, "1", nil)
	add(1, "7", "s1", "large", 5, 2000, "1", nil)
	add(1, "7", "s1", "large", 9, 2000, "1", finish("length"))
	add(1, "7", "s1", "large", 30, 2000, "1", nil)
	add(1, "8", "s1", "large", 31, 2000, "1", nil)
	add(1, "7", "s1", "small", 31, 2000, "1", nil)
	add(1, "7", "s2", "large", 0, 3000, "4", class("upstream_error"))
	add(1, "7", "s2", "large", 1, 3000, "8", nil)
	add(1, "7", "s2", "large", 2, 600, "0.5", nil)
	add(1, "7", "s2", "large", 3, 600, "0.5", nil)
	add(1, "7", "", "large", 4, 5000, "0.25", class("client_cancelled"))
	add(1, "7", "", "large", 5, 5000, "0.75", finish("max_tokens"))
	add(1, "7", "", "large", 6, 5000, "0.75", nil)
	add(1, "7", "s3", "large", 6, 5000, "0", class("timeout"))
	add(2, "7", "s1", "large", 6, 2000, "99", nil)

	org := uint(1)
	q := tokenusage.AnalyticsQuery{Scope: tokenusage.AnalyticsScope{OrganizationID: &org}, StartDate: start, EndDate: start.AddDate(0, 0, 1)}
	out, err := tokenusage.NewService(&TokenUsageGormRepository{db: db}).GetAnalyticsWaste(context.Background(), q, true)
	require.NoError(t, err)
	got := map[string]string{}
	for _, r := range out.Reasons {
		got[r.Key] = fmt.Sprintf("%d %s", r.Requests, r.CostUSD)
	}
	require.Equal(t, map[string]string{"failed": "1 4", "cancelled": "1 0.25", "repeated": "2 2", "cut_short": "1 0.75"}, got,
		"another person, model, organization, a small request, a failure before it or a longer gap is no repeat")
	require.Equal(t, "20.75", out.SpendUSD.String())
	require.Equal(t, "7", out.WasteUSD.String())
	require.InDelta(t, 0.337349, *out.Share, 1e-9)
	require.Len(t, out.ByModel, 1)
	require.Equal(t, "claude-code", out.ByClient[0].Key)
	require.Len(t, out.Sessions, 2, "a session without waste is not listed")
	first, second := out.Sessions[0], out.Sessions[1]
	require.Equal(t, []string{"s2", "failed", "4", "13", "7"}, []string{first.ClientSessionID, first.MainReason, first.WasteUSD.String(), first.SpendUSD.String(), first.UserID})
	require.Equal(t, []string{"s1", "repeated", "2", "5"}, []string{second.ClientSessionID, second.MainReason, second.WasteUSD.String(), second.SpendUSD.String()})

	out, err = tokenusage.NewService(&TokenUsageGormRepository{db: db}).GetAnalyticsWaste(context.Background(), q, false)
	require.NoError(t, err)
	require.Empty(t, out.Sessions)
	require.Equal(t, "7", out.WasteUSD.String())
}
