# tokevo-services/services/core/internal/domain/insights/clientidentity: tests

## client_test.go

### `TestJanAgentIsItsOwnLabelAndBareJanIsNot`

- `for _, raw := range []string{"jan", "Jan", "jan-desktop", "jan_agent", "jan agent"} {`: Bare "jan" would also claim a future Jan Desktop label; the underscore spelling has no known sender.

## user_agent_test.go

### `TestFromUserAgentReadsTheProductTokenOnly`

- `"codex-tui/0.160.0 (Windows 10.0.26200; x86_64) WindowsTerminal (codex-tui; 0.160.0)":          "codex-cli",`: Real Codex wire forms: the product is the originator.
- `"claude-cli/2.1.287 (external, claude-desktop-3p)":      "claude-cowork",`: Claude Desktop's third-party deployment marks Cowork in the comment.

### `TestReconcilePrefersTheRunningCodexBinary`

- `{"codex-app", cli, "codex-cli"},`: The app launcher's header on a plain CLI request (shared config).
- `{"codex-app", "curl/8.0", "codex-app"},`: An unrecognised User-Agent never overrides the declaration.
- `{"claude-code", cli, "claude-code"},`: Only the two Codex labels are reconciled.
