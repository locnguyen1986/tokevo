package model

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
)

const rankedModels = 3

var (
	notForChains = regexp.MustCompile(`(?i)codex|gpt-.*-pro$|(?:^|/)o\d-pro|usagestub`)
	strongFirst  = []*regexp.Regexp{
		regexp.MustCompile(`(?i)claude-?[\d.-]*sonnet`),
		regexp.MustCompile(`(?i)gpt-[\d.]+$`),
		regexp.MustCompile(`(?i)gemini-[\d.]+-pro$`),
		regexp.MustCompile(`(?i)claude-?[\d.-]*opus`),
		regexp.MustCompile(`(?i)grok-[\d.]+$`),
		regexp.MustCompile(`(?i)deepseek-(?:v[\d.]+|chat|reasoner)$`),
		regexp.MustCompile(`(?i)mistral-large`),
	}
	smallModel = regexp.MustCompile(`(?i)haiku|mini|nano|flash|lite|small|fast|instant|ministral`)
	modelSize  = regexp.MustCompile(`(?i)(\d+)b\b`)
)

func chainModels(live []*ProviderModel) []*ProviderModel {
	seen := map[string]bool{}
	var out []*ProviderModel
	for _, pm := range live {
		if pm == nil || seen[pm.ModelPublicID] || notForChat.MatchString(pm.ModelPublicID) || notForChains.MatchString(pm.ModelPublicID) {
			continue
		}
		if _, priced := blendedPrice(pm); !priced {
			continue
		}
		seen[pm.ModelPublicID] = true
		out = append(out, pm)
	}
	return out
}

func blendedPrice(pm *ProviderModel) (MicroUSD, bool) {
	var input, output MicroUSD
	var hasInput, hasOutput bool
	for _, line := range pm.Pricing.Lines {
		switch line.Unit {
		case Per1KPromptTokens:
			input, hasInput = line.Amount, true
		case Per1KCompletionTokens:
			output, hasOutput = line.Amount, true
		default:
		}
	}
	return 3*input + output, hasInput && hasOutput
}

func CheapestModels(live []*ProviderModel) []string {
	models := chainModels(live)
	slices.SortStableFunc(models, func(a, b *ProviderModel) int {
		x, _ := blendedPrice(a)
		y, _ := blendedPrice(b)
		return cmp.Or(cmp.Compare(x, y), cmp.Compare(sizeOf(b), sizeOf(a)), cmp.Compare(a.ModelPublicID, b.ModelPublicID))
	})
	return publicIDs(models)
}

func StrongestModels(live []*ProviderModel) []string {
	models := chainModels(live)
	family := func(pm *ProviderModel) int {
		if i := slices.IndexFunc(strongFirst, func(re *regexp.Regexp) bool { return re.MatchString(pm.ModelPublicID) }); i >= 0 {
			return i
		}
		if smallModel.MatchString(pm.ModelPublicID) {
			return len(strongFirst) + 1
		}
		return len(strongFirst)
	}
	slices.SortStableFunc(models, func(a, b *ProviderModel) int {
		if order := cmp.Compare(family(a), family(b)); order != 0 {
			return order
		}
		if family(a) < len(strongFirst) {
			return compareNumeric(b.ModelPublicID, a.ModelPublicID)
		}
		x, _ := blendedPrice(a)
		y, _ := blendedPrice(b)
		return cmp.Or(cmp.Compare(y, x), cmp.Compare(sizeOf(b), sizeOf(a)), cmp.Compare(a.ModelPublicID, b.ModelPublicID))
	})
	used := map[int]bool{}
	return publicIDs(slices.DeleteFunc(models, func(pm *ProviderModel) bool {
		known := family(pm) < len(strongFirst)
		again := known && used[family(pm)]
		used[family(pm)] = true
		return again
	}))
}

func FirstOf(models []string) []string { return models[:min(rankedModels, len(models))] }

func sizeOf(pm *ProviderModel) int {
	size := 0
	for _, match := range modelSize.FindAllStringSubmatch(pm.ModelPublicID, -1) {
		if n, err := strconv.Atoi(match[1]); err == nil {
			size = max(size, n)
		}
	}
	return size
}

func publicIDs(models []*ProviderModel) []string {
	out := make([]string, len(models))
	for i, pm := range models {
		out[i] = pm.ModelPublicID
	}
	return out
}
