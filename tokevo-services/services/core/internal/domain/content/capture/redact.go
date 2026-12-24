package capture

import (
	"regexp"
)

var secretShapes = []struct {
	kind string
	re   *regexp.Regexp
}{
	{"private_key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`)},
	{"anthropic_key", regexp.MustCompile(`sk-ant-[A-Za-z0-9_\-]{20,}`)},
	{"openai_key", regexp.MustCompile(`sk-(?:proj-|svcacct-)?[A-Za-z0-9_\-]{20,}`)},
	{"github_token", regexp.MustCompile(`(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{50,})`)},
	{"aws_access_key", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"aws_secret_key", regexp.MustCompile(`(?i)aws_secret_access_key\s*[:=]\s*["']?[A-Za-z0-9/+=]{40}`)},
	{"slack_token", regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`)},
	{"google_api_key", regexp.MustCompile(`AIza[0-9A-Za-z\-_]{35}`)},
	{"jwt", regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
}

const RedactorVersion = "v1"

func RedactString(s string) (string, int) {
	n := 0
	for _, shape := range secretShapes {
		s = shape.re.ReplaceAllStringFunc(s, func(string) string {
			n++
			return "[REDACTED:" + shape.kind + "]"
		})
	}
	return s, n
}

func RedactValue(v any) (any, int) {
	switch t := v.(type) {
	case string:
		return RedactString(t)
	case []any:
		total := 0
		for i := range t {
			var n int
			t[i], n = RedactValue(t[i])
			total += n
		}
		return t, total
	case map[string]any:
		total := 0
		for k, val := range t {
			if (k == "signature" && t["type"] == "thinking") || (k == "data" && t["type"] == "redacted_thinking") {
				continue
			}
			var n int
			t[k], n = RedactValue(val)
			total += n
		}
		return t, total
	}
	return v, 0
}
