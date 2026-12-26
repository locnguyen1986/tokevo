package model

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxSuggestedModels    = 4
	suggestEveryModelUpTo = 4
)

var (
	notForChat        = regexp.MustCompile(`(?i)embed|whisper|tts|audio|realtime|transcri|speech|image|dall-?e|imagen|veo|sora|moderation|rerank|guard|live|search`)
	notFirst          = regexp.MustCompile(`(?i)preview|beta|:free|:extended|:thinking|\d{8}$|\d{4}-\d{2}-\d{2}$|latest$|instruct|base$`)
	suggestedFamilies = []*regexp.Regexp{
		regexp.MustCompile(`(?i)claude-?[\d.-]*sonnet`),
		regexp.MustCompile(`(?i)claude-?[\d.-]*opus`),
		regexp.MustCompile(`(?i)claude-?[\d.-]*haiku`),
		regexp.MustCompile(`(?i)gpt-[\d.]+-codex$`),
		regexp.MustCompile(`(?i)gpt-[\d.]+$`),
		regexp.MustCompile(`(?i)gpt-[\d.]+-mini$`),
		regexp.MustCompile(`(?i)gemini-[\d.]+-pro$`),
		regexp.MustCompile(`(?i)gemini-[\d.]+-flash$`),
		regexp.MustCompile(`(?i)deepseek-(?:v[\d.]+|chat)$`),
		regexp.MustCompile(`(?i)devstral|codestral|mistral-large`),
		regexp.MustCompile(`(?i)qwen[\d.]*-?coder`),
		regexp.MustCompile(`(?i)llama-[\d.]+-70b`),
	}
	digitsOrText = regexp.MustCompile(`\d+|\D+`)
)

func SuggestModels(previews []ProviderModelPreview) {
	var chat, usable []*ProviderModelPreview
	for i := range previews {
		preview := &previews[i]
		id := preview.ProviderOriginalModelID
		if notForChat.MatchString(id) {
			continue
		}
		chat = append(chat, preview)
		if hasKnownPrice(preview) && !notFirst.MatchString(id) {
			usable = append(usable, preview)
		}
	}
	if len(chat) <= suggestEveryModelUpTo {
		for _, preview := range chat {
			preview.Suggested = true
		}
		return
	}
	picked := 0
	for _, family := range suggestedFamilies {
		var best *ProviderModelPreview
		for _, preview := range usable {
			if preview.Suggested || !family.MatchString(preview.ProviderOriginalModelID) {
				continue
			}
			if best == nil || compareNumeric(preview.ProviderOriginalModelID, best.ProviderOriginalModelID) > 0 {
				best = preview
			}
		}
		if best != nil && picked < maxSuggestedModels {
			best.Suggested = true
			picked++
		}
	}
	if picked == 0 {
		for _, preview := range usable[:min(3, len(usable))] {
			preview.Suggested = true
		}
	}
}

func hasKnownPrice(preview *ProviderModelPreview) bool {
	pricing := preview.Pricing
	if len(pricing.Lines) == 0 && preview.ReferencePricing != nil {
		pricing = *preview.ReferencePricing
	}
	amount := func(unit PriceUnit) (MicroUSD, bool) {
		i := slices.IndexFunc(pricing.Lines, func(line PriceLine) bool { return line.Unit == unit })
		if i < 0 {
			return 0, false
		}
		return pricing.Lines[i].Amount, true
	}
	input, inputOK := amount(Per1KPromptTokens)
	output, outputOK := amount(Per1KCompletionTokens)
	return inputOK && outputOK && (input > 0 || output > 0)
}

func compareNumeric(a, b string) int {
	return slices.CompareFunc(digitsOrText.FindAllString(a, -1), digitsOrText.FindAllString(b, -1), func(x, y string) int {
		m, errX := strconv.Atoi(x)
		n, errY := strconv.Atoi(y)
		if errX == nil && errY == nil {
			return m - n
		}
		return strings.Compare(strings.ToLower(x), strings.ToLower(y))
	})
}

const maxRecommendedModels = 24

const (
	LeftOutNotChat = "not_chat"
	LeftOutNoPrice = "no_price"
	LeftOutVariant = "variant"
	LeftOutOlder   = "older"
	LeftOutMore    = "more"
)

var (
	variantOnly   = regexp.MustCompile(`(?i)preview|beta|-exp\b|:free|:extended|:thinking|latest$|base$|gpt-.*instruct`)
	releaseSuffix = regexp.MustCompile(`-(?:\d{8}|\d{4}-\d{2}-\d{2}|\d{4})$`)
	digits        = regexp.MustCompile(`\d+`)
)

func RecommendModels(previews []ProviderModelPreview) {
	var chat []*ProviderModelPreview
	listed, priced := map[string]bool{}, false
	for i := range previews {
		preview := &previews[i]
		preview.Recommended, preview.LeftOut = false, ""
		listed[strings.ToLower(preview.ProviderOriginalModelID)] = true
		if notForChat.MatchString(preview.ProviderOriginalModelID) {
			preview.LeftOut = LeftOutNotChat
			continue
		}
		priced = priced || hasKnownPrice(preview)
		chat = append(chat, preview)
	}
	usable := make([]*ProviderModelPreview, 0, len(chat))
	for _, preview := range chat {
		id := strings.ToLower(preview.ProviderOriginalModelID)
		undated := releaseSuffix.ReplaceAllString(id, "")
		switch {
		case priced && !hasKnownPrice(preview):
			preview.LeftOut = LeftOutNoPrice
		case len(chat) > suggestEveryModelUpTo && (variantOnly.MatchString(id) || (undated != id && listed[undated])):
			preview.LeftOut = LeftOutVariant
		default:
			usable = append(usable, preview)
		}
	}
	if len(usable) > maxRecommendedModels {
		usable = newestOfEachFamily(usable)
	}
	if len(usable) > maxRecommendedModels {
		usable = knownFamiliesOnly(usable)
	}
	for _, preview := range usable {
		preview.Recommended = true
	}
}

func newestOfEachFamily(models []*ProviderModelPreview) []*ProviderModelPreview {
	newest := map[string]*ProviderModelPreview{}
	family := func(preview *ProviderModelPreview) string {
		name := releaseSuffix.ReplaceAllString(strings.ToLower(preview.ProviderOriginalModelID), "")
		return strings.Trim(strings.ReplaceAll(digits.ReplaceAllString(name, ""), ".", ""), "-")
	}
	for _, preview := range models {
		best := newest[family(preview)]
		if best == nil || compareNumeric(preview.ProviderOriginalModelID, best.ProviderOriginalModelID) > 0 {
			newest[family(preview)] = preview
		}
	}
	return keepOnly(models, LeftOutOlder, func(preview *ProviderModelPreview) bool { return newest[family(preview)] == preview })
}

func knownFamiliesOnly(models []*ProviderModelPreview) []*ProviderModelPreview {
	known := func(preview *ProviderModelPreview) bool {
		return slices.ContainsFunc(suggestedFamilies, func(family *regexp.Regexp) bool {
			return family.MatchString(preview.ProviderOriginalModelID)
		})
	}
	picked := models
	if slices.ContainsFunc(models, known) {
		picked = keepOnly(models, LeftOutMore, known)
	}
	for _, preview := range picked[min(maxRecommendedModels, len(picked)):] {
		preview.LeftOut = LeftOutMore
	}
	return picked[:min(maxRecommendedModels, len(picked))]
}

func keepOnly(models []*ProviderModelPreview, reason string, keep func(*ProviderModelPreview) bool) []*ProviderModelPreview {
	var kept []*ProviderModelPreview
	for _, preview := range models {
		if keep(preview) {
			kept = append(kept, preview)
		} else {
			preview.LeftOut = reason
		}
	}
	return kept
}
