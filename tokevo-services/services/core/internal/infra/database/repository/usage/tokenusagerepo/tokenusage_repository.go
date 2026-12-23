package tokenusagerepo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/infra/database/transaction"
)

type TokenUsageGormRepository struct {
	db *gorm.DB
	tx *transaction.Database
}

var _ tokenusage.Repository = (*TokenUsageGormRepository)(nil)

func NewTokenUsageGormRepository(db *gorm.DB) tokenusage.Repository {
	return &TokenUsageGormRepository{db: db, tx: transaction.NewDatabase(db)}
}

func (r *TokenUsageGormRepository) Create(ctx context.Context, usage *tokenusage.TokenUsage) error {
	return asDuplicateKey(r.usageInsert(ctx, usage).Create(usage).Error)
}

func (r *TokenUsageGormRepository) CreateForSettlement(ctx context.Context, usage *tokenusage.TokenUsage) error {
	if usage == nil {
		return nil
	}
	if usage.ExecutionID == nil || *usage.ExecutionID == "" {
		return fmt.Errorf(
			"tokenusagerepo: a settlement's usage row must carry its execution id (A0 EX-3)")
	}
	sealed := time.Now().UTC()
	usage.SettledAt = &sealed

	res := r.conn(ctx).Model(&tokenusage.TokenUsage{}).
		Where("execution_id = ?", *usage.ExecutionID).
		Updates(map[string]any{
			"estimated_cost_usd": usage.EstimatedCostUSD,
			"cost_basis":         gorm.Expr("COALESCE(NULLIF(?, ''), 'unknown')", usage.CostBasis),
			"pricing_version":    usage.PricingVersion,
			"settled_at":         sealed,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		return nil
	}
	return r.usageInsert(ctx, usage).Create(usage).Error
}

func (r *TokenUsageGormRepository) conn(ctx context.Context) *gorm.DB {
	if r.tx == nil {
		return r.db.WithContext(ctx)
	}
	return r.tx.GetTx(ctx).WithContext(ctx)
}

const uniqueViolation = "23505"

var tokenUsageUniqueIndexes = map[string]bool{
	"uq_token_usage_execution_id":     true,
	"uq_token_usage_otlp_request_id":  true,
	"uq_token_usage_proxy_request_id": true,
	"idx_token_usage_request_id":      true,
}

func asDuplicateKey(err error) error {
	if err == nil {
		return nil
	}

	var pgxErr *pgconn.PgError
	if errors.As(err, &pgxErr) && pgxErr.Code == uniqueViolation {
		if tokenUsageUniqueIndexes[pgxErr.ConstraintName] {
			return fmt.Errorf("%w (%s): %w", tokenusage.ErrDuplicateKey, pgxErr.ConstraintName, err)
		}
		return err
	}

	var pqErr *pq.Error
	if errors.As(err, &pqErr) && string(pqErr.Code) == uniqueViolation {
		if tokenUsageUniqueIndexes[pqErr.Constraint] {
			return fmt.Errorf("%w (%s): %w", tokenusage.ErrDuplicateKey, pqErr.Constraint, err)
		}
		return err
	}

	return err
}

func (r *TokenUsageGormRepository) GetByID(ctx context.Context, id int64) (*tokenusage.TokenUsage, error) {
	var usage tokenusage.TokenUsage
	err := r.db.WithContext(ctx).First(&usage, id).Error
	if err != nil {
		return nil, err
	}
	return &usage, nil
}

func (r *TokenUsageGormRepository) GetUserUsage(ctx context.Context, userID string, startDate, endDate time.Time) ([]tokenusage.UsageSummary, error) {
	var summaries []tokenusage.UsageSummary

	err := r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			model,
			provider,
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count,
			SUM(COALESCE(cache_read_tokens, 0)) as cache_read_tokens,
			SUM(COALESCE(cache_creation_tokens, 0)) as cache_creation_tokens
		`).
		Where("user_id = ? AND created_at >= ? AND created_at < ?", userID, startDate, endDate).
		Group("model, provider").
		Scan(&summaries).Error

	return summaries, err
}

func (r *TokenUsageGormRepository) GetDailyAggregates(ctx context.Context, filter tokenusage.UsageFilter) ([]tokenusage.DailyAggregate, error) {
	var aggregates []tokenusage.DailyAggregate

	src := rollupDaily
	if !tokenusage.DayAligned(filter.StartDate, filter.EndDate) || filter.ProjectID != "" {
		src = rawRollup
	}
	query := r.db.WithContext(ctx).Table(src.table + " daily_facts")

	if filter.UserID != "" {
		query = query.Where("user_id = ?", filter.UserID)
	}
	if filter.ProjectID != "" {
		query = query.Where("project_id = ?", filter.ProjectID)
	}
	if filter.Model != "" {
		query = query.Where("model = ?", filter.Model)
	}
	if filter.Provider != "" {
		query = query.Where("provider = ?", filter.Provider)
	}
	if !filter.StartDate.IsZero() {
		query = query.Where(src.timeCol+" >= ?", filter.StartDate)
	}
	if !filter.EndDate.IsZero() {
		query = query.Where(src.timeCol+" < ?", filter.EndDate)
	}

	err := query.
		Select(`
			usage_date as date,
			SUM(total_prompt_tokens) as total_prompt_tokens,
			SUM(total_completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			SUM(request_count) as request_count
		`).
		Group("usage_date").
		Order("usage_date DESC").
		Scan(&aggregates).Error

	return aggregates, err
}

func applyPlatformFilters(query *gorm.DB, source string) *gorm.DB {
	if source == "proxy" || source == "otlp" {
		query = query.Where("source = ?", source)
	}
	return query
}

func (r *TokenUsageGormRepository) GetTopUsers(ctx context.Context, startDate, endDate time.Time, limit int, source string) ([]tokenusage.UserUsage, error) {
	var users []tokenusage.UserUsage

	query := r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			user_id,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count
		`).
		Where("created_at >= ? AND created_at < ?", startDate, endDate)
	query = applyPlatformFilters(query, source)

	err := query.
		Group("user_id").
		Order("total_tokens DESC").
		Limit(limit).
		Scan(&users).Error

	return users, err
}

func (r *TokenUsageGormRepository) GetTotalUsage(ctx context.Context, startDate, endDate time.Time, source string) (*tokenusage.UsageSummary, error) {
	var summary tokenusage.UsageSummary

	query := r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count,
			SUM(COALESCE(cache_read_tokens, 0)) as cache_read_tokens,
			SUM(COALESCE(cache_creation_tokens, 0)) as cache_creation_tokens
		`).
		Where("created_at >= ? AND created_at < ?", startDate, endDate)
	query = applyPlatformFilters(query, source)

	err := query.Scan(&summary).Error
	return &summary, err
}

func (r *TokenUsageGormRepository) GetUsageByModel(ctx context.Context, startDate, endDate time.Time, source string) ([]tokenusage.UsageSummary, error) {
	var summaries []tokenusage.UsageSummary

	query := r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			model,
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count,
			SUM(COALESCE(cache_read_tokens, 0)) as cache_read_tokens,
			SUM(COALESCE(cache_creation_tokens, 0)) as cache_creation_tokens
		`).
		Where("created_at >= ? AND created_at < ?", startDate, endDate)
	query = applyPlatformFilters(query, source)

	err := query.
		Group("model").
		Order("total_tokens DESC").
		Scan(&summaries).Error

	return summaries, err
}

func (r *TokenUsageGormRepository) GetUsageByProvider(ctx context.Context, startDate, endDate time.Time, source string) ([]tokenusage.UsageSummary, error) {
	var summaries []tokenusage.UsageSummary

	query := r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			provider,
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count,
			SUM(COALESCE(cache_read_tokens, 0)) as cache_read_tokens,
			SUM(COALESCE(cache_creation_tokens, 0)) as cache_creation_tokens
		`).
		Where("created_at >= ? AND created_at < ?", startDate, endDate)
	query = applyPlatformFilters(query, source)

	err := query.
		Group("provider").
		Order("total_tokens DESC").
		Scan(&summaries).Error

	return summaries, err
}

func (r *TokenUsageGormRepository) GetAllUsersUsage(ctx context.Context, startDate, endDate time.Time, limit, offset int) ([]tokenusage.UserUsageDetail, int64, error) {
	var users []tokenusage.UserUsageDetail
	var total int64

	err := r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Where("created_at >= ? AND created_at < ?", startDate, endDate).
		Distinct("user_id").
		Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			user_id,
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count
		`).
		Where("created_at >= ? AND created_at < ?", startDate, endDate).
		Group("user_id").
		Order("total_tokens DESC").
		Limit(limit).
		Offset(offset).
		Scan(&users).Error

	return users, total, err
}

func (r *TokenUsageGormRepository) GetUserUsageDetail(ctx context.Context, userID string, startDate, endDate time.Time) (*tokenusage.UserUsageDetail, error) {
	var detail tokenusage.UserUsageDetail

	err := r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			user_id,
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count
		`).
		Where("user_id = ? AND created_at >= ? AND created_at < ?", userID, startDate, endDate).
		Group("user_id").
		Scan(&detail).Error
	if err != nil {
		return nil, err
	}

	var byModel []tokenusage.UsageSummary
	err = r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			model,
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count
		`).
		Where("user_id = ? AND created_at >= ? AND created_at < ?", userID, startDate, endDate).
		Group("model").
		Order("total_tokens DESC").
		Scan(&byModel).Error
	if err != nil {
		return nil, err
	}
	detail.ByModel = byModel

	var byProvider []tokenusage.UsageSummary
	err = r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			provider,
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count
		`).
		Where("user_id = ? AND created_at >= ? AND created_at < ?", userID, startDate, endDate).
		Group("provider").
		Order("total_tokens DESC").
		Scan(&byProvider).Error
	if err != nil {
		return nil, err
	}
	detail.ByProvider = byProvider

	return &detail, nil
}

func (r *TokenUsageGormRepository) GetUsageStatistics(ctx context.Context, startDate, endDate time.Time) (*tokenusage.UsageStatistics, error) {
	type dailyStats struct {
		UsageDate    time.Time `gorm:"column:usage_date"`
		TotalTokens  int64     `gorm:"column:total_tokens"`
		RequestCount int64     `gorm:"column:request_count"`
		ActiveUsers  int64     `gorm:"column:active_users"`
	}

	var dailyData []dailyStats

	err := r.db.WithContext(ctx).Raw(exactLegacyQuery(`
		SELECT
			usage_date,
			SUM(total_tokens) as total_tokens,
			SUM(request_count) as request_count,
			COUNT(DISTINCT user_id) as active_users
		FROM token_usage_daily
		WHERE usage_date >= ? AND usage_date < ?
		GROUP BY usage_date
		ORDER BY usage_date ASC
	`, startDate, endDate), startDate, endDate).Scan(&dailyData).Error
	if err != nil {
		return nil, fmt.Errorf("get daily statistics for range %s to %s: %w",
			startDate.Format("2006-01-02"), endDate.Format("2006-01-02"), err)
	}

	totalDays := len(dailyData)
	if totalDays == 0 {
		return &tokenusage.UsageStatistics{
			Period: tokenusage.Period{
				StartDate: startDate,
				EndDate:   endDate,
			},
			TotalDays:         0,
			TokensPerDay:      tokenusage.StatRow{},
			RequestsPerDay:    tokenusage.StatRow{},
			ActiveUsersPerDay: tokenusage.StatRow{},
		}, nil
	}

	tokensMin, tokensMax := dailyData[0].TotalTokens, dailyData[0].TotalTokens
	requestsMin, requestsMax := dailyData[0].RequestCount, dailyData[0].RequestCount
	usersMin, usersMax := dailyData[0].ActiveUsers, dailyData[0].ActiveUsers
	var tokensSum, requestsSum, usersSum int64

	for _, d := range dailyData {
		tokensSum += d.TotalTokens
		requestsSum += d.RequestCount
		usersSum += d.ActiveUsers

		if d.TotalTokens < tokensMin {
			tokensMin = d.TotalTokens
		}
		if d.TotalTokens > tokensMax {
			tokensMax = d.TotalTokens
		}
		if d.RequestCount < requestsMin {
			requestsMin = d.RequestCount
		}
		if d.RequestCount > requestsMax {
			requestsMax = d.RequestCount
		}
		if d.ActiveUsers < usersMin {
			usersMin = d.ActiveUsers
		}
		if d.ActiveUsers > usersMax {
			usersMax = d.ActiveUsers
		}
	}

	return &tokenusage.UsageStatistics{
		Period: tokenusage.Period{
			StartDate: startDate,
			EndDate:   endDate,
		},
		TotalDays: totalDays,
		TokensPerDay: tokenusage.StatRow{
			Min:  tokensMin,
			Mean: float64(tokensSum) / float64(totalDays),
			Max:  tokensMax,
		},
		RequestsPerDay: tokenusage.StatRow{
			Min:  requestsMin,
			Mean: float64(requestsSum) / float64(totalDays),
			Max:  requestsMax,
		},
		ActiveUsersPerDay: tokenusage.StatRow{
			Min:  usersMin,
			Mean: float64(usersSum) / float64(totalDays),
			Max:  usersMax,
		},
	}, nil
}

func (r *TokenUsageGormRepository) GetUsageStatisticsWithGranularity(ctx context.Context, startDate, endDate time.Time, granularity tokenusage.Granularity) (*tokenusage.UsageStatistics, error) {
	if granularity == tokenusage.GranularityDays {
		stats, err := r.GetUsageStatistics(ctx, startDate, endDate)
		if err != nil {
			return nil, err
		}
		stats.TotalPeriods = stats.TotalDays
		stats.Granularity = granularity
		return stats, nil
	}

	type bucketStats struct {
		BucketTime   time.Time `gorm:"column:bucket_time"`
		TotalTokens  int64     `gorm:"column:total_tokens"`
		RequestCount int64     `gorm:"column:request_count"`
		ActiveUsers  int64     `gorm:"column:active_users"`
	}

	var bucketData []bucketStats
	var query string

	switch granularity {
	case tokenusage.GranularityMinutes:
		query = `
			SELECT
				bucket_time,
				SUM(total_tokens) as total_tokens,
				SUM(request_count) as request_count,
				COUNT(DISTINCT user_id) as active_users
			FROM token_usage_5min
			WHERE bucket_time >= ? AND bucket_time < ?
			GROUP BY bucket_time
			ORDER BY bucket_time ASC
		`
	case tokenusage.GranularityHours:
		query = `
			SELECT
				date_trunc('hour', bucket_time) as bucket_time,
				SUM(total_tokens) as total_tokens,
				SUM(request_count) as request_count,
				COUNT(DISTINCT user_id) as active_users
			FROM token_usage_5min
			WHERE bucket_time >= ? AND bucket_time < ?
			GROUP BY date_trunc('hour', bucket_time)
			ORDER BY bucket_time ASC
		`
	default:
	}

	err := r.db.WithContext(ctx).Raw(exactLegacyQuery(query, startDate, endDate), startDate, endDate).Scan(&bucketData).Error
	if err != nil {
		return nil, fmt.Errorf("get usage statistics with granularity %s for range %s to %s: %w",
			granularity, startDate.Format(time.RFC3339), endDate.Format(time.RFC3339), err)
	}

	totalPeriods := len(bucketData)
	if totalPeriods == 0 {
		return &tokenusage.UsageStatistics{
			Period: tokenusage.Period{
				StartDate: startDate,
				EndDate:   endDate,
			},
			TotalDays:         0,
			TotalPeriods:      0,
			Granularity:       granularity,
			TokensPerDay:      tokenusage.StatRow{},
			RequestsPerDay:    tokenusage.StatRow{},
			ActiveUsersPerDay: tokenusage.StatRow{},
		}, nil
	}

	tokensMin, tokensMax := bucketData[0].TotalTokens, bucketData[0].TotalTokens
	requestsMin, requestsMax := bucketData[0].RequestCount, bucketData[0].RequestCount
	usersMin, usersMax := bucketData[0].ActiveUsers, bucketData[0].ActiveUsers
	var tokensSum, requestsSum, usersSum int64

	for _, d := range bucketData {
		tokensSum += d.TotalTokens
		requestsSum += d.RequestCount
		usersSum += d.ActiveUsers

		if d.TotalTokens < tokensMin {
			tokensMin = d.TotalTokens
		}
		if d.TotalTokens > tokensMax {
			tokensMax = d.TotalTokens
		}
		if d.RequestCount < requestsMin {
			requestsMin = d.RequestCount
		}
		if d.RequestCount > requestsMax {
			requestsMax = d.RequestCount
		}
		if d.ActiveUsers < usersMin {
			usersMin = d.ActiveUsers
		}
		if d.ActiveUsers > usersMax {
			usersMax = d.ActiveUsers
		}
	}

	return &tokenusage.UsageStatistics{
		Period: tokenusage.Period{
			StartDate: startDate,
			EndDate:   endDate,
		},
		TotalDays:    totalPeriods,
		TotalPeriods: totalPeriods,
		Granularity:  granularity,
		TokensPerDay: tokenusage.StatRow{
			Min:  tokensMin,
			Mean: float64(tokensSum) / float64(totalPeriods),
			Max:  tokensMax,
		},
		RequestsPerDay: tokenusage.StatRow{
			Min:  requestsMin,
			Mean: float64(requestsSum) / float64(totalPeriods),
			Max:  requestsMax,
		},
		ActiveUsersPerDay: tokenusage.StatRow{
			Min:  usersMin,
			Mean: float64(usersSum) / float64(totalPeriods),
			Max:  usersMax,
		},
	}, nil
}

func (r *TokenUsageGormRepository) GetPlatformTrendsWithGranularity(ctx context.Context, startDate, endDate time.Time, granularity tokenusage.Granularity, providerFilter string) ([]tokenusage.PlatformDailyTrend, error) {
	if granularity == tokenusage.GranularityDays {
		return r.GetPlatformDailyTrends(ctx, startDate, endDate, providerFilter)
	}

	var trends []tokenusage.PlatformDailyTrend

	var query string
	args := []interface{}{startDate, endDate}
	extraClause := ""
	if providerFilter != "" {
		extraClause += " AND provider = ?"
		args = append(args, providerFilter)
	}

	switch granularity {
	case tokenusage.GranularityMinutes:
		query = `
			SELECT
				bucket_time as date,
				SUM(total_prompt_tokens) as total_prompt_tokens,
				SUM(total_completion_tokens) as total_completion_tokens,
				SUM(total_tokens) as total_tokens,
				SUM(request_count) as request_count,
				COUNT(DISTINCT user_id) as active_users,
				COALESCE(SUM(estimated_cost_usd), 0) as estimated_cost_usd
			FROM token_usage_5min
			WHERE bucket_time >= ? AND bucket_time < ?` + extraClause + `
			GROUP BY bucket_time
			ORDER BY bucket_time ASC
		`
	case tokenusage.GranularityHours:
		query = `
			SELECT
				date_trunc('hour', bucket_time) as date,
				SUM(total_prompt_tokens) as total_prompt_tokens,
				SUM(total_completion_tokens) as total_completion_tokens,
				SUM(total_tokens) as total_tokens,
				SUM(request_count) as request_count,
				COUNT(DISTINCT user_id) as active_users,
				COALESCE(SUM(estimated_cost_usd), 0) as estimated_cost_usd
			FROM token_usage_5min
			WHERE bucket_time >= ? AND bucket_time < ?` + extraClause + `
			GROUP BY date_trunc('hour', bucket_time)
			ORDER BY date ASC
		`
	default:
	}

	err := r.db.WithContext(ctx).Raw(exactLegacyQuery(query, startDate, endDate), args...).Scan(&trends).Error
	if err != nil {
		return nil, fmt.Errorf("get platform trends with granularity %s for range %s to %s: %w",
			granularity, startDate.Format(time.RFC3339), endDate.Format(time.RFC3339), err)
	}

	return trends, nil
}

func (r *TokenUsageGormRepository) GetPlatformDailyTrends(ctx context.Context, startDate, endDate time.Time, providerFilter string) ([]tokenusage.PlatformDailyTrend, error) {
	var trends []tokenusage.PlatformDailyTrend
	args := []interface{}{startDate, endDate}
	extraClause := ""
	if providerFilter != "" {
		extraClause += " AND provider = ?"
		args = append(args, providerFilter)
	}

	query := `
		SELECT
			usage_date as date,
			SUM(total_prompt_tokens) as total_prompt_tokens,
			SUM(total_completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(request_count) as request_count,
			COUNT(DISTINCT user_id) as active_users,
			COALESCE(SUM(estimated_cost_usd), 0) as estimated_cost_usd
		FROM token_usage_daily
		WHERE usage_date >= ? AND usage_date < ?` + extraClause + `
		GROUP BY usage_date
		ORDER BY usage_date ASC
	`

	err := r.db.WithContext(ctx).Raw(exactLegacyQuery(query, startDate, endDate), args...).Scan(&trends).Error
	if err != nil {
		return nil, fmt.Errorf("get platform daily trends for range %s to %s: %w",
			startDate.Format("2006-01-02"), endDate.Format("2006-01-02"), err)
	}

	return trends, nil
}

func getSortExpression(sortBy string, days int) string {
	switch sortBy {
	case "tokens":
		return "SUM(total_tokens)"
	case "requests":
		return "COUNT(*)"
	case "daily_avg":
		return fmt.Sprintf("CAST(SUM(total_tokens) AS FLOAT) / %d", days)
	case "performance":
		return "CAST(SUM(total_tokens) AS FLOAT) / NULLIF(COUNT(*), 0)"
	default:
		return "SUM(total_tokens)"
	}
}

func (r *TokenUsageGormRepository) GetLeaderboard(ctx context.Context, filter tokenusage.LeaderboardFilter) ([]tokenusage.LeaderboardEntry, int64, error) {
	var total int64

	internalFilter := ""
	var internalArgs []interface{}
	if filter.InternalOnly {
		internalFilter, internalArgs = internalUserPredicate(internalEmailDomains())
	}

	providerFilter := ""
	if filter.Provider != "" {
		providerFilter = " AND tu.provider = ?"
	}

	if filter.InternalOnly {
		countQuery := `
			SELECT COUNT(DISTINCT tu.user_id)
			FROM token_usage tu
			JOIN users u ON CAST(tu.user_id AS BIGINT) = u.id
			WHERE tu.created_at >= ? AND tu.created_at < ?
		` + internalFilter + providerFilter
		countArgs := append([]interface{}{filter.StartDate, filter.EndDate}, internalArgs...)
		if filter.Provider != "" {
			countArgs = append(countArgs, filter.Provider)
		}
		err := r.db.WithContext(ctx).Raw(countQuery, countArgs...).Scan(&total).Error
		if err != nil {
			return nil, 0, fmt.Errorf("count distinct internal/invited users: %w", err)
		}
	} else {
		providerFilterNoJoin := ""
		if filter.Provider != "" {
			providerFilterNoJoin = " AND provider = ?"
		}
		countQuery := `SELECT COUNT(DISTINCT user_id) FROM token_usage WHERE created_at >= ? AND created_at < ?` + providerFilterNoJoin
		countArgs := []interface{}{filter.StartDate, filter.EndDate}
		if filter.Provider != "" {
			countArgs = append(countArgs, filter.Provider)
		}
		err := r.db.WithContext(ctx).Raw(countQuery, countArgs...).Scan(&total).Error
		if err != nil {
			return nil, 0, fmt.Errorf("count distinct users: %w", err)
		}
	}

	days := int(filter.EndDate.Sub(filter.StartDate).Hours()/24) + 1
	if days < 1 {
		days = 1
	} else if days > 366 {
		days = 366
	}

	sortExpression := getSortExpression(filter.SortBy, days)

	type leaderboardRow struct {
		UserID                string          `gorm:"column:user_id"`
		TotalPromptTokens     int64           `gorm:"column:total_prompt_tokens"`
		TotalCompletionTokens int64           `gorm:"column:total_completion_tokens"`
		TotalTokens           int64           `gorm:"column:total_tokens"`
		RequestCount          int64           `gorm:"column:request_count"`
		DailyAvgTokens        float64         `gorm:"column:daily_avg_tokens"`
		Performance           float64         `gorm:"column:performance"`
		EstimatedCostUSD      decimal.Decimal `gorm:"column:estimated_cost_usd"`
		RowNum                int             `gorm:"column:row_num"`
	}

	var rows []leaderboardRow

	var query string
	var queryArgs []interface{}
	if filter.InternalOnly {
		query = `
			WITH ranked AS (
				SELECT
					tu.user_id,
					SUM(tu.prompt_tokens) as total_prompt_tokens,
					SUM(tu.completion_tokens) as total_completion_tokens,
					SUM(tu.total_tokens) as total_tokens,
					COUNT(*) as request_count,
					CAST(SUM(tu.total_tokens) AS FLOAT) / ? as daily_avg_tokens,
					CAST(SUM(tu.total_tokens) AS FLOAT) / NULLIF(COUNT(*), 0) as performance,
					SUM(tu.estimated_cost_usd) as estimated_cost_usd,
					ROW_NUMBER() OVER (ORDER BY ` + sortExpression + ` DESC) as row_num
				FROM token_usage tu
				JOIN users u ON CAST(tu.user_id AS BIGINT) = u.id
				WHERE tu.created_at >= ? AND tu.created_at < ?
		` + internalFilter + providerFilter + `
				GROUP BY tu.user_id
			)
			SELECT * FROM ranked
			ORDER BY row_num
			LIMIT ? OFFSET ?
		`
		queryArgs = append([]interface{}{days, filter.StartDate, filter.EndDate}, internalArgs...)
		if filter.Provider != "" {
			queryArgs = append(queryArgs, filter.Provider)
		}
		queryArgs = append(queryArgs, filter.Limit, filter.Offset)
	} else {
		providerFilterNoJoin := ""
		if filter.Provider != "" {
			providerFilterNoJoin = " AND provider = ?"
		}
		query = `
			WITH ranked AS (
				SELECT
					user_id,
					SUM(prompt_tokens) as total_prompt_tokens,
					SUM(completion_tokens) as total_completion_tokens,
					SUM(total_tokens) as total_tokens,
					COUNT(*) as request_count,
					CAST(SUM(total_tokens) AS FLOAT) / ? as daily_avg_tokens,
					CAST(SUM(total_tokens) AS FLOAT) / NULLIF(COUNT(*), 0) as performance,
					SUM(estimated_cost_usd) as estimated_cost_usd,
					ROW_NUMBER() OVER (ORDER BY ` + sortExpression + ` DESC) as row_num
				FROM token_usage
				WHERE created_at >= ? AND created_at < ?
		` + providerFilterNoJoin + `
				GROUP BY user_id
			)
			SELECT * FROM ranked
			ORDER BY row_num
			LIMIT ? OFFSET ?
		`
		queryArgs = []interface{}{days, filter.StartDate, filter.EndDate}
		if filter.Provider != "" {
			queryArgs = append(queryArgs, filter.Provider)
		}
		queryArgs = append(queryArgs, filter.Limit, filter.Offset)
	}
	err := r.db.WithContext(ctx).Raw(query, queryArgs...).Scan(&rows).Error
	if err != nil {
		return nil, 0, fmt.Errorf("get leaderboard entries: %w", err)
	}

	entries := make([]tokenusage.LeaderboardEntry, len(rows))
	for i, row := range rows {
		entries[i] = tokenusage.LeaderboardEntry{
			Rank:                  row.RowNum,
			UserID:                row.UserID,
			TotalPromptTokens:     row.TotalPromptTokens,
			TotalCompletionTokens: row.TotalCompletionTokens,
			TotalTokens:           row.TotalTokens,
			RequestCount:          row.RequestCount,
			DailyAvgTokens:        row.DailyAvgTokens,
			AvgTokensPerRequest:   row.Performance,
			Performance:           row.Performance,
			EstimatedCostUSD:      row.EstimatedCostUSD,
		}
	}

	return entries, total, nil
}

func (r *TokenUsageGormRepository) GetUserDailyUsageForLeaderboard(ctx context.Context, userIDs []string, startDate, endDate time.Time) (map[string][]tokenusage.UserDailyUsage, error) {
	if len(userIDs) == 0 {
		return make(map[string][]tokenusage.UserDailyUsage), nil
	}

	type dailyRow struct {
		UserID      string    `gorm:"column:user_id"`
		UsageDate   time.Time `gorm:"column:usage_date"`
		TotalTokens int64     `gorm:"column:total_tokens"`
	}

	var rows []dailyRow

	err := r.db.WithContext(ctx).Raw(`
		SELECT
			user_id,
			usage_date,
			SUM(total_tokens) as total_tokens
		FROM token_usage_daily
		WHERE user_id IN ? AND usage_date >= ? AND usage_date < ?
		GROUP BY user_id, usage_date
		ORDER BY user_id, usage_date ASC
	`, userIDs, startDate, endDate).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("get user daily usage for %d users: %w", len(userIDs), err)
	}

	result := make(map[string][]tokenusage.UserDailyUsage)
	for _, row := range rows {
		result[row.UserID] = append(result[row.UserID], tokenusage.UserDailyUsage{
			Date:        row.UsageDate,
			TotalTokens: row.TotalTokens,
		})
	}

	return result, nil
}

func (r *TokenUsageGormRepository) GetPlatformStats(ctx context.Context, startDate, endDate time.Time, internalOnly bool) (*tokenusage.PlatformStats, error) {
	type statsRow struct {
		TotalUsers    int64  `gorm:"column:total_users"`
		TotalTokens   int64  `gorm:"column:total_tokens"`
		TotalRequests int64  `gorm:"column:total_requests"`
		TopUserTokens int64  `gorm:"column:top_user_tokens"`
		TopUserID     string `gorm:"column:top_user_id"`
	}

	var stats statsRow

	var query string
	args := []interface{}{startDate, endDate}
	if internalOnly {
		internalFilter, internalArgs := internalUserPredicate(internalEmailDomains())
		args = append(args, internalArgs...)
		query = `
			WITH user_totals AS (
				SELECT
					tu.user_id,
					SUM(tu.total_tokens) as user_tokens,
					COUNT(*) as user_requests
				FROM token_usage tu
				JOIN users u ON CAST(tu.user_id AS BIGINT) = u.id
				WHERE tu.created_at >= ? AND tu.created_at < ?
				` + internalFilter + `
				GROUP BY tu.user_id
			),
			top_user AS (
				SELECT user_id, user_tokens
				FROM user_totals
				ORDER BY user_tokens DESC
				LIMIT 1
			)
			SELECT
				COUNT(DISTINCT ut.user_id) as total_users,
				COALESCE(SUM(ut.user_tokens), 0) as total_tokens,
				COALESCE(SUM(ut.user_requests), 0) as total_requests,
				COALESCE((SELECT user_tokens FROM top_user), 0) as top_user_tokens,
				COALESCE((SELECT user_id FROM top_user), '') as top_user_id
			FROM user_totals ut
		`
	} else {
		query = `
			WITH user_totals AS (
				SELECT
					user_id,
					SUM(total_tokens) as user_tokens,
					COUNT(*) as user_requests
				FROM token_usage
				WHERE created_at >= ? AND created_at < ?
				GROUP BY user_id
			),
			top_user AS (
				SELECT user_id, user_tokens
				FROM user_totals
				ORDER BY user_tokens DESC
				LIMIT 1
			)
			SELECT
				COUNT(DISTINCT ut.user_id) as total_users,
				COALESCE(SUM(ut.user_tokens), 0) as total_tokens,
				COALESCE(SUM(ut.user_requests), 0) as total_requests,
				COALESCE((SELECT user_tokens FROM top_user), 0) as top_user_tokens,
				COALESCE((SELECT user_id FROM top_user), '') as top_user_id
			FROM user_totals ut
		`
	}

	err := r.db.WithContext(ctx).Raw(exactLegacyQuery(query, startDate, endDate), args...).Scan(&stats).Error
	if err != nil {
		return nil, fmt.Errorf("get platform stats: %w", err)
	}

	return &tokenusage.PlatformStats{
		Period: tokenusage.Period{
			StartDate: startDate,
			EndDate:   endDate,
		},
		TotalUsers:    stats.TotalUsers,
		TotalTokens:   stats.TotalTokens,
		TotalRequests: stats.TotalRequests,
		TopUserTokens: stats.TopUserTokens,
		TopUserID:     stats.TopUserID,
	}, nil
}

func (r *TokenUsageGormRepository) GetUserEnhancedDetails(ctx context.Context, userID string, startDate, endDate time.Time, internalOnly bool) (*tokenusage.UserUsageDetailEnhanced, error) {
	type usageRow struct {
		TotalPromptTokens     int64 `gorm:"column:total_prompt_tokens"`
		TotalCompletionTokens int64 `gorm:"column:total_completion_tokens"`
		TotalTokens           int64 `gorm:"column:total_tokens"`
		RequestCount          int64 `gorm:"column:request_count"`
	}

	var usage usageRow
	err := r.db.WithContext(ctx).Raw(`
		SELECT
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			COUNT(*) as request_count
		FROM token_usage
		WHERE user_id = ? AND created_at >= ? AND created_at < ?
	`, userID, startDate, endDate).Scan(&usage).Error
	if err != nil {
		return nil, fmt.Errorf("get user usage: %w", err)
	}

	var daysActive int
	err = r.db.WithContext(ctx).Raw(`
		SELECT COUNT(DISTINCT DATE(created_at))
		FROM token_usage
		WHERE user_id = ? AND created_at >= ? AND created_at < ?
	`, userID, startDate, endDate).Scan(&daysActive).Error
	if err != nil {
		return nil, fmt.Errorf("get days active: %w", err)
	}

	var globalRank int
	var rankQuery string
	rankArgs := []interface{}{startDate, endDate}
	if internalOnly {
		internalFilter, internalArgs := internalUserPredicate(internalEmailDomains())
		rankArgs = append(rankArgs, internalArgs...)
		rankQuery = `
			WITH user_totals AS (
				SELECT
					tu.user_id,
					SUM(tu.total_tokens) as total_tokens,
					ROW_NUMBER() OVER (ORDER BY SUM(tu.total_tokens) DESC) as rank
				FROM token_usage tu
				JOIN users u ON CAST(tu.user_id AS BIGINT) = u.id
				WHERE tu.created_at >= ? AND tu.created_at < ?
				` + internalFilter + `
				GROUP BY tu.user_id
			)
			SELECT COALESCE(rank, 0) FROM user_totals WHERE user_id = ?
		`
	} else {
		rankQuery = `
			WITH user_totals AS (
				SELECT
					user_id,
					SUM(total_tokens) as total_tokens,
					ROW_NUMBER() OVER (ORDER BY SUM(total_tokens) DESC) as rank
				FROM token_usage
				WHERE created_at >= ? AND created_at < ?
				GROUP BY user_id
			)
			SELECT COALESCE(rank, 0) FROM user_totals WHERE user_id = ?
		`
	}
	err = r.db.WithContext(ctx).Raw(rankQuery, append(rankArgs, userID)...).Scan(&globalRank).Error
	if err != nil {
		return nil, fmt.Errorf("get global rank: %w", err)
	}

	var mostUsedModel string
	err = r.db.WithContext(ctx).Raw(`
		SELECT model
		FROM token_usage
		WHERE user_id = ? AND created_at >= ? AND created_at < ?
		GROUP BY model
		ORDER BY SUM(total_tokens) DESC
		LIMIT 1
	`, userID, startDate, endDate).Scan(&mostUsedModel).Error
	if err != nil {
		mostUsedModel = ""
	}

	type dailyRow struct {
		Date         time.Time `gorm:"column:date"`
		TotalTokens  int64     `gorm:"column:total_tokens"`
		RequestCount int64     `gorm:"column:request_count"`
	}
	var dailyRows []dailyRow
	err = r.db.WithContext(ctx).Raw(`
		SELECT
			DATE(created_at) as date,
			SUM(total_tokens) as total_tokens,
			COUNT(*) as request_count
		FROM token_usage
		WHERE user_id = ? AND created_at >= ? AND created_at < ?
		GROUP BY DATE(created_at)
		ORDER BY date ASC
	`, userID, startDate, endDate).Scan(&dailyRows).Error
	if err != nil {
		return nil, fmt.Errorf("get daily usage: %w", err)
	}

	dailyUsage := make([]tokenusage.DailyUsageDetail, len(dailyRows))
	var peakUsageDay *tokenusage.DailyUsageDetail
	var maxTokens int64
	for i, row := range dailyRows {
		dailyUsage[i] = tokenusage.DailyUsageDetail{
			Date:         row.Date,
			TotalTokens:  row.TotalTokens,
			RequestCount: row.RequestCount,
		}
		if row.TotalTokens > maxTokens {
			maxTokens = row.TotalTokens
			peakUsageDay = &dailyUsage[i]
		}
	}

	var byModel []tokenusage.UsageSummary
	err = r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			model,
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count
		`).
		Where("user_id = ? AND created_at >= ? AND created_at < ?", userID, startDate, endDate).
		Group("model").
		Order("total_tokens DESC").
		Scan(&byModel).Error
	if err != nil {
		return nil, fmt.Errorf("get usage by model: %w", err)
	}

	var byProvider []tokenusage.UsageSummary
	err = r.db.WithContext(ctx).
		Model(&tokenusage.TokenUsage{}).
		Select(`
			provider,
			SUM(prompt_tokens) as total_prompt_tokens,
			SUM(completion_tokens) as total_completion_tokens,
			SUM(total_tokens) as total_tokens,
			SUM(estimated_cost_usd) as estimated_cost_usd,
			COUNT(*) as request_count
		`).
		Where("user_id = ? AND created_at >= ? AND created_at < ?", userID, startDate, endDate).
		Group("provider").
		Order("total_tokens DESC").
		Scan(&byProvider).Error
	if err != nil {
		return nil, fmt.Errorf("get usage by provider: %w", err)
	}

	var dailyAvgTokens float64
	if daysActive > 0 {
		dailyAvgTokens = float64(usage.TotalTokens) / float64(daysActive)
	}

	return &tokenusage.UserUsageDetailEnhanced{
		UserID:                userID,
		TotalPromptTokens:     usage.TotalPromptTokens,
		TotalCompletionTokens: usage.TotalCompletionTokens,
		TotalTokens:           usage.TotalTokens,
		RequestCount:          usage.RequestCount,
		DaysActive:            daysActive,
		GlobalRank:            globalRank,
		DailyAvgTokens:        dailyAvgTokens,
		PeakUsageDay:          peakUsageDay,
		MostUsedModel:         mostUsedModel,
		LastUpdated:           time.Now(),
		ByModel:               byModel,
		ByProvider:            byProvider,
		DailyUsage:            dailyUsage,
	}, nil
}

func (r *TokenUsageGormRepository) usageInsert(ctx context.Context, usage *tokenusage.TokenUsage) *gorm.DB {
	db := r.conn(ctx)
	if usage != nil && usage.UsageReported == nil {
		db = db.Omit("UsageReported")
	}
	return db
}
