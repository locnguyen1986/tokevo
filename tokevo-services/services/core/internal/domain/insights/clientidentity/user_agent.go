package clientidentity

import "strings"

func FromUserAgent(ua string) string {
	ua = strings.TrimSpace(ua)
	if ua == "" {
		return "unknown"
	}
	lower := strings.ToLower(ua)
	product := lower
	if i := strings.IndexAny(product, "/("); i >= 0 {
		product = product[:i]
	}
	product = strings.TrimSpace(product)
	if label := productLabel(product, lower); label != "unknown" {
		return label
	}
	if i := strings.IndexByte(product, ' '); i >= 0 {
		return productLabel(product[:i], lower)
	}
	return "unknown"
}

func productLabel(product, ua string) string {
	switch product {
	case "claude-cli":
		if cowork := claudeEntrypoint(ua); cowork == "claude-desktop-3p" || cowork == "local-agent" {
			return "claude-cowork"
		}
		return "claude-code"
	case "omp", "oh-my-pi":
		return "oh-my-pi"
	case "opencode":
		return "opencode"
	case "deepseek-harness", "dsh":
		return "deepseek-harness"
	case "pi":
		return "pi"
	case "codex_cli_rs", "codex-cli", "codex", "codex-tui", "codex_exec":
		return "codex-cli"
	case "codex desktop", "codex_desktop":
		return "codex-app"
	case "droid":
		return "droid"
	case "copilot", "github-copilot", "copilot-cli":
		return "copilot"
	case "jan-agent":
		return "jan-agent"
	}
	return "unknown"
}

func claudeEntrypoint(ua string) string {
	open := strings.IndexByte(ua, '(')
	if open < 0 {
		return ""
	}
	comment := ua[open+1:]
	if end := strings.IndexByte(comment, ')'); end >= 0 {
		comment = comment[:end]
	}
	fields := strings.Split(comment, ",")
	if len(fields) < 2 {
		return ""
	}
	return strings.TrimSpace(fields[1])
}

func Reconcile(declared, ua string) string {
	if declared != "codex-cli" && declared != "codex-app" {
		return declared
	}
	if derived := FromUserAgent(ua); derived == "codex-cli" || derived == "codex-app" {
		return derived
	}
	return declared
}
