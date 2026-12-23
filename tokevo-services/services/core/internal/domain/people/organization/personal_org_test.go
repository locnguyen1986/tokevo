package organization

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const testIntentID = "0f1e2d3c-4b5a-4968-8778-6655443322f1"

func TestPersonalOrgSlugIsDeterministicAndPrefixed(t *testing.T) {
	first, err := PersonalOrgSlug(testIntentID)
	if err != nil {
		t.Fatalf("PersonalOrgSlug: %v", err)
	}
	second, err := PersonalOrgSlug(strings.ToUpper(testIntentID))
	if err != nil {
		t.Fatalf("PersonalOrgSlug (uppercase): %v", err)
	}
	if first != second {
		t.Errorf("slug is case-sensitive: %q vs %q — a retry that re-reads the id differently would mint a second org", first, second)
	}
	if !IsPersonalOrgSlug(first) {
		t.Errorf("slug %q is not recognised as personal", first)
	}
	if strings.Contains(first, "-") == false || !strings.HasPrefix(first, PersonalOrgSlugPrefix) {
		t.Errorf("slug %q does not carry the personal prefix", first)
	}
	if len(first) > 100 {
		t.Errorf("slug is %d chars, too long for organizations.slug", len(first))
	}
}

func TestPersonalOrgSlugRefusesANonUUIDIntentID(t *testing.T) {
	for _, bad := range []string{"", "  ", "not-a-uuid", "../../etc/passwd", "0f1e2d3c-4b5a-4968-8778-6655443322f1-extra"} {
		if _, err := PersonalOrgSlug(bad); err == nil {
			t.Errorf("PersonalOrgSlug(%q) succeeded; a slug we cannot reproduce is not an idempotency key", bad)
		}
	}
}

func TestEnsurePersonalOrganizationIsIdempotent(t *testing.T) {
	svc, store, sync := newTestService()

	first, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("first EnsurePersonalOrganization: %v", err)
	}
	if !strings.HasPrefix(first.PublicID, PublicIDPrefix) {
		t.Errorf("public id = %q, want the org_ prefix", first.PublicID)
	}
	if !IsPersonalOrgSlug(first.Slug) {
		t.Errorf("slug = %q, want the personal marker", first.Slug)
	}
	if store.members[mkey(first.ID, 42)] == nil {
		t.Error("the owner grant was not written")
	}
	if sync.roles[0] != "owner" {
		t.Errorf("RBAC role = %q, want owner (the owner floor needs one, R8)", sync.roles[0])
	}

	second, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("second EnsurePersonalOrganization: %v", err)
	}
	if second.ID != first.ID || second.PublicID != first.PublicID {
		t.Fatalf("second call returned a different org (%d/%s vs %d/%s) — a second public_id can never be retired (BS-4/BS-5)",
			second.ID, second.PublicID, first.ID, first.PublicID)
	}
	if len(store.orgs) != 1 {
		t.Errorf("store holds %d orgs, want 1", len(store.orgs))
	}
}

func TestEnsurePersonalOrganizationDistinctPerIntent(t *testing.T) {
	svc, store, _ := newTestService()
	const otherIntent = "11112222-3333-4444-5555-666677778888"

	first, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := svc.EnsurePersonalOrganization(context.Background(), otherIntent, 43, 0)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first.ID == second.ID || first.PublicID == second.PublicID || first.Slug == second.Slug {
		t.Fatalf("two intents collapsed onto one org: %+v vs %+v", first, second)
	}
	if len(store.orgs) != 2 {
		t.Errorf("store holds %d orgs, want 2", len(store.orgs))
	}
}

func TestEnsurePersonalOrganizationReusesAConcurrentWinner(t *testing.T) {
	svc, store, _ := newTestService()
	slug, err := PersonalOrgSlug(testIntentID)
	if err != nil {
		t.Fatalf("slug: %v", err)
	}
	store.orgs[900] = &Organization{ID: 900, PublicID: "org_0000000000000384", Name: PersonalOrgName, Slug: slug}
	store.slugLookupErr = nil

	svc.store = &raceStore{fakeStore: store, missFirstLookup: true}
	got, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("EnsurePersonalOrganization: %v", err)
	}
	if got.ID != 900 {
		t.Fatalf("returned org %d, want the concurrent winner 900", got.ID)
	}
}

type raceStore struct {
	*fakeStore
	missFirstLookup bool
}

func (r *raceStore) GetOrganizationBySlug(ctx context.Context, slug string) (*Organization, error) {
	if r.missFirstLookup {
		r.missFirstLookup = false
		return nil, nil
	}
	return r.fakeStore.GetOrganizationBySlug(ctx, slug)
}

func TestEnsurePersonalOrganizationDoesNotGuessWhenTheLookupFails(t *testing.T) {
	svc, store, _ := newTestService()
	store.slugLookupErr = errors.New("db down")

	if _, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0); err == nil {
		t.Fatal("expected an error rather than a speculative create")
	}
	if len(store.orgs) != 0 {
		t.Errorf("created %d orgs on an unreadable lookup", len(store.orgs))
	}
}

func TestEnsurePersonalOrganizationRequiresAnOwner(t *testing.T) {
	svc, store, _ := newTestService()
	if _, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 0, 0); err == nil {
		t.Fatal("expected an error with no owner user id")
	}
	if len(store.orgs) != 0 {
		t.Error("must not create an org it cannot grant an owner to")
	}
}

func TestEnsurePersonalOrganizationArchivesOnOwnerGrantFailure(t *testing.T) {
	svc, store, _ := newTestService()
	store.memberUpsertErr = errors.New("membership write failed")

	if _, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0); err == nil {
		t.Fatal("expected the owner-grant failure to surface")
	}
	if len(store.orgs) != 1 {
		t.Fatalf("store holds %d orgs, want the row preserved for the retry", len(store.orgs))
	}
	for _, org := range store.orgs {
		if org.ArchivedAt == nil {
			t.Error("an owner-less org must be archived, not left live")
		}
	}

	store.memberUpsertErr = nil
	var archivedPublicID string
	for _, org := range store.orgs {
		archivedPublicID = org.PublicID
	}
	got, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if got.PublicID != archivedPublicID {
		t.Errorf("retry minted %q, want the existing %q", got.PublicID, archivedPublicID)
	}
	if len(store.orgs) != 1 {
		t.Errorf("store holds %d orgs after the retry, want 1", len(store.orgs))
	}
	if got.IsArchived() {
		t.Error("the returned org is still archived after a successful retry")
	}
	for _, org := range store.orgs {
		if org.ArchivedAt != nil {
			t.Error("the stored org is still archived after a successful retry; " +
				"the intent will be failed as not-admissible")
		}
	}
}

func TestAFailedReReadAfterUnarchivingReturnsTheLiveOrg(t *testing.T) {
	svc, store, _ := newTestService()
	store.memberUpsertErr = errors.New("membership write failed")
	if _, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0); err == nil {
		t.Fatal("expected the owner-grant failure to surface")
	}
	store.memberUpsertErr = nil

	store.afterSetArchived = func() { store.getByIDErr = errors.New("connection reset by peer") }

	got, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if !errors.Is(err, ErrPersonalOrgIncomplete) {
		t.Fatalf("err = %v, want ErrPersonalOrgIncomplete so the driver retries", err)
	}
	if got == nil {
		t.Fatal("the healed org must be returned alongside the error")
	}
	if got.IsArchived() {
		t.Error("the returned org still says archived after the unarchive committed; " +
			"handleProvisionedCore would terminalize the intent as not admissible")
	}
	for _, org := range store.orgs {
		if org.ArchivedAt != nil {
			t.Error("the stored org is still archived: the unarchive did not commit")
		}
	}
}

func TestTwoIntentsForOneOwnerConvergeOnOneOrg(t *testing.T) {
	svc, store, _ := newTestService()
	const secondIntent = "11112222-3333-4444-5555-666677778888"

	first, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("first intent: %v", err)
	}
	second, err := svc.EnsurePersonalOrganization(context.Background(), secondIntent, 42, 0)
	if err != nil {
		t.Fatalf("second intent: %v", err)
	}
	if second.ID != first.ID || second.PublicID != first.PublicID {
		t.Fatalf("two intents for one owner produced two orgs (%d/%s vs %d/%s)",
			first.ID, first.PublicID, second.ID, second.PublicID)
	}
	if len(store.orgs) != 1 {
		t.Errorf("store holds %d orgs, want 1 personal org for this owner", len(store.orgs))
	}
}

func TestDifferentOwnersGetDifferentPersonalOrgs(t *testing.T) {
	svc, store, _ := newTestService()
	const otherIntent = "11112222-3333-4444-5555-666677778888"

	first, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("owner 42: %v", err)
	}
	second, err := svc.EnsurePersonalOrganization(context.Background(), otherIntent, 43, 0)
	if err != nil {
		t.Fatalf("owner 43: %v", err)
	}
	if first.ID == second.ID {
		t.Fatal("two different owners must not share a personal org")
	}
	if len(store.orgs) != 2 {
		t.Errorf("store holds %d orgs, want 2", len(store.orgs))
	}
}

func TestKnownOrgIDWinsOverEverythingElse(t *testing.T) {
	svc, store, _ := newTestService()
	const earlierIntent = "22223333-4444-5555-6666-777788889999"

	decoy, err := svc.EnsurePersonalOrganization(context.Background(), earlierIntent, 42, 0)
	if err != nil {
		t.Fatalf("seed decoy: %v", err)
	}
	slug, err := PersonalOrgSlug(testIntentID)
	if err != nil {
		t.Fatalf("derive slug: %v", err)
	}
	named := &Organization{ID: 900, PublicID: "org_0000000000000384", Name: PersonalOrgName, Slug: slug}
	store.orgs[900] = named

	got, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 900)
	if err != nil {
		t.Fatalf("EnsurePersonalOrganization: %v", err)
	}
	if got.ID != 900 {
		t.Fatalf("returned org %d, want the intent's own org 900 (not the decoy %d)", got.ID, decoy.ID)
	}
}

func TestKnownOrgIDMustNotAdoptAnotherUsersPersonalOrg(t *testing.T) {
	svc, store, sync := newTestService()
	const victimIntent = "33334444-5555-6666-7777-888899990000"

	victim, err := svc.EnsurePersonalOrganization(context.Background(), victimIntent, 7, 0)
	if err != nil {
		t.Fatalf("seed victim org: %v", err)
	}
	if !IsPersonalOrgSlug(victim.Slug) {
		t.Fatalf("victim slug %q is not personal; the fixture does not test what it claims", victim.Slug)
	}
	grantsBefore := sync.members

	got, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, victim.ID)
	if err == nil {
		t.Fatal("EnsurePersonalOrganization adopted ANOTHER USER'S personal org; the slug prefix is a shape, not a binding")
	}
	if got != nil {
		t.Errorf("returned org %+v, want nil", got)
	}
	if store.members[mkey(victim.ID, 42)] != nil {
		t.Error("user 42 was granted membership of user 7's personal organization")
	}
	if sync.members != grantsBefore {
		t.Errorf("an RBAC role was mirrored for user 7's org (%d grants, want %d)", sync.members, grantsBefore)
	}
}

func TestKnownOrgIDMustBePersonalBeforeGrantingOwnership(t *testing.T) {
	svc, store, sync := newTestService()

	victim := &Organization{ID: 900, PublicID: "org_0000000000000384", Name: "Acme Corp", Slug: "acme-corp-7f3a"}
	store.orgs[900] = victim
	snapshotsBefore, grantsBefore := sync.orgs, sync.members

	got, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 900)
	if err == nil {
		t.Fatal("EnsurePersonalOrganization succeeded against a NON-personal org; the intent's id is only as trustworthy as the row it came from, and this branch grants ownership")
	}
	if got != nil {
		t.Errorf("returned org %+v, want nil — nothing about this call may be treated as a provisioned personal org", got)
	}

	if store.members[mkey(900, 42)] != nil {
		t.Error("user 42 was granted membership of an unrelated organization")
	}
	if sync.members != grantsBefore {
		t.Errorf("an RBAC role was mirrored for an unrelated organization (%d grants, want %d)", sync.members, grantsBefore)
	}
	if sync.orgs != snapshotsBefore {
		t.Errorf("an org.upsert was re-enqueued for an unrelated organization (%d, want %d)", sync.orgs, snapshotsBefore)
	}

	if len(store.orgs) != 1 {
		t.Errorf("store holds %d orgs, want 1 — the guard must not fall through into minting a rival org", len(store.orgs))
	}
}

func TestReconcileReAssertsTheSnapshotAndTheGrant(t *testing.T) {
	svc, store, sync := newTestService()

	first, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	snapshotsAfterCreate := sync.orgs
	grantsAfterCreate := sync.members

	if _, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, first.ID); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if sync.orgs <= snapshotsAfterCreate {
		t.Errorf("org.upsert emitted %d times, want more than %d — the resume path must re-assert the snapshot",
			sync.orgs, snapshotsAfterCreate)
	}
	if sync.members <= grantsAfterCreate {
		t.Errorf("owner grant emitted %d times, want more than %d", sync.members, grantsAfterCreate)
	}
	if len(store.orgs) != 1 {
		t.Errorf("store holds %d orgs, want 1", len(store.orgs))
	}
}

func TestPostInsertFailureIsReportedAsIncomplete(t *testing.T) {
	svc, store, _ := newTestService()
	store.memberUpsertErr = errors.New("membership write failed")

	org, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if !errors.Is(err, ErrPersonalOrgIncomplete) {
		t.Fatalf("err = %v, want ErrPersonalOrgIncomplete", err)
	}
	if org == nil || org.ID == 0 {
		t.Fatal("the org that WAS created must be returned so the caller knows a row exists")
	}
}

func TestFindOrganizationDistinguishesMissingFromFailed(t *testing.T) {
	svc, store, _ := newTestService()
	store.orgs[7] = &Organization{ID: 7, PublicID: "org_00000000000000a7"}

	got, err := svc.FindOrganization(context.Background(), 7)
	if err != nil || got == nil || got.ID != 7 {
		t.Fatalf("FindOrganization(7) = (%+v, %v), want the org", got, err)
	}
	got, err = svc.FindOrganization(context.Background(), 999)
	if err != nil {
		t.Fatalf("FindOrganization(999) errored: %v", err)
	}
	if got != nil {
		t.Errorf("FindOrganization(999) = %+v, want nil (missing is not an error)", got)
	}
}

type uniqueOwnerStore struct {
	*fakeStore
	missOwnerLookups int
}

func (u *uniqueOwnerStore) SetOrganizationOwner(ctx context.Context, orgID, ownerUserID uint) error {
	for id, o := range u.orgs {
		if id != orgID && o != nil && o.IsPersonal && o.OwnerID != nil && *o.OwnerID == ownerUserID {
			return errors.New(`duplicate key value violates unique constraint "uq_organizations_personal_owner"`)
		}
	}
	return u.fakeStore.SetOrganizationOwner(ctx, orgID, ownerUserID)
}

func (u *uniqueOwnerStore) ListOrganizationsForUser(ctx context.Context, userID uint) ([]OrganizationMembershipView, error) {
	if u.missOwnerLookups > 0 {
		u.missOwnerLookups--
		return nil, nil
	}
	return u.fakeStore.ListOrganizationsForUser(ctx, userID)
}

func TestALosingIntentConvergesOnTheWinnersOrg(t *testing.T) {
	svc, base, _ := newTestService()
	store := &uniqueOwnerStore{fakeStore: base}
	svc.store = store
	const secondIntent = "11112222-3333-4444-5555-666677778888"
	ctx := context.Background()

	winner, err := svc.EnsurePersonalOrganization(ctx, testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("first intent: %v", err)
	}

	store.missOwnerLookups = 1
	_, err = svc.EnsurePersonalOrganization(ctx, secondIntent, 42, 0)
	if !errors.Is(err, ErrPersonalOrgIncomplete) {
		t.Fatalf("the losing replica must report incomplete (held, not failed), got %v", err)
	}
	if len(base.orgs) != 2 {
		t.Fatalf("store holds %d orgs after the race, want the winner and the loser", len(base.orgs))
	}

	got, err := svc.EnsurePersonalOrganization(ctx, secondIntent, 42, 0)
	if err != nil {
		t.Fatalf("the losing intent's retry must converge, got %v", err)
	}
	if got.ID != winner.ID || got.PublicID != winner.PublicID {
		t.Fatalf("retry resolved org %d/%s, want the winner %d/%s", got.ID, got.PublicID, winner.ID, winner.PublicID)
	}
	for id, o := range base.orgs {
		if id == winner.ID {
			if o.ArchivedAt != nil {
				t.Error("the winner must stay live")
			}
			continue
		}
		if o.ArchivedAt == nil {
			t.Error("the losing row must be archived, not left as a second live personal org")
		}
		if o.OwnerID != nil {
			t.Error("the losing row must not have acquired the owner column")
		}
	}
	again, err := svc.EnsurePersonalOrganization(ctx, secondIntent, 42, 0)
	if err != nil || again.ID != winner.ID {
		t.Fatalf("a later cycle = %v, %v; want the winner again", again, err)
	}
}

type archiveFailingStore struct {
	*uniqueOwnerStore
	failArchives int
}

func (a *archiveFailingStore) SetOrganizationArchived(ctx context.Context, id uint, archived bool) error {
	if archived && a.failArchives > 0 {
		a.failArchives--
		return errors.New("archive write failed")
	}
	return a.uniqueOwnerStore.SetOrganizationArchived(ctx, id, archived)
}

func TestAFailedArchiveOfTheLoserHoldsTheIntent(t *testing.T) {
	svc, base, _ := newTestService()
	store := &archiveFailingStore{uniqueOwnerStore: &uniqueOwnerStore{fakeStore: base}}
	svc.store = store
	const secondIntent = "11112222-3333-4444-5555-666677778888"
	ctx := context.Background()

	winner, err := svc.EnsurePersonalOrganization(ctx, testIntentID, 42, 0)
	if err != nil {
		t.Fatalf("first intent: %v", err)
	}
	store.missOwnerLookups = 1
	if _, err := svc.EnsurePersonalOrganization(ctx, secondIntent, 42, 0); !errors.Is(err, ErrPersonalOrgIncomplete) {
		t.Fatalf("the losing replica must report incomplete, got %v", err)
	}

	store.failArchives = 1
	got, err := svc.EnsurePersonalOrganization(ctx, secondIntent, 42, 0)
	if !errors.Is(err, ErrPersonalOrgIncomplete) {
		t.Fatalf("a failed archive must hold the intent as incomplete, got org=%v err=%v", got, err)
	}
	for id, o := range base.orgs {
		if id != winner.ID && o.ArchivedAt != nil {
			t.Fatal("the fake archived the loser despite failing the write")
		}
	}

	got, err = svc.EnsurePersonalOrganization(ctx, secondIntent, 42, 0)
	if err != nil || got.ID != winner.ID {
		t.Fatalf("the following cycle = %v, %v; want the winner", got, err)
	}
	for id, o := range base.orgs {
		if id != winner.ID && o.ArchivedAt == nil {
			t.Error("the losing row is still live after the retry that could archive it")
		}
	}
}

func TestAUserWhoJoinedAnOrganizationMeanwhileGetsPersonalOrg(t *testing.T) {
	svc, store, _ := newTestService()
	store.orgs[500] = &Organization{ID: 500, PublicID: "org_00000000000001f4", Name: "Acme", Slug: "acme"}
	store.members["500:42"] = &Member{ID: 1, OrganizationID: 500, UserID: 42, Role: RoleMember}

	got, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0)
	if err != nil || got == nil || !got.IsPersonal {
		t.Fatalf("a user who belongs to %q must receive a personal org, got %+v", "acme", got)
	}
	if len(store.orgs) != 2 {
		t.Fatalf("store holds %d orgs, want shared and personal organizations", len(store.orgs))
	}
	store.orgs[500].ArchivedAt = ptrTime(time.Now())
	if _, err := svc.EnsurePersonalOrganization(context.Background(), testIntentID, 42, 0); err != nil {
		t.Fatalf("an archived organization must not block the personal org: %v", err)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
