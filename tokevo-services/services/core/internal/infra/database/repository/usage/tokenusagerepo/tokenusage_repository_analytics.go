package tokenusagerepo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"tokevo/core/internal/domain/usage/tokenusage"
)

func applyRollupScope(q *gorm.DB, scope tokenusage.AnalyticsScope) *gorm.DB {
	if scope.UserID != "" {
		q = q.Where("user_id = ?", scope.UserID)
	}
	if scope.OrganizationID != nil {
		q = q.Where("organization_id = ?", *scope.OrganizationID)
	}
	if len(scope.TeamIDs) > 0 {
		q = q.Where("team_id IN ?", scope.TeamIDs)
	} else if scope.TeamID != nil {
		q = q.Where("team_id = ?", *scope.TeamID)
	}
	switch scope.APIKeyID {
	case "":
	case tokenusage.KeyFilterUnattributed:
		q = q.Where("api_key_id = ?", tokenusage.UnattributedKeySentinel)
	default:
		q = q.Where("api_key_id = ?", scope.APIKeyID)
	}
	switch scope.AgentID {
	case "":
	case tokenusage.UnattributedBreakdownKey:
		q = q.Where("agent_id = ''")
	default:
		q = q.Where("agent_id = ?", scope.AgentID)
	}
	switch scope.Tag {
	case "":
	case tokenusage.UnattributedBreakdownKey:
		q = q.Where("tags IS NULL")
	default:
		q = q.Where(tagContainsSQL("tags"), scope.Tag)
	}
	if scope.Model != "" {
		q = q.Where("model = ?", scope.Model)
	}
	if scope.Provider != "" {
		q = q.Where("provider = ?", scope.Provider)
	}
	return q
}

func tagContainsSQL(col string) string {
	return col + " @> ARRAY[?]::text[]"
}

func applyRawScope(q *gorm.DB, scope tokenusage.AnalyticsScope) *gorm.DB {
	if scope.UserID != "" {
		q = q.Where("user_id = ?", scope.UserID)
	}
	if scope.OrganizationID != nil {
		if *scope.OrganizationID == 0 {
			q = q.Where("organization_id IS NULL")
		} else {
			q = q.Where("organization_id = ?", *scope.OrganizationID)
		}
	}
	if len(scope.TeamIDs) > 0 {
		q = q.Where("team_id IN ?", scope.TeamIDs)
	} else if scope.TeamID != nil {
		if *scope.TeamID == 0 {
			q = q.Where("team_id IS NULL")
		} else {
			q = q.Where("team_id = ?", *scope.TeamID)
		}
	}
	switch scope.APIKeyID {
	case "":
	case tokenusage.KeyFilterUnattributed:
		q = q.Where("api_key_id IS NULL")
	default:
		q = q.Where("api_key_id = ?", scope.APIKeyID)
	}
	switch scope.AgentID {
	case "":
	case tokenusage.UnattributedBreakdownKey:
		q = q.Where("agent_id IS NULL")
	default:
		q = q.Where("agent_id = ?", scope.AgentID)
	}
	switch scope.Tag {
	case "":
	case tokenusage.UnattributedBreakdownKey:
		q = q.Where("tags IS NULL")
	default:
		q = q.Where(tagContainsSQL("tags"), scope.Tag)
	}
	if scope.Model != "" {
		q = q.Where("model = ?", scope.Model)
	}
	if scope.Provider != "" {
		q = q.Where("provider = ?", scope.Provider)
	}
	return q
}

type rollupSource struct {
	model   interface{}
	table   string
	timeCol string
}

var (
	rollup5Min  = rollupSource{model: &tokenusage.TokenUsage5Min{}, table: "token_usage_5min", timeCol: "bucket_time"}
	rollupDaily = rollupSource{model: &tokenusage.TokenUsageDaily{}, table: "token_usage_daily", timeCol: "usage_date"}
)

func rollupForWindow(start, end time.Time) rollupSource {
	if tokenusage.DayAligned(start, end) {
		return rollupDaily
	}
	if start.Equal(start.Truncate(5*time.Minute)) && end.Equal(end.Truncate(5*time.Minute)) {
		return rollup5Min
	}
	return edgeRollup(start, end)
}

func timeBounds(src rollupSource, alias string, start, end time.Time) (string, []interface{}) {
	col := src.timeCol
	if alias != "" {
		col = alias + "." + col
	}
	return col + " >= ? AND " + col + " < ?", []interface{}{start.UTC(), end.UTC()}
}

func rollupForSeries(g tokenusage.ActivityGranularity, start, end time.Time) rollupSource {
	if g == tokenusage.ActivityDay && tokenusage.DayAligned(start, end) {
		return rollupDaily
	}
	if start.Equal(start.Truncate(5*time.Minute)) && end.Equal(end.Truncate(5*time.Minute)) {
		return rollup5Min
	}
	return edgeRollup(start, end)
}

func sourceForWindow(scope tokenusage.AnalyticsScope, start, end time.Time) rollupSource {
	if scope.ReadsFactTable() {
		return rawRollup
	}
	return rollupForWindow(start, end)
}

func sourceForSeries(scope tokenusage.AnalyticsScope, g tokenusage.ActivityGranularity, start, end time.Time) rollupSource {
	if scope.ReadsFactTable() {
		return rawRollup
	}
	return rollupForSeries(g, start, end)
}

func bucketExpr(src rollupSource, alias string, g tokenusage.ActivityGranularity) string {
	col := src.timeCol
	if alias != "" {
		col = alias + "." + col
	}
	if src.table == rollupDaily.table {
		return col
	}
	if src.timeCol == "created_at" {
		return strings.ReplaceAll(rawBucketExpr(g), "created_at", col)
	}
	switch g {
	case tokenusage.ActivityDay:
		return fmt.Sprintf("date_trunc('day', %s, 'UTC')", col)
	case tokenusage.ActivityHour:
		return fmt.Sprintf("date_trunc('hour', %s, 'UTC')", col)
	default:
		return col
	}
}

func rawBucketExpr(g tokenusage.ActivityGranularity) string {
	switch g {
	case tokenusage.ActivityDay:
		return "date_trunc('day', created_at, 'UTC')"
	case tokenusage.ActivityHour:
		return "date_trunc('hour', created_at, 'UTC')"
	default:
		return "date_trunc('hour', created_at, 'UTC') + (floor(extract(minute FROM created_at AT TIME ZONE 'UTC') / 5) * interval '5 minutes')"
	}
}

func (r *TokenUsageGormRepository) GetAnalyticsTotals(ctx context.Context, q tokenusage.AnalyticsQuery) (tokenusage.AnalyticsTotals, error) {
	src := sourceForWindow(q.Scope, q.StartDate, q.EndDate)
	where, args := timeBounds(src, "", q.StartDate, q.EndDate)
	var totals tokenusage.AnalyticsTotals
	db := r.db.WithContext(ctx).Table(src.table+" AS usage_source").
		Select(`
			COALESCE(SUM(request_count), 0) AS request_count,
			COALESCE(SUM(total_prompt_tokens), 0) AS total_prompt_tokens,
			COALESCE(SUM(total_completion_tokens), 0) AS total_completion_tokens,
			COALESCE(SUM(total_tokens), 0) AS total_tokens,
			COALESCE(SUM(estimated_cost_usd), 0) AS estimated_cost_usd,
			COUNT(DISTINCT user_id) FILTER (WHERE agents.uid IS NULL) AS active_users,
			COUNT(DISTINCT user_id) FILTER (WHERE agents.uid IS NOT NULL) AS active_agents,
			COUNT(DISTINCT api_key_id) FILTER (WHERE api_key_id <> ?) AS active_keys,
			COUNT(DISTINCT model) AS active_models`, tokenusage.UnattributedKeySentinel).
		Joins("LEFT JOIN (SELECT id::text AS uid FROM users WHERE auth_provider = 'service_account') agents ON agents.uid = usage_source.user_id").
		Where(where, args...)
	db = applyRollupScope(db, q.Scope)
	err := db.Scan(&totals).Error
	return totals, err
}

func breakdownColumn(by tokenusage.BreakdownDimension) (groupCol, keyExpr, labelExpr, join string, ok bool) {
	switch by {
	case tokenusage.BreakdownModel:
		return "r.model", "r.model", "''", "", true
	case tokenusage.BreakdownProvider:
		return "r.provider", "r.provider", "''", "", true
	case tokenusage.BreakdownAPIKey:
		return "r.api_key_id", "r.api_key_id::text", "''", "", true
	case tokenusage.BreakdownUser:
		return "r.user_id", "r.user_id", "COALESCE(NULLIF(MAX(u.email), ''), MAX(CASE WHEN u.auth_provider = 'service_account' THEN u.name END), '')",
			"LEFT JOIN users u ON u.id = CAST(r.user_id AS BIGINT)", true
	case tokenusage.BreakdownTeam:
		return "r.team_id", "r.team_id::text", "COALESCE(MAX(t.name), '')",
			"LEFT JOIN teams t ON t.id = r.team_id", true
	case tokenusage.BreakdownOrganization:
		return "r.organization_id", "r.organization_id::text", "COALESCE(MAX(o.name), '')",
			"LEFT JOIN organizations o ON o.id = r.organization_id", true
	default:
	}
	return "", "", "", "", false
}

func principalKindExpr(by tokenusage.BreakdownDimension) string {
	if by == tokenusage.BreakdownUser {
		return "CASE WHEN BOOL_OR(u.auth_provider = 'service_account') THEN '" + tokenusage.PrincipalKindAgent + "' ELSE '' END"
	}
	return "''"
}

func normalizeBreakdownKey(by tokenusage.BreakdownDimension, key string) string {
	switch by {
	case tokenusage.BreakdownAPIKey:
		if key == tokenusage.UnattributedKeySentinel {
			return tokenusage.UnattributedBreakdownKey
		}
	case tokenusage.BreakdownTeam, tokenusage.BreakdownOrganization:
		if key == "0" {
			return tokenusage.UnattributedBreakdownKey
		}
	case tokenusage.BreakdownWorkloadClass, tokenusage.BreakdownAgent, tokenusage.BreakdownTag:
		if key == "" {
			return tokenusage.UnattributedBreakdownKey
		}
	default:
	}
	return key
}

func breakdownOrder(sort tokenusage.BreakdownSort) string {
	switch sort {
	case tokenusage.BreakdownSortCost:
		return "estimated_cost_usd DESC"
	case tokenusage.BreakdownSortRequests:
		return "request_count DESC"
	default:
		return "total_tokens DESC"
	}
}

func rollupScopeSQL(scope tokenusage.AnalyticsScope, alias string) (string, []interface{}) {
	clause := ""
	var args []interface{}
	add := func(cond string, v interface{}) {
		clause += " AND " + alias + "." + cond
		args = append(args, v)
	}
	if scope.UserID != "" {
		add("user_id = ?", scope.UserID)
	}
	if scope.OrganizationID != nil {
		add("organization_id = ?", *scope.OrganizationID)
	}
	if len(scope.TeamIDs) > 0 {
		add("team_id IN ?", scope.TeamIDs)
	} else if scope.TeamID != nil {
		add("team_id = ?", *scope.TeamID)
	}
	switch scope.APIKeyID {
	case "":
	case tokenusage.KeyFilterUnattributed:
		add("api_key_id = ?", tokenusage.UnattributedKeySentinel)
	default:
		add("api_key_id = ?", scope.APIKeyID)
	}
	switch scope.AgentID {
	case "":
	case tokenusage.UnattributedBreakdownKey:
		add("agent_id = ?", "")
	default:
		add("agent_id = ?", scope.AgentID)
	}
	switch scope.Tag {
	case "":
	case tokenusage.UnattributedBreakdownKey:
		clause += " AND " + alias + ".tags IS NULL"
	default:
		add(tagContainsSQL("tags"), scope.Tag)
	}
	if scope.Model != "" {
		add("model = ?", scope.Model)
	}
	if scope.Provider != "" {
		add("provider = ?", scope.Provider)
	}
	return clause, args
}

func (r *TokenUsageGormRepository) GetAnalyticsBreakdown(ctx context.Context, q tokenusage.AnalyticsQuery, by tokenusage.BreakdownDimension, sort tokenusage.BreakdownSort, limit, offset int) ([]tokenusage.BreakdownRow, int64, error) {
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	if by.ReadsFactTable() {
		return r.factDimensionBreakdown(ctx, q, by, sort, limit, offset)
	}
	groupCol, keyExpr, labelExpr, join, ok := breakdownColumn(by)
	if !ok {
		return nil, 0, fmt.Errorf("unsupported breakdown dimension %q", by)
	}
	src := sourceForWindow(q.Scope, q.StartDate, q.EndDate)
	scopeClause, scopeArgs := rollupScopeSQL(q.Scope, "r")
	timeClause, timeArgs := timeBounds(src, "r", q.StartDate, q.EndDate)
	baseArgs := append(append([]interface{}{}, timeArgs...), scopeArgs...)

	var total int64
	countSQL := fmt.Sprintf(`SELECT COUNT(DISTINCT %s) FROM %s r WHERE %s%s`, groupCol, src.table, timeClause, scopeClause)
	if err := r.db.WithContext(ctx).Raw(countSQL, baseArgs...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}

	var rows []tokenusage.BreakdownRow
	pageSQL := fmt.Sprintf(`
		SELECT
			%s AS key,
			%s AS label,
			%s AS principal_kind,
			SUM(r.request_count) AS request_count,
			SUM(r.total_prompt_tokens) AS total_prompt_tokens,
			SUM(r.total_completion_tokens) AS total_completion_tokens,
			SUM(r.total_tokens) AS total_tokens,
			COALESCE(SUM(r.estimated_cost_usd), 0) AS estimated_cost_usd,
			MAX(r.%s) AS last_active_at
		FROM %s r
		%s
		WHERE %s%s
		GROUP BY %s
		ORDER BY %s, key ASC
		LIMIT ? OFFSET ?`,
		keyExpr, labelExpr, principalKindExpr(by), src.timeCol, src.table, join, timeClause, scopeClause, groupCol, breakdownOrder(sort))
	pageArgs := append(append([]interface{}{}, baseArgs...), limit, offset)
	if err := r.db.WithContext(ctx).Raw(pageSQL, pageArgs...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	for i := range rows {
		rows[i].Key = normalizeBreakdownKey(by, rows[i].Key)
	}
	return rows, total, nil
}

func (r *TokenUsageGormRepository) GetAnalyticsGroupedSeries(ctx context.Context, q tokenusage.AnalyticsQuery, g tokenusage.ActivityGranularity, by tokenusage.BreakdownDimension, top int) ([]tokenusage.GroupedSeriesPoint, error) {
	if top <= 0 {
		top = 5
	}
	if by.ReadsFactTable() {
		return r.factDimensionGroupedSeries(ctx, q, g, by, top)
	}
	groupCol, keyExpr, _, _, ok := breakdownColumn(by)
	if !ok {
		return nil, fmt.Errorf("unsupported breakdown dimension %q", by)
	}
	src := sourceForSeries(q.Scope, g, q.StartDate, q.EndDate)
	scopeClause, scopeArgs := rollupScopeSQL(q.Scope, "r")
	timeClause, timeArgs := timeBounds(src, "r", q.StartDate, q.EndDate)
	bucket := bucketExpr(src, "r", g)

	windowArgs := append(append([]interface{}{}, timeArgs...), scopeArgs...)
	args := append(append([]interface{}{}, windowArgs...), top)
	args = append(args, windowArgs...)

	sql := fmt.Sprintf(`
		WITH top_groups AS (
			SELECT %s AS k
			FROM %s r
			WHERE %s%s
			GROUP BY %s
			ORDER BY SUM(r.total_tokens) DESC, k ASC
			LIMIT ?
		)
		SELECT
			%s AS bucket_time,
			%s AS key,
			SUM(r.total_prompt_tokens) AS total_prompt_tokens,
			SUM(r.total_completion_tokens) AS total_completion_tokens,
			SUM(r.total_tokens) AS total_tokens,
			SUM(r.request_count) AS request_count,
			COALESCE(SUM(r.estimated_cost_usd), 0) AS estimated_cost_usd
		FROM %s r
		JOIN top_groups tg ON tg.k = %s
		WHERE %s%s
		GROUP BY 1, 2
		ORDER BY 1 ASC, 2 ASC`,
		groupCol, src.table, timeClause, scopeClause, groupCol,
		bucket, keyExpr, src.table, groupCol, timeClause, scopeClause)

	var points []tokenusage.GroupedSeriesPoint
	if err := r.db.WithContext(ctx).Raw(sql, args...).Scan(&points).Error; err != nil {
		return nil, err
	}
	for i := range points {
		points[i].Key = normalizeBreakdownKey(by, points[i].Key)
	}
	return points, nil
}

func (r *TokenUsageGormRepository) GetAnalyticsReliability(ctx context.Context, q tokenusage.AnalyticsQuery) (tokenusage.AnalyticsReliability, error) {
	var row struct {
		RequestCount        int64
		ErrorCount          int64
		StreamCount         int64
		CacheReadTokens     int64
		CacheCreationTokens int64
		AvgDurationMS       *float64
		P50DurationMS       *float64
		P95DurationMS       *float64
		P99DurationMS       *float64
		AvgTTFTMS           *float64 `gorm:"column:avg_ttft_ms"`
		P95TTFTMS           *float64 `gorm:"column:p95_ttft_ms"`
	}
	var rel tokenusage.AnalyticsReliability
	db := r.db.WithContext(ctx).Model(&tokenusage.TokenUsage{}).
		Select(`
			COUNT(*) AS request_count,
			COUNT(*) FILTER (WHERE error_class IS NOT NULL) AS error_count,
			COUNT(*) FILTER (WHERE stream) AS stream_count,
			COALESCE(SUM(cache_read_tokens), 0) AS cache_read_tokens,
			COALESCE(SUM(cache_creation_tokens), 0) AS cache_creation_tokens,
			AVG(duration_ms) AS avg_duration_ms,
			percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms) AS p50_duration_ms,
			percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms) AS p95_duration_ms,
			percentile_cont(0.99) WITHIN GROUP (ORDER BY duration_ms) AS p99_duration_ms,
			AVG(time_to_first_token_ms) AS avg_ttft_ms,
			percentile_cont(0.95) WITHIN GROUP (ORDER BY time_to_first_token_ms) AS p95_ttft_ms`).
		Where("created_at >= ? AND created_at < ?", q.StartDate, q.EndDate)
	db = applyRawScope(db, q.Scope)
	if err := db.Scan(&row).Error; err != nil {
		return rel, err
	}
	rel = tokenusage.AnalyticsReliability{
		RequestCount:        row.RequestCount,
		ErrorCount:          row.ErrorCount,
		StreamCount:         row.StreamCount,
		CacheReadTokens:     row.CacheReadTokens,
		CacheCreationTokens: row.CacheCreationTokens,
		AvgDurationMS:       row.AvgDurationMS,
		P50DurationMS:       row.P50DurationMS,
		P95DurationMS:       row.P95DurationMS,
		P99DurationMS:       row.P99DurationMS,
		AvgTTFTMS:           row.AvgTTFTMS,
		P95TTFTMS:           row.P95TTFTMS,
	}

	var errs []tokenusage.ErrorClassCount
	eq := r.db.WithContext(ctx).Model(&tokenusage.TokenUsage{}).
		Select("error_class, COUNT(*) AS count").
		Where("created_at >= ? AND created_at < ? AND error_class IS NOT NULL", q.StartDate, q.EndDate)
	eq = applyRawScope(eq, q.Scope)
	if err := eq.Group("error_class").Order("count DESC, error_class ASC").Limit(20).Scan(&errs).Error; err != nil {
		return rel, err
	}
	rel.Errors = errs
	return rel, nil
}

func (r *TokenUsageGormRepository) GetAnalyticsReliabilitySeries(ctx context.Context, q tokenusage.AnalyticsQuery, g tokenusage.ActivityGranularity) ([]tokenusage.ReliabilityPoint, error) {
	bucket := rawBucketExpr(g)
	var points []tokenusage.ReliabilityPoint
	db := r.db.WithContext(ctx).Model(&tokenusage.TokenUsage{}).
		Select(bucket+` AS bucket_time,
			COUNT(*) AS request_count,
			COUNT(*) FILTER (WHERE error_class IS NOT NULL) AS error_count,
			AVG(duration_ms) AS avg_duration_ms,
			percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms) AS p95_duration_ms,
			AVG(time_to_first_token_ms) AS avg_ttft_ms`).
		Where("created_at >= ? AND created_at < ?", q.StartDate, q.EndDate)
	db = applyRawScope(db, q.Scope)
	err := db.Group(bucket).Order("bucket_time ASC").Scan(&points).Error
	return points, err
}
