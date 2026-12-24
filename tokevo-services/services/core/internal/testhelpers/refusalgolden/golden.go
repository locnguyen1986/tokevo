package refusalgolden

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/billing/billingadmission"
	"tokevo/core/internal/handlers/inference/creditgate"
)

const UpdateEnv = "UPDATE_REFUSAL_GOLDEN"

const (
	RouteChat      = "chat"
	RouteMessages  = "messages"
	RouteResponses = "responses"
)

var Paths = map[string]string{
	RouteChat:      "/v1/chat/completions",
	RouteMessages:  "/v1/messages",
	RouteResponses: "/v1/responses",
}

func Routes() []string { return []string{RouteChat, RouteMessages, RouteResponses} }

func Dir() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("refusalgolden: cannot locate the package directory")
	}
	return filepath.Join(filepath.Dir(file), "testdata")
}

func Path(route, name string) string {
	return filepath.Join(Dir(), route, name+".golden")
}

func Render(status int, header http.Header, body []byte) string {
	var b strings.Builder
	fmt.Fprintf(&b, "HTTP %d\n", status)
	names := make([]string, 0, len(header))
	for name := range header {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, v := range header[name] {
			fmt.Fprintf(&b, "%s: %s\n", name, v)
		}
	}
	b.WriteString("\n")
	var pretty bytes.Buffer
	if json.Indent(&pretty, body, "", "  ") == nil {
		b.Write(pretty.Bytes())
	} else {
		b.Write(body)
	}
	b.WriteString("\n")
	return b.String()
}

func Compare(t testing.TB, route, name string, rec *httptest.ResponseRecorder) {
	t.Helper()
	got := Render(rec.Code, rec.Header(), rec.Body.Bytes())
	path := Path(route, name)
	if os.Getenv(UpdateEnv) != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // G304: path is built from the test's own route and name
	if err != nil {
		t.Fatalf("read golden %s: %v (run with %s=1 to create it)", path, err, UpdateEnv)
	}
	if got != string(want) {
		t.Errorf("refusal body drifted from %s\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}

func RefusingGate() *creditgate.Gate {
	log := zerolog.Nop()
	coordinator := billingadmission.NewCoordinator(billingadmission.Deps{}, billingadmission.Config{}, log)
	return creditgate.New(creditgate.Deps{
		Coordinator: coordinator,
		Enabled:     func() bool { return true },
		Authority:   func() bool { return true },
	}, log)
}
