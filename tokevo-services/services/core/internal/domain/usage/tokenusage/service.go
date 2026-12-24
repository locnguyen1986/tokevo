package tokenusage

import (
	"context"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/shopspring/decimal"
)

type Service struct {
	repo          Repository
	billingStatus BillingStatusResolver
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) RecordUsage(ctx context.Context, usage *TokenUsage) error {
	_, err := s.RecordUsageBatch(ctx, []*TokenUsage{usage})
	return err
}

func (s *Service) RecordUsageBatch(ctx context.Context, usages []*TokenUsage) (int64, error) {
	if len(usages) == 0 {
		return 0, nil
	}
	for _, usage := range usages {
		normalizeUsageRow(usage)
	}
	return s.repo.CreateBatchWithRollups(ctx, usages)
}

func normalizeUsageRow(usage *TokenUsage) {
	hasTokens := usage.PromptTokens+usage.CompletionTokens+usage.CacheCreationTokens+usage.CacheReadTokens > 0
	if usage.EstimatedCostUSD.IsZero() && !usage.CostIsExplicit && hasTokens && !shouldSkipAutomaticCostCalculation(usage) {
		usage.EstimatedCostUSD = EstimateCost(DefaultPriceLookup(), []string{usage.Model, usage.RoutingTarget}, Tokens{
			Prompt: usage.PromptTokens, Completion: usage.CompletionTokens,
			CacheCreation: usage.CacheCreationTokens, CacheCreation1h: usage.CacheCreation1hTokens,
			CacheRead: usage.CacheReadTokens,
		})
	}

	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens +
			usage.CacheCreationTokens + usage.CacheReadTokens
	}

	if usage.CreatedAt.IsZero() {
		usage.CreatedAt = time.Now()
	}
}

func (s *Service) RecordSettled(ctx context.Context, usage *TokenUsage) error {
	if usage == nil {
		return nil
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens +
			usage.CacheCreationTokens + usage.CacheReadTokens
	}
	return s.repo.CreateForSettlement(ctx, usage)
}

func shouldSkipAutomaticCostCalculation(usage *TokenUsage) bool {
	if usage == nil {
		return false
	}
	return usage.Source == "otlp" && usage.Provider == "codex"
}

func (s *Service) GetMyUsage(ctx context.Context, userID string, startDate, endDate time.Time) (*UsageResponse, error) {
	summaries, err := s.repo.GetUserUsage(ctx, userID, startDate, endDate)
	if err != nil {
		return nil, err
	}

	return s.buildUsageResponse(summaries, startDate, endDate), nil
}

func (s *Service) GetMyDailyUsage(ctx context.Context, userID string, startDate, endDate time.Time) ([]DailyAggregate, error) {
	filter := UsageFilter{
		UserID:    userID,
		StartDate: startDate,
		EndDate:   endDate,
	}
	return s.repo.GetDailyAggregates(ctx, filter)
}

func (s *Service) GetPlatformUsage(ctx context.Context, startDate, endDate time.Time, source string) (*PlatformUsageResponse, error) {
	totalUsage, err := s.repo.GetTotalUsage(ctx, startDate, endDate, source)
	if err != nil {
		return nil, err
	}

	byModel, err := s.repo.GetUsageByModel(ctx, startDate, endDate, source)
	if err != nil {
		return nil, err
	}

	byProvider, err := s.repo.GetUsageByProvider(ctx, startDate, endDate, source)
	if err != nil {
		return nil, err
	}

	topUsers, err := s.repo.GetTopUsers(ctx, startDate, endDate, 10, source)
	if err != nil {
		return nil, err
	}

	totalUsage.CacheSavingsUSD = applyCacheSavings(byModel)

	return &PlatformUsageResponse{
		Period: Period{
			StartDate: startDate,
			EndDate:   endDate,
		},
		TotalUsage: *totalUsage,
		ByModel:    byModel,
		ByProvider: byProvider,
		TopUsers:   topUsers,
	}, nil
}

func (s *Service) GetDailyTrends(ctx context.Context, filter UsageFilter) ([]DailyAggregate, error) {
	return s.repo.GetDailyAggregates(ctx, filter)
}

func (s *Service) GetUsageByOrganization(ctx context.Context, startDate, endDate time.Time) ([]OrgUsageSummary, error) {
	summaries, err := s.repo.GetUsageByOrganization(ctx, startDate, endDate)
	if err != nil {
		return nil, err
	}
	for i := range summaries {
		if summaries[i].OrganizationID == 0 {
			summaries[i].Unattributed = true
			if summaries[i].OrganizationName == "" {
				summaries[i].OrganizationName = UnattributedOrganizationName
			}
		}
	}
	return summaries, nil
}

const UnattributedOrganizationName = "Unattributed (no organization)"

func (s *Service) GetScopedUsage(ctx context.Context, scope ScopeFilter, startDate, endDate time.Time) (*PlatformUsageResponse, error) {
	totalUsage, err := s.repo.GetScopedTotalUsage(ctx, scope, startDate, endDate)
	if err != nil {
		return nil, err
	}
	byModel, err := s.repo.GetScopedUsageByModel(ctx, scope, startDate, endDate)
	if err != nil {
		return nil, err
	}
	byProvider, err := s.repo.GetScopedUsageByProvider(ctx, scope, startDate, endDate)
	if err != nil {
		return nil, err
	}
	totalUsage.CacheSavingsUSD = applyCacheSavings(byModel)
	return &PlatformUsageResponse{
		Period:     Period{StartDate: startDate, EndDate: endDate},
		TotalUsage: *totalUsage,
		ByModel:    byModel,
		ByProvider: byProvider,
		TopUsers:   []UserUsage{},
	}, nil
}

func (s *Service) GetScopedTrends(ctx context.Context, scope ScopeFilter, startDate, endDate time.Time, granularity Granularity) ([]PlatformDailyTrend, error) {
	return s.repo.GetScopedTrends(ctx, scope, startDate, endDate, granularity)
}

func (s *Service) GetScopedMemberUsage(ctx context.Context, scope ScopeFilter, startDate, endDate time.Time, limit, offset int) (*AllUsersUsageResponse, error) {
	users, total, err := s.repo.GetScopedMemberUsage(ctx, scope, startDate, endDate, limit, offset)
	if err != nil {
		return nil, err
	}
	return &AllUsersUsageResponse{
		Period: Period{StartDate: startDate, EndDate: endDate},
		Users:  users,
		Total:  total,
	}, nil
}

func (s *Service) GetAllUsersUsage(ctx context.Context, startDate, endDate time.Time, limit, offset int) (*AllUsersUsageResponse, error) {
	users, total, err := s.repo.GetAllUsersUsage(ctx, startDate, endDate, limit, offset)
	if err != nil {
		return nil, err
	}

	return &AllUsersUsageResponse{
		Period: Period{
			StartDate: startDate,
			EndDate:   endDate,
		},
		Users: users,
		Total: total,
	}, nil
}

func (s *Service) GetAdminUserUsage(ctx context.Context, userID string, startDate, endDate time.Time) (*UserUsageDetail, error) {
	return s.repo.GetUserUsageDetail(ctx, userID, startDate, endDate)
}

func (s *Service) GetPlatformStatistics(ctx context.Context, startDate, endDate time.Time) (*UsageStatistics, error) {
	return s.repo.GetUsageStatistics(ctx, startDate, endDate)
}

func (s *Service) GetPlatformStatisticsWithGranularity(ctx context.Context, startDate, endDate time.Time, granularity Granularity) (*UsageStatistics, error) {
	return s.repo.GetUsageStatisticsWithGranularity(ctx, startDate, endDate, granularity)
}

func (s *Service) GetPlatformDailyTrends(ctx context.Context, startDate, endDate time.Time, providerFilter string) ([]PlatformDailyTrend, error) {
	return s.repo.GetPlatformDailyTrends(ctx, startDate, endDate, providerFilter)
}

func (s *Service) GetPlatformTrendsWithGranularity(ctx context.Context, startDate, endDate time.Time, granularity Granularity, providerFilter string) ([]PlatformDailyTrend, error) {
	return s.repo.GetPlatformTrendsWithGranularity(ctx, startDate, endDate, granularity, providerFilter)
}

func (s *Service) GetLeaderboard(ctx context.Context, filter LeaderboardFilter) (*LeaderboardResponse, error) {
	entries, total, err := s.repo.GetLeaderboard(ctx, filter)
	if err != nil {
		return nil, err
	}

	if len(entries) > 0 {
		userIDs := make([]string, len(entries))
		for i, entry := range entries {
			userIDs[i] = entry.UserID
		}

		dailyUsageMap, err := s.repo.GetUserDailyUsageForLeaderboard(ctx, userIDs, filter.StartDate, filter.EndDate)
		if err != nil {
			log.Warn().Err(err).Msg("failed to fetch daily usage for leaderboard mini charts")
		} else {
			for i := range entries {
				if usage, ok := dailyUsageMap[entries[i].UserID]; ok {
					entries[i].DailyUsage = usage
				}
			}
		}
	}

	return &LeaderboardResponse{
		Period: Period{
			StartDate: filter.StartDate,
			EndDate:   filter.EndDate,
		},
		Entries: entries,
		Total:   total,
		Limit:   filter.Limit,
		Offset:  filter.Offset,
	}, nil
}

func (s *Service) GetPlatformStats(ctx context.Context, startDate, endDate time.Time, internalOnly bool) (*PlatformStats, error) {
	return s.repo.GetPlatformStats(ctx, startDate, endDate, internalOnly)
}

func (s *Service) GetUserEnhancedDetails(ctx context.Context, userID string, startDate, endDate time.Time, internalOnly bool) (*UserUsageDetailEnhanced, error) {
	return s.repo.GetUserEnhancedDetails(ctx, userID, startDate, endDate, internalOnly)
}

func (s *Service) buildUsageResponse(summaries []UsageSummary, startDate, endDate time.Time) *UsageResponse {
	response := &UsageResponse{
		Period: Period{
			StartDate: startDate,
			EndDate:   endDate,
		},
		ByModel:    make([]UsageSummary, 0),
		ByProvider: make([]UsageSummary, 0),
	}

	totalPrompt := int64(0)
	totalCompletion := int64(0)
	totalTokens := int64(0)
	totalCost := decimal.Zero
	totalRequests := int64(0)
	totalCacheRead := int64(0)
	totalCacheCreation := int64(0)

	modelMap := make(map[string]*UsageSummary)
	providerMap := make(map[string]*UsageSummary)

	for _, summary := range summaries {
		totalPrompt += summary.TotalPromptTokens
		totalCompletion += summary.TotalCompletionTokens
		totalTokens += summary.TotalTokens
		totalCost = totalCost.Add(summary.EstimatedCostUSD)
		totalRequests += summary.RequestCount
		totalCacheRead += summary.CacheReadTokens
		totalCacheCreation += summary.CacheCreationTokens

		if existing, ok := modelMap[summary.Model]; ok {
			existing.TotalPromptTokens += summary.TotalPromptTokens
			existing.TotalCompletionTokens += summary.TotalCompletionTokens
			existing.TotalTokens += summary.TotalTokens
			existing.EstimatedCostUSD = existing.EstimatedCostUSD.Add(summary.EstimatedCostUSD)
			existing.RequestCount += summary.RequestCount
			existing.CacheReadTokens += summary.CacheReadTokens
			existing.CacheCreationTokens += summary.CacheCreationTokens
		} else {
			modelSummary := summary
			modelSummary.Provider = ""
			modelMap[summary.Model] = &modelSummary
		}

		if existing, ok := providerMap[summary.Provider]; ok {
			existing.TotalPromptTokens += summary.TotalPromptTokens
			existing.TotalCompletionTokens += summary.TotalCompletionTokens
			existing.TotalTokens += summary.TotalTokens
			existing.EstimatedCostUSD = existing.EstimatedCostUSD.Add(summary.EstimatedCostUSD)
			existing.RequestCount += summary.RequestCount
			existing.CacheReadTokens += summary.CacheReadTokens
			existing.CacheCreationTokens += summary.CacheCreationTokens
		} else {
			providerSummary := summary
			providerSummary.Model = ""
			providerMap[summary.Provider] = &providerSummary
		}
	}

	response.TotalUsage = UsageSummary{
		TotalPromptTokens:     totalPrompt,
		TotalCompletionTokens: totalCompletion,
		TotalTokens:           totalTokens,
		EstimatedCostUSD:      totalCost,
		RequestCount:          totalRequests,
		CacheReadTokens:       totalCacheRead,
		CacheCreationTokens:   totalCacheCreation,
	}

	for _, v := range modelMap {
		response.ByModel = append(response.ByModel, *v)
	}

	for _, v := range providerMap {
		response.ByProvider = append(response.ByProvider, *v)
	}

	response.TotalUsage.CacheSavingsUSD = applyCacheSavings(response.ByModel)

	return response
}

func applyCacheSavings(summaries []UsageSummary) decimal.Decimal {
	lookup, total := DefaultPriceLookup(), decimal.Zero
	for i := range summaries {
		if summaries[i].Model == "" {
			continue
		}
		saving := CacheSavings(lookup, summaries[i].Model, int(summaries[i].CacheReadTokens))
		summaries[i].CacheSavingsUSD = saving
		total = total.Add(saving)
	}
	return total
}

// UsageResponse represents the API response for usage queries
type UsageResponse struct {
	Period     Period         `json:"period"`
	TotalUsage UsageSummary   `json:"total_usage"`
	ByModel    []UsageSummary `json:"by_model"`
	ByProvider []UsageSummary `json:"by_provider"`
}

type PlatformUsageResponse struct {
	Period     Period         `json:"period"`
	TotalUsage UsageSummary   `json:"total_usage"`
	ByModel    []UsageSummary `json:"by_model"`
	ByProvider []UsageSummary `json:"by_provider"`
	TopUsers   []UserUsage    `json:"top_users"`
}

type AllUsersUsageResponse struct {
	Period Period            `json:"period"`
	Users  []UserUsageDetail `json:"users"`
	Total  int64             `json:"total"`
}

// Period represents a date range for usage queries
type Period struct {
	StartDate time.Time `json:"start_date"`
	EndDate   time.Time `json:"end_date"`
}
