package passthrough

import (
	"testing"

	"github.com/shopspring/decimal"

	domainmodel "tokevo/core/internal/domain/catalog/model"
	"tokevo/core/internal/domain/usage/usagetracking"
	"tokevo/core/internal/handlers/inference/creditgate"
	"tokevo/core/internal/infra/inference"
)

func linesPerK(in, out domainmodel.MicroUSD) domainmodel.Pricing {
	return domainmodel.Pricing{Lines: []domainmodel.PriceLine{
		{Unit: domainmodel.Per1KPromptTokens, Amount: in, Currency: "USD"},
		{Unit: domainmodel.Per1KCompletionTokens, Amount: out, Currency: "USD"},
	}}
}

func TestApplyBYOKMetersAtTheInternalPrice(t *testing.T) {
	list := linesPerK(2000, 10000)
	internal := linesPerK(1600, 8000)
	provider := decimal.RequireFromString("0.1")
	e := usagetracking.UsageEvent{CostBasis: "catalog_estimate", ProviderCostUSD: &provider}
	usage := &inference.PassthroughUsage{Found: true, PromptTokens: 1000, CompletionTokens: 500}
	applyBYOK(&e, &BYOKMetering{OrgCredentialID: 9, InternalPricing: internal, ListPricing: &list, PricingVersion: "org-v1-abc"}, "", usage)

	if e.CostBasis != creditgate.CostBasisBYOKInternal || !e.HasExplicitCost || e.CredentialSource != "org_key" {
		t.Fatalf("basis/source: %+v", e)
	}
	if got := e.CostUSD.String(); got != "0.0056" {
		t.Fatalf("internal cost: %s", got)
	}
	if e.ListCostUSD == nil || e.ListCostUSD.String() != "0.007" {
		t.Fatalf("list value: %v", e.ListCostUSD)
	}
	if e.ProviderCostUSD == nil || !e.ProviderCostUSD.IsZero() {
		t.Fatalf("provider cost must be zero: %v", e.ProviderCostUSD)
	}
	if e.OrgCredentialID == nil || *e.OrgCredentialID != 9 || *e.PricingVersion != "org-v1-abc" {
		t.Fatalf("attribution: %+v", e)
	}

	f := usagetracking.UsageEvent{}
	applyBYOK(&f, &BYOKMetering{OrgCredentialID: 9, InternalPricing: internal}, "", nil)
	if !f.CostUSD.IsZero() || f.OrgCredentialID == nil || f.CostBasis != creditgate.CostBasisBYOKInternal {
		t.Fatalf("failure row: %+v", f)
	}

	p := usagetracking.UsageEvent{CostBasis: "catalog_estimate"}
	applyBYOK(&p, nil, "", usage)
	if p.CostBasis != "catalog_estimate" || p.OrgCredentialID != nil {
		t.Fatalf("platform row touched: %+v", p)
	}
}

func TestApplyBYOKMetersCachedInputWithoutALineAtTheInputRate(t *testing.T) {
	e := usagetracking.UsageEvent{}
	usage := &inference.PassthroughUsage{Found: true, PromptTokens: 1000, CompletionTokens: 500, CacheReadTokens: 2000, CacheWriteTokens: 1000}
	applyBYOK(&e, &BYOKMetering{OrgCredentialID: 9, InternalPricing: linesPerK(1600, 8000)}, "", usage)
	if got := e.CostUSD.String(); got != "0.0104" {
		t.Fatalf("internal cost: %s", got)
	}
}

func TestForwardGateRequestIsChargeExemptOnlyForBYOK(t *testing.T) {
	if forwardGateRequest(Admission{ModelKey: "m"}, nil).ChargeExempt {
		t.Fatal("a platform forward must be charged")
	}
	if !forwardGateRequest(Admission{ModelKey: "m", BYOK: &BYOKMetering{}}, nil).ChargeExempt {
		t.Fatal("an org-key forward must be charge exempt")
	}
}
