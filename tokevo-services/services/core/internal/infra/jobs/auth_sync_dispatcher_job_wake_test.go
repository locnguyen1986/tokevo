package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"tokevo/core/internal/domain/people/authsync"
)

type drainCounter struct{ drains chan struct{} }

func (d *drainCounter) Enqueue(context.Context, authsync.EventKind, any) error { return nil }
func (d *drainCounter) ListPending(context.Context, int) ([]authsync.Event, error) {
	d.drains <- struct{}{}
	return nil, nil
}
func (d *drainCounter) MarkDispatched(context.Context, uint, string) error { return nil }
func (d *drainCounter) MarkRetry(context.Context, uint, string, time.Time) error {
	return nil
}
func (d *drainCounter) WithDispatchLock(ctx context.Context, fn func(context.Context) error) (bool, error) {
	return true, fn(ctx)
}

type noSend struct{}

func (noSend) Send(context.Context, authsync.Event) error { return nil }

func TestAuthSyncDispatcherJobDrainsOnRequest(t *testing.T) {
	outbox := &drainCounter{drains: make(chan struct{}, 4)}
	recorder := authsync.NewRecorder(outbox)
	job := NewAuthSyncDispatcherJob(authsync.NewDispatcher(outbox, noSend{}), time.Hour, zerolog.Nop()).
		WithWake(recorder.DispatchRequests())
	job.Start()
	defer job.Stop()

	wait := func(what string) {
		t.Helper()
		select {
		case <-outbox.drains:
		case <-time.After(30 * time.Second):
			t.Fatalf("no drain %s within 30s", what)
		}
	}
	wait("at startup")
	recorder.RequestDispatch()
	wait("after RequestDispatch")
}

func TestRecorderRequestDispatchNeverBlocks(t *testing.T) {
	recorder := authsync.NewRecorder(&drainCounter{drains: make(chan struct{}, 1)})
	done := make(chan struct{})
	go func() {
		for range 3 {
			recorder.RequestDispatch()
		}
		var nilRecorder *authsync.Recorder
		nilRecorder.RequestDispatch()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("RequestDispatch blocked")
	}
}
