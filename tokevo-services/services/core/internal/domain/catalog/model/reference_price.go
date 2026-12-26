package model

import (
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

const (
	ReferencePricingFromProvider   = "provider"
	ReferencePricingFromPublicList = "public_list"
)

var referenceVendors = map[ProviderKind]string{
	ProviderOpenAI:     "openai",
	ProviderAnthropic:  "anthropic",
	ProviderGoogle:     "google",
	ProviderMistral:    "mistralai",
	ProviderCohere:     "cohere",
	ProviderPerplexity: "perplexity",
}

func HasReferencePrices(kind ProviderKind) bool {
	_, ok := referenceVendors[kind]
	return ok
}

func ReferencePrice(kind ProviderKind, upstreamID string, prices map[string]Pricing) (Pricing, bool) {
	vendor, ok := referenceVendors[kind]
	if !ok {
		return Pricing{}, false
	}
	name := strings.ToLower(strings.TrimSpace(upstreamID))
	if slash := strings.LastIndex(name, "/"); slash >= 0 {
		name = name[slash+1:]
	}
	if name == "" {
		return Pricing{}, false
	}
	undated := withoutReleaseDate(name)
	for _, candidate := range []string{name, dottedVersion(name), undated, dottedVersion(undated)} {
		if pricing, found := prices[vendor+"/"+candidate]; found {
			return pricing, true
		}
	}
	return Pricing{}, false
}

func allDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func withoutReleaseDate(name string) string {
	dash := strings.LastIndex(name, "-")
	if dash > 0 && len(name)-dash-1 == 8 && allDigits(name[dash+1:]) {
		return name[:dash]
	}
	return name
}

func dottedVersion(name string) string {
	parts := strings.Split(name, "-")
	out := parts[:1:1]
	for _, part := range parts[1:] {
		if last := out[len(out)-1]; allDigits(part) && allDigits(last) {
			out[len(out)-1] = last + "." + part
			continue
		}
		out = append(out, part)
	}
	return strings.Join(out, "-")
}

func PricingFromUSDPerToken(prompt, completion, cacheWrite, cacheRead string) (Pricing, bool) {
	input, inputOK := microUSDPer1K(prompt)
	output, outputOK := microUSDPer1K(completion)
	if !inputOK || !outputOK {
		return Pricing{}, false
	}
	lines := []PriceLine{
		{Unit: Per1KPromptTokens, Amount: input, Currency: "USD"},
		{Unit: Per1KCompletionTokens, Amount: output, Currency: "USD"},
	}
	if amount, ok := microUSDPer1K(cacheWrite); ok {
		lines = append(lines, PriceLine{Unit: Per1KCacheCreationTokens, Amount: amount, Currency: "USD"})
	}
	if amount, ok := microUSDPer1K(cacheRead); ok {
		lines = append(lines, PriceLine{Unit: Per1KCacheReadTokens, Amount: amount, Currency: "USD"})
	}
	return Pricing{Lines: lines}, true
}

var maxUSDPerToken = decimal.New(1, -2)

func listedUSDPerToken(raw map[string]any) *Pricing {
	for _, list := range []string{"pricing_usd", "pricing"} {
		pricing, _ := raw[list].(map[string]any)
		text := func(keys ...string) string {
			for _, key := range keys {
				if value, ok := pricing[key].(string); ok {
					return value
				}
			}
			return ""
		}
		found, ok := PricingFromUSDPerToken(text("prompt"), text("completion"), text("input_cache_write", "cache_write"), text("input_cache_read", "cache_read"))
		if !ok {
			continue
		}
		if amount, ok := microUSDPer1K(text("input_cache_write_1h", "cache_write_1h")); ok {
			found.Lines = append(found.Lines, PriceLine{Unit: Per1KCacheCreation1hTokens, Amount: amount, Currency: "USD"})
		}
		return &found
	}
	return nil
}

func answersInText(raw map[string]any) bool {
	outputs := extractStringSliceFromMap(raw, "architecture", "output_modalities")
	return len(outputs) == 0 || slices.Contains(outputs, "text")
}

func microUSDPer1K(usdPerToken string) (MicroUSD, bool) {
	value, err := decimal.NewFromString(strings.TrimSpace(usdPerToken))
	if err != nil || !value.IsPositive() || value.GreaterThan(maxUSDPerToken) {
		return 0, false
	}
	return MicroUSD(max(value.Shift(9).Round(0).IntPart(), 1)), true
}
