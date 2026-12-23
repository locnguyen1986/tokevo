# tokevo-services/services/core/internal/domain/insights/requestprompt

## service.go

Package requestprompt stages the prompts of request-derived sessions for the session summariser.

Session summaries were written only from the `user_prompt` events a launched client exports. A member whose agent calls the API directly sends no telemetry, so its sessions, though fully metered, could never be summarised. For organizations with organization.FeatureInsightsPromptSummaries on, the request path now hands the conversation's first user message and each new person's turn here; the summariser adopts them once the reconciler has built the session row they name.

Best effort by contract: staging never blocks or fails a request, a full queue drops the prompt, and a switch that cannot be read reads as OFF, so an unreadable switch never keeps text the organization did not ask for. Nothing here is billing evidence and nothing here grants scope.

### `Capture`

Capture is one staged prompt.

### `Capture.EventID`

EventID is the replay key (EventID): the same turn resent on a later request of the conversation stages nothing.

### `Capture.SessionRowID`

SessionRowID is the client_sessions row the reconciler builds for the request's derived session id.

### `Store`

Store persists staged prompts; a conflicting EventID is not an error.

### `FeatureChecker`

FeatureChecker reads an organization switch.

### `switchTTL`

switchTTL bounds how long a switch change takes to apply to staging. The switch is read on the request path; an uncached read would be one organization lookup per inference request.

### `maxInFlight`

maxInFlight bounds concurrent staging writes. A write beyond it is dropped, never queued behind the request.

### `seenGeneration`

seenGeneration bounds the remembered event ids: two generations of at most this many, the older dropped when the newer fills.

### `Service`

Service stages prompts. A nil \*Service is valid and stages nothing.

### `Service.seenMu`

seen and older remember event ids already handed to a write. Every request of a conversation carries its opening turn again; without this each one would take a write slot for an insert that conflicts, and under load crowd out the new turns that are sent only once.

### `NewService`

NewService returns a Service; nil store or orgs disables it.

### `Service.Available`

Available reports whether the service can stage at all.

### `Service.Enabled`

Enabled reports the organization's prompt-summary switch, cached for switchTTL. A lookup failure reads as OFF and is not cached.

### `Service.Stage`

Stage writes captures in the background. It returns at once. A capture this replica already handed to a write is skipped; when maxInFlight writes are already running the rest are dropped and may be staged by a later request that carries them again.

### `Service.unseen`

unseen keeps the captures not already handed to a write and remembers them.

### `Service.forget`

forget releases captures whose write never happened, so a later request carrying the same turn stages it.

### `EventID`

EventID is the replay key of one turn: a digest of the session row, the turn's position in the conversation and its text, length-prefixed so no two field lists hash alike. 64 hex characters, as client_prompt_captures wants.
