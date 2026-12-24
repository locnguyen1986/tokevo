package billing

import (
	"context"
	"errors"
	"testing"
)

type stubStore struct {
	Store
	events   []LifecycleEvent
	decision LifecycleDecision
	err      error
}

func (s *stubStore) ApplyLifecycleEvent(_ context.Context, ev LifecycleEvent) (LifecycleDecision, error) {
	s.events = append(s.events, ev)
	return s.decision, s.err
}

func TestLifecycleHandlerValidatesTheSubjectAtTheBoundary(t *testing.T) {
	store := &stubStore{decision: LifecycleDecision{Outcome: LifecycleApplied}}
	h := StoreLifecycleHandler{Store: store}

	d, err := h.HandleEvent(context.Background(), LifecycleEvent{
		Kind: EventOrgCreated, SubjectID: "42", EventID: "e1", SubjectVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.Outcome != LifecycleRefused {
		t.Fatalf("a numeric subject id = %s, want refused (BS-2/BS-3)", d.Outcome)
	}
	if len(store.events) != 0 {
		t.Fatal("a malformed subject must not reach the store")
	}
}

func TestLifecycleHandlerRefusesASelfMerge(t *testing.T) {
	store := &stubStore{decision: LifecycleDecision{Outcome: LifecycleApplied}}
	h := StoreLifecycleHandler{Store: store}
	const subject = "org_0000000000000001"

	d, err := h.HandleEvent(context.Background(), LifecycleEvent{
		Kind: EventOrgMerged, SubjectID: subject, IntoSubjectID: subject,
		EventID: "e1", SubjectVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.Outcome != LifecycleRefused {
		t.Fatalf("a self-merge = %s, want refused", d.Outcome)
	}
	if len(store.events) != 0 {
		t.Fatal("a self-merge must not reach the store")
	}

	if _, err := h.HandleEvent(context.Background(), LifecycleEvent{
		Kind: EventOrgMerged, SubjectID: subject, IntoSubjectID: "org_0000000000000002",
		EventID: "e2", SubjectVersion: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if len(store.events) != 1 {
		t.Fatalf("%d events reached the store, want 1", len(store.events))
	}
}

func TestLifecycleHandlerRefusesAMergeWithNoTarget(t *testing.T) {
	store := &stubStore{decision: LifecycleDecision{Outcome: LifecycleApplied}}
	h := StoreLifecycleHandler{Store: store}
	d, err := h.HandleEvent(context.Background(), LifecycleEvent{
		Kind: EventOrgMerged, SubjectID: "org_0000000000000001",
		EventID: "e1", SubjectVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.Outcome != LifecycleRefused {
		t.Fatalf("a merge with no target = %s, want refused", d.Outcome)
	}
}

func TestDrainLifecycleDoesNotSwallowAHandlerError(t *testing.T) {
	boom := errors.New("store unavailable")
	src := &fakeSource{events: []LifecycleEvent{{
		Kind: EventOrgCreated, SubjectID: "org_0000000000000001", EventID: "e1", SubjectVersion: 1,
	}}}
	handler := StoreLifecycleHandler{Store: &stubStore{err: boom}}
	if _, err := DrainLifecycle(context.Background(), src, handler); !errors.Is(err, boom) {
		t.Fatalf("DrainLifecycle = %v, want the handler's error", err)
	}
}

type fakeSource struct{ events []LifecycleEvent }

func (fakeSource) Name() string { return "fake" }

func (f *fakeSource) Drain(ctx context.Context, handle func(context.Context, LifecycleEvent) error) (int, error) {
	for i, ev := range f.events {
		if err := handle(ctx, ev); err != nil {
			return i, err
		}
	}
	return len(f.events), nil
}
