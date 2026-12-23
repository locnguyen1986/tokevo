package model

import (
	"testing"

	"tokevo/core/internal/utils/httpclients/chat"
)

func TestReferencePriceMatchesOnlyTheNamedModel(t *testing.T) {
	price := func(amount MicroUSD) Pricing {
		return Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: amount, Currency: "USD"}}}
	}
	prices := map[string]Pricing{
		"anthropic/claude-opus-4.6":   price(1),
		"openai/gpt-4o":               price(2),
		"openai/gpt-4o-2024-05-13":    price(3),
		"google/gemini-2.5-pro":       price(4),
		"mistralai/mistral-large":     price(5),
		"meta-llama/llama-3.3-70b":    price(6),
		"anthropic/claude-3-7-sonnet": price(7),
	}
	for _, tc := range []struct {
		kind ProviderKind
		id   string
		want MicroUSD
	}{
		{ProviderAnthropic, "claude-opus-4-6", 1},
		{ProviderAnthropic, "claude-opus-4-6-20260101", 1},
		{ProviderAnthropic, "claude-3-7-sonnet-20250219", 7},
		{ProviderOpenAI, "gpt-4o", 2},
		{ProviderOpenAI, "gpt-4o-2024-05-13", 3},
		{ProviderGoogle, "models/gemini-2.5-pro", 4},
		{ProviderMistral, "mistral-large", 5},
		// A dated or smaller sibling can cost something else: no suggestion.
		{ProviderOpenAI, "gpt-4o-2024-11-20", 0},
		{ProviderOpenAI, "gpt-4o-mini", 0},
		{ProviderAnthropic, "claude-opus-4-7", 0},
		// Hosts set their own prices for other companies' models.
		{ProviderGroq, "llama-3.3-70b", 0},
		{ProviderCustom, "gpt-4o", 0},
		{ProviderOpenAI, "", 0},
	} {
		got, ok := ReferencePrice(tc.kind, tc.id, prices)
		if ok != (tc.want != 0) || (ok && got.Lines[0].Amount != tc.want) {
			t.Errorf("%s %q: got %v %v, want %d", tc.kind, tc.id, got, ok, tc.want)
		}
	}
}

func TestPricingFromUSDPerToken(t *testing.T) {
	got, ok := PricingFromUSDPerToken("0.000003", "0.000015", "0.00000375", "0.0000003")
	want := []PriceLine{
		{Unit: Per1KPromptTokens, Amount: 3000, Currency: "USD"},
		{Unit: Per1KCompletionTokens, Amount: 15000, Currency: "USD"},
		{Unit: Per1KCacheCreationTokens, Amount: 3750, Currency: "USD"},
		{Unit: Per1KCacheReadTokens, Amount: 300, Currency: "USD"},
	}
	if !ok || len(got.Lines) != len(want) {
		t.Fatalf("got %v %v", got, ok)
	}
	for i := range want {
		if got.Lines[i] != want[i] {
			t.Errorf("line %d: got %v, want %v", i, got.Lines[i], want[i])
		}
	}
	if got, ok := PricingFromUSDPerToken("0.0000000001", "0.000001", "", ""); !ok || got.Lines[0].Amount != 1 {
		t.Errorf("a tiny price must not become free: %v %v", got, ok)
	}
	for _, bad := range [][2]string{{"0", "0"}, {"-1", "-1"}, {"0.000003", ""}, {"", "0.000003"}, {"abc", "0.1"}, {"3", "15"}} {
		if got, ok := PricingFromUSDPerToken(bad[0], bad[1], "", ""); ok {
			t.Errorf("%v must be unknown, got %v", bad, got)
		}
	}
}

func TestManualModelIDs(t *testing.T) {
	provider := &Provider{Metadata: map[string]string{MetadataKeyManualModelIDs: " a/b, c:7b ,,\r\na/b\nd"}}
	ids := ManualModelIDs(provider)
	if len(ids) != 3 || ids[0] != "a/b" || ids[1] != "c:7b" || ids[2] != "d" {
		t.Fatalf("got %q", ids)
	}
	if ManualModelIDs(nil) != nil || len(ManualModelIDs(&Provider{})) != 0 {
		t.Fatal("no metadata must mean no ids")
	}
	merged := WithManualModels([]chat.Model{{ID: "d"}, {ID: "x"}}, ids)
	if len(merged) != 4 || merged[0].ID != "d" || merged[1].ID != "x" || merged[2].ID != "a/b" || merged[3].ID != "c:7b" {
		t.Fatalf("got %v", merged)
	}
}

func TestListedUSDPerToken(t *testing.T) {
	raw := func(prompt, completion any) map[string]any {
		return map[string]any{"pricing": map[string]any{"prompt": prompt, "completion": completion}}
	}
	if got := listedUSDPerToken(raw("0.0000004", "0.0000016")); got == nil || got.Lines[0].Amount != 400 || got.Lines[1].Amount != 1600 {
		t.Errorf("OpenRouter format: got %v", got)
	}
	for name, bad := range map[string]map[string]any{
		"no pricing": {}, "free": raw("0", "0"), "router": raw("-1", "-1"),
		"USD per million": raw("0.6", "0.8"), "numbers": raw(0.0000004, 0.0000016),
	} {
		if got := listedUSDPerToken(bad); got != nil {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
