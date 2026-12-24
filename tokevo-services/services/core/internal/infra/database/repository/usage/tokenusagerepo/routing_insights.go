package tokenusagerepo

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/insights/routinginsights"
	"tokevo/core/internal/domain/usage/tokenusage"
)

func NewRoutingInsightsRepository(db *gorm.DB) routinginsights.Repository {
	return &TokenUsageGormRepository{db: db}
}

const answeredRow = `r.error_class IS DISTINCT FROM 'fallback'`

const scannedRows = `
SELECT COUNT(*) FILTER (WHERE r.source IN ('proxy', 'passthrough', 'image')) AS all_requests,
       COALESCE(array_agg(r.id) FILTER (WHERE r.routing_decision->'model_route' IS NOT NULL), '{}') AS routed_ids
FROM token_usage r
WHERE r.created_at >= ? AND r.created_at < ? AND ` + answeredRow + `%s`

const routedRows = `
SELECT r.created_at, r.model::text AS model, r.estimated_cost_usd, r.total_tokens, r.duration_ms, r.time_to_first_token_ms,
  (r.status >= 400 OR NULLIF(r.error_class, '') IS NOT NULL) AS failed,
  (r.finish_reason IN ('length', 'max_tokens', 'max_output_tokens')) AS truncated,
  COALESCE(mr->>'tier', '') AS tier,
  COALESCE(mr->>'reason', '') AS reason,
  COALESCE(mr->>'classifier', '') AS classifier,
  COALESCE(mr->>'task', '') AS task,
  COALESCE(jsonb_typeof(mr->'task_applied') = 'boolean' AND (mr->>'task_applied')::boolean, false) AS task_applied,
  COALESCE(mr->>'picked_by', '') AS picked_by,
  COALESCE(mr->>'policy_scope', '') AS policy_scope,
  CASE WHEN jsonb_typeof(mr->'policy_version') = 'number' THEN (mr->>'policy_version')::int END AS policy_version,
  CASE WHEN jsonb_typeof(mr->'tier_rank') = 'number' THEN (mr->>'tier_rank')::int END AS tier_rank,
  CASE WHEN jsonb_typeof(mr->'confidence') = 'number' THEN (mr->>'confidence')::float8 END AS confidence,
  CASE WHEN jsonb_typeof(mr->'baseline_cost_usd') IN ('string', 'number')
        AND (mr->>'baseline_cost_usd') ~ '^-{0,1}[0-9]+(\.[0-9]+){0,1}$'
       THEN (mr->>'baseline_cost_usd')::numeric END AS baseline_cost,
  COALESCE(jsonb_typeof(mr->'cached') = 'boolean' AND (mr->>'cached')::boolean, false) AS cached,
  CASE WHEN jsonb_typeof(mr->'classifier_input_tokens') = 'number' THEN (mr->>'classifier_input_tokens')::bigint END AS cls_tokens,
  CASE WHEN jsonb_typeof(mr->'classifier_latency_ms') = 'number' THEN (mr->>'classifier_latency_ms')::float8 END AS cls_ms,
  COALESCE(r.request_id, '') AS request_id,
  COALESCE(jsonb_typeof(mr->'correction') = 'boolean' AND (mr->>'correction')::boolean, false) AS correction,
  CASE WHEN jsonb_typeof(mr->'correction_probability') = 'number' THEN (mr->>'correction_probability')::float8 END AS correction_p,
  COALESCE(jsonb_typeof(mr->'sticky') = 'boolean' AND (mr->>'sticky')::boolean, false) AS sticky,
  COALESCE(mr->>'previous_model', '') AS previous_model,
  COALESCE(mr->>'previous_tier', '') AS previous_tier,
  CASE WHEN jsonb_typeof(mr->'previous_tier_rank') = 'number' THEN (mr->>'previous_tier_rank')::int END AS previous_tier_rank,
  COALESCE(mr->>'escalation_held', '') AS escalation_held,
  mr->'rejected' AS rejected, mr->'rule_trials' AS rule_trials,
  COALESCE(mr->>'rule', '') AS rule, COALESCE(mr->>'rule_mode', '') AS rule_mode
FROM (SELECT r.created_at, r.model, r.estimated_cost_usd, r.total_tokens, r.duration_ms, r.time_to_first_token_ms, r.status,
             r.error_class, r.finish_reason, r.request_id, r.routing_decision->'model_route' AS mr
      FROM token_usage r
      WHERE r.created_at >= ? AND r.created_at < ? AND r.id = ANY((SELECT routed_ids FROM scanned)::bigint[])
        AND r.routing_decision->'model_route' IS NOT NULL%s
      OFFSET 0) r`

var routingGroupColumns = []string{"tier", "model", "reason", "conf_bucket", "policy_scope", "policy_version", "bucket", "classifier", "task", "picked_by",
	"previous_tier", "previous_tier_rank", "previous_model"}

func groupingMask(cols ...string) int {
	n := len(routingGroupColumns)
	mask := 1<<n - 1
	for _, c := range cols {
		for i, name := range routingGroupColumns {
			if name == c {
				mask &^= 1 << (n - 1 - i)
			}
		}
	}
	return mask
}

var (
	maskTotal      = groupingMask()
	maskTier       = groupingMask("tier")
	maskModel      = groupingMask("model")
	maskReason     = groupingMask("reason")
	maskConfidence = groupingMask("conf_bucket")
	maskPolicy     = groupingMask("policy_scope", "policy_version")
	maskSeries     = groupingMask("bucket", "tier")
	maskClassifier = groupingMask("classifier")
	maskTask       = groupingMask("task")
	maskTaskModel  = groupingMask("task", "model")
	maskPickedBy   = groupingMask("picked_by")
	maskPrevTier   = groupingMask("previous_tier", "previous_tier_rank")
	maskPrevModel  = groupingMask("previous_model")
)

type routingMetric struct {
	name, sqlType, expr string
	light               bool
}

var routingMetrics = []routingMetric{
	{"requests", "bigint", `COUNT(*)`, true},
	{"tokens", "bigint", `COALESCE(SUM(total_tokens), 0)`, false},
	{"spend_usd", "numeric", `COALESCE(SUM(estimated_cost_usd), 0)`, true},
	{"baseline_requests", "bigint", `COUNT(*) FILTER (WHERE baseline_cost IS NOT NULL)`, false},
	{"baseline_spend_usd", "numeric", `COALESCE(SUM(estimated_cost_usd) FILTER (WHERE baseline_cost IS NOT NULL), 0)`, true},
	{"baseline_cost_usd", "numeric", `COALESCE(SUM(baseline_cost), 0)`, true},
	{"errors", "bigint", `COUNT(*) FILTER (WHERE failed)`, false},
	{"truncated", "bigint", `COUNT(*) FILTER (WHERE truncated)`, false},
	{"cached", "bigint", `COUNT(*) FILTER (WHERE cached)`, false},
	{"escalated", "bigint", `COUNT(*) FILTER (WHERE reason = 'low_confidence_escalated')`, false},
	{"fallbacks", "bigint", `COUNT(*) FILTER (WHERE reason = 'classifier_failed')`, false},
	{"task_applied", "bigint", `COUNT(*) FILTER (WHERE task_applied)`, false},
	{"follow_ups", "bigint", `COUNT(*) FILTER (WHERE correction_p IS NOT NULL AND NOT cached)`, true},
	{"corrections", "bigint", `COUNT(*) FILTER (WHERE correction AND NOT cached)`, true},
	{"remembered", "bigint", `COUNT(*) FILTER (WHERE correction_p IS NOT NULL AND NOT cached AND previous_model <> '')`, false},
	{"correction_escalated", "bigint", `COUNT(*) FILTER (WHERE reason = 'correction_escalated' AND NOT cached)`, false},
	{"tool_escalated", "bigint", `COUNT(*) FILTER (WHERE reason = 'tool_failures_escalated')`, false},
	{"tool_escalated_usd", "numeric", `COALESCE(SUM(estimated_cost_usd) FILTER (WHERE reason = 'tool_failures_escalated'), 0)`, false},
	{"tool_held", "bigint", `COUNT(*) FILTER (WHERE escalation_held <> '')`, false},
	{"sticky", "bigint", `COUNT(*) FILTER (WHERE sticky)`, false},
	{"p50_latency_ms", "float8", `PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY duration_ms)`, false},
	{"p95_latency_ms", "float8", `PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY duration_ms)`, false},
	{"p50_ttft_ms", "float8", `PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY time_to_first_token_ms)`, false},
	{"avg_confidence", "float8", `AVG(confidence)`, false},
	{"classifier_calls", "bigint", `COUNT(*) FILTER (WHERE cls_tokens > 0)`, true},
	{"classifier_input_tokens", "numeric", `COALESCE(SUM(cls_tokens) FILTER (WHERE cls_tokens > 0), 0)`, true},
	{"classifier_p50_ms", "float8", `PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY cls_ms) FILTER (WHERE cls_tokens > 0)`, false},
	{"classifier_p95_ms", "float8", `PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY cls_ms) FILTER (WHERE cls_tokens > 0)`, false},
	{"tier_rank", "int", `MIN(tier_rank)`, false},
	{"first_seen", "timestamptz", `MIN(created_at)`, true},
	{"last_seen", "timestamptz", `MAX(created_at)`, true},
}

var routingDimensionTypes = []string{"text", "text", "text", "int", "text", "int", "timestamp", "text", "text", "text", "text", "int", "text"}

var routingEventColumns = [][2]string{{"ord", "bigint"}, {"at", "timestamptz"}, {"request_id", "text"}, {"probability", "float8"}, {"event_escalated", "boolean"}}

var (
	routingFullSets  = [][]string{{}, {"tier"}, {"model"}, {"task"}, {"task", "model"}}
	routingLightSets = [][]string{{"reason"}, {"conf_bucket"}, {"policy_scope", "policy_version"}, {"bucket", "tier"}, {"classifier"},
		{"picked_by"}, {"previous_tier", "previous_tier_rank"}, {"previous_model"}}
)

const (
	routingRejectionsMark  = -1
	routingCorrectionsMark = -2
	routingAllRequestsMark = -3
	routingRulesMark       = -4
)

func routingBranch(values map[string]string, tail string) string {
	var columns []string
	add := func(name, sqlType string) {
		if expr, ok := values[name]; ok {
			columns = append(columns, expr+" AS "+name)
		} else {
			columns = append(columns, "NULL::"+sqlType+" AS "+name)
		}
	}
	add("g", "int")
	for i, name := range routingGroupColumns {
		add(name, routingDimensionTypes[i])
	}
	for _, metric := range routingMetrics {
		add(metric.name, metric.sqlType)
	}
	for _, column := range routingEventColumns {
		add(column[0], column[1])
	}
	return "SELECT " + strings.Join(columns, ", ") + "\n" + tail
}

func routingGroupedBranch(sets [][]string, lightOnly bool) string {
	used := map[string]bool{}
	var setSQL []string
	for _, set := range sets {
		for _, column := range set {
			used[column] = true
		}
		setSQL = append(setSQL, "("+strings.Join(set, ", ")+")")
	}
	values := map[string]string{}
	n := len(routingGroupColumns)
	absent := 0
	var bits []string
	for i, column := range routingGroupColumns {
		if used[column] {
			values[column] = column
			bits = append(bits, fmt.Sprintf("(GROUPING(%s) << %d)", column, n-1-i))
		} else {
			absent |= 1 << (n - 1 - i)
		}
	}
	values["g"] = "(" + strings.Join(append(bits, strconv.Itoa(absent)), " | ") + ")"
	for _, metric := range routingMetrics {
		if metric.light || !lightOnly {
			values[metric.name] = metric.expr
		}
	}
	return routingBranch(values, "FROM routed GROUP BY GROUPING SETS ("+strings.Join(setSQL, ", ")+")")
}

func routingSnapshotSQL(trunc, scope string, recent bool) string {
	branches := []string{
		routingBranch(map[string]string{"g": strconv.Itoa(routingAllRequestsMark), "requests": "all_requests"}, "FROM scanned"),
		routingGroupedBranch(routingFullSets, false),
		routingGroupedBranch(routingLightSets, true),
		routingBranch(map[string]string{"g": strconv.Itoa(routingRejectionsMark), "model": "model", "tier": "tier", "reason": "reason",
			"requests": "requests", "ord": "ord"}, `FROM (SELECT model, tier, reason, requests, row_number() OVER (ORDER BY requests DESC, model ASC) AS ord
 FROM (SELECT COALESCE(rej->>'model', '') AS model, COALESCE(rej->>'tier', '') AS tier, COALESCE(rej->>'reason', '') AS reason, COUNT(*) AS requests
  FROM routed r
  CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(r.rejected) = 'array' THEN r.rejected ELSE '[]'::jsonb END) rej
  GROUP BY 1, 2, 3 ORDER BY requests DESC, model ASC LIMIT 50) rejections) rejections`),
		routingBranch(map[string]string{"g": strconv.Itoa(routingRulesMark), "model": "rule", "reason": "outcome", "requests": "COUNT(*)",
			"spend_usd": "COALESCE(SUM(estimated_cost_usd), 0)", "errors": "COUNT(*) FILTER (WHERE failed)",
			"baseline_requests":  "COUNT(rule_cost)",
			"baseline_spend_usd": "COALESCE(SUM(estimated_cost_usd) FILTER (WHERE rule_cost IS NOT NULL), 0)",
			"baseline_cost_usd":  "COALESCE(SUM(rule_cost), 0)"}, `FROM (SELECT r.estimated_cost_usd, r.failed, t.*
 FROM routed r
 CROSS JOIN LATERAL (
  SELECT r.rule AS rule, r.rule_mode AS outcome, NULL::numeric AS rule_cost WHERE r.rule <> ''
  UNION ALL
  SELECT COALESCE(tr->>'rule', ''), COALESCE(tr->>'outcome', ''),
   CASE WHEN tr->>'cost_usd' ~ '^[0-9]+(\.[0-9]+){0,1}$' THEN (tr->>'cost_usd')::numeric END
  FROM jsonb_array_elements(CASE WHEN jsonb_typeof(r.rule_trials) = 'array' THEN r.rule_trials ELSE '[]'::jsonb END) tr) t) rules
GROUP BY rule, outcome`),
	}
	if recent {
		branches = append(branches, routingBranch(map[string]string{"g": strconv.Itoa(routingCorrectionsMark), "ord": "ord", "at": "created_at",
			"request_id": "request_id", "previous_model": "previous_model", "previous_tier": "previous_tier", "model": "model", "tier": "tier",
			"task": "task", "probability": "correction_p", "event_escalated": "reason = 'correction_escalated'"},
			fmt.Sprintf(`FROM (SELECT *, row_number() OVER (ORDER BY created_at DESC) AS ord
 FROM (SELECT * FROM routed WHERE correction AND NOT cached ORDER BY created_at DESC LIMIT %d) latest) corrections`, routinginsights.MaxRecentCorrections)))
	}
	return fmt.Sprintf(`WITH scanned AS MATERIALIZED (%s),
routed AS MATERIALIZED (
SELECT x.*, CASE WHEN x.confidence IS NOT NULL THEN LEAST(width_bucket(x.confidence, 0, 1, 10), 10) END AS conf_bucket,
       date_trunc('%s', x.created_at AT TIME ZONE 'UTC') AS bucket
FROM (%s) x)
(%s)
ORDER BY g, ord, model, task, tier, bucket, reason, conf_bucket, policy_scope, policy_version, classifier, picked_by,
  previous_tier, previous_tier_rank, previous_model`, fmt.Sprintf(scannedRows, scope), trunc, fmt.Sprintf(routedRows, scope),
		strings.Join(branches, ")\nUNION ALL\n("))
}

type routingGroupRow struct {
	G             int        `gorm:"column:g"`
	Tier          *string    `gorm:"column:tier"`
	Model         *string    `gorm:"column:model"`
	Reason        *string    `gorm:"column:reason"`
	ConfBucket    *int       `gorm:"column:conf_bucket"`
	PolicyScope   *string    `gorm:"column:policy_scope"`
	PolicyVersion *int       `gorm:"column:policy_version"`
	Bucket        *time.Time `gorm:"column:bucket"`
	Classifier    *string    `gorm:"column:classifier"`
	Task          *string    `gorm:"column:task"`
	PickedBy      *string    `gorm:"column:picked_by"`
	PreviousTier  *string    `gorm:"column:previous_tier"`
	PreviousRank  *int       `gorm:"column:previous_tier_rank"`
	PreviousModel *string    `gorm:"column:previous_model"`

	Requests         int64           `gorm:"column:requests"`
	Tokens           int64           `gorm:"column:tokens"`
	SpendUSD         decimal.Decimal `gorm:"column:spend_usd"`
	BaselineRequests int64           `gorm:"column:baseline_requests"`
	BaselineSpendUSD decimal.Decimal `gorm:"column:baseline_spend_usd"`
	BaselineCostUSD  decimal.Decimal `gorm:"column:baseline_cost_usd"`
	Errors           int64           `gorm:"column:errors"`
	Truncated        int64           `gorm:"column:truncated"`
	Cached           int64           `gorm:"column:cached"`
	Escalated        int64           `gorm:"column:escalated"`
	Fallbacks        int64           `gorm:"column:fallbacks"`
	TaskApplied      int64           `gorm:"column:task_applied"`
	FollowUps        int64           `gorm:"column:follow_ups"`
	Corrections      int64           `gorm:"column:corrections"`
	Remembered       int64           `gorm:"column:remembered"`
	CorrEscalated    int64           `gorm:"column:correction_escalated"`
	ToolEscalated    int64           `gorm:"column:tool_escalated"`
	ToolEscalatedUSD decimal.Decimal `gorm:"column:tool_escalated_usd"`
	ToolHeld         int64           `gorm:"column:tool_held"`
	Sticky           int64           `gorm:"column:sticky"`
	P50LatencyMS     *float64        `gorm:"column:p50_latency_ms"`
	P95LatencyMS     *float64        `gorm:"column:p95_latency_ms"`
	P50TTFTMS        *float64        `gorm:"column:p50_ttft_ms"`
	AvgConfidence    *float64        `gorm:"column:avg_confidence"`

	ClassifierCalls       int64    `gorm:"column:classifier_calls"`
	ClassifierInputTokens int64    `gorm:"column:classifier_input_tokens"`
	ClassifierP50MS       *float64 `gorm:"column:classifier_p50_ms"`
	ClassifierP95MS       *float64 `gorm:"column:classifier_p95_ms"`

	TierRank  *int       `gorm:"column:tier_rank"`
	FirstSeen *time.Time `gorm:"column:first_seen"`
	LastSeen  *time.Time `gorm:"column:last_seen"`

	At             *time.Time `gorm:"column:at"`
	RequestID      *string    `gorm:"column:request_id"`
	Probability    *float64   `gorm:"column:probability"`
	EventEscalated *bool      `gorm:"column:event_escalated"`
}

func (g routingGroupRow) metrics() routinginsights.Metrics {
	return routinginsights.Metrics{
		Requests: g.Requests, Tokens: g.Tokens, SpendUSD: g.SpendUSD,
		BaselineRequests: g.BaselineRequests, BaselineSpendUSD: g.BaselineSpendUSD, BaselineCostUSD: g.BaselineCostUSD,
		Errors: g.Errors, Truncated: g.Truncated, Cached: g.Cached, Escalated: g.Escalated, Fallbacks: g.Fallbacks, TaskApplied: g.TaskApplied,
		P50LatencyMS: g.P50LatencyMS, P95LatencyMS: g.P95LatencyMS, P50TTFTMS: g.P50TTFTMS, AvgConfidence: g.AvgConfidence,
	}
}

func textOf(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (r *TokenUsageGormRepository) RoutingSnapshot(ctx context.Context, q tokenusage.AnalyticsQuery, g routinginsights.Granularity, opts routinginsights.Options) (routinginsights.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	trunc := "day"
	if g == routinginsights.GranularityHour {
		trunc = "hour"
	}
	var out routinginsights.Snapshot
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT set_config('plan_cache_mode', 'force_custom_plan', true), set_config('jit', 'off', true)").Error; err != nil {
			return err
		}
		scope, scopeArgs := rawScopeSQL(q.Scope, "r")
		window := append([]interface{}{q.StartDate, q.EndDate}, scopeArgs...)
		args := append(append([]interface{}{}, window...), window...)

		var rows []routingGroupRow
		if err := tx.Raw(routingSnapshotSQL(trunc, scope, opts.RecentCorrections), args...).Scan(&rows).Error; err != nil {
			return err
		}
		if opts.RecentCorrections {
			out.RecentCorrections = []routinginsights.CorrectionEvent{}
		}
		for _, row := range rows {
			switch row.G {
			case routingAllRequestsMark:
				out.AllRequests = row.Requests
			case routingRejectionsMark:
				out.Rejections = append(out.Rejections, routinginsights.Rejection{
					Model: textOf(row.Model), Tier: textOf(row.Tier), Reason: textOf(row.Reason), Requests: row.Requests,
				})
			case routingRulesMark:
				out.ByRule = append(out.ByRule, routinginsights.RuleRow{
					Rule: textOf(row.Model), Outcome: textOf(row.Reason), Requests: row.Requests, SpendUSD: row.SpendUSD, Errors: row.Errors,
					PricedRequests: row.BaselineRequests, PricedSpendUSD: row.BaselineSpendUSD, RuleCostUSD: row.BaselineCostUSD,
				})
			case routingCorrectionsMark:
				event := routinginsights.CorrectionEvent{
					RequestID: textOf(row.RequestID), PreviousModel: textOf(row.PreviousModel), PreviousTier: textOf(row.PreviousTier),
					Model: textOf(row.Model), Tier: textOf(row.Tier), Task: textOf(row.Task), Probability: row.Probability,
					Escalated: row.EventEscalated != nil && *row.EventEscalated,
				}
				if row.At != nil {
					event.At = *row.At
				}
				out.RecentCorrections = append(out.RecentCorrections, event)
			default:
				addRoutingGroup(&out, row)
			}
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, insightsError(ctx, err)
	}
	return out, nil
}

func addRoutingGroup(out *routinginsights.Snapshot, row routingGroupRow) {
	switch row.G {
	case maskTotal:
		out.Totals = row.metrics()
		out.Sessions = routinginsights.SessionMetrics{
			FollowUps: row.FollowUps, Corrections: row.Corrections, Remembered: row.Remembered,
			Escalated: row.CorrEscalated, Sticky: row.Sticky,
		}
		out.ToolFailures = routinginsights.ToolFailureMetrics{Escalated: row.ToolEscalated, EscalatedSpendUSD: row.ToolEscalatedUSD, Held: row.ToolHeld}
		out.Classifier = routinginsights.ClassifierMetrics{
			Calls: row.ClassifierCalls, InputTokens: row.ClassifierInputTokens,
			P50MS: row.ClassifierP50MS, P95MS: row.ClassifierP95MS,
		}
	case maskTier:
		rank := 0
		if row.TierRank != nil {
			rank = *row.TierRank
		}
		out.ByTier = append(out.ByTier, routinginsights.TierRow{Tier: textOf(row.Tier), Rank: rank, Metrics: row.metrics()})
	case maskModel:
		out.ByModel = append(out.ByModel, routinginsights.ModelRow{Model: textOf(row.Model), Metrics: row.metrics()})
	case maskReason:
		out.Reasons = append(out.Reasons, routinginsights.Count{Key: textOf(row.Reason), Requests: row.Requests})
	case maskConfidence:
		if row.ConfBucket != nil {
			out.Confidence = append(out.Confidence, routinginsights.ConfidenceBucket{Lower: float64(*row.ConfBucket-1) / 10, Requests: row.Requests})
		}
	case maskPolicy:
		pv := routinginsights.PolicyVersion{Scope: textOf(row.PolicyScope), Requests: row.Requests}
		if row.PolicyVersion != nil {
			pv.Version = *row.PolicyVersion
		}
		if row.FirstSeen != nil {
			pv.FirstSeen = row.FirstSeen.UTC()
		}
		if row.LastSeen != nil {
			pv.LastSeen = row.LastSeen.UTC()
		}
		out.Policies = append(out.Policies, pv)
	case maskSeries:
		if row.Bucket != nil {
			out.Series = append(out.Series, routinginsights.SeriesPoint{
				Bucket: row.Bucket.UTC(), Tier: textOf(row.Tier), Requests: row.Requests,
				SpendUSD: row.SpendUSD, BaselineCostUSD: row.BaselineCostUSD, BaselineSpend: row.BaselineSpendUSD,
			})
		}
	case maskTask:
		out.ByTask = append(out.ByTask, routinginsights.TaskRow{Task: textOf(row.Task), Metrics: row.metrics()})
	case maskTaskModel:
		out.TaskModels = append(out.TaskModels, routinginsights.TaskModelRow{Task: textOf(row.Task), Model: textOf(row.Model), Metrics: row.metrics()})
	case maskPrevTier:
		if row.FollowUps > 0 && textOf(row.PreviousTier) != "" {
			out.ByPreviousTier = append(out.ByPreviousTier, routinginsights.CorrectionRow{
				Tier: textOf(row.PreviousTier), Rank: row.PreviousRank, FollowUps: row.FollowUps, Corrections: row.Corrections,
			})
		}
	case maskPrevModel:
		if row.FollowUps > 0 && textOf(row.PreviousModel) != "" {
			out.ByPreviousModel = append(out.ByPreviousModel, routinginsights.CorrectionRow{
				Model: textOf(row.PreviousModel), FollowUps: row.FollowUps, Corrections: row.Corrections,
			})
		}
	case maskPickedBy:
		out.PickedBy = append(out.PickedBy, routinginsights.Count{Key: textOf(row.PickedBy), Requests: row.Requests})
	case maskClassifier:
		out.Classifiers = append(out.Classifiers, routinginsights.ClassifierRow{
			Classifier: textOf(row.Classifier), Calls: row.ClassifierCalls, InputTokens: row.ClassifierInputTokens,
		})
	}
}
