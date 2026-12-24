package billing

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingsettle"
	"tokevo/core/internal/domain/usage/tokenusage"
)

func TestSettlementWriterPreservesAgentAttribution(t *testing.T) {
	repo := &dimensionUsageRepo{}
	writer := NewSettlementUsageWriter(tokenusage.NewService(repo))
	typ, id, rev := "custom", "custom:0123456789abcdef", 5
	require.NoError(t, writer.Record(context.Background(), billingsettle.UsageRow{
		ExecutionID: uuid.New(), AgentType: &typ, AgentID: &id, AgentRevision: &rev, PromptTokens: 1,
	}))
	require.Equal(t, &typ, repo.row.AgentType)
	require.Equal(t, &id, repo.row.AgentID)
	require.Equal(t, &rev, repo.row.AgentRevision)

	require.NoError(t, writer.Record(context.Background(), billingsettle.UsageRow{ExecutionID: uuid.New()}))
	require.Nil(t, repo.row.AgentType)
	require.Nil(t, repo.row.AgentID)
	require.Nil(t, repo.row.AgentRevision)
}
