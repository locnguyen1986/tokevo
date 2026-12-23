package dbutil

import "testing"

func TestTruncateText(t *testing.T) {
	for _, c := range []struct {
		name, in string
		max      int
		want     string
	}{
		{"short", "abc", 5, "abc"},
		{"exact", "abc", 3, "abc"},
		{"ascii", "abcdef", 3, "abc"},
		{"splits a character", "ab\u00e9", 3, "ab"},
		{"keeps a whole character", "ab\u00e9x", 4, "ab\u00e9"},
		{"invalid bytes", "a\xc3b\x00c", 10, "abc"},
		{"zero", "\u00e9", 0, ""},
		{"negative", "abc", -1, ""},
	} {
		if got := TruncateText(c.in, c.max); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
