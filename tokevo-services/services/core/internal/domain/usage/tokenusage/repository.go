package tokenusage

import (
	"context"
	"errors"
	"time"

	domainmodel "tokevo/core/internal/domain/catalog/model"
)

var ErrDuplicateKey = errors.New("token_usage: unique constraint violated")

type Repository interface {
	Create(ctx context.Context, usage *TokenUsage) error

	CreateForSettlement(ctx context.Context, usage *TokenUsage) error

	CreateBatchWithRollups(ctx context.Context, usages []*TokenUsage) (int64, error)

	GetGenerationByRequestID(ctx context.Context, userID, requestID string) (*TokenUsage, error)

	GetActivityPoints(ctx context.Context, filter ActivityFilter) ([]ActivityPoint, error)

	ListUserRequests(ctx context.Context, filter RequestFilter) ([]*TokenUsage, error)

	GetUserKeyUsage(ctx context.Context, userID string, startDate, endDate time.Time) ([]KeyUsageSummary, error)

	GetUserKeyTotals(ctx context.Context, userID, apiKeyID string, startDate, endDate time.Time) (KeyUsageSummary, error)

	GetByID(ctx context.Context, id int64) (*TokenUsage, error)

	GetUserUsage(ctx context.Context, userID string, startDate, endDate time.Time) ([]UsageSummary, error)

	GetDailyAggregates(ctx context.Context, filter UsageFilter) ([]DailyAggregate, error)

	GetTopUsers(ctx context.Context, startDate, endDate time.Time, limit int, source string) ([]UserUsage, error)

	GetTotalUsage(ctx context.Context, startDate, endDate time.Time, source string) (*UsageSummary, error)

	GetUsageByModel(ctx context.Context, startDate, endDate time.Time, source string) ([]UsageSummary, error)

	GetUsageByProvider(ctx context.Context, startDate, endDate time.Time, source string) ([]UsageSummary, error)

	GetAllUsersUsage(ctx context.Context, startDate, endDate time.Time, limit, offset int) ([]UserUsageDetail, int64, error)

	GetUserUsageDetail(ctx context.Context, userID string, startDate, endDate time.Time) (*UserUsageDetail, error)

	GetUsageStatistics(ctx context.Context, startDate, endDate time.Time) (*UsageStatistics, error)

	GetUsageStatisticsWithGranularity(ctx context.Context, startDate, endDate time.Time, granularity Granularity) (*UsageStatistics, error)

	GetPlatformDailyTrends(ctx context.Context, startDate, endDate time.Time, providerFilter string) ([]PlatformDailyTrend, error)

	GetPlatformTrendsWithGranularity(ctx context.Context, startDate, endDate time.Time, granularity Granularity, providerFilter string) ([]PlatformDailyTrend, error)

	GetLeaderboard(ctx context.Context, filter LeaderboardFilter) ([]LeaderboardEntry, int64, error)

	GetUserDailyUsageForLeaderboard(ctx context.Context, userIDs []string, startDate, endDate time.Time) (map[string][]UserDailyUsage, error)

	GetPlatformStats(ctx context.Context, startDate, endDate time.Time, internalOnly bool) (*PlatformStats, error)

	GetUserEnhancedDetails(ctx context.Context, userID string, startDate, endDate time.Time, internalOnly bool) (*UserUsageDetailEnhanced, error)

	GetUsageByOrganization(ctx context.Context, startDate, endDate time.Time) ([]OrgUsageSummary, error)

	GetScopedTotalUsage(ctx context.Context, scope ScopeFilter, startDate, endDate time.Time) (*UsageSummary, error)
	GetScopedUsageByModel(ctx context.Context, scope ScopeFilter, startDate, endDate time.Time) ([]UsageSummary, error)
	GetScopedUsageByProvider(ctx context.Context, scope ScopeFilter, startDate, endDate time.Time) ([]UsageSummary, error)
	GetScopedTrends(ctx context.Context, scope ScopeFilter, startDate, endDate time.Time, granularity Granularity) ([]PlatformDailyTrend, error)
	GetScopedMemberUsage(ctx context.Context, scope ScopeFilter, startDate, endDate time.Time, limit, offset int) ([]UserUsageDetail, int64, error)

	GetAnalyticsTotals(ctx context.Context, q AnalyticsQuery) (AnalyticsTotals, error)
	GetAnalyticsGroupedSeries(ctx context.Context, q AnalyticsQuery, granularity ActivityGranularity, by BreakdownDimension, top int) ([]GroupedSeriesPoint, error)
	GetAnalyticsBreakdown(ctx context.Context, q AnalyticsQuery, by BreakdownDimension, sort BreakdownSort, limit, offset int) ([]BreakdownRow, int64, error)
	GetAnalyticsReliability(ctx context.Context, q AnalyticsQuery) (AnalyticsReliability, error)
	GetAnalyticsReliabilitySeries(ctx context.Context, q AnalyticsQuery, granularity ActivityGranularity) ([]ReliabilityPoint, error)
	GetAnalyticsCostToServe(ctx context.Context, q AnalyticsQuery) (AnalyticsCostToServe, error)
	GetAnalyticsWaste(ctx context.Context, q AnalyticsQuery, sessions bool) (AnalyticsWaste, error)
	GetCacheGroups(ctx context.Context, q AnalyticsQuery) ([]CacheGroup, error)
	GetPriceHistory(ctx context.Context, organizationID *uint, models []string) (map[string][]domainmodel.Pricing, error)
	GetDailyExportRows(ctx context.Context, q AnalyticsQuery, limit int) ([]DailyExportRow, error)
}

type ScopeFilter struct {
	OrganizationID *uint
}
