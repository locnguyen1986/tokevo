// Package cichecks tests the shell checks in tokevo-services/scripts/ci.
package cichecks

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func script(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("../../../scripts/ci", name))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func run(t *testing.T, dir string, env []string, name string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Dir = dir
	// Nothing of the surrounding repository or CI run may reach the script.
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "NO_PROXY=*",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
	}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestGrandfatherListsMayOnlyShrink(t *testing.T) {
	const list = "tokevo-services/services/core/grandfather/legacy_param.txt"
	base := "# routes\nGET /v1/a/:id\nGET /v1/b/:id\n"
	for name, tc := range map[string]struct {
		head string
		ok   bool
	}{
		"unchanged": {base, true},
		"shrunk":    {"# routes\nGET /v1/a/:id\n", true},
		"emptied":   {"# routes\n", true},
		"comment":   {base + "# a note\n", true},
		"grown":     {base + "GET /v1/c/:id\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			write := func(path, content string) {
				t.Helper()
				path = filepath.Join(repo, path)
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			dir := filepath.Dir(list)
			write(list, base)
			write(filepath.Join(dir, "nonstandard_auth.txt"), "# none\n")
			write(filepath.Join(dir, "forbidden_header_reads.txt"), "# none\n")
			for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-q", "-m", "base"}} {
				if out, err := run(t, repo, nil, "git", args...); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			write(list, tc.head)
			out, err := run(t, filepath.Join(repo, "tokevo-services"), nil, "bash", script(t, "verify-grandfather-shrink.sh"))
			if (err == nil) != tc.ok {
				t.Fatalf("accepted = %v, want %v\n%s", err == nil, tc.ok, out)
			}
			if !tc.ok && !strings.Contains(out, "grew from 2 -> 3") {
				t.Fatalf("the refusal does not name the growth:\n%s", out)
			}
		})
	}
}

func TestFrozenAPIPinNeedsAWorkingGateway(t *testing.T) {
	for status, ok := range map[int]bool{
		http.StatusUnauthorized:        true,
		http.StatusBadRequest:          true,
		http.StatusTooManyRequests:     true,
		http.StatusNotFound:            false,
		http.StatusInternalServerError: false,
		http.StatusBadGateway:          false,
		http.StatusGatewayTimeout:      false,
	} {
		gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		out, err := run(t, t.TempDir(), []string{"GATEWAY_URL=" + gateway.URL}, "bash", script(t, "frozen-api-pin.sh"))
		gateway.Close()
		if (err == nil) != ok {
			t.Errorf("status %d: accepted = %v, want %v\n%s", status, err == nil, ok, out)
		}
		if ok {
			continue
		}
		// The same address with nothing listening.
		if out, err := run(t, t.TempDir(), []string{"GATEWAY_URL=" + gateway.URL}, "bash", script(t, "frozen-api-pin.sh")); err == nil {
			t.Errorf("no gateway: accepted\n%s", out)
		}
	}
}
