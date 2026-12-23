package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/people/authsync"
)

func captureLogger(buf *bytes.Buffer) zerolog.Logger {
	return zerolog.New(buf).Level(zerolog.DebugLevel)
}

func linesOf(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, ln := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("log line is not JSON: %q (%v)", ln, err)
		}
		out = append(out, m)
	}
	return out
}

func stall(id uint) *authsync.StalledEvent {
	return &authsync.StalledEvent{
		ID:       id,
		Kind:     authsync.KindOrgUpsert,
		Attempts: 3,
		Err:      "auth sync unauthorized (401): check AUTH_SERVICE_TOKEN",
		Age:      90 * time.Second,
	}
}

func TestReportStall_WarnsImmediatelyOnNewStall(t *testing.T) {
	var buf bytes.Buffer
	j := NewAuthSyncDispatcherJob(nil, time.Second, captureLogger(&buf))

	j.reportStall(stall(7))

	lines := linesOf(t, &buf)
	if len(lines) != 1 {
		t.Fatalf("got %d log lines, want 1: %s", len(lines), buf.String())
	}
	if lines[0]["level"] != "warn" {
		t.Errorf("level = %v, want warn", lines[0]["level"])
	}
	for _, k := range []string{"event_id", "kind", "attempts", "age", "last_error"} {
		if _, ok := lines[0][k]; !ok {
			t.Errorf("log line is missing %q: %v", k, lines[0])
		}
	}
}

func TestReportStall_ThrottlesRepeatsOfTheSameStall(t *testing.T) {
	var buf bytes.Buffer
	j := NewAuthSyncDispatcherJob(nil, time.Second, captureLogger(&buf))

	for range 5 {
		j.reportStall(stall(7))
	}

	if n := len(linesOf(t, &buf)); n != 1 {
		t.Fatalf("got %d log lines for one persistent stall, want 1: %s", n, buf.String())
	}
}

func TestReportStall_ReportsWhenTheStalledEventChanges(t *testing.T) {
	var buf bytes.Buffer
	j := NewAuthSyncDispatcherJob(nil, time.Second, captureLogger(&buf))

	j.reportStall(stall(7))
	j.reportStall(stall(8))

	if n := len(linesOf(t, &buf)); n != 2 {
		t.Fatalf("got %d log lines, want one per distinct stalled event: %s", n, buf.String())
	}
}

func TestReportStall_LogsRecoveryOnceWhenTheQueueDrains(t *testing.T) {
	var buf bytes.Buffer
	j := NewAuthSyncDispatcherJob(nil, time.Second, captureLogger(&buf))

	j.reportStall(stall(7))
	buf.Reset()
	j.reportStall(nil)
	j.reportStall(nil)

	lines := linesOf(t, &buf)
	if len(lines) != 1 {
		t.Fatalf("got %d log lines, want exactly one recovery line: %s", len(lines), buf.String())
	}
	if lines[0]["level"] != "info" {
		t.Errorf("level = %v, want info", lines[0]["level"])
	}
	if !strings.Contains(lines[0]["message"].(string), "recovered") {
		t.Errorf("message = %v, want it to say the queue recovered", lines[0]["message"])
	}
}

func TestReportStall_SilentWhenNeverStalled(t *testing.T) {
	var buf bytes.Buffer
	j := NewAuthSyncDispatcherJob(nil, time.Second, captureLogger(&buf))

	j.reportStall(nil)

	if s := strings.TrimSpace(buf.String()); s != "" {
		t.Fatalf("expected no output, got %q", s)
	}
}

type stuckOutbox struct {
	event           authsync.Event
	lockUnavailable bool
}

func (o *stuckOutbox) Enqueue(context.Context, authsync.EventKind, any) error { return nil }

func (o *stuckOutbox) ListPending(context.Context, int) ([]authsync.Event, error) {
	return []authsync.Event{o.event}, nil
}

func (o *stuckOutbox) MarkDispatched(context.Context, uint, string) error { return nil }

func (o *stuckOutbox) MarkRetry(_ context.Context, _ uint, lastErr string, next time.Time) error {
	o.event.Attempts++
	o.event.LastError = lastErr
	o.event.NextAttemptAt = next
	return nil
}

func (o *stuckOutbox) WithDispatchLock(ctx context.Context, fn func(context.Context) error) (bool, error) {
	if o.lockUnavailable {
		return false, nil
	}
	return true, fn(ctx)
}

type failingSender struct{ err error }

func (s failingSender) Send(context.Context, authsync.Event) error { return s.err }

func newStuckJob(buf *bytes.Buffer) (*AuthSyncDispatcherJob, *stuckOutbox) {
	outbox := &stuckOutbox{event: authsync.Event{
		ID:            1,
		Kind:          authsync.KindOrgUpsert,
		NextAttemptAt: time.Now().Add(-time.Second),
		CreatedAt:     time.Now().Add(-2 * time.Minute),
	}}
	sender := failingSender{err: errors.New("auth sync unauthorized (401): check AUTH_SERVICE_TOKEN")}
	d := authsync.NewDispatcher(outbox, sender)
	return NewAuthSyncDispatcherJob(d, time.Second, captureLogger(buf)), outbox
}

func countMessages(t *testing.T, buf *bytes.Buffer, substr string) int {
	t.Helper()
	n := 0
	for _, l := range linesOf(t, buf) {
		if msg, ok := l["message"].(string); ok && strings.Contains(msg, substr) {
			n++
		}
	}
	return n
}

func TestDispatch_StuckQueueNeverLogsRecovery(t *testing.T) {
	var buf bytes.Buffer
	j, _ := newStuckJob(&buf)

	for range 4 {
		j.dispatch()
	}

	if n := countMessages(t, &buf, "recovered"); n != 0 {
		t.Errorf("logged %d false recovery lines during a sustained stall: %s", n, buf.String())
	}
	if n := countMessages(t, &buf, "stalled"); n != 1 {
		t.Errorf("logged %d stall warnings across the backoff window, want exactly 1: %s", n, buf.String())
	}
}

func TestDispatch_LostLockRaceDoesNotLogRecovery(t *testing.T) {
	var buf bytes.Buffer
	j, outbox := newStuckJob(&buf)

	j.dispatch()
	if n := countMessages(t, &buf, "stalled"); n != 1 {
		t.Fatalf("setup: want one stall warning, got %d: %s", n, buf.String())
	}
	buf.Reset()

	outbox.lockUnavailable = true
	j.dispatch()
	j.dispatch()

	if n := countMessages(t, &buf, "recovered"); n != 0 {
		t.Errorf("a lost lock race logged %d recovery lines: %s", n, buf.String())
	}
}

func TestDispatch_RealRecoveryIsStillLogged(t *testing.T) {
	var buf bytes.Buffer
	j, outbox := newStuckJob(&buf)

	j.dispatch()
	buf.Reset()

	outbox.event = authsync.Event{}
	drained := &emptyOutbox{}
	j.dispatcher = authsync.NewDispatcher(drained, failingSender{err: nil})
	j.dispatch()

	if n := countMessages(t, &buf, "recovered"); n != 1 {
		t.Errorf("logged %d recovery lines after a real drain, want 1: %s", n, buf.String())
	}
}

type emptyOutbox struct{}

func (emptyOutbox) Enqueue(context.Context, authsync.EventKind, any) error { return nil }
func (emptyOutbox) ListPending(context.Context, int) ([]authsync.Event, error) {
	return nil, nil
}
func (emptyOutbox) MarkDispatched(context.Context, uint, string) error { return nil }
func (emptyOutbox) MarkRetry(context.Context, uint, string, time.Time) error {
	return nil
}
func (emptyOutbox) WithDispatchLock(ctx context.Context, fn func(context.Context) error) (bool, error) {
	return true, fn(ctx)
}
