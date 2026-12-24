package model

import (
	"strings"

	"github.com/shopspring/decimal"
)

// Where a ReferencePricing suggestion came from.
const (
	ReferencePricingFromProvider   = "provider"    // the provider's own model list
	ReferencePricingFromPublicList = "public_list" // TOKEVO_CORE_REFERENCE_PRICES_URL
)

// referenceVendors maps a provider kind that sells its own models to the
// vendor prefix public price lists use. A host of other companies' models
// (Groq, Together, DeepInfra, a custom endpoint) sets its own prices, so
// nothing is suggested for it.
var referenceVendors = map[ProviderKind]string{
	ProviderOpenAI:     "openai",
	ProviderAnthropic:  "anthropic",
	ProviderGoogle:     "google",
	ProviderMistral:    "mistralai",
	ProviderCohere:     "cohere",
	ProviderPerplexity: "perplexity",
}

// HasReferencePrices reports whether public list prices apply to this kind.
func HasReferencePrices(kind ProviderKind) bool {
	_, ok := referenceVendors[kind]
	return ok
}

// ReferencePrice finds the public list price of an upstream model id. It
// accepts the exact name, the same name with its version dotted
// (claude-opus-4-6 for claude-opus-4.6) and the same name without an
// eight-digit release date. It never falls back to a related model.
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

// dottedVersion joins neighbouring numeric segments: claude-opus-4-6 becomes
// claude-opus-4.6.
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

// PricingFromUSDPerToken builds price lines from USD-per-token strings. It
// answers false unless both the input and output prices are positive: a
// missing or zero price is unknown, never free.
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

// maxUSDPerToken ($10,000 per million) is far above any real price: a larger
// figure is a price per million tokens in the wrong field, not a price.
var maxUSDPerToken = decimal.New(1, -2)

// listedUSDPerToken reads a price from a provider's own model list in the
// OpenRouter format: {"pricing": {"prompt": "0.000003", "completion": ...}},
// strings in USD per token. A sync does not read this format, so it is only
// ever a suggestion.
func listedUSDPerToken(raw map[string]any) *Pricing {
	pricing, ok := raw["pricing"].(map[string]any)
	if !ok {
		return nil
	}
	text := func(key string) string {
		value, _ := pricing[key].(string)
		return value
	}
	found, ok := PricingFromUSDPerToken(text("prompt"), text("completion"), text("input_cache_write"), text("input_cache_read"))
	if !ok {
		return nil
	}
	return &found
}

// microUSDPer1K converts USD per token to micro-USD per 1K tokens. A positive
// price below one unit becomes one, so it never turns into free.
func microUSDPer1K(usdPerToken string) (MicroUSD, bool) {
	value, err := decimal.NewFromString(strings.TrimSpace(usdPerToken))
	if err != nil || !value.IsPositive() || value.GreaterThan(maxUSDPerToken) {
		return 0, false
	}
	return MicroUSD(max(value.Shift(9).Round(0).IntPart(), 1)), true
}
