package model

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	maxSuggestedModels = 4
	// A provider with this few chat models is usually someone's own server:
	// everything it serves was put there on purpose.
	suggestEveryModelUpTo = 4
)

var (
	notForChat = regexp.MustCompile(`(?i)embed|whisper|tts|audio|realtime|transcri|speech|image|dall-?e|imagen|veo|sora|moderation|rerank|guard|live|search`)
	notFirst   = regexp.MustCompile(`(?i)preview|beta|:free|:extended|:thinking|\d{8}$|\d{4}-\d{2}-\d{2}$|latest$|instruct|base$`)
	// The families coding tools use, the most useful first.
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

// SuggestModels marks the models to start with: every chat model of a short
// list, otherwise the newest priced model of a few families. It only marks;
// a person or a command still decides what is added.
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

// hasKnownPrice reports whether a preview has an input and an output price.
// Zero for both means "not stated" as often as "free".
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

// compareNumeric orders ids so that a higher version is larger: 4.10 after 4.9.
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
