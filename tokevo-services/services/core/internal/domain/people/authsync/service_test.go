package authsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type fakeOutbox struct {
	events          []Event
	dispatched      map[uint]string
	retried         map[uint]time.Time
	lockUnavailable bool
	nextID          uint
}

func newFakeOutbox() *fakeOutbox {
	return &fakeOutbox{dispatched: map[uint]string{}, retried: map[uint]time.Time{}}
}

func (f *fakeOutbox) Enqueue(_ context.Context, kind EventKind, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	f.nextID++
	f.events = append(f.events, Event{ID: f.nextID, Kind: kind, Payload: raw, NextAttemptAt: time.Now()})
	return nil
}

func (f *fakeOutbox) ListPending(context.Context, int) ([]Event, error) {
	pending := []Event{}
	for _, e := range f.events {
		if _, done := f.dispatched[e.ID]; done {
			continue
		}
		pending = append(pending, e)
	}
	return pending, nil
}

func (f *fakeOutbox) MarkDispatched(_ context.Context, id uint, lastError string) error {
	f.dispatched[id] = lastError
	return nil
}

func (f *fakeOutbox) MarkRetry(_ context.Context, id uint, _ string, next time.Time) error {
	f.retried[id] = next
	return nil
}

func (f *fakeOutbox) WithDispatchLock(ctx context.Context, fn func(ctx context.Context) error) (bool, error) {
	if f.lockUnavailable {
		return false, nil
	}
	return true, fn(ctx)
}

type scriptedSender struct {
	results map[uint]error
	sent    []uint
}

func (s *scriptedSender) Send(_ context.Context, event Event) error {
	s.sent = append(s.sent, event.ID)
	return s.results[event.ID]
}

func TestDispatchPending_OrderAndOutcomes(t *testing.T) {
	outbox := newFakeOutbox()
	rec := NewRecorder(outbox)
	ctx := context.Background()
	if err := rec.OrgMemberUpserted(ctx, 7, 10, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := rec.OrgMemberUpserted(ctx, 7, 11, "manager"); err != nil {
		t.Fatal(err)
	}
	if err := rec.OrgMemberRemoved(ctx, 7, 11); err != nil {
		t.Fatal(err)
	}

	sender := &scriptedSender{results: map[uint]error{
		2: fmt.Errorf("%w: owner_floor", ErrPermanent),
	}}
	d := NewDispatcher(outbox, sender)

	res, err := d.DispatchPending(ctx)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if res.Sent != 2 || res.Rejected != 1 {
		t.Fatalf("sent=%d rejected=%d, want 2/1", res.Sent, res.Rejected)
	}
	if len(sender.sent) != 3 || sender.sent[0] != 1 || sender.sent[1] != 2 || sender.sent[2] != 3 {
		t.Fatalf("send order = %v, want [1 2 3]", sender.sent)
	}
	if msg := outbox.dispatched[2]; msg == "" {
		t.Fatalf("permanent rejection must be recorded on the event")
	}
}

func TestDispatchPending_TransientStopsCycle(t *testing.T) {
	outbox := newFakeOutbox()
	rec := NewRecorder(outbox)
	ctx := context.Background()
	_ = rec.OrgMemberUpserted(ctx, 5, 42, "admin")
	_ = rec.OrgMemberRemoved(ctx, 5, 42)

	sender := &scriptedSender{results: map[uint]error{
		1: errors.New("connection refused"),
	}}
	d := NewDispatcher(outbox, sender)

	res, err := d.DispatchPending(ctx)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if res.Sent != 0 || res.Rejected != 0 {
		t.Fatalf("sent=%d rejected=%d, want 0/0", res.Sent, res.Rejected)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("the cycle must stop at the first transient failure; sent %v", sender.sent)
	}
	if _, ok := outbox.retried[1]; !ok {
		t.Fatalf("transient failure must schedule a retry")
	}
	if _, ok := outbox.dispatched[2]; ok {
		t.Fatalf("event 2 must not be dispatched while event 1 is pending retry")
	}
}

func TestBackoffCapped(t *testing.T) {
	d := NewDispatcher(newFakeOutbox(), &scriptedSender{})
	if got := d.backoff(1); got != 5*time.Second {
		t.Fatalf("backoff(1) = %v, want 5s", got)
	}
	if got := d.backoff(3); got != 20*time.Second {
		t.Fatalf("backoff(3) = %v, want 20s", got)
	}
	if got := d.backoff(20); got != 5*time.Minute {
		t.Fatalf("backoff(20) = %v, want 5m cap", got)
	}
}

func TestRecorderPayloadContract(t *testing.T) {
	outbox := newFakeOutbox()
	rec := NewRecorder(outbox)
	ctx := context.Background()
	if err := rec.OrgMemberUpserted(ctx, 2, 9, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := rec.ScopePurged(ctx, "org", 3); err != nil {
		t.Fatal(err)
	}

	var member map[string]any
	if err := json.Unmarshal(outbox.events[0].Payload, &member); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"org_id", "user_id", "role"} {
		if _, ok := member[key]; !ok {
			t.Errorf("org member payload missing %q: %s", key, outbox.events[0].Payload)
		}
	}
	var purge map[string]any
	if err := json.Unmarshal(outbox.events[1].Payload, &purge); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"scope_kind", "scope_id"} {
		if _, ok := purge[key]; !ok {
			t.Errorf("purge payload missing %q: %s", key, outbox.events[1].Payload)
		}
	}
}

func TestDrainStopsAtABackedOffEventInsteadOfSkippingIt(t *testing.T) {
	outbox := newFakeOutbox()
	ctx := context.Background()
	payload := OrgLifecyclePayload{OrgID: 7, BillingSubjectID: "org_00000000000000a7"}
	if err := outbox.Enqueue(ctx, KindOrgArchived, payload); err != nil {
		t.Fatal(err)
	}
	if err := outbox.Enqueue(ctx, KindOrgUnarchived, payload); err != nil {
		t.Fatal(err)
	}
	sender := &scriptedSender{results: map[uint]error{1: errors.New("auth 503")}}
	dispatcher := NewDispatcher(outbox, sender)

	if _, err := dispatcher.DispatchPending(ctx); err != nil {
		t.Fatalf("cycle 1: %v", err)
	}
	if len(sender.sent) != 1 || sender.sent[0] != 1 {
		t.Fatalf("cycle 1 sent %v, want [1]", sender.sent)
	}
	if _, backedOff := outbox.retried[1]; !backedOff {
		t.Fatal("event 1 should have been scheduled for retry")
	}

	outbox.events[0].NextAttemptAt = time.Now().Add(time.Minute)
	if _, err := dispatcher.DispatchPending(ctx); err != nil {
		t.Fatalf("cycle 2: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("cycle 2 sent %v; event 2 overtook the backed-off event 1", sender.sent)
	}

	outbox.events[0].NextAttemptAt = time.Now().Add(-time.Second)
	sender.results[1] = nil
	if _, err := dispatcher.DispatchPending(ctx); err != nil {
		t.Fatalf("cycle 3: %v", err)
	}
	if len(sender.sent) != 3 || sender.sent[1] != 1 || sender.sent[2] != 2 {
		t.Fatalf("delivery order = %v, want event 1 then event 2", sender.sent)
	}
}

func TestDrainSkipsNothingWhenEverythingIsDue(t *testing.T) {
	outbox := newFakeOutbox()
	ctx := context.Background()
	for range 3 {
		if err := outbox.Enqueue(ctx, KindOrgArchived, OrgLifecyclePayload{OrgID: 7, BillingSubjectID: "org_00000000000000a7"}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := NewDispatcher(outbox, &scriptedSender{results: map[uint]error{}}).DispatchPending(ctx)
	if err != nil {
		t.Fatalf("DispatchPending: %v", err)
	}
	if res.Sent != 3 || res.Rejected != 0 {
		t.Fatalf("sent = %d rejected = %d, want 3 and 0", res.Sent, res.Rejected)
	}
}

func TestPermanentRejectionDoesNotBlockTheQueue(t *testing.T) {
	outbox := newFakeOutbox()
	ctx := context.Background()
	for range 2 {
		if err := outbox.Enqueue(ctx, KindOrgArchived, OrgLifecyclePayload{OrgID: 7, BillingSubjectID: "org_00000000000000a7"}); err != nil {
			t.Fatal(err)
		}
	}
	sender := &scriptedSender{results: map[uint]error{1: fmt.Errorf("%w: auth said no", ErrPermanent)}}
	res, err := NewDispatcher(outbox, sender).DispatchPending(ctx)
	if err != nil {
		t.Fatalf("DispatchPending: %v", err)
	}
	if res.Sent != 1 || res.Rejected != 1 {
		t.Fatalf("sent = %d rejected = %d, want 1 and 1", res.Sent, res.Rejected)
	}
	if len(sender.sent) != 2 {
		t.Errorf("sent %v, want both events attempted", sender.sent)
	}
}

func TestDispatchPending_ReportsStallOnTransientFailure(t *testing.T) {
	outbox := newFakeOutbox()
	rec := NewRecorder(outbox)
	ctx := context.Background()
	if err := rec.OrgMemberUpserted(ctx, 5, 42, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := rec.OrgMemberUpserted(ctx, 5, 43, "admin"); err != nil {
		t.Fatal(err)
	}
	sender := &scriptedSender{results: map[uint]error{
		1: errors.New("auth sync unauthorized (401): check AUTH_SERVICE_TOKEN"),
	}}

	res, err := NewDispatcher(outbox, sender).DispatchPending(ctx)
	if err != nil {
		t.Fatalf("DispatchPending: %v", err)
	}
	if res.Stalled == nil {
		t.Fatal("Stalled must be set when a cycle ends on a transient failure")
	}
	if res.Stalled.ID != 1 {
		t.Errorf("Stalled.ID = %d, want the head event 1", res.Stalled.ID)
	}
	if res.Stalled.Attempts != 1 {
		t.Errorf("Stalled.Attempts = %d, want 1", res.Stalled.Attempts)
	}
	if !strings.Contains(res.Stalled.Err, "401") {
		t.Errorf("Stalled.Err = %q, want the upstream error preserved", res.Stalled.Err)
	}
	if res.Stalled.Age < 0 {
		t.Errorf("Stalled.Age = %v, want a non-negative wait", res.Stalled.Age)
	}
}

func TestDispatchPending_NoStallWhenEverythingDelivers(t *testing.T) {
	outbox := newFakeOutbox()
	rec := NewRecorder(outbox)
	ctx := context.Background()
	if err := rec.OrgMemberUpserted(ctx, 5, 42, "admin"); err != nil {
		t.Fatal(err)
	}

	res, err := NewDispatcher(outbox, &scriptedSender{results: map[uint]error{}}).DispatchPending(ctx)
	if err != nil {
		t.Fatalf("DispatchPending: %v", err)
	}
	if res.Stalled != nil {
		t.Fatalf("Stalled = %+v, want nil on a clean cycle", res.Stalled)
	}
	if res.Sent != 1 {
		t.Errorf("Sent = %d, want 1", res.Sent)
	}
}

func TestDispatchPending_PermanentRejectionIsNotAStall(t *testing.T) {
	outbox := newFakeOutbox()
	rec := NewRecorder(outbox)
	ctx := context.Background()
	if err := rec.OrgMemberUpserted(ctx, 5, 42, "admin"); err != nil {
		t.Fatal(err)
	}
	sender := &scriptedSender{results: map[uint]error{
		1: fmt.Errorf("%w: owner_floor", ErrPermanent),
	}}

	res, err := NewDispatcher(outbox, sender).DispatchPending(ctx)
	if err != nil {
		t.Fatalf("DispatchPending: %v", err)
	}
	if res.Stalled != nil {
		t.Fatalf("Stalled = %+v, want nil for a permanent rejection", res.Stalled)
	}
	if res.Rejected != 1 {
		t.Errorf("Rejected = %d, want 1", res.Rejected)
	}
}

func TestDispatchPending_ReportsStallAcrossABackoffWindow(t *testing.T) {
	outbox := newFakeOutbox()
	rec := NewRecorder(outbox)
	ctx := context.Background()
	if err := rec.OrgMemberUpserted(ctx, 5, 42, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := rec.OrgMemberUpserted(ctx, 5, 43, "admin"); err != nil {
		t.Fatal(err)
	}
	sender := &scriptedSender{results: map[uint]error{
		1: errors.New("auth sync unauthorized (401): check AUTH_SERVICE_TOKEN"),
	}}
	d := NewDispatcher(outbox, sender)

	first, err := d.DispatchPending(ctx)
	if err != nil {
		t.Fatalf("cycle 1: %v", err)
	}
	if first.Stalled == nil || first.Stalled.ID != 1 {
		t.Fatalf("cycle 1 Stalled = %+v, want the head event 1", first.Stalled)
	}

	outbox.events[0].NextAttemptAt = time.Now().Add(time.Minute)
	outbox.events[0].Attempts = 1
	outbox.events[0].LastError = "auth sync unauthorized (401): check AUTH_SERVICE_TOKEN"
	second, err := d.DispatchPending(ctx)
	if err != nil {
		t.Fatalf("cycle 2: %v", err)
	}
	if second.Stalled == nil {
		t.Fatal("cycle 2 must still report the stall; a nil here reads as recovery")
	}
	if second.Stalled.ID != 1 {
		t.Errorf("cycle 2 Stalled.ID = %d, want 1", second.Stalled.ID)
	}
	if second.Stalled.Attempts != 1 {
		t.Errorf("cycle 2 Stalled.Attempts = %d, want the recorded 1", second.Stalled.Attempts)
	}
	if !strings.Contains(second.Stalled.Err, "401") {
		t.Errorf("cycle 2 Stalled.Err = %q, want the recorded error", second.Stalled.Err)
	}
	if len(sender.sent) != 1 {
		t.Errorf("cycle 2 must not attempt a send; sent %v", sender.sent)
	}
}

func TestDispatchPending_FutureEventWithNoAttemptsIsNotAStall(t *testing.T) {
	outbox := newFakeOutbox()
	rec := NewRecorder(outbox)
	ctx := context.Background()
	if err := rec.OrgMemberUpserted(ctx, 5, 42, "admin"); err != nil {
		t.Fatal(err)
	}
	outbox.events[0].NextAttemptAt = time.Now().Add(time.Minute)

	res, err := NewDispatcher(outbox, &scriptedSender{results: map[uint]error{}}).DispatchPending(ctx)
	if err != nil {
		t.Fatalf("DispatchPending: %v", err)
	}
	if res.Stalled != nil {
		t.Fatalf("Stalled = %+v, want nil for a never-attempted event", res.Stalled)
	}
}

func TestDispatchPending_ReportsWhetherTheCycleRan(t *testing.T) {
	outbox := newFakeOutbox()
	rec := NewRecorder(outbox)
	ctx := context.Background()
	if err := rec.OrgMemberUpserted(ctx, 5, 42, "admin"); err != nil {
		t.Fatal(err)
	}

	ran, err := NewDispatcher(outbox, &scriptedSender{results: map[uint]error{}}).DispatchPending(ctx)
	if err != nil {
		t.Fatalf("acquired: %v", err)
	}
	if !ran.Ran {
		t.Error("Ran = false for a cycle that held the lock")
	}

	outbox.lockUnavailable = true
	lost, err := NewDispatcher(outbox, &scriptedSender{results: map[uint]error{}}).DispatchPending(ctx)
	if err != nil {
		t.Fatalf("lost: %v", err)
	}
	if lost.Ran {
		t.Error("Ran = true for a cycle that never held the lock")
	}
	if lost.Stalled != nil || lost.Sent != 0 || lost.Rejected != 0 {
		t.Errorf("lost-lock cycle = %+v, want an all-zero result", lost)
	}
}
