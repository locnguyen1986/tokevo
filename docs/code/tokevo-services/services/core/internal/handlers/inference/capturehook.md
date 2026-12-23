# tokevo-services/services/core/internal/handlers/inference/capturehook

## hook.go

Package capturehook is the request-path glue of data capture: it reads the capture service off the gin context, decides per request, and hands the buffers a forward already holds to the service's non-blocking queue. It never blocks, never fails a request, and does nothing when the organization has capture off.

### `Middleware`

Middleware puts the capture service on every request's context so the inference paths can find it without each handler carrying the dependency.

### `Pending`

Pending is one capturing request between its decision and its record.

### `OrgOf`

OrgOf is the organization a request is captured under: the admission's payer when known, the caller's active organization otherwise.

### `Begin`

Begin decides whether this request is captured. nil means no: the caller keeps no buffers for it. A non-nil Pending must end in Finish or Release.

- `agentCap := agentCaptureCap(c)`: An agent's own ceiling is applied last so no header or tag can raise it; an agent that records nothing skips the policy lookup entirely.

### `agentCaptureCap`

agentCaptureCap is the calling agent's capture ceiling from its verified delegation claim; inherit for people and for requests without one.

### `Pending.CaptureBytes`

CaptureBytes is how much of the response the forward should keep.

### `Pending.Release`

Release returns the memory budget when the forward ended before Finish.

### `Forward`

Forward is what a finished forward knows.

### `Usage`

Usage is what the forward observed about the response. The passthrough package fills it from its own usage struct, so this package never imports the inference client (it reaches no provider).

### `requestHeaders`

requestHeaders is the bounded allow-list kept on a record. Never Authorization, X-Api-Key or cookies.

### `Pending.Finish`

Finish builds the event from buffers the forward already holds and hands it to Stage 0. It never panics into the request path.

### `Image`

Image records an image generation or edit, whose handler binds JSON and bypasses the passthrough forward.
