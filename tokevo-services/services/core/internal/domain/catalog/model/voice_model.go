package model

import "strings"

func IsVoiceModel(pm *ProviderModel) bool {
	if pm == nil {
		return false
	}
	if PricesAudioSeconds(pm.Pricing) {
		return true
	}
	for _, l := range pm.Pricing.Lines {
		if l.Unit == Per1KAudioOutputTokens {
			return true
		}
	}
	return IsVoiceModelID(pm.ProviderOriginalModelID) || IsVoiceModelID(pm.ModelPublicID)
}

var (
	voiceModelPrefixes = []string{"gpt-realtime", "gpt-live-", "whisper-", "tts-"}
	voiceModelMarks    = []string{"transcribe", "-tts", "-realtime"}
)

func IsVoiceModelID(id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	if id == "" {
		return false
	}
	for _, p := range voiceModelPrefixes {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	for _, m := range voiceModelMarks {
		if strings.Contains(id, m) {
			return true
		}
	}
	return false
}
