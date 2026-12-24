package usage

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/responses"
)

const (
	metricsSeriesLimit   = 500
	metricsCacheTTL      = 30 * time.Second
	metricsCacheEntries  = 1024
	metricsLatencyWindow = 5 * time.Minute
)

var metricsLabels = map[tokenusage.BreakdownDimension][]string{
	tokenusage.BreakdownModel:    {"model"},
	tokenusage.BreakdownProvider: {"provider"},
	tokenusage.BreakdownTeam:     {"team", "team_name"},
	tokenusage.BreakdownAPIKey:   {"api_key"},
}

type usageMetrics struct {
	by      tokenusage.BreakdownDimension
	usage   *tokenusage.BreakdownPage
	today   *tokenusage.AnalyticsReliability
	recent  *tokenusage.AnalyticsReliability
	expires time.Time
}

type usageMetricsCache struct {
	mu      sync.Mutex
	entries map[string]*usageMetrics
}

func (c *usageMetricsCache) get(key string, now time.Time) *usageMetrics {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.entries[key]; m != nil && now.Before(m.expires) {
		return m
	}
	return nil
}

func (c *usageMetricsCache) put(key string, m *usageMetrics) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= metricsCacheEntries {
		c.entries = map[string]*usageMetrics{}
	}
	c.entries[key] = m
}

// OrgUsageMetrics godoc
// @Summary Usage of the active organization for Prometheus and Grafana
// @Description Text in the Prometheus or OpenMetrics format. Requests, tokens and cost count from the start of the UTC month, errors from the start of the UTC day; a counter that goes back to zero is a reset, which rate() and increase() handle. Latency covers the last five minutes. Answers are kept for 30 seconds.
// @Tags Usage
// @Produce plain
// @Security BearerAuth
// @Param by query string false "Split requests, tokens and cost by model (default), provider, team or api_key"
// @Success 200 {string} string "metrics"
// @Failure 400 {object} map[string]string
// @Failure 403 {object} map[string]string
// @Router /v1/admin/active-org/usage/metrics [get]
func (h *UsageHandler) OrgUsageMetrics(c *gin.Context) {
	orgID, ok := requireActiveOrg(c)
	if !ok {
		return
	}
	by := tokenusage.BreakdownDimension(strings.TrimSpace(c.DefaultQuery("by", string(tokenusage.BreakdownModel))))
	if metricsLabels[by] == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "by must be one of model, provider, team, api_key"})
		return
	}
	now := time.Now().UTC()
	key := fmt.Sprintf("%d/%s", orgID, by)
	snapshot := h.metrics.get(key, now)
	if snapshot == nil {
		loaded, err := h.loadUsageMetrics(c.Request.Context(), orgID, by, now)
		if err != nil {
			responses.HandleError(c, err, "failed to read usage metrics")
			return
		}
		snapshot = loaded
		h.metrics.put(key, snapshot)
	}
	registry := prometheus.NewRegistry()
	registry.MustRegister(snapshot)
	c.Header("Cache-Control", "no-store")
	promhttp.HandlerFor(registry, promhttp.HandlerOpts{EnableOpenMetrics: true}).ServeHTTP(c.Writer, c.Request)
}

func (h *UsageHandler) loadUsageMetrics(ctx context.Context, orgID uint, by tokenusage.BreakdownDimension, now time.Time) (*usageMetrics, error) {
	scope := tokenusage.AnalyticsScope{OrganizationID: &orgID}
	today := now.Truncate(24 * time.Hour)
	tomorrow := today.AddDate(0, 0, 1)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	usage, err := h.usageService.GetAnalyticsBreakdown(ctx, tokenusage.AnalyticsQuery{Scope: scope, StartDate: month, EndDate: tomorrow}, by, tokenusage.BreakdownSortCost, metricsSeriesLimit, 0)
	if err != nil {
		return nil, err
	}
	outcomes, err := h.usageService.GetAnalyticsReliability(ctx, tokenusage.AnalyticsQuery{Scope: scope, StartDate: today, EndDate: tomorrow})
	if err != nil {
		return nil, err
	}
	recent, err := h.usageService.GetAnalyticsReliability(ctx, tokenusage.AnalyticsQuery{Scope: scope, StartDate: now.Add(-metricsLatencyWindow), EndDate: now})
	if err != nil {
		return nil, err
	}
	return &usageMetrics{by: by, usage: usage, today: outcomes, recent: recent, expires: now.Add(metricsCacheTTL)}, nil
}

func (m *usageMetrics) Describe(ch chan<- *prometheus.Desc) {
	prometheus.DescribeByCollect(m, ch)
}

func (m *usageMetrics) Collect(ch chan<- prometheus.Metric) {
	labels := metricsLabels[m.by]
	requests := prometheus.NewDesc("tokevo_usage_requests_total", "Requests since the start of the UTC month.", labels, nil)
	tokens := prometheus.NewDesc("tokevo_usage_tokens_total", "Tokens since the start of the UTC month.", append(append([]string{}, labels...), "type"), nil)
	cost := prometheus.NewDesc("tokevo_usage_cost_usd_total", "Usage cost in US dollars since the start of the UTC month. Not a wallet debit.", labels, nil)
	for _, row := range m.usage.Rows {
		values := []string{row.Key}
		if len(labels) > 1 {
			values = append(values, row.Label)
		}
		for i := range values {
			values[i] = strings.ToValidUTF8(values[i], "")
		}
		ch <- prometheus.MustNewConstMetric(requests, prometheus.CounterValue, float64(row.RequestCount), values...)
		ch <- prometheus.MustNewConstMetric(tokens, prometheus.CounterValue, float64(row.TotalPromptTokens), append(append([]string{}, values...), "input")...)
		ch <- prometheus.MustNewConstMetric(tokens, prometheus.CounterValue, float64(row.TotalCompletionTokens), append(append([]string{}, values...), "output")...)
		ch <- prometheus.MustNewConstMetric(cost, prometheus.CounterValue, row.EstimatedCostUSD.InexactFloat64(), values...)
	}
	gauge := func(name, help string, value float64, labelled ...string) {
		names, values := []string(nil), []string(nil)
		if len(labelled) == 2 {
			names, values = labelled[:1], labelled[1:]
		}
		ch <- prometheus.MustNewConstMetric(prometheus.NewDesc(name, help, names, nil), prometheus.GaugeValue, value, values...)
	}
	gauge("tokevo_usage_series_omitted", "Rows left out because there are too many to list.", float64(max(m.usage.Total-int64(len(m.usage.Rows)), 0)))

	failures := prometheus.NewDesc("tokevo_usage_errors_total", "Failed requests since the start of the UTC day.", []string{"error_class"}, nil)
	classified := int64(0)
	for _, class := range m.today.Errors {
		classified += class.Count
		ch <- prometheus.MustNewConstMetric(failures, prometheus.CounterValue, float64(class.Count), strings.ToValidUTF8(class.ErrorClass, ""))
	}
	if rest := m.today.ErrorCount - classified; rest > 0 || len(m.today.Errors) == 0 {
		ch <- prometheus.MustNewConstMetric(failures, prometheus.CounterValue, float64(max(rest, 0)), "other")
	}

	for quantile, value := range map[string]*float64{"0.5": m.recent.P50DurationMS, "0.95": m.recent.P95DurationMS, "0.99": m.recent.P99DurationMS} {
		if value != nil {
			gauge("tokevo_usage_request_duration_seconds", "Request duration over the last five minutes.", *value/1000, "quantile", quantile)
		}
	}
	if m.recent.P95TTFTMS != nil {
		gauge("tokevo_usage_time_to_first_token_seconds", "Time to the first token over the last five minutes.", *m.recent.P95TTFTMS/1000, "quantile", "0.95")
	}
}
