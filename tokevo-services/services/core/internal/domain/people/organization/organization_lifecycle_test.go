package organization

import (
	"context"
	"errors"
	"testing"
)

type lifecycleEvent struct {
	kind  string
	from  string
	into  string
	actor string
}

type fakeLifecycle struct {
	events []lifecycleEvent
	err    error
}

func (f *fakeLifecycle) OrgArchived(_ context.Context, org *Organization, actor string) error {
	return f.record("org.archived", org.PublicID, "", actor)
}

func (f *fakeLifecycle) OrgUnarchived(_ context.Context, org *Organization, actor string) error {
	return f.record("org.unarchived", org.PublicID, "", actor)
}

func (f *fakeLifecycle) OrgDeleted(_ context.Context, org *Organization, actor string) error {
	return f.record("org.deleted", org.PublicID, "", actor)
}

func (f *fakeLifecycle) OrgMerged(_ context.Context, from, into *Organization, actor string) error {
	return f.record("org.merged", from.PublicID, into.PublicID, actor)
}

func (f *fakeLifecycle) record(kind, from, into, actor string) error {
	if f.err != nil {
		return f.err
	}
	f.events = append(f.events, lifecycleEvent{kind: kind, from: from, into: into, actor: actor})
	return nil
}

func newLifecycleTestService() (*Service, *fakeStore, *fakeSync, *fakeLifecycle) {
	svc, store, sync := newTestService()
	lifecycle := &fakeLifecycle{}
	svc.SetOrgLifecycle(lifecycle)
	return svc, store, sync, lifecycle
}

func TestArchiveEmitsTheArchivedLifecycleFact(t *testing.T) {
	svc, store, sync, lifecycle := newLifecycleTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Acme"}

	if _, err := svc.ArchiveOrganization(context.Background(), 7); err != nil {
		t.Fatalf("ArchiveOrganization: %v", err)
	}
	if len(lifecycle.events) != 1 || lifecycle.events[0].kind != "org.archived" {
		t.Fatalf("lifecycle events = %+v, want one org.archived", lifecycle.events)
	}
	if lifecycle.events[0].from != "org_00000000000000a7" {
		t.Errorf("billing subject = %q, want the org public_id", lifecycle.events[0].from)
	}
	if sync.orgs != 1 {
		t.Errorf("org.upsert emitted %d times, want 1 alongside the fact", sync.orgs)
	}
}

func TestUnarchiveEmitsTheUnarchivedLifecycleFact(t *testing.T) {
	svc, store, _, lifecycle := newLifecycleTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Acme"}

	if _, err := svc.ArchiveOrganization(context.Background(), 7); err != nil {
		t.Fatalf("ArchiveOrganization: %v", err)
	}
	if _, err := svc.UnarchiveOrganization(context.Background(), 7); err != nil {
		t.Fatalf("UnarchiveOrganization: %v", err)
	}
	got := []string{}
	for _, e := range lifecycle.events {
		got = append(got, e.kind)
	}
	if len(got) != 2 || got[0] != "org.archived" || got[1] != "org.unarchived" {
		t.Fatalf("lifecycle events = %v, want [org.archived org.unarchived]", got)
	}
}

func TestNoOpArchiveEmitsNothing(t *testing.T) {
	svc, store, _, lifecycle := newLifecycleTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Acme"}

	if _, err := svc.ArchiveOrganization(context.Background(), 7); err != nil {
		t.Fatalf("first archive: %v", err)
	}
	if _, err := svc.ArchiveOrganization(context.Background(), 7); err != nil {
		t.Fatalf("second archive: %v", err)
	}
	if len(lifecycle.events) != 1 {
		t.Fatalf("lifecycle events = %+v, want exactly one org.archived", lifecycle.events)
	}
}

func TestNoOpUnarchiveEmitsNothing(t *testing.T) {
	svc, store, _, lifecycle := newLifecycleTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Acme"}

	if _, err := svc.UnarchiveOrganization(context.Background(), 7); err != nil {
		t.Fatalf("unarchive of a live org: %v", err)
	}
	if len(lifecycle.events) != 0 {
		t.Fatalf("lifecycle events = %+v, want none for a no-op unarchive", lifecycle.events)
	}
}

func TestEmittedFactFollowsTheReReadStateNotTheArgument(t *testing.T) {
	svc, store, _, lifecycle := newLifecycleTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Acme"}
	store.afterSetArchived = func() {
		store.orgs[7].ArchivedAt = nil
	}

	if _, err := svc.ArchiveOrganization(context.Background(), 7); err != nil {
		t.Fatalf("ArchiveOrganization: %v", err)
	}
	if len(lifecycle.events) != 0 {
		t.Fatalf("lifecycle events = %+v, want none — the row never changed state", lifecycle.events)
	}
}

func TestArchiveRefusalEmitsNothing(t *testing.T) {
	svc, store, _, lifecycle := newLifecycleTestService()
	store.orgs[1] = &Organization{ID: 1, PublicID: "org_0000000000000001", Name: "Tokevo", IsDefault: true}

	if _, err := svc.ArchiveOrganization(context.Background(), 1); err == nil {
		t.Fatal("expected the default org to be unarchivable")
	}
	if len(lifecycle.events) != 0 {
		t.Fatalf("refused archive emitted %+v", lifecycle.events)
	}
}

func TestLifecycleEmissionFailureFailsTheOperation(t *testing.T) {
	svc, store, _, lifecycle := newLifecycleTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Acme"}
	lifecycle.err = errors.New("outbox unavailable")

	if _, err := svc.ArchiveOrganization(context.Background(), 7); err == nil {
		t.Fatal("expected the archive to fail when the lifecycle fact cannot be enqueued")
	}
}

func TestArchiveWithoutLifecycleWiringStillWorks(t *testing.T) {
	svc, store, _ := newTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Acme"}

	if _, err := svc.ArchiveOrganization(context.Background(), 7); err != nil {
		t.Fatalf("ArchiveOrganization with no lifecycle emitter: %v", err)
	}
	if store.orgs[7].ArchivedAt == nil {
		t.Fatal("org should still be archived")
	}
}

func TestRecordOrganizationDeletedEmitsTheTerminalFact(t *testing.T) {
	svc, store, _, lifecycle := newLifecycleTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Acme"}

	if err := svc.RecordOrganizationDeleted(context.Background(), 7, "usr_42"); err != nil {
		t.Fatalf("RecordOrganizationDeleted: %v", err)
	}
	if len(lifecycle.events) != 1 || lifecycle.events[0].kind != "org.deleted" {
		t.Fatalf("lifecycle events = %+v, want one org.deleted", lifecycle.events)
	}
	if lifecycle.events[0].actor != "usr_42" {
		t.Errorf("actor = %q, want usr_42", lifecycle.events[0].actor)
	}
	if store.orgs[7] == nil {
		t.Error("the seam must not delete the row — core has no deletion path for it to be atomic with")
	}
}

func TestRecordOrganizationDeletedRejectsAnUnknownOrg(t *testing.T) {
	svc, _, _, lifecycle := newLifecycleTestService()
	if err := svc.RecordOrganizationDeleted(context.Background(), 999, "usr_1"); err == nil {
		t.Fatal("expected a not-found error")
	}
	if len(lifecycle.events) != 0 {
		t.Fatalf("emitted a fact for a nonexistent org: %+v", lifecycle.events)
	}
}

func TestRecordOrganizationMergedNamesBothSides(t *testing.T) {
	svc, store, _, lifecycle := newLifecycleTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Absorbed"}
	store.orgs[8] = &Organization{ID: 8, PublicID: "org_00000000000000a8", Name: "Survivor"}

	if err := svc.RecordOrganizationMerged(context.Background(), 7, 8, "usr_42"); err != nil {
		t.Fatalf("RecordOrganizationMerged: %v", err)
	}
	if len(lifecycle.events) != 1 {
		t.Fatalf("lifecycle events = %+v, want one", lifecycle.events)
	}
	got := lifecycle.events[0]
	if got.kind != "org.merged" || got.from != "org_00000000000000a7" || got.into != "org_00000000000000a8" {
		t.Errorf("merge fact = %+v, want from=…a7 into=…a8", got)
	}
}

func TestRecordOrganizationMergedRefusesASelfMerge(t *testing.T) {
	svc, store, _, lifecycle := newLifecycleTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Acme"}

	if err := svc.RecordOrganizationMerged(context.Background(), 7, 7, "usr_1"); err == nil {
		t.Fatal("expected a self-merge to be refused")
	}
	if len(lifecycle.events) != 0 {
		t.Fatalf("emitted a self-merge: %+v", lifecycle.events)
	}
}

func TestRecordOrganizationMergedRejectsAnUnknownSurvivor(t *testing.T) {
	svc, store, _, lifecycle := newLifecycleTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7", Name: "Acme"}

	if err := svc.RecordOrganizationMerged(context.Background(), 7, 999, "usr_1"); err == nil {
		t.Fatal("expected a not-found error for the survivor")
	}
	if len(lifecycle.events) != 0 {
		t.Fatalf("emitted a merge into a nonexistent org: %+v", lifecycle.events)
	}
}
