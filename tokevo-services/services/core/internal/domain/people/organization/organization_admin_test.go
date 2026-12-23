package organization

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tokevo/contract/utils/platformerrors"
)

type fakeStore struct {
	unverifiedDomains map[string]bool
	orgs              map[uint]*Organization
	userByEmail       map[string]uint
	members           map[string]*Member
	usersByDomain     []UserEmail
	nextID            uint
	slugLookupErr     error
	memberUpsertErr   error
	locks             int
	afterLock         func()
	afterSetArchived  func()
	getByIDErr        error
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		orgs:        map[uint]*Organization{},
		userByEmail: map[string]uint{},
		members:     map[string]*Member{},
		nextID:      100,
	}
}

func mkey(orgID, userID uint) string { return fmt.Sprintf("%d:%d", orgID, userID) }

func (f *fakeStore) GetDefaultOrganization(context.Context) (*Organization, error) {
	for _, o := range f.orgs {
		if o.IsDefault {
			return o, nil
		}
	}
	return nil, platformerrors.NewError(context.Background(),
		platformerrors.LayerRepository, platformerrors.ErrorTypeNotFound,
		"default organization not found", nil, "a8be8a41-62c1-49e8-a9b4-e2ab65684815")
}
func (f *fakeStore) ListOrganizations(_ context.Context, includeArchived bool) ([]Organization, error) {
	var out []Organization
	for _, o := range f.orgs {
		if includeArchived || o.ArchivedAt == nil {
			out = append(out, *o)
		}
	}
	return out, nil
}

func (f *fakeStore) ListOrganizationsByEmailDomain(_ context.Context, domain string) ([]Organization, error) {
	var organizations []Organization
	for _, org := range f.orgs {
		if !org.IsArchived() && !IsPersonalOrg(org) && emailDomainAllowed("test@"+domain, org.AllowedEmailDomains) {
			organizations = append(organizations, *org)
		}
	}
	return organizations, nil
}
func (f *fakeStore) GetOrganizationByID(_ context.Context, id uint) (*Organization, error) {
	if err := f.getByIDErr; err != nil {
		f.getByIDErr = nil
		return nil, err
	}
	return f.orgs[id], nil
}
func (f *fakeStore) GetOrganizationByPublicID(_ context.Context, publicID string) (*Organization, error) {
	for _, o := range f.orgs {
		if o != nil && o.PublicID == publicID {
			return o, nil
		}
	}
	return nil, nil
}
func (f *fakeStore) GetOrganizationBySlug(_ context.Context, slug string) (*Organization, error) {
	if f.slugLookupErr != nil {
		return nil, f.slugLookupErr
	}
	for _, o := range f.orgs {
		if o != nil && o.Slug == slug {
			return o, nil
		}
	}
	return nil, nil
}

func (f *fakeStore) CreateOrganization(_ context.Context, o *Organization) error {
	for _, existing := range f.orgs {
		if existing != nil && existing.Slug == o.Slug {
			return errDuplicateSlug
		}
	}
	o.ID = f.nextID
	f.nextID++
	cp := *o
	f.orgs[o.ID] = &cp
	return nil
}

var errDuplicateSlug = errors.New("duplicate key value violates unique constraint \"organizations_slug_key\"")

func (f *fakeStore) UpdateOrganizationName(_ context.Context, id uint, name string) error {
	if o := f.orgs[id]; o != nil {
		o.Name = name
	}
	return nil
}
func (f *fakeStore) SetOrganizationArchived(_ context.Context, id uint, archived bool) error {
	o := f.orgs[id]
	if o == nil {
		return nil
	}
	if archived {
		t := time.Now()
		o.ArchivedAt = &t
	} else {
		o.ArchivedAt = nil
	}
	if f.afterSetArchived != nil {
		hook := f.afterSetArchived
		f.afterSetArchived = nil
		hook()
	}
	return nil
}
func (f *fakeStore) GetUserIDByEmail(_ context.Context, email string) (uint, bool, error) {
	id, ok := f.userByEmail[strings.ToLower(email)]
	return id, ok, nil
}

func (f *fakeStore) ListAutoJoinDomains(_ context.Context, orgID uint) ([]string, error) {
	if o := f.orgs[orgID]; o != nil {
		return o.AllowedEmailDomains, nil
	}
	return nil, nil
}
func (f *fakeStore) SetAutoJoinDomains(_ context.Context, orgID uint, domains []string) ([]string, error) {
	var bad []string
	for _, d := range domains {
		if f.unverifiedDomains[d] {
			bad = append(bad, d)
		}
	}
	if len(bad) > 0 {
		return bad, nil
	}
	if o := f.orgs[orgID]; o != nil {
		o.AllowedEmailDomains = domains
	}
	return nil, nil
}
func (f *fakeStore) SetOrganizationInternalModel(_ context.Context, orgID uint, model string) error {
	if o := f.orgs[orgID]; o != nil {
		o.InternalModel = model
	}
	return nil
}
func (f *fakeStore) SetOrganizationOwner(_ context.Context, orgID, ownerUserID uint) error {
	if o := f.orgs[orgID]; o != nil {
		id := ownerUserID
		o.OwnerID = &id
	}
	return nil
}
func (f *fakeStore) MergeOrganizationFeatures(ctx context.Context, orgID uint, partial map[string]bool) error {
	if o := f.orgs[orgID]; o != nil {
		merged, err := MergeFeatures(ctx, o.EnabledFeatures, partial)
		if err != nil {
			return err
		}
		o.EnabledFeatures = merged
	}
	return nil
}
func (f *fakeStore) GetMembership(_ context.Context, orgID, userID uint) (*Member, error) {
	return f.members[mkey(orgID, userID)], nil
}
func (f *fakeStore) ListOrganizationsForUser(_ context.Context, userID uint) ([]OrganizationMembershipView, error) {
	var out []OrganizationMembershipView
	for _, m := range f.members {
		if m.UserID != userID {
			continue
		}
		if o := f.orgs[m.OrganizationID]; o != nil && o.ArchivedAt == nil {
			out = append(out, OrganizationMembershipView{Organization: *o, Role: m.Role})
		}
	}
	return out, nil
}
func (f *fakeStore) ListOrganizationMembers(_ context.Context, orgID uint) ([]Member, error) {
	var out []Member
	for _, m := range f.members {
		if m.OrganizationID == orgID {
			out = append(out, *m)
		}
	}
	return out, nil
}
func (f *fakeStore) UpsertOrganizationMember(_ context.Context, m *Member) error {
	if f.memberUpsertErr != nil {
		return f.memberUpsertErr
	}
	cp := *m
	cp.ID = 1
	if prev := f.members[mkey(m.OrganizationID, m.UserID)]; prev != nil {
		cp.DisabledAt, cp.DisabledBy = prev.DisabledAt, prev.DisabledBy
	}
	f.members[mkey(m.OrganizationID, m.UserID)] = &cp
	return nil
}

func (f *fakeStore) EnrollOrganizationMember(ctx context.Context, member *Member, email string, publish func(context.Context) error) (bool, error) {
	org := f.orgs[member.OrganizationID]
	if org == nil || org.IsArchived() || org.IsPersonal || !emailDomainAllowed(email, org.AllowedEmailDomains) {
		return false, nil
	}
	if f.members[mkey(member.OrganizationID, member.UserID)] != nil {
		return false, nil
	}
	if err := publish(ctx); err != nil {
		return false, err
	}
	return true, f.UpsertOrganizationMember(ctx, member)
}
func (f *fakeStore) RemoveOrganizationMember(_ context.Context, orgID, userID uint) error {
	delete(f.members, mkey(orgID, userID))
	return nil
}
func (f *fakeStore) ListUsersByEmailDomains(context.Context, []string) ([]UserEmail, error) {
	return f.usersByDomain, nil
}

type fakeSync struct {
	orgs     int
	members  int
	removals int
	roles    []string
	disabled []bool
	failNext error
	roleErr  error
}

func (f *fakeSync) SyncOrganization(context.Context, *Organization) error { f.orgs++; return nil }

func (f *fakeSync) MirrorOrgRole(_ context.Context, _ uint, _ uint, role string) error {
	if f.roleErr != nil {
		return f.roleErr
	}
	f.members++
	f.roles = append(f.roles, role)
	return nil
}

func (f *fakeSync) MirrorOrgRoleRemoval(context.Context, uint, uint) error {
	f.removals++
	return nil
}

func emailDomainAllowed(email string, domains []string) bool {
	if email == "" || len(domains) == 0 {
		return false
	}
	email = strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 || strings.Count(email, "@") != 1 {
		return false
	}
	userDomain := email[at+1:]
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d != "" && d == userDomain {
			return true
		}
	}
	return false
}

func newTestService() (*Service, *fakeStore, *fakeSync) {
	store := newFakeStore()
	sync := &fakeSync{}
	svc := NewService(store)
	svc.SetOrgSync(sync)
	svc.SetRBACMirror(sync)
	return svc, store, sync
}

func TestCreateOrganization(t *testing.T) {
	svc, store, sync := newTestService()
	org, err := svc.CreateOrganization(context.Background(), "Harbor University", "", "")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	if !strings.HasPrefix(org.PublicID, PublicIDPrefix) {
		t.Fatalf("public id = %q, want %s prefix", org.PublicID, PublicIDPrefix)
	}
	if !strings.HasPrefix(org.Slug, "harbor-university-") {
		t.Fatalf("slug = %q, want harbor-university- prefix", org.Slug)
	}
	if store.orgs[org.ID] == nil {
		t.Fatal("org not persisted")
	}
	if sync.orgs != 1 {
		t.Fatalf("auth sync called %d times, want 1", sync.orgs)
	}
}

func TestCreateOrganization_RequiresName(t *testing.T) {
	svc, _, _ := newTestService()
	if _, err := svc.CreateOrganization(context.Background(), "   ", "", ""); err == nil {
		t.Fatal("expected error for blank name")
	}
}

func TestArchiveDefaultOrgRejected(t *testing.T) {
	svc, store, _ := newTestService()
	store.orgs[1] = &Organization{ID: 1, Name: "Tokevo", IsDefault: true}
	if _, err := svc.ArchiveOrganization(context.Background(), 1); err == nil {
		t.Fatal("expected the default org to be unarchivable")
	}
	if store.orgs[1].ArchivedAt != nil {
		t.Fatal("default org must not be archived")
	}
}

func TestArchiveAndUnarchive(t *testing.T) {
	svc, store, sync := newTestService()
	store.orgs[7] = &Organization{ID: 7, Name: "Harbor"}
	if _, err := svc.ArchiveOrganization(context.Background(), 7); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if store.orgs[7].ArchivedAt == nil {
		t.Fatal("org should be archived")
	}
	if _, err := svc.UnarchiveOrganization(context.Background(), 7); err != nil {
		t.Fatalf("unarchive: %v", err)
	}
	if store.orgs[7].ArchivedAt != nil {
		t.Fatal("org should be unarchived")
	}
	if sync.orgs != 2 {
		t.Fatalf("auth sync called %d times, want 2 (archive+unarchive)", sync.orgs)
	}
}

func TestAddOrganizationAdmin(t *testing.T) {
	svc, store, sync := newTestService()
	store.orgs[7] = &Organization{ID: 7, Name: "Harbor"}

	if _, err := svc.AddOrganizationAdmin(context.Background(), 7, "ghost@example.com", 0); err == nil {
		t.Fatal("expected not-found error for unknown email")
	}

	store.userByEmail["alex@example.com"] = 42
	member, err := svc.AddOrganizationAdmin(context.Background(), 7, "Alex@Example.com", 0)
	if err != nil {
		t.Fatalf("AddOrganizationAdmin: %v", err)
	}
	if member.UserID != 42 || member.Role != RoleAdmin || member.OrganizationID != 7 {
		t.Fatalf("member = %+v, want user 42 admin@org 7", member)
	}
	if sync.members != 1 {
		t.Fatalf("membership sync called %d times, want 1", sync.members)
	}
	if sync.roles[0] != "owner" {
		t.Fatalf("first admin RBAC role = %q, want owner", sync.roles[0])
	}

	store.userByEmail["bach@example.com"] = 43
	if _, err := svc.AddOrganizationAdmin(context.Background(), 7, "bach@example.com", 0); err != nil {
		t.Fatalf("AddOrganizationAdmin (second): %v", err)
	}
	if sync.roles[1] != "admin" {
		t.Fatalf("second admin RBAC role = %q, want admin", sync.roles[1])
	}
}

func TestCreateOrganizationForUser(t *testing.T) {
	svc, store, sync := newTestService()

	org, err := svc.CreateOrganizationForUser(context.Background(), "Acme Corp", "", 42)
	if err != nil {
		t.Fatalf("CreateOrganizationForUser: %v", err)
	}
	if store.orgs[org.ID] == nil {
		t.Fatal("org not persisted")
	}
	member := store.members[mkey(org.ID, 42)]
	if member == nil {
		t.Fatal("creator was not added as a member")
	}
	if len(sync.roles) == 0 || sync.roles[len(sync.roles)-1] != "owner" {
		t.Fatalf("creator RBAC role = %v, want the last mirrored role to be owner", sync.roles)
	}
}

type wakingSync struct {
	OrgSync
	onWake func()
}

func (w wakingSync) RequestDispatch() { w.onWake() }

func TestCreateOrganizationForUserDeliversAtOnce(t *testing.T) {
	svc, _, sync := newTestService()
	woken := 0
	svc.SetOrgSync(wakingSync{OrgSync: sync, onWake: func() {
		woken++
		if len(sync.roles) == 0 {
			t.Error("delivery requested before the owner fact was recorded")
		}
	}})
	if _, err := svc.CreateOrganizationForUser(context.Background(), "Acme Corp", "", 42); err != nil {
		t.Fatalf("CreateOrganizationForUser: %v", err)
	}
	if woken != 1 {
		t.Fatalf("deliveries requested = %d, want 1", woken)
	}
}

func TestCreateOrganizationForUser_RequiresUserID(t *testing.T) {
	svc, _, _ := newTestService()
	if _, err := svc.CreateOrganizationForUser(context.Background(), "Acme Corp", "", 0); err == nil {
		t.Fatal("expected error for missing user id")
	}
}

func TestListOrganizationsForUser(t *testing.T) {
	svc, _, _ := newTestService()

	acme, err := svc.CreateOrganizationForUser(context.Background(), "Acme Corp", "", 42)
	if err != nil {
		t.Fatalf("CreateOrganizationForUser(Acme): %v", err)
	}
	if _, err := svc.CreateOrganizationForUser(context.Background(), "Widgets Inc", "", 99); err != nil {
		t.Fatalf("CreateOrganizationForUser(Widgets): %v", err)
	}
	beta, err := svc.CreateOrganizationForUser(context.Background(), "Beta Org", "", 42)
	if err != nil {
		t.Fatalf("CreateOrganizationForUser(Beta): %v", err)
	}
	if _, err := svc.ArchiveOrganization(context.Background(), beta.ID); err != nil {
		t.Fatalf("ArchiveOrganization(Beta): %v", err)
	}

	orgs, err := svc.ListOrganizationsForUser(context.Background(), 42)
	if err != nil {
		t.Fatalf("ListOrganizationsForUser: %v", err)
	}
	if len(orgs) != 1 || orgs[0].Organization.ID != acme.ID {
		t.Fatalf("orgs = %+v, want only the non-archived Acme org", orgs)
	}
	if orgs[0].Role != RoleAdmin {
		t.Fatalf("role = %q, want admin (owner is RBAC-only, not a membership-row value)", orgs[0].Role)
	}
}

func TestListOrganizationsForUser_RequiresUserID(t *testing.T) {
	svc, _, _ := newTestService()
	if _, err := svc.ListOrganizationsForUser(context.Background(), 0); err == nil {
		t.Fatal("expected error for missing user id")
	}
}

func TestArchiveMissingOrg(t *testing.T) {
	svc, _, _ := newTestService()
	if _, err := svc.ArchiveOrganization(context.Background(), 999); err == nil {
		t.Fatal("expected not-found for missing org")
	}
}

func TestMemberManagementForOrg(t *testing.T) {
	svc, store, _ := newTestService()
	store.orgs[1] = &Organization{ID: 1, Name: "Default", IsDefault: true}
	store.orgs[7] = &Organization{ID: 7, Name: "Org7"}

	if _, err := svc.UpsertMemberForOrgID(context.Background(), 7, 42, RoleMember); err != nil {
		t.Fatalf("UpsertMemberForOrgID(7): %v", err)
	}
	if _, err := svc.UpsertMemberForOrgID(context.Background(), 0, 99, RoleAdmin); err != nil {
		t.Fatalf("UpsertMemberForOrgID(0 -> default): %v", err)
	}

	org7, err := svc.ListMembersForOrg(context.Background(), 7)
	if err != nil {
		t.Fatalf("ListMembersForOrg(7): %v", err)
	}
	if len(org7) != 1 || org7[0].UserID != 42 {
		t.Fatalf("org 7 members = %+v, want exactly user 42", org7)
	}

	def, err := svc.ListMembersForOrg(context.Background(), 0)
	if err != nil {
		t.Fatalf("ListMembersForOrg(0 -> default): %v", err)
	}
	if len(def) != 1 || def[0].UserID != 99 {
		t.Fatalf("default-org members = %+v, want exactly user 99", def)
	}

	if err := svc.RemoveMemberForOrg(context.Background(), 7, 42); err != nil {
		t.Fatalf("RemoveMemberForOrg(7,42): %v", err)
	}
	if after, _ := svc.ListMembersForOrg(context.Background(), 7); len(after) != 0 {
		t.Fatalf("org 7 after remove = %+v, want empty", after)
	}
	if after, _ := svc.ListMembersForOrg(context.Background(), 0); len(after) != 1 {
		t.Fatalf("default-org members after org-7 remove = %+v, want user 99 intact", after)
	}
}

func TestAllowedEmailDomainsForOrg(t *testing.T) {
	svc, store, _ := newTestService()
	store.orgs[1] = &Organization{ID: 1, Name: "Default", IsDefault: true, AllowedEmailDomains: []string{"default.com"}}
	store.orgs[7] = &Organization{ID: 7, Name: "Org7", AllowedEmailDomains: []string{"org7.com"}}

	if d, err := svc.GetAllowedEmailDomainsForOrg(context.Background(), 7); err != nil || len(d) != 1 || d[0] != "org7.com" {
		t.Fatalf("org7 domains = %v (err %v), want [org7.com]", d, err)
	}
	if d, err := svc.GetAllowedEmailDomainsForOrg(context.Background(), 0); err != nil || len(d) != 1 || d[0] != "default.com" {
		t.Fatalf("default domains = %v (err %v), want [default.com]", d, err)
	}

	got, err := svc.UpdateAllowedEmailDomainsForOrg(context.Background(), 7, []string{" Foo.COM ", "foo.com", "bar.io", ""})
	if err != nil {
		t.Fatalf("update domains: %v", err)
	}
	if len(got) != 2 || got[0] != "foo.com" || got[1] != "bar.io" {
		t.Fatalf("normalized = %v, want [foo.com bar.io]", got)
	}

	if d, _ := svc.GetAllowedEmailDomainsForOrg(context.Background(), 7); len(d) != 2 {
		t.Fatalf("auto-join domains after update = %v", d)
	}

	store.unverifiedDomains = map[string]bool{"squatted.com": true}
	if _, err := svc.UpdateAllowedEmailDomainsForOrg(context.Background(), 7, []string{"foo.com", "squatted.com"}); err == nil || !strings.Contains(err.Error(), "squatted.com") {
		t.Fatalf("unverified domain accepted: %v", err)
	}
	if d, _ := svc.GetAllowedEmailDomainsForOrg(context.Background(), 7); len(d) != 2 {
		t.Fatalf("refused update changed domains: %v", d)
	}

	if _, err := svc.UpdateAllowedEmailDomainsForOrg(context.Background(), 7, []string{"a@b.com"}); err == nil {
		t.Fatal("expected error for domain containing '@'")
	}
	if _, err := svc.UpdateAllowedEmailDomainsForOrg(context.Background(), 7, []string{"a b.com"}); err == nil {
		t.Fatal("expected error for domain containing a space")
	}
}

func TestBackfillMembersForOrg(t *testing.T) {
	svc, store, _ := newTestService()
	store.orgs[1] = &Organization{ID: 1, Name: "Default", IsDefault: true}
	store.orgs[7] = &Organization{ID: 7, Name: "Org7", AllowedEmailDomains: []string{"org7.com"}}

	if n, err := svc.BackfillMembersForOrg(context.Background(), 0); err != nil || n != 0 {
		t.Fatalf("backfill default = %d, %v; want 0, nil", n, err)
	}

	store.usersByDomain = []UserEmail{{UserID: 11, Email: "a@org7.com"}, {UserID: 12, Email: "b@org7.com"}}
	n, err := svc.BackfillMembersForOrg(context.Background(), 7)
	if err != nil {
		t.Fatalf("backfill org7: %v", err)
	}
	if n != 2 {
		t.Fatalf("backfill created %d, want 2", n)
	}
	if members, _ := svc.ListMembersForOrg(context.Background(), 7); len(members) != 2 {
		t.Fatalf("org7 has %d members after backfill, want 2", len(members))
	}
	if n2, _ := svc.BackfillMembersForOrg(context.Background(), 7); n2 != 0 {
		t.Fatalf("second backfill created %d, want 0 (idempotent)", n2)
	}
}

func TestBackfillLeavesNoRowAuthWasNotToldAbout(t *testing.T) {
	svc, store, sync := newTestService()
	store.orgs[7] = &Organization{ID: 7, Name: "Org7", AllowedEmailDomains: []string{"org7.com"}}
	store.usersByDomain = []UserEmail{{UserID: 11, Email: "a@org7.com"}}
	sync.roleErr = errors.New("outbox insert failed")

	if n, err := svc.BackfillMembersForOrg(context.Background(), 7); err == nil || n != 0 {
		t.Fatalf("backfill = %d, %v; want 0 and the enqueue error", n, err)
	}
	if store.members[mkey(7, 11)] != nil {
		t.Fatal("the row survived although auth was never told")
	}
	sync.roleErr = nil
	if n, err := svc.BackfillMembersForOrg(context.Background(), 7); err != nil || n != 1 {
		t.Fatalf("retry = %d, %v; want 1, nil", n, err)
	}
}

func TestUpsertMemberRestoresTheExistingMembershipWhenTheMirrorFails(t *testing.T) {
	svc, store, sync := newTestService()
	store.orgs[7] = &Organization{ID: 7, Name: "Org7"}
	store.members[mkey(7, 11)] = &Member{OrganizationID: 7, UserID: 11, Role: RoleBillingAdmin}
	sync.roleErr = errors.New("outbox insert failed")

	if _, err := svc.UpsertMemberForOrgID(context.Background(), 7, 11, RoleMember); err == nil {
		t.Fatal("the enqueue failure must surface")
	}
	m := store.members[mkey(7, 11)]
	if m == nil || m.Role != RoleBillingAdmin {
		t.Fatalf("membership after rollback = %+v, want the billing_admin row it was", m)
	}
}

type fakeTransferrer struct {
	calls []struct{ orgID, from, to, grantedBy uint }
	err   error
}

func (f *fakeTransferrer) TransferOrgOwnership(_ context.Context, orgID, fromUserID, toUserID, grantedBy uint) error {
	if f.err != nil {
		return f.err
	}
	f.calls = append(f.calls, struct{ orgID, from, to, grantedBy uint }{orgID, fromUserID, toUserID, grantedBy})
	return nil
}

func TestCreateOrganizationWithOwnerEmailRecordsOwner(t *testing.T) {
	svc, store, sync := newTestService()
	store.userByEmail["founder@example.com"] = 77

	org, err := svc.CreateOrganization(context.Background(), "Owned Org", "", "founder@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	if org.OwnerID == nil || *org.OwnerID != 77 {
		t.Fatalf("owner id = %#v, want 77", org.OwnerID)
	}
	if stored := store.orgs[org.ID]; stored == nil || stored.OwnerID == nil || *stored.OwnerID != 77 {
		t.Fatalf("owner not persisted: %#v", stored)
	}
	if len(sync.roles) != 1 || sync.roles[0] != "owner" {
		t.Fatalf("mirrored roles = %#v, want [owner]", sync.roles)
	}
}

func TestCreateOrganizationWithUnknownOwnerArchivesTheOrg(t *testing.T) {
	svc, store, _ := newTestService()

	if _, err := svc.CreateOrganization(context.Background(), "Doomed Org", "", "ghost@example.com"); err == nil {
		t.Fatal("expected a not-found error for an unknown owner email")
	}
	for _, o := range store.orgs {
		if o.ArchivedAt == nil {
			t.Fatalf("org %q was left live with no owner", o.Name)
		}
	}
}

func TestCreateOrganizationForUserRecordsOwner(t *testing.T) {
	svc, store, _ := newTestService()

	org, err := svc.CreateOrganizationForUser(context.Background(), "Self Serve", "", 42)
	if err != nil {
		t.Fatalf("CreateOrganizationForUser: %v", err)
	}
	if org.OwnerID == nil || *org.OwnerID != 42 {
		t.Fatalf("owner id = %#v, want 42", org.OwnerID)
	}
	if stored := store.orgs[org.ID]; stored.OwnerID == nil || *stored.OwnerID != 42 {
		t.Fatalf("owner not persisted: %#v", stored.OwnerID)
	}
}

func TestAddOrganizationAdminRecordsFirstOwner(t *testing.T) {
	svc, store, _ := newTestService()
	org, err := svc.CreateOrganization(context.Background(), "Empty Org", "", "")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	store.userByEmail["first@example.com"] = 11
	store.userByEmail["second@example.com"] = 12

	if _, err := svc.AddOrganizationAdmin(context.Background(), org.ID, "first@example.com", 0); err != nil {
		t.Fatalf("AddOrganizationAdmin: %v", err)
	}
	if got := store.orgs[org.ID].OwnerID; got == nil || *got != 11 {
		t.Fatalf("owner id after first admin = %#v, want 11", got)
	}
	if _, err := svc.AddOrganizationAdmin(context.Background(), org.ID, "second@example.com", 0); err != nil {
		t.Fatalf("AddOrganizationAdmin (second): %v", err)
	}
	if got := store.orgs[org.ID].OwnerID; got == nil || *got != 11 {
		t.Fatalf("owner id after second admin = %#v, want it to stay 11", got)
	}
}

func TestSetOrganizationOwnerTransfersThroughAuth(t *testing.T) {
	svc, store, _ := newTestService()
	transfers := &fakeTransferrer{}
	svc.SetOwnershipTransferrer(transfers)
	store.userByEmail["old@example.com"] = 1
	store.userByEmail["new@example.com"] = 2

	org, err := svc.CreateOrganization(context.Background(), "Handover", "", "old@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}

	member, err := svc.SetOrganizationOwner(context.Background(), org.ID, "new@example.com", 7)
	if err != nil {
		t.Fatalf("SetOrganizationOwner: %v", err)
	}
	if member.UserID != 2 {
		t.Fatalf("returned member = %d, want the new owner (2)", member.UserID)
	}
	if got := store.orgs[org.ID].OwnerID; got == nil || *got != 2 {
		t.Fatalf("owner id = %#v, want 2", got)
	}
	if len(transfers.calls) != 1 {
		t.Fatalf("transfer calls = %#v, want exactly one", transfers.calls)
	}
	if c := transfers.calls[0]; c.orgID != org.ID || c.from != 1 || c.to != 2 {
		t.Fatalf("transfer = %#v, want org %d from 1 to 2", c, org.ID)
	}
}

func TestSetOrganizationOwnerRefusesADisabledMember(t *testing.T) {
	svc, store, _ := newTestService()
	transfers := &fakeTransferrer{}
	svc.SetOwnershipTransferrer(transfers)
	store.userByEmail["old@example.com"] = 1
	store.userByEmail["new@example.com"] = 2
	ctx := context.Background()
	org, err := svc.CreateOrganization(ctx, "Handover", "", "old@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	now := time.Now()
	store.members[mkey(org.ID, 2)] = &Member{OrganizationID: org.ID, UserID: 2, Role: RoleMember, DisabledAt: &now}

	_, err = svc.SetOrganizationOwner(ctx, org.ID, "new@example.com", 7)
	if err == nil || !platformerrors.IsErrorType(err, platformerrors.ErrorTypeConflict) {
		t.Fatalf("transfer to a disabled member: err = %v, want a conflict", err)
	}
	if len(transfers.calls) != 0 {
		t.Fatalf("a refused transfer reached auth: %#v", transfers.calls)
	}
	if got := store.orgs[org.ID].OwnerID; got == nil || *got != 1 {
		t.Fatalf("owner id = %#v, want the incumbent (1)", got)
	}
	if m := store.members[mkey(org.ID, 2)]; m.Role != RoleMember || m.DisabledAt == nil {
		t.Fatalf("refused transfer changed the roster row: %+v", m)
	}

	store.members[mkey(org.ID, 2)].DisabledAt = nil
	if _, err := svc.SetOrganizationOwner(ctx, org.ID, "new@example.com", 7); err != nil {
		t.Fatalf("transfer to the re-enabled member: %v", err)
	}
	if got := store.orgs[org.ID].OwnerID; got == nil || *got != 2 || len(transfers.calls) != 1 {
		t.Fatalf("owner id = %#v, transfers = %#v; want 2 via one transfer", got, transfers.calls)
	}
}

func TestSetOrganizationOwnerDoesNotPreGrantOwnerBeforeTransfer(t *testing.T) {
	svc, store, sync := newTestService()
	transfers := &fakeTransferrer{}
	svc.SetOwnershipTransferrer(transfers)
	store.userByEmail["old@example.com"] = 1
	store.userByEmail["new@example.com"] = 2

	org, err := svc.CreateOrganization(context.Background(), "Handover", "", "old@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	rolesBefore := len(sync.roles)

	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "new@example.com", 7); err != nil {
		t.Fatalf("SetOrganizationOwner: %v", err)
	}

	if got := sync.roles[rolesBefore:]; len(got) != 0 {
		t.Fatalf("the hand-over must mirror no role (auth's transfer owns the RBAC half), got %#v", got)
	}
	if len(transfers.calls) != 1 {
		t.Fatalf("the hand-over must go through the atomic transfer, got %#v", transfers.calls)
	}
}

func TestSetOrganizationOwnerLeavesNoSplitStateOnTransferFailure(t *testing.T) {
	svc, store, sync := newTestService()
	svc.SetOwnershipTransferrer(&fakeTransferrer{err: errors.New("auth refused: from_user is not the current owner")})
	store.userByEmail["old@example.com"] = 1
	store.userByEmail["new@example.com"] = 2

	org, err := svc.CreateOrganization(context.Background(), "Stuck", "", "old@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	rolesBefore := len(sync.roles)

	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "new@example.com", 7); err == nil {
		t.Fatal("expected the transfer failure to surface")
	}
	if got := store.orgs[org.ID].OwnerID; got == nil || *got != 1 {
		t.Fatalf("owner id = %#v, want it to stay with the incumbent (1)", got)
	}
	if got := sync.roles[rolesBefore:]; len(got) != 0 {
		t.Fatalf("a failed hand-over must have mirrored nothing, got %#v", got)
	}
	if _, ok := store.members[mkey(org.ID, 2)]; ok {
		t.Fatal("the roster row must be rolled back when the transfer fails")
	}
}

func TestSetOrganizationOwnerOnOrphanedOrgIssuesNoTransfer(t *testing.T) {
	svc, store, _ := newTestService()
	transfers := &fakeTransferrer{}
	svc.SetOwnershipTransferrer(transfers)
	store.userByEmail["rescuer@example.com"] = 9

	org, err := svc.CreateOrganization(context.Background(), "Orphan", "", "")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "rescuer@example.com", 7); err != nil {
		t.Fatalf("SetOrganizationOwner: %v", err)
	}
	if got := store.orgs[org.ID].OwnerID; got == nil || *got != 9 {
		t.Fatalf("owner id = %#v, want 9", got)
	}
	if len(transfers.calls) != 0 {
		t.Fatalf("expected no transfer for an org with no incumbent, got %#v", transfers.calls)
	}
}

func TestSetOrganizationOwnerKeepsAnExistingRoleWhenAuthRefuses(t *testing.T) {
	svc, store, _ := newTestService()
	svc.SetOwnershipTransferrer(&fakeTransferrer{err: errors.New("auth returned 409: {\"code\":\"member_disabled\"}")})
	store.userByEmail["old@example.com"] = 1
	store.userByEmail["new@example.com"] = 2
	org, err := svc.CreateOrganization(context.Background(), "Pending", "", "old@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	store.members[mkey(org.ID, 2)] = &Member{OrganizationID: org.ID, UserID: 2, Role: RoleMember, PublicID: "om_pending"}

	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "new@example.com", 7); err == nil {
		t.Fatal("expected auth's refusal to surface")
	}
	m := store.members[mkey(org.ID, 2)]
	if m == nil || m.Role != RoleMember {
		t.Fatalf("roster row after the refused transfer = %+v, want role %q kept", m, RoleMember)
	}
	if got := store.orgs[org.ID].OwnerID; got == nil || *got != 1 {
		t.Fatalf("owner id = %#v, want the incumbent (1)", got)
	}

	svc.SetOwnershipTransferrer(&fakeTransferrer{})
	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "new@example.com", 7); err != nil {
		t.Fatalf("SetOrganizationOwner: %v", err)
	}
	if m := store.members[mkey(org.ID, 2)]; m == nil || m.Role != RoleAdmin {
		t.Fatalf("roster row after the accepted transfer = %+v, want admin", m)
	}
	if got := store.orgs[org.ID].OwnerID; got == nil || *got != 2 {
		t.Fatalf("owner id = %#v, want 2", got)
	}
}

func TestIsOrgMemberTreatsADisabledMembershipAsAbsent(t *testing.T) {
	svc, store, _ := newTestService()
	store.userByEmail["old@example.com"] = 1
	org, err := svc.CreateOrganization(context.Background(), "Teams", "", "old@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	now := time.Now()
	store.members[mkey(org.ID, 2)] = &Member{OrganizationID: org.ID, UserID: 2, Role: RoleMember}
	if in, err := svc.IsOrgMember(context.Background(), org.ID, 2); err != nil || !in {
		t.Fatalf("enabled member: in=%v err=%v", in, err)
	}
	store.members[mkey(org.ID, 2)].DisabledAt = &now
	if in, err := svc.IsOrgMember(context.Background(), org.ID, 2); err != nil || in {
		t.Fatalf("disabled member: in=%v err=%v, want false", in, err)
	}
	if in, err := svc.IsOrgMember(context.Background(), org.ID, 3); err != nil || in {
		t.Fatalf("non-member: in=%v err=%v, want false", in, err)
	}
}

func TestSetOrganizationOwnerKeepsOwnerIDOnTransferFailure(t *testing.T) {
	svc, store, _ := newTestService()
	svc.SetOwnershipTransferrer(&fakeTransferrer{err: errors.New("auth refused: owner_floor")})
	store.userByEmail["old@example.com"] = 1
	store.userByEmail["new@example.com"] = 2

	org, err := svc.CreateOrganization(context.Background(), "Stuck", "", "old@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "new@example.com", 7); err == nil {
		t.Fatal("expected the transfer failure to surface")
	}
	if got := store.orgs[org.ID].OwnerID; got == nil || *got != 1 {
		t.Fatalf("owner id = %#v, want it to stay with the incumbent (1)", got)
	}
}

func TestSetOrganizationOwnerRejectsUnknownEmail(t *testing.T) {
	svc, _, _ := newTestService()
	org, err := svc.CreateOrganization(context.Background(), "Org", "", "")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "nobody@example.com", 7); err == nil {
		t.Fatal("expected a not-found error for an unknown email")
	}
}

func TestSetOrganizationOwnerAttributesTheActingOperator(t *testing.T) {
	svc, store, _ := newTestService()
	transfers := &fakeTransferrer{}
	svc.SetOwnershipTransferrer(transfers)
	store.userByEmail["old@example.com"] = 1
	store.userByEmail["new@example.com"] = 2

	org, err := svc.CreateOrganization(context.Background(), "Handover", "", "old@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	const actingOperator = uint(1234)
	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "new@example.com", actingOperator); err != nil {
		t.Fatalf("SetOrganizationOwner: %v", err)
	}
	if len(transfers.calls) != 1 {
		t.Fatalf("expected one transfer, got %#v", transfers.calls)
	}
	if got := transfers.calls[0].grantedBy; got != actingOperator {
		t.Fatalf("granted_by = %d, want the acting operator %d (not the new owner)", got, actingOperator)
	}
}

func TestUpsertMemberForOrgIDRefusesToChangeTheOwnersRole(t *testing.T) {
	svc, store, _ := newTestService()
	store.userByEmail["owner@example.com"] = 5

	org, err := svc.CreateOrganization(context.Background(), "Owned", "", "owner@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	if _, err := svc.UpsertMemberForOrgID(context.Background(), org.ID, 5, RoleMember); err == nil {
		t.Fatal("expected the owner's role change to be refused")
	}
	if _, err := svc.UpsertMemberForOrgID(context.Background(), org.ID, 6, RoleMember); err != nil {
		t.Fatalf("a non-owner member must stay editable: %v", err)
	}
}

func TestRemoveMemberForOrgRefusesToRemoveTheOwner(t *testing.T) {
	svc, store, _ := newTestService()
	store.userByEmail["owner@example.com"] = 5

	org, err := svc.CreateOrganization(context.Background(), "Owned", "", "owner@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	if err := svc.RemoveMemberForOrg(context.Background(), org.ID, 5); err == nil {
		t.Fatal("expected the owner's removal to be refused")
	}
}

type failingOwnerWriteStore struct {
	*fakeStore
	failOwnerWrites int
}

func (f *failingOwnerWriteStore) SetOrganizationOwner(ctx context.Context, orgID, ownerUserID uint) error {
	if f.failOwnerWrites > 0 {
		f.failOwnerWrites--
		return errors.New("transient write failure")
	}
	return f.fakeStore.SetOrganizationOwner(ctx, orgID, ownerUserID)
}

func TestSetOrganizationOwnerRollsBackTheTransferWhenTheLocalWriteFails(t *testing.T) {
	base := newFakeStore()
	store := &failingOwnerWriteStore{fakeStore: base}
	sync := &fakeSync{}
	svc := NewService(store)
	svc.SetOrgSync(sync)
	svc.SetRBACMirror(sync)
	transfers := &fakeTransferrer{}
	svc.SetOwnershipTransferrer(transfers)
	base.userByEmail["old@example.com"] = 1
	base.userByEmail["new@example.com"] = 2

	org, err := svc.CreateOrganization(context.Background(), "Handover", "", "old@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	transfers.calls = nil
	store.failOwnerWrites = 1

	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "new@example.com", 7); err == nil {
		t.Fatal("expected the local write failure to surface")
	}

	if len(transfers.calls) != 2 {
		t.Fatalf("expected the transfer and its rollback, got %#v", transfers.calls)
	}
	forward, back := transfers.calls[0], transfers.calls[1]
	if forward.from != 1 || forward.to != 2 {
		t.Fatalf("first call should be the hand-over 1 -> 2, got %#v", forward)
	}
	if back.from != 2 || back.to != 1 {
		t.Fatalf("second call should put auth back 2 -> 1, got %#v", back)
	}
	if got := base.orgs[org.ID].OwnerID; got == nil || *got != 1 {
		t.Fatalf("core must still name the incumbent, got %#v", got)
	}
}

func TestAddOrganizationAdminRefusesSelfAppointment(t *testing.T) {
	svc, store, _ := newTestService()
	org, err := svc.CreateOrganization(context.Background(), "Target", "", "")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	store.userByEmail["operator@example.com"] = 900

	if _, err := svc.AddOrganizationAdmin(context.Background(), org.ID, "operator@example.com", 900); err == nil {
		t.Fatal("a platform operator must not appoint themselves an org admin")
	}
	store.userByEmail["colleague@example.com"] = 901
	if _, err := svc.AddOrganizationAdmin(context.Background(), org.ID, "colleague@example.com", 900); err != nil {
		t.Fatalf("appointing another user must still work: %v", err)
	}
}

func TestSetOrganizationOwnerRefusesSelfAppointment(t *testing.T) {
	svc, store, _ := newTestService()
	org, err := svc.CreateOrganization(context.Background(), "Target", "", "")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	store.userByEmail["operator@example.com"] = 900

	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "operator@example.com", 900); err == nil {
		t.Fatal("a platform operator must not make themselves the owner")
	}
}

func TestSetOrganizationOwnerWithoutTransferPortNeverLeavesTheOrgOwnerless(t *testing.T) {
	base := newFakeStore()
	store := &failingOwnerWriteStore{fakeStore: base}
	sync := &fakeSync{}
	svc := NewService(store)
	svc.SetOrgSync(sync)
	svc.SetRBACMirror(sync)
	base.userByEmail["old@example.com"] = 1
	base.userByEmail["new@example.com"] = 2

	org, err := svc.CreateOrganization(context.Background(), "Single store", "", "old@example.com")
	if err != nil {
		t.Fatalf("CreateOrganization: %v", err)
	}
	rolesBefore := len(sync.roles)
	store.failOwnerWrites = 1

	if _, err := svc.SetOrganizationOwner(context.Background(), org.ID, "new@example.com", 7); err == nil {
		t.Fatal("expected the owner_id write failure to surface")
	}

	for _, role := range sync.roles[rolesBefore:] {
		if role == string(RoleAdmin) {
			t.Fatalf("the incumbent was demoted before the owner_id write landed: %#v", sync.roles[rolesBefore:])
		}
	}
	if got := base.orgs[org.ID].OwnerID; got == nil || *got != 1 {
		t.Fatalf("core must still name the incumbent, got %#v", got)
	}
}

func TestAutoEnrollIfAllowed_NoDefaultOrgIsNotAnError(t *testing.T) {
	store := newFakeStore()
	svc := NewService(store)

	enrolled, err := svc.AutoEnrollIfAllowed(context.Background(), 42, "someone@corp.test")

	if err != nil {
		t.Fatalf("a missing default organization must not fail the login bootstrap, got %v", err)
	}
	if enrolled {
		t.Fatalf("nothing to enrol into, so enrolled must be false")
	}
}

func TestAutoEnrollIfAllowed_StillEnrollsWhenADefaultOrgExists(t *testing.T) {
	store := newFakeStore()
	store.orgs[1] = &Organization{
		ID:                  1,
		Name:                "Default",
		IsDefault:           true,
		AllowedEmailDomains: []string{"corp.test"},
	}
	svc := NewService(store)

	enrolled, err := svc.AutoEnrollIfAllowed(context.Background(), 42, "someone@corp.test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !enrolled {
		t.Fatalf("a matching domain on the default org must still auto-enrol")
	}
	if m := store.members[mkey(1, 42)]; m == nil || m.Role != RoleMember {
		t.Fatalf("expected a member row for user 42 in org 1, got %+v", m)
	}
}

func TestAutoEnrollIfAllowed_NonMatchingDomainDoesNotEnroll(t *testing.T) {
	store := newFakeStore()
	store.orgs[1] = &Organization{
		ID: 1, Name: "Default", IsDefault: true,
		AllowedEmailDomains: []string{"corp.test"},
	}
	svc := NewService(store)

	enrolled, err := svc.AutoEnrollIfAllowed(context.Background(), 42, "outsider@example.com")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if enrolled {
		t.Fatalf("a non-matching domain must not enrol")
	}
}

func TestAddOrganizationAdminDoesNotPromoteWhenAnOwnerIsRecorded(t *testing.T) {
	svc, store, sync := newTestService()
	deletedOwner := uint(99)
	store.orgs[7] = &Organization{ID: 7, Name: "Harbor", OwnerID: &deletedOwner}
	store.userByEmail["alex@example.com"] = 42

	member, err := svc.AddOrganizationAdmin(context.Background(), 7, "alex@example.com", 0)
	if err != nil {
		t.Fatalf("AddOrganizationAdmin: %v", err)
	}
	if member.Role != RoleAdmin {
		t.Fatalf("member role = %q, want admin", member.Role)
	}
	if len(sync.roles) != 1 || sync.roles[0] != "admin" {
		t.Fatalf("RBAC role granted = %v, want a plain admin grant while an owner is recorded", sync.roles)
	}
	if store.orgs[7].OwnerID == nil || *store.orgs[7].OwnerID != deletedOwner {
		t.Fatalf("owner_id = %v, must stay %d (a recorded owner is replaced only through the transfer path)", store.orgs[7].OwnerID, deletedOwner)
	}
}
