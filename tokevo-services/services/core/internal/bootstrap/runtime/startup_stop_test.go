package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// A startup step cancelled by the shutdown signal is a clean stop; the same
// error without the signal, or any other error, is still a failure.
func TestStoppedDuringStartup(t *testing.T) {
	stopped, stop := context.WithCancel(context.Background())
	stop()
	running := context.Background()

	cases := []struct {
		name string
		ctx  context.Context
		err  error
		want bool
	}{
		{"signal cancelled the step", stopped, fmt.Errorf("ready: %w", context.Canceled), true},
		{"cancelled without a signal", running, context.Canceled, false},
		{"real failure during shutdown", stopped, errors.New("relation usage_journal_entries does not exist"), false},
		{"timeout is a failure", stopped, context.DeadlineExceeded, false},
	}
	for _, c := range cases {
		if got := stoppedDuringStartup(c.ctx, c.err); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// The profiler must not keep the process alive after the shutdown signal.
func TestPprofStopsWithTheProcess(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- servePprof(ctx, "127.0.0.1:0") }()
	select {
	case err := <-done:
		t.Fatalf("stopped before the signal: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("a clean stop is not a failure: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still serving after the signal")
	}
	if err := servePprof(context.Background(), "127.0.0.1:-1"); err == nil {
		t.Fatal("an address it cannot listen on must be reported")
	}
}
