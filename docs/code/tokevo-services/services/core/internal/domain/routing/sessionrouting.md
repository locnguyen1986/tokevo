# tokevo-services/services/core/internal/domain/routing/sessionrouting

## keys.go

Package sessionrouting owns core's routing-only session key.

Every layer used to have its own idea of a session: Claude Code's body session and X-Claude-Code-Session-Id, Codex's session-id header and prompt_cache_key, the launcher's X-Tokevo-Launch-Id. Core now derives ONE raw session id per request (handlers/inference/sessionroute owns the order) and hashes it here, with a server secret, into the keys the routing layers use:

- Endpoint: HMAC(secret, org ‖ session) picks the upstream replica (rendezvous hashing with bounded load, infra/router), so a session stays on the replica that holds its prefix cache and two organizations that send the same id never share a placement;
- Affinity: HMAC(secret, org ‖ user ‖ model ‖ session) keys the Claude Pool's credential affinity, shared across replicas;
- the repeat-prompt counter keys on the Endpoint key.

Every field is length-prefixed, so no two field lists hash alike, and the secret never leaves core, so nothing outside it can recompute a key. Only the hashed key reaches logs and metrics; the raw id never does. Usage attribution does NOT use this key: it stays on usagemeta's client_session_id.

### `Key`

Key is a derived routing key. The zero Key means "no session": callers fall back to their session-less behaviour (round-robin, the per-user affinity).

### `Key.IsZero`

IsZero reports whether k is the no-session key.

### `Key.Hex`

Hex is the full key, hex-encoded (a Redis key, never a log line).

### `Key.Short`

Short is a 12-hex-digit prefix for logs: enough to correlate lines, never the raw session id.

### `Keyer`

Keyer derives keys under one server secret.

### `NewKeyer`

NewKeyer returns a Keyer over secret. The slice is copied.

### `secretLabel`

secretLabel domain-separates the routing secret from every other use of the key it is derived from.

### `SecretFrom`

SecretFrom derives the routing secret from MODEL_PROVIDER_SECRET, which every replica of a deployment already shares because it decrypts provider keys, so there is no second secret to distribute. Derived, never the provider secret itself, so a routing key can never be used to learn anything about it. Every replica must hold the same provider secret or they place one session differently; rotating it re-places every session once (a cold prefix cache and pool affinity, not an error).

### `Keyer.Endpoint`

Endpoint is HMAC(secret, org ‖ session): the upstream-replica placement key. Zero when session is empty.

### `Keyer.Affinity`

Affinity is HMAC(secret, org ‖ user ‖ model ‖ session): the Claude Pool's credential-affinity key. The model is lower-cased, as the pool's old key did. An empty session still yields a key, scoped to (org, user, model): the pool's old per-user behaviour, now organization-scoped.

### `Keyer.Conversation`

Conversation is HMAC(secret, digest): the label usagemeta derives for a request that named no session, from a digest of its conversation's opening turn. Keyed so the stored label cannot be used to confirm a guessed prompt. Zero when digest is empty.

### `init`

- `secret := make([]byte, 32)`: A process-random secret until boot configures the real one: keys are still well-formed (tests, tools), they just do not agree across processes. runtime.Run calls SetDefault before serving.

### `SetDefault`

SetDefault installs the process keyer. Called once at boot.

### `Default`

Default is the process keyer.

## repeat.go

Repeat-prompt detection (tokevo_inference_repeat_prompt_total).

A repeat is the same session key and the same prompt id within the window: a client resending one turn (a retry storm), not a new turn. The prompt id is Claude Code's x-claude-code-prompt-id hint header when the client sends it, else a digest of the last user message (PromptDigest). State is one bounded LRU per replica, so the count undercounts across replicas; that is the documented trade for keeping it off the network.

a minimal, bounds-checked JSON structure walker

It never panics on malformed input: every helper returns -1 (or false) when the bytes do not continue as JSON would.

### `RepeatWindow`

Defaults for the per-replica detector.

### `RepeatKey`

RepeatKey folds a session's endpoint key and a prompt id into the one digest the detector stores. The prompt id is hashed in, never kept.

### `RepeatDetector`

RepeatDetector remembers recent (session, prompt) digests.

### `NewRepeatDetector`

NewRepeatDetector returns a detector holding at most capacity digests for window each. Non-positive values take the defaults.

### `RepeatDetector.Seen`

Seen records k and reports whether it was already seen within the window. Each sighting restarts the window, so a storm of resends counts every resend, not only those within 60 s of the first.

### `PromptDigest`

PromptDigest is the prompt id used when the client sent none: a digest of the last user message. It reads the top-level "messages" array (Chat Completions, Messages) or "input" (Responses: a string, or an array of items), takes the last element whose "role" is "user", and hashes that element's bytes as sent. ok is false when there is none or the body is not shaped as expected; the request is then not counted.

A byte-level scan, not a decode: it allocates nothing but the digest and only walks the structure. It is a metric input, so exotic spellings (an escaped "messages" key, say) simply yield no digest.

### `skipString`

skipString returns the index just past the string starting at b[i] == '"'.

### `skipValue`

skipValue returns the index just past the value starting at b[i].

### `members`

members calls fn with each top-level member's raw (quoted) key and raw value of the object in b.

### `elements`

elements calls fn with each raw element of the array in b.
