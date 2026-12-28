package config

import "testing"

func TestParseCLICommand(t *testing.T) {
	for in, want := range map[string]string{"": "", " tokevo ": "", "acme": "acme", " Acme ": "acme", "xyx": "xyx", "my-ai2": "my-ai2"} {
		if got, err := ParseCLICommand(in); err != nil || got != want {
			t.Errorf("ParseCLICommand(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{
		"a", "2ai", "-ai", "ai-", "a b", "a;rm", "$(id)", "../ai", "a'b", "ai\nrm", "ái", "claude", "git", "cd", "tokevo-dev",
		"abcdefghijklmnopqrstuvwxy",
	} {
		if got, err := ParseCLICommand(bad); err == nil {
			t.Errorf("ParseCLICommand(%q) = %q, want an error", bad, got)
		}
	}
}
