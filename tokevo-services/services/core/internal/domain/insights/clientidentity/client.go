package clientidentity

import "strings"

var aliases = map[string]string{
	"claude":           "claude-code",
	"claude-code":      "claude-code",
	"claude_code":      "claude-code",
	"claude-cli":       "claude-code",
	"codex":            "codex-cli",
	"codex-cli":        "codex-cli",
	"codex_cli":        "codex-cli",
	"codex_cli_rs":     "codex-cli",
	"codex-tui":        "codex-cli",
	"codex_exec":       "codex-cli",
	"codex-app":        "codex-app",
	"tokevo-app":       "codex-app",
	"claude-cowork":    "claude-cowork",
	"cowork":           "claude-cowork",
	"opencode":         "opencode",
	"deepseek-harness": "deepseek-harness",
	"dsh":              "deepseek-harness",
	"copilot":          "copilot",
	"copilot-cli":      "copilot",
	"droid":            "droid",
	"oh-my-pi":         "oh-my-pi",
	"omp":              "oh-my-pi",
	"pi":               "pi",
	"jan-agent":        "jan-agent",
}

func Normalize(raw string) string {
	if label, ok := aliases[strings.ToLower(strings.TrimSpace(raw))]; ok {
		return label
	}
	return "unknown"
}

func Aliases() map[string]string {
	out := make(map[string]string, len(aliases))
	for k, v := range aliases {
		out[k] = v
	}
	return out
}
