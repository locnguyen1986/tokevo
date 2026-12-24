# tokevo-services/services/core/internal/handlers/inference/guardrailhook: tests

## hook_voice_test.go

### `TestUnscreenedVoiceRefused`

A file transcription is refused for a key a guardrail policy applies to, unless the policy allows unscreened voice; with no policy, or no guardrail service wired, it is served.
