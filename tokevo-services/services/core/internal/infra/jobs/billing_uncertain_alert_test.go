package jobs

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

func captureLine(t *testing.T, emit func(zerolog.Logger)) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	emit(zerolog.New(&buf))
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 || lines[0] == "" {
		t.Fatalf("expected exactly one log line, got %d:\n%s", len(lines), buf.String())
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &m); err != nil {
		t.Fatalf("log line is not JSON: %v\n%s", err, lines[0])
	}
	return m
}

func TestUncertainBacklogRaisesExactlyOneAlert(t *testing.T) {
	seen := captureLine(t, func(l zerolog.Logger) { reportUncertainBacklogSeen(l, 3) })
	alert := captureLine(t, func(l zerolog.Logger) { reportUncertainBacklogAlert(l, 3, 3) })

	if seen["level"] != "warn" {
		t.Fatalf("admission reaper level = %v, want warn", seen["level"])
	}
	if alert["level"] != "error" {
		t.Fatalf("settlement finalizer level = %v, want error", alert["level"])
	}

	for name, line := range map[string]map[string]any{"reaper": seen, "finalizer": alert} {
		msg, _ := line["message"].(string)
		if !strings.Contains(msg, "UNCERTAIN and holding customer credit") {
			t.Fatalf("%s line no longer names the condition: %s", name, msg)
		}
	}
}

func TestUncertainAlertsDoNotClaimTheFinalizerIsMissing(t *testing.T) {
	lines := []map[string]any{
		captureLine(t, func(l zerolog.Logger) { reportUncertainBacklogSeen(l, 1) }),
		captureLine(t, func(l zerolog.Logger) { reportUncertainBacklogAlert(l, 1, 0) }),
	}
	for _, line := range lines {
		msg, _ := line["message"].(string)
		for _, stale := range []string{"no finalizer exists", "PR C2", "require operator attention"} {
			if strings.Contains(msg, stale) {
				t.Fatalf("alert still claims %q: %s", stale, msg)
			}
		}
	}
}

func TestUncertainAlertCarriesTheCountsThatSeparateTheCauses(t *testing.T) {
	waiting := captureLine(t, func(l zerolog.Logger) { reportUncertainBacklogAlert(l, 3, 3) })
	if waiting["uncertain"] != float64(3) || waiting["deferred"] != float64(3) {
		t.Fatalf("waiting-on-evidence alert = %v, want uncertain=3 deferred=3", waiting)
	}
	stuck := captureLine(t, func(l zerolog.Logger) { reportUncertainBacklogAlert(l, 3, 0) })
	if stuck["uncertain"] != float64(3) || stuck["deferred"] != float64(0) {
		t.Fatalf("stuck alert = %v, want uncertain=3 deferred=0", stuck)
	}
	if seen := captureLine(t, func(l zerolog.Logger) { reportUncertainBacklogSeen(l, 7) }); seen["uncertain"] != float64(7) {
		t.Fatalf("reaper line lost its count: %v", seen)
	}
}
