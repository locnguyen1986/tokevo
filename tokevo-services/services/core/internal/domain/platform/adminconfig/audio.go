package adminconfig

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	KeySpeechEnabled       = "TOKEVO_CORE_SPEECH_ENABLED"
	KeySpeechModel         = "TOKEVO_CORE_SPEECH_MODEL"
	KeySpeechFallbackModel = "TOKEVO_CORE_SPEECH_FALLBACK_MODEL"
	KeySpeechVoice         = "TOKEVO_CORE_SPEECH_VOICE"
	KeySpeechFormat        = "TOKEVO_CORE_SPEECH_FORMAT"
	KeySpeechRetries       = "TOKEVO_CORE_SPEECH_RETRIES"
	KeySpeechMaxInputChars = "TOKEVO_CORE_SPEECH_MAX_INPUT_CHARS"

	KeyRealtimeEnabled            = "TOKEVO_CORE_REALTIME_ENABLED"
	KeyRealtimeMaxSessionSeconds  = "TOKEVO_CORE_REALTIME_MAX_SESSION_SECONDS"
	KeyRealtimeIdleTimeoutSeconds = "TOKEVO_CORE_REALTIME_IDLE_TIMEOUT_SECONDS"
	KeyRealtimeOutputCap          = "TOKEVO_CORE_REALTIME_OUTPUT_CAP"
	KeyRealtimeMaxSessionsPerOrg  = "TOKEVO_CORE_REALTIME_MAX_SESSIONS_PER_ORG"
	KeyRealtimeTranscriptionModel = "TOKEVO_CORE_REALTIME_TRANSCRIPTION_MODEL"
)

var AudioKeys = []string{
	KeySpeechEnabled, KeySpeechModel, KeySpeechFallbackModel, KeySpeechVoice, KeySpeechFormat,
	KeySpeechRetries, KeySpeechMaxInputChars,
	KeyRealtimeEnabled, KeyRealtimeTranscriptionModel, KeyRealtimeMaxSessionSeconds,
	KeyRealtimeIdleTimeoutSeconds, KeyRealtimeOutputCap, KeyRealtimeMaxSessionsPerOrg,
}

var SpeechVoices = []string{"alloy", "ash", "ballad", "coral", "echo", "sage", "shimmer", "verse", "marin", "cedar"}

var SpeechFormats = []string{"wav", "pcm"}

type IntBound struct{ Min, Max int }

var AudioIntBounds = map[string]IntBound{
	KeySpeechRetries:              {0, 5},
	KeySpeechMaxInputChars:        {1, 4096},
	KeyRealtimeMaxSessionSeconds:  {60, 3600},
	KeyRealtimeIdleTimeoutSeconds: {30, 3600},
	KeyRealtimeOutputCap:          {64, 4096},
	KeyRealtimeMaxSessionsPerOrg:  {0, 1000},
}

func audioInt(key string) func(string) error {
	return func(value string) error {
		b := AudioIntBounds[key]
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return errors.New("setting requires a whole number")
		}
		if n < b.Min || n > b.Max {
			return fmt.Errorf("setting must be between %d and %d", b.Min, b.Max)
		}
		return nil
	}
}

func audioModel(required bool) func(string) error {
	return func(value string) error {
		v := strings.TrimSpace(value)
		if v == "" {
			if required {
				return errors.New("setting requires a model id")
			}
			return nil
		}
		if len(v) > 200 || strings.ContainsAny(v, " \t\n\r") {
			return errors.New("setting must be a catalog model id such as openai/gpt-realtime-2.1-mini")
		}
		return nil
	}
}
