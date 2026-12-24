# tokevo-services/services/core/internal/handlers/inference/guardrailhook

## hook.go

Package guardrailhook is the request-path glue of guardrails: it puts the guardrail service on the gin context, screens a forward's body once per request, and writes the refusal when a rule blocks. An organization with guardrails off (or no policy) costs one cached lookup and the body is forwarded byte-for-byte.

### `Middleware`

Middleware puts the guardrail service on every request's context.

### `UnscreenedVoiceRefused`

UnscreenedVoiceRefused reports whether a request whose audio cannot be screened (a file transcription) must be refused for orgID: a policy applies to the caller's key and does not allow unscreened voice (guardrail.Policy.AllowUnscreenedVoice). A policy that cannot be resolved is left to Screen, which applies the organization's fail mode as for text.

### `Outcome`

Outcome is what screening decided for the forward.

### `Outcome.Body`

Body is what to forward (the caller's bytes unless a mask/cloak applied).

### `Outcome.Output`

Output screens and restores the answer; nil when nothing to do.

### `Outcome.Handled`

Handled means the response was already written (block, fail-closed).

### `Screen`

Screen runs the input stage once per request. raw is the caller's body; path is the forward's upstream suffix (/chat/completions, /messages, …).

### `screen`

- `defer func() {`: Registered before Resolve so a panic while loading or compiling a policy follows the organization's fail mode too, not gin's 500.
