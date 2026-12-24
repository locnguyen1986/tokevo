package usage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"tokevo/contract"
	"tokevo/core/internal/domain/usage/tokenusage"
)

type metricsRepo struct {
	stubTokenUsageRepo
	breakdowns []tokenusage.AnalyticsQuery
	windows    []time.Duration
	quiet      bool
}

func (r *metricsRepo) GetAnalyticsBreakdown(_ context.Context, q tokenusage.AnalyticsQuery, by tokenusage.BreakdownDimension, _ tokenusage.BreakdownSort, _, _ int) ([]tokenusage.BreakdownRow, int64, error) {
	r.breakdowns = append(r.breakdowns, q)
	if r.quiet {
		return nil, 0, nil
	}
	row := tokenusage.BreakdownRow{Key: "acme/\"fast\"\xff", RequestCount: 12, TotalPromptTokens: 900, TotalCompletionTokens: 100, EstimatedCostUSD: decimal.RequireFromString("0.25")}
	if by == tokenusage.BreakdownTeam {
		row.Key, row.Label = "7", "Core"
	}
	return []tokenusage.BreakdownRow{row}, 3, nil
}

func (r *metricsRepo) GetAnalyticsReliability(_ context.Context, q tokenusage.AnalyticsQuery) (tokenusage.AnalyticsReliability, error) {
	r.windows = append(r.windows, q.EndDate.Sub(q.StartDate))
	if r.quiet {
		return tokenusage.AnalyticsReliability{}, nil
	}
	p95 := 1500.0
	return tokenusage.AnalyticsReliability{RequestCount: 12, ErrorCount: 5, P95DurationMS: &p95, P95TTFTMS: &p95,
		Errors: []tokenusage.ErrorClassCount{{ErrorClass: "rate_limited", Count: 3}}}, nil
}

func scrapeUsage(t *testing.T, h *UsageHandler, org int64, query, accept string) *httptest.ResponseRecorder {
	t.Helper()
	router := gin.New()
	router.GET("/metrics", func(c *gin.Context) {
		contract.SetAuthorizedRequest(c, contract.AuthorizedRequest{Principal: contract.Principal{ID: 9, OrgID: org}})
	}, h.OrgUsageMetrics)
	req := httptest.NewRequest(http.MethodGet, "/metrics"+query, http.NoBody)
	req.Header.Set("Accept", accept)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func metricsHandler(repo tokenusage.Repository) *UsageHandler {
	return NewUsageHandler(tokenusage.NewService(repo), nil, nil, nil, nil, nil, nil, nil, nil, nil)
}

func TestOrgUsageMetrics(t *testing.T) {
	repo := &metricsRepo{}
	h := metricsHandler(repo)
	rec := scrapeUsage(t, h, 42, "", "")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, line := range []string{
		`tokevo_usage_requests_total{model="acme/\"fast\""} 12`,
		`tokevo_usage_tokens_total{model="acme/\"fast\"",type="input"} 900`,
		`tokevo_usage_tokens_total{model="acme/\"fast\"",type="output"} 100`,
		`tokevo_usage_cost_usd_total{model="acme/\"fast\""} 0.25`,
		`tokevo_usage_series_omitted 2`,
		`tokevo_usage_errors_total{error_class="rate_limited"} 3`,
		`tokevo_usage_errors_total{error_class="other"} 2`,
		`tokevo_usage_request_duration_seconds{quantile="0.95"} 1.5`,
		`tokevo_usage_time_to_first_token_seconds{quantile="0.95"} 1.5`,
	} {
		if !strings.Contains(rec.Body.String(), line+"\n") {
			t.Errorf("missing %s in\n%s", line, rec.Body.String())
		}
	}
	q := repo.breakdowns[0]
	if *q.Scope.OrganizationID != 42 || q.StartDate.Day() != 1 || !tokenusage.DayAligned(q.StartDate, q.EndDate) {
		t.Errorf("month window %+v", q)
	}
	if repo.windows[0] != 24*time.Hour || repo.windows[1] != metricsLatencyWindow {
		t.Errorf("windows %v", repo.windows)
	}

	if rec := scrapeUsage(t, h, 42, "", "application/openmetrics-text; version=1.0.0"); !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/openmetrics-text") || !strings.HasSuffix(rec.Body.String(), "# EOF\n") {
		t.Errorf("openmetrics %s", rec.Header().Get("Content-Type"))
	}
	if len(repo.breakdowns) != 1 {
		t.Errorf("a second scrape within 30 seconds read the database again: %d", len(repo.breakdowns))
	}
	scrapeUsage(t, h, 43, "", "")
	if len(repo.breakdowns) != 2 || *repo.breakdowns[1].Scope.OrganizationID != 43 {
		t.Errorf("another organization got a kept answer: %+v", repo.breakdowns)
	}
	if rec := scrapeUsage(t, h, 42, "?by=team", ""); !strings.Contains(rec.Body.String(), `tokevo_usage_requests_total{team="7",team_name="Core"} 12`) {
		t.Errorf("by team:\n%s", rec.Body.String())
	}
}

func TestOrgUsageMetricsRefusalsAndQuiet(t *testing.T) {
	h := metricsHandler(&metricsRepo{quiet: true})
	for _, by := range []string{"user", "tag", "agent", "nonsense"} {
		if rec := scrapeUsage(t, h, 42, "?by="+by, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("by=%s: %d", by, rec.Code)
		}
	}
	if rec := scrapeUsage(t, h, 0, "", ""); rec.Code != http.StatusForbidden {
		t.Errorf("no organization: %d", rec.Code)
	}
	rec := scrapeUsage(t, h, 42, "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `tokevo_usage_errors_total{error_class="other"} 0`) {
		t.Errorf("quiet organization: %d\n%s", rec.Code, rec.Body.String())
	}
}
