package dbutil

import (
	"strings"
	"unicode/utf8"
)

// EscapeLike escapes LIKE metacharacters so s matches literally under
// PostgreSQL's default backslash escape.
func EscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// TruncateText returns s as text PostgreSQL accepts, in at most maxBytes bytes:
// invalid UTF-8 and NUL bytes are removed and a character is never split.
func TruncateText(s string, maxBytes int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
	if len(s) <= maxBytes {
		return s
	}
	cut := max(maxBytes, 0)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
