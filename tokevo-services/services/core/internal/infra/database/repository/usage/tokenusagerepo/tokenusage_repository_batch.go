package tokenusagerepo

import (
	"context"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"

	"tokevo/core/internal/domain/usage/tokenusage"
)

var batchInsertColumns = []string{
	"user_id", "project_id", "organization_id", "team_id",
	"model", "provider", "routing_target",
	"prompt_tokens", "completion_tokens", "total_tokens",
	"cache_read_tokens", "cache_creation_tokens",
	"run_id", "cost_basis", "pricing_version", "routing_decision",
	"estimated_cost_usd", "provider_cost_usd", "request_id", "stream",
	"user_agent", "client_name", "source", "workload_class",
	"usage_limit_reservation_group_id",
	"api_key_id", "duration_ms", "time_to_first_token_ms",
	"status", "upstream_status", "error_class", "finish_reason", "usage_reported",
	"credential_source", "pool_credential_id",
	"org_credential_id", "list_cost_usd",
	"agent_type", "agent_id", "agent_revision",
	"launch_id", "client_session_id", "upstream_request_id",
	"cache_creation_1h_tokens",
	"tags",
	"execution_id",
	"created_at",
}

func (r *TokenUsageGormRepository) CreateBatchWithRollups(ctx context.Context, usages []*tokenusage.TokenUsage) (int64, error) {
	if len(usages) == 0 {
		return 0, nil
	}

	payload, err := json.Marshal(batchPayload(usages))
	if err != nil {
		return 0, fmt.Errorf("tokenusagerepo: encode the usage batch: %w", err)
	}

	var inserted int64
	var receipt string
	for _, row := range usages {
		row.Inserted = false
	}
	if err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SET LOCAL tokevo.usage_rollup_write = 'on'`).Error; err != nil {
			return err
		}
		if err := tx.Raw(`SELECT record_usage_batch(?::jsonb)`, string(payload)).Scan(&inserted).Error; err != nil {
			return err
		}
		return tx.Raw(`SELECT COALESCE(current_setting('tokevo.usage_inserted_execution_ids', true), '')`).Scan(&receipt).Error
	}); err != nil {
		return 0, err
	}
	var ids []string
	_ = json.Unmarshal([]byte(receipt), &ids)
	fresh := make(map[string]bool, len(ids))
	for _, id := range ids {
		fresh[id] = true
	}
	for _, row := range usages {
		row.Inserted = inserted == int64(len(usages))
		if row.ExecutionID != nil && fresh[*row.ExecutionID] {
			row.Inserted = true
			delete(fresh, *row.ExecutionID)
		}
	}
	return inserted, nil
}

func batchRowArgs(u *tokenusage.TokenUsage) []any {
	return []any{
		u.UserID, u.ProjectID, u.OrganizationID, u.TeamID,
		u.Model, u.Provider, u.RoutingTarget,
		u.PromptTokens, u.CompletionTokens, u.TotalTokens,
		u.CacheReadTokens, u.CacheCreationTokens,
		u.RunID, u.CostBasis, u.PricingVersion, u.RoutingDecision,
		u.EstimatedCostUSD, u.ProviderCostUSD, u.RequestID, u.Stream,
		u.UserAgent, u.ClientName, u.Source, u.WorkloadClass,
		u.UsageLimitReservationGroupID,
		u.APIKeyID, u.DurationMS, u.TimeToFirstTokenMS,
		u.Status, u.UpstreamStatus, u.ErrorClass, u.FinishReason, u.UsageReported,
		u.CredentialSource, u.PoolCredentialID,
		u.OrgCredentialID, u.ListCostUSD,
		u.AgentType, u.AgentID, u.AgentRevision,
		u.LaunchID, u.ClientSessionID, u.UpstreamRequestID,
		u.CacheCreation1hTokens,
		u.Tags,
		u.ExecutionID,
		u.CreatedAt,
	}
}

func batchPayload(usages []*tokenusage.TokenUsage) []map[string]any {
	out := make([]map[string]any, 0, len(usages))
	for _, u := range usages {
		row := map[string]any{}
		args := batchRowArgs(u)
		for i, col := range batchInsertColumns {
			row[col] = args[i]
		}
		if u.RoutingDecision != nil && json.Valid([]byte(*u.RoutingDecision)) {
			row["routing_decision"] = json.RawMessage(*u.RoutingDecision)
		}
		out = append(out, row)
	}
	return out
}
