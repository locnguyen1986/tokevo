package server

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func TestStripCallerScopeHeaders(t *testing.T) {
	h := http.Header{}
	h.Set("X-Tokevo-Team-ID", "9999")
	h.Set("X-Tokevo-Organization-ID", "4242")
	h.Set("Authorization", "Bearer delegation-token")
	h.Set("Content-Type", "application/json")

	stripCallerScopeHeaders(h)

	for _, name := range []string{"X-Tokevo-Team-ID", "X-Tokevo-Organization-ID"} {
		if got := h.Get(name); got != "" {
			t.Errorf("%s survived the strip = %q, want empty", name, got)
		}
	}

	if got := h.Get("Authorization"); got != "Bearer delegation-token" {
		t.Errorf("Authorization = %q, want the delegation token intact", got)
	}
	if got := h.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want it preserved", got)
	}
}

func TestCallerScopeHeadersCoverCoreReaders(t *testing.T) {
	coreDir := filepath.Join("..", "..", "..", "core")
	if _, err := os.Stat(coreDir); err != nil {
		t.Fatalf("cannot reach core's source at %s: %v — this guard is inert without it, "+
			"so fix the path rather than skipping", coreDir, err)
	}

	pattern := regexp.MustCompile(
		`(?:GetHeader|Header\.Get|parseUintHeaderOrQuery)\(\s*(?:[A-Za-z0-9_.]+\s*,\s*)?"(X-Tokevo-[A-Za-z0-9-]*-ID)"`)

	for _, fixture := range []struct{ src, want string }{
		{`raw := c.GetHeader("X-Tokevo-Organization-ID")`, "X-Tokevo-Organization-ID"},
		{`v := r.Header.Get("X-Tokevo-Team-ID")`, "X-Tokevo-Team-ID"},
		{`id := parseUintHeaderOrQuery(c, "X-Tokevo-Organization-ID", "organization_id")`,
			"X-Tokevo-Organization-ID"},
	} {
		m := pattern.FindStringSubmatch(fixture.src)
		if m == nil || m[1] != fixture.want {
			t.Fatalf("the guard's pattern no longer recognises a scope-header read of the "+
				"shape %q; an empty scan of core would then be the pattern rotting, not core "+
				"being clean", fixture.src)
		}
	}
	if pattern.MatchString(`c.Header("X-Tokevo-Authz-Organization-ID", id)`) {
		t.Fatal("the guard's pattern matches a header WRITE; it would then insist on stripping " +
			"core's own authenticated output")
	}

	found := map[string][]string{}
	err := filepath.WalkDir(coreDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range pattern.FindAllStringSubmatch(string(src), -1) {
			found[m[1]] = append(found[m[1]], path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk core source: %v", err)
	}
	t.Logf("guard scanned core and found %d scope-header read(s): %v", len(found), keysOf(found))

	stripped := map[string]bool{}
	for _, name := range callerScopeHeaders {
		stripped[name] = true
	}
	for name, files := range found {
		if !stripped[name] {
			t.Errorf("core reads %q (%s) but callerScopeHeaders does not strip it — "+
				"it is forgeable by any caller", name, strings.Join(files, ", "))
		}
	}
}

func keysOf(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
