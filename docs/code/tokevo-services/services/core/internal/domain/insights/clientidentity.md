# tokevo-services/services/core/internal/domain/insights/clientidentity

## client.go

Package clientidentity bounds caller-declared analytics labels. These labels are never authorization, pricing, quota or executable-attestation inputs.

### `aliases`

aliases maps every accepted X-Client-Name / service.name spelling, lower-case and trimmed, onto its canonical label; every canonical label is also an alias of itself. It is the one list Normalize reads, and the tokenusagerepo SQL mirror (clientExpr) is checked against it in both directions, so an alias added here and not there fails a test.

Bare "jan" is deliberately absent: it would also claim a future Jan Desktop label. Only the agent's own name (its service.name and User-Agent product) is accepted.

### `Normalize`

Normalize folds a declared client name onto the bounded vocabulary; anything it does not know is "unknown".

### `Aliases`

Aliases returns a copy of the accepted spellings and the label each maps to, for the drift tests of the vocabulary's mirrors.

## user_agent.go

### `FromUserAgent`

FromUserAgent derives the client label from a User-Agent when the request carried no X-Client-Name. It exists because several launchers can only place headers in a provider configuration the client does not forward (OpenCode, Pi, DeepSeek Harness), so their requests arrived unlabelled while their User-Agent named them unambiguously. Only the product token is read: the text before the first slash or parenthesis, which may contain a space ("Codex Desktop/0.155.0 …"), then its first word as a fallback. Versions and platforms are ignored; the Claude comment is read only for its entrypoint. Unknown agents stay "unknown" — a label is never invented.

### `productLabel`

- `if cowork := claudeEntrypoint(ua); cowork == "claude-desktop-3p" || cowork == "local-agent" {`: Claude Code, its SDK entrypoints and Cowork all present claude-cli; the comment carries the entrypoint. Claude Desktop's third-party deployment sets `claude-desktop-3p` for Cowork sessions and `local-agent` for Cowork's background sampler (2.9939–2.19675); Claude Code itself says `cli`, its SDK `sdk-cli`.
- `return "codex-cli"`: Codex names the product after its originator: `codex-tui` for the interactive client, `codex_exec` for `codex exec`, `codex_cli_rs` only when nothing set one (codex-rs login/src/auth/default_client.rs).
- `return "codex-app"`: The desktop app runs its bundled CLI with the originator `Codex Desktop` (26.915–26.930). The VS Code extension, the SDK and the app's helper originators stay unknown until labels are agreed.
- `return "jan-agent"`: Jan Agent sends `Jan-Agent/<ver> (<os>; <arch>)`. Jan Desktop's `Jan/<ver>` is a different product token and stays unknown.

### `claudeEntrypoint`

claudeEntrypoint is the second field of a Claude Code User-Agent comment: `claude-cli/<ver> (<user type>, <entrypoint>[, …])`.

### `Reconcile`

Reconcile corrects one known mislabel: Codex CLI and the Codex app read the same ~/.codex/config.toml, so the provider header one launcher wrote also rides on the other client's requests. When the declared label and the User-Agent both name a Codex client and disagree, the User-Agent — which Codex derives from the running binary's originator — wins. Every other declared label is returned unchanged.
