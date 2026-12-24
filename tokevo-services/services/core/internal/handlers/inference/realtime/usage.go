package realtime

import (
	"encoding/json"
	"fmt"
	"math"
)

type turnUsage struct {
	TextInput      int64
	TextCached     int64
	AudioInput     int64
	AudioCached    int64
	ImageInput     int64
	ImageCached    int64
	TextOutput     int64
	AudioOutput    int64
	TotalInput     int64
	TotalOutput    int64
	TotalCached    int64
	ReasoningInOut int64
}

type wireTurnUsage struct {
	InputTokens       *int64 `json:"input_tokens"`
	OutputTokens      *int64 `json:"output_tokens"`
	InputTokenDetails *struct {
		TextTokens          int64 `json:"text_tokens"`
		AudioTokens         int64 `json:"audio_tokens"`
		ImageTokens         int64 `json:"image_tokens"`
		CachedTokens        int64 `json:"cached_tokens"`
		CachedTokensDetails *struct {
			TextTokens  int64 `json:"text_tokens"`
			AudioTokens int64 `json:"audio_tokens"`
			ImageTokens int64 `json:"image_tokens"`
		} `json:"cached_tokens_details"`
	} `json:"input_token_details"`
	OutputTokenDetails *struct {
		TextTokens      int64 `json:"text_tokens"`
		AudioTokens     int64 `json:"audio_tokens"`
		ReasoningTokens int64 `json:"reasoning_tokens"`
	} `json:"output_token_details"`
}

func parseTurnUsage(raw json.RawMessage) (turnUsage, bool, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return turnUsage{}, false, nil
	}
	var w wireTurnUsage
	if err := json.Unmarshal(raw, &w); err != nil {
		return turnUsage{}, false, fmt.Errorf("realtime: decode usage: %w", err)
	}
	if w.InputTokens == nil || w.OutputTokens == nil {
		return turnUsage{}, false, nil
	}
	u := turnUsage{TotalInput: *w.InputTokens, TotalOutput: *w.OutputTokens}
	if d := w.InputTokenDetails; d != nil {
		u.TextInput, u.AudioInput, u.ImageInput = d.TextTokens, d.AudioTokens, d.ImageTokens
		u.TotalCached = d.CachedTokens
		if cd := d.CachedTokensDetails; cd != nil {
			u.TextCached, u.AudioCached, u.ImageCached = cd.TextTokens, cd.AudioTokens, cd.ImageTokens
		} else {
			u.TextCached = d.CachedTokens
		}
	} else {
		u.TextInput = u.TotalInput
	}
	if d := w.OutputTokenDetails; d != nil {
		u.TextOutput, u.AudioOutput, u.ReasoningInOut = d.TextTokens, d.AudioTokens, d.ReasoningTokens
	} else {
		u.TextOutput = u.TotalOutput
	}
	for _, v := range []int64{u.TotalInput, u.TotalOutput, u.TextInput, u.AudioInput, u.ImageInput,
		u.TextCached, u.AudioCached, u.ImageCached, u.TextOutput, u.AudioOutput} {
		if v < 0 {
			return turnUsage{}, false, fmt.Errorf("realtime: usage reports a negative count")
		}
	}
	if u.TextCached > u.TextInput || u.AudioCached > u.AudioInput || u.ImageCached > u.ImageInput {
		return turnUsage{}, false, fmt.Errorf("realtime: usage reports more cached tokens than input tokens of that modality")
	}
	if u.TextInput+u.AudioInput+u.ImageInput != u.TotalInput || u.TextOutput+u.AudioOutput != u.TotalOutput {
		return turnUsage{}, false, fmt.Errorf("realtime: usage breakdown does not sum to its totals")
	}
	u.TextInput -= u.TextCached
	u.AudioInput -= u.AudioCached
	u.ImageInput -= u.ImageCached
	return u, true, nil
}

type itemUsage struct {
	Seconds int64
	Tokens  bool
}

func parseItemUsage(raw json.RawMessage) (itemUsage, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return itemUsage{}, false
	}
	var w struct {
		Type    string   `json:"type"`
		Seconds *float64 `json:"seconds"`
	}
	if err := json.Unmarshal(raw, &w); err != nil {
		return itemUsage{}, false
	}
	switch w.Type {
	case "duration":
		if w.Seconds == nil || *w.Seconds < 0 {
			return itemUsage{}, false
		}
		return itemUsage{Seconds: int64(math.Ceil(*w.Seconds))}, true
	case "tokens":
		return itemUsage{Tokens: true}, false
	}
	return itemUsage{}, false
}
