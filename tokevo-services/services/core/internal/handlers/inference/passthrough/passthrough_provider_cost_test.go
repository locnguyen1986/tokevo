package passthrough

import (
	"net/http"
	"testing"

	"github.com/rs/zerolog"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/limits/usagelimits"
	"tokevo/core/internal/domain/usage/tokenusage"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/infra/inference"
)

func TestRecordUsage_SuccessRowCarriesProviderCost(t *testing.T) {
	repo := &capturingTokenRepo{}
	limits := usagelimits.NewService(&recordingLimitRepo{})
	tracking := usagetracking.NewService(tokenusage.NewService(repo), limits, nil, zerolog.Nop())

	c, _ := newCtx(`{"model":"m"}`, false)
	group := "grp_provider_cost"
	pricing := &domainmodel.Pricing{Lines: []domainmodel.PriceLine{
		{Unit: domainmodel.Per1KPromptTokens, Amount: 2000, Currency: "USD"},
		{Unit: domainmodel.Per1KCompletionTokens, Amount: 12000, Currency: "USD"},
	}}
	RecordUsage(c, tracking, limits, 42, "m", "openai", http.StatusOK,
		&inference.PassthroughUsage{Found: true, PromptTokens: 1000, CompletionTokens: 500},
		UsageIdentity{ReservationGroupID: &group, ProviderPricing: pricing})

	rows := repo.snapshot()
	if len(rows) != 1 {
		t.Fatalf("expected one row, got %d", len(rows))
	}
	row := rows[0]
	if row.ProviderCostUSD == nil {
		t.Fatal("provider_cost_usd must be written for a priced model")
	}
	if row.ProviderCostUSD.String() != "0.008" {
		t.Errorf("provider_cost_usd = %s, want 0.008", row.ProviderCostUSD.String())
	}
	if row.EstimatedCostUSD.IsZero() {
		t.Logf("estimated_cost_usd is zero in this harness (no catalog price registered); the column is untouched by this change")
	}
}

func TestRecordUsage_UnpricedModelLeavesProviderCostNull(t *testing.T) {
	repo := &capturingTokenRepo{}
	limits := usagelimits.NewService(&recordingLimitRepo{})
	tracking := usagetracking.NewService(tokenusage.NewService(repo), limits, nil, zerolog.Nop())

	c, _ := newCtx(`{"model":"m"}`, false)
	group := "grp_unpriced"
	RecordUsage(c, tracking, limits, 42, "m", "openai", http.StatusOK,
		&inference.PassthroughUsage{Found: true, PromptTokens: 1000, CompletionTokens: 500},
		UsageIdentity{ReservationGroupID: &group})

	rows := repo.snapshot()
	if len(rows) != 1 {
		t.Fatalf("expected one row, got %d", len(rows))
	}
	if rows[0].ProviderCostUSD != nil {
		t.Errorf("provider_cost_usd = %s for an unpriced model, want NULL", rows[0].ProviderCostUSD.String())
	}
}
