package organization

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// TestEnsurePersonalOrganizationEmitsPersonalLifecycleFact pins the call
// organization_admin.go promised and never made: the personal-org entry point
// emits org.created with is_personal=true, through the same outbox path as the
// admin entry point, in the same transaction as the row.
func TestEnsurePersonalOrganizationEmitsPersonalLifecycleFact(t *testing.T) {
	svc, store, _ := newTestService()
	emitter := &factEmitter{}
	uow := &txUnitOfWork{}
	svc.SetBillingLifecycle(emitter, uow)

	org, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("EnsurePersonalOrganization: %v", err)
	}
	if !org.IsPersonal {
		t.Error("the returned org must carry is_personal=true (PP-8)")
	}
	if stored := store.orgs[org.ID]; stored == nil || !stored.IsPersonal {
		t.Error("the persisted row must carry is_personal=true (PP-8)")
	}
	if org.OwnerID == nil || *org.OwnerID != 42 {
		t.Errorf("owner_id = %v, want 42: the owner column must follow the RBAC owner grant (R8)", org.OwnerID)
	}
	if len(emitter.facts) != 1 {
		t.Fatalf("emitted %d facts, want exactly one org.created: %+v", len(emitter.facts), emitter.facts)
	}
	fact := emitter.facts[0]
	if fact.Kind != "org.created" || fact.PublicID != org.PublicID {
		t.Errorf("fact = %+v, want org.created for %s", fact, org.PublicID)
	}
	if !fact.Personal {
		t.Error("org.created must carry is_personal=true so billing picks the personal enrolment policy (BS-16)")
	}
	if fact.Actor != "42" {
		t.Errorf("actor = %q, want the owner user id (the driver has no session)", fact.Actor)
	}
	if uow.entered != 1 {
		t.Errorf("transaction entered %d times, want 1: the row and the fact commit together", uow.entered)
	}

	// The RESUME path re-asserts the snapshot and the grant, but the fact is
	// emitted once — a second org.created for the same subject would be a
	// duplicate lifecycle event billing has to dedupe.
	if _, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0); err != nil {
		t.Fatalf("second EnsurePersonalOrganization: %v", err)
	}
	if len(emitter.facts) != 1 {
		t.Errorf("emitted %d facts after the resume, want still 1", len(emitter.facts))
	}
}

// TestEnsurePersonalOrganizationRollsBackRowWhenFactFails: a lifecycle fact that
// cannot be appended must take the org row with it (A0 BS-16), otherwise a
// personal org exists that billing will never provision a wallet for, and
// the intent can never reach ACTIVE.
func TestEnsurePersonalOrganizationRollsBackRowWhenFactFails(t *testing.T) {
	svc, store, _ := newTestService()
	emitter := &factEmitter{err: errors.New("outbox unavailable")}
	uow := &txUnitOfWork{rollback: func() {
		for id := range store.orgs {
			delete(store.orgs, id)
		}
	}}
	svc.SetBillingLifecycle(emitter, uow)

	if _, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0); err == nil {
		t.Fatal("expected the emission failure to surface")
	}
	if len(store.orgs) != 0 {
		t.Errorf("store holds %d orgs after a failed emission, want 0 (row and fact commit together)", len(store.orgs))
	}
}

// TestIsPersonalOrgReadsColumnFirst: the column decides; the slug shape is
// belt-and-braces and a user-named "Personal" org must not pass.
func TestIsPersonalOrgReadsColumnFirst(t *testing.T) {
	slug, _ := PersonalOrgSlug(testIntentID)
	cases := []struct {
		name string
		org  *Organization
		want bool
	}{
		{"nil", nil, false},
		{"column set", &Organization{IsPersonal: true, Slug: "anything"}, true},
		{"slug shape only", &Organization{Slug: slug}, true},
		{"user org named Personal", &Organization{Slug: "personal-1a2b3c4d"}, false},
		{"ordinary", &Organization{Slug: "acme-1a2b3c4d"}, false},
	}
	for _, tc := range cases {
		if got := IsPersonalOrg(tc.org); got != tc.want {
			t.Errorf("%s: IsPersonalOrg = %v, want %v", tc.name, got, tc.want)
		}
	}
	if IsPersonalOrgSlug("personal-1a2b3c4d") {
		t.Error("a slugified user name that happens to start with personal- is not the intent-derived shape")
	}
}

// The heal has to reverse the archive for billing as well: billing refuses paid
// use for a subject whose last fact is org.archived.
func TestHealedPersonalOrgEmitsUnarchived(t *testing.T) {
	svc, store, _ := newTestService()
	facts := &factEmitter{}
	svc.SetBillingLifecycle(facts, &txUnitOfWork{})
	authFacts := &fakeLifecycle{}
	svc.SetOrgLifecycle(authFacts)

	store.memberUpsertErr = errors.New("membership write failed")
	if _, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0); err == nil {
		t.Fatal("expected the owner-grant failure to surface")
	}
	store.memberUpsertErr = nil
	org, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if org.IsArchived() {
		t.Fatal("the healed org is still archived")
	}
	var kinds []string
	for _, f := range facts.facts {
		kinds = append(kinds, f.Kind)
	}
	want := []string{"org.created", "org.archived", "org.unarchived"}
	if !slices.Equal(kinds, want) {
		t.Fatalf("billing facts = %v, want %v", kinds, want)
	}
	if n := len(authFacts.events); n == 0 || authFacts.events[n-1].kind != "org.unarchived" {
		t.Fatalf("auth facts = %+v, want the last one to be unarchived", authFacts.events)
	}
}
