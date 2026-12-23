package jobs

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"tokevo/core/internal/domain/billing/billingoutbox"
)

type countStub struct{ n int64 }

func (c *countStub) ProtocolMismatches() int64 { return c.n }

func TestReaperJob_ReportsProtocolMismatchesAsADelta(t *testing.T) {
	var logged bytes.Buffer
	stub := &countStub{}
	job := NewBillingAdmissionReaperJob(nil, stub, 0, true, nil, zerolog.New(&logged))

	job.reportProtocolMismatches()
	require.Empty(t, logged.String(), "a healthy peer must produce no line at all")

	stub.n = 3
	job.reportProtocolMismatches()
	require.Contains(t, logged.String(), `"since_last_sweep":3`)
	require.Contains(t, logged.String(), `"total":3`)
	require.Contains(t, logged.String(), `"level":"error"`,
		"holds not being released is an error-level fact, not a counter")

	logged.Reset()
	job.reportProtocolMismatches()
	require.Empty(t, logged.String(),
		"a single transient mismatch must not re-announce itself every interval forever")

	stub.n = 5
	job.reportProtocolMismatches()
	require.Contains(t, logged.String(), `"since_last_sweep":2`)
	require.Contains(t, logged.String(), `"total":5`)
	require.Equal(t, 1, strings.Count(logged.String(), "\n"), "exactly one line")
}

func TestReaperJob_ToleratesNoCounter(t *testing.T) {
	var logged bytes.Buffer
	job := NewBillingAdmissionReaperJob(nil, nil, 0, true, nil, zerolog.New(&logged))
	job.reportProtocolMismatches()
	require.Empty(t, logged.String())

	job.sweep()
	require.Empty(t, logged.String())
}

type pendingStub struct {
	n   int64
	err error
}

func (p pendingStub) Pending(context.Context) (int64, error) { return p.n, p.err }

func TestPendingWorkDecision_RecoveryCannotBeDisabledWhileItIsOwed(t *testing.T) {
	log := zerolog.Nop()

	t.Run("an empty queue permits idling", func(t *testing.T) {
		require.False(t, pendingWorkDecision(pendingStub{n: 0}, log, "x"))
	})

	t.Run("outstanding work forces the loop on", func(t *testing.T) {
		require.True(t, pendingWorkDecision(pendingStub{n: 1}, log, "x"))
	})

	t.Run("a failed probe forces the loop on", func(t *testing.T) {
		require.True(t, pendingWorkDecision(pendingStub{err: errors.New("db down")}, log, "x"),
			"an unreadable queue is not evidence of an empty one")
	})

	t.Run("a negative count is a broken probe, not an empty queue", func(t *testing.T) {
		require.True(t, pendingWorkDecision(pendingStub{n: -1}, log, "x"))
	})

	t.Run("no probe available permits idling", func(t *testing.T) {
		require.False(t, pendingWorkDecision(nil, log, "x"))
	})
}

func TestAwaitWork_ReturnsImmediatelyWhenWorkExists(t *testing.T) {
	stop := make(chan struct{})
	require.True(t, awaitWork(stop, pendingStub{n: 2}, zerolog.Nop(), "x"))
}

func TestAwaitWork_ShutdownBeatsPendingWork(t *testing.T) {
	stop := make(chan struct{})
	close(stop)
	require.False(t, awaitWork(stop, pendingStub{n: 5}, zerolog.Nop(), "x"),
		"a closed stop channel must win even when the probe finds work")
}

func TestStop_CancelsThePassContext(t *testing.T) {
	t.Run("reaper", func(t *testing.T) {
		j := NewBillingAdmissionReaperJob(nil, nil, 0, true, nil, zerolog.Nop())
		require.NoError(t, j.jobContext().Err(), "a fresh job's context must be live")

		j.Stop()
		require.ErrorIs(t, j.jobContext().Err(), context.Canceled,
			"Stop must cancel the context every pass derives from")

		ctx, cancel := context.WithTimeout(j.jobContext(), time.Minute)
		defer cancel()
		require.ErrorIs(t, ctx.Err(), context.Canceled,
			"a pass beginning after Stop must abort at once, not run out its timeout")
	})

	t.Run("dispatcher", func(t *testing.T) {
		j := NewBillingLifecycleDispatcherJob(nil, 0, true, nil, zerolog.Nop())
		require.NoError(t, j.jobContext().Err())

		j.Stop()
		require.ErrorIs(t, j.jobContext().Err(), context.Canceled)
	})

	t.Run("a hand-built zero job does not panic", func(t *testing.T) {
		var reaper BillingAdmissionReaperJob
		require.NoError(t, reaper.jobContext().Err())
		var dispatcher BillingLifecycleDispatcherJob
		require.NoError(t, dispatcher.jobContext().Err())
	})
}

func TestAwaitWork_StopsOnShutdown(t *testing.T) {
	stop := make(chan struct{})
	done := make(chan bool, 1)
	go func() { done <- awaitWork(stop, pendingStub{n: 0}, zerolog.Nop(), "x") }()

	close(stop)
	select {
	case got := <-done:
		require.False(t, got, "a watcher interrupted by shutdown must not start the loop")
	case <-time.After(5 * time.Second):
		t.Fatal("awaitWork did not return after stop was closed")
	}
}

func TestAwaitWork_NoProbeDoesNotSpin(t *testing.T) {
	stop := make(chan struct{})
	done := make(chan bool, 1)
	go func() { done <- awaitWork(stop, nil, zerolog.Nop(), "x") }()

	select {
	case got := <-done:
		require.False(t, got)
	case <-time.After(5 * time.Second):
		t.Fatal("awaitWork with no probe should return at once")
	}
}

func TestStart_DisabledJobsDoNotLoopImmediately(t *testing.T) {
	var logged syncBuffer

	reaper := NewBillingAdmissionReaperJob(nil, nil, 0, false, pendingStub{n: 0}, zerolog.New(&logged))
	reaper.Start()
	dispatcher := NewBillingLifecycleDispatcherJob(nil, 0, false, pendingStub{n: 0}, zerolog.New(&logged))
	dispatcher.Start()

	require.Eventually(t, func() bool {
		return strings.Count(logged.String(), "is idle") == 2
	}, 5*time.Second, 10*time.Millisecond, "both jobs should report idling, got: %s", logged.String())

	require.NotContains(t, logged.String(), "reaper started")
	require.NotContains(t, logged.String(), "dispatcher started")

	reaper.Stop()
	dispatcher.Stop()
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type lifecycleSource struct {
	reports chan struct{}
	wake    chan struct{}
}

func (s lifecycleSource) ReportMissing(context.Context) (int, error) {
	s.reports <- struct{}{}
	return 1, nil
}
func (s lifecycleSource) DispatchRequests() <-chan struct{} { return s.wake }

type closedGate struct{ asked chan struct{} }

func (g closedGate) DeliveryEnabled() bool { g.asked <- struct{}{}; return false }

func TestLifecycleDispatcherCatchesUpAndWakes(t *testing.T) {
	source := lifecycleSource{reports: make(chan struct{}, 9), wake: make(chan struct{}, 1)}
	gate := closedGate{asked: make(chan struct{}, 9)}
	dispatcher := billingoutbox.NewDispatcher(nil, nil, gate, nil, billingoutbox.DispatcherConfig{}, zerolog.Nop())
	job := NewBillingLifecycleDispatcherJob(dispatcher, time.Hour, true, nil, zerolog.Nop()).WithSource(source)
	job.Start()
	defer job.Stop()
	wait := func(c chan struct{}, what string) {
		t.Helper()
		select {
		case <-c:
		case <-time.After(5 * time.Second):
			t.Fatal(what)
		}
	}
	wait(source.reports, "no catch-up at start")
	wait(gate.asked, "no delivery at start")
	source.wake <- struct{}{}
	wait(gate.asked, "a new fact did not wake the job")
	if len(source.reports) != 0 {
		t.Fatal("the job searched again at once")
	}
}
