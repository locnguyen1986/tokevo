package adminusers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/people/user"
)

type rosterUserRepo struct {
	users        map[uint]*user.User
	listCalls    int
	listIDs      []uint
	findByIDs    int
	failListWith error
}

func strp(s string) *string { return &s }

func (r *rosterUserRepo) FindByIssuerAndSubject(context.Context, string, string) (*user.User, error) {
	return nil, nil
}
func (r *rosterUserRepo) FindByID(_ context.Context, id uint) (*user.User, error) {
	r.findByIDs++
	return r.users[id], nil
}
func (r *rosterUserRepo) FindByEmail(context.Context, string) (*user.User, error) { return nil, nil }
func (r *rosterUserRepo) List(_ context.Context, params user.ListParams) (*user.ListResult, error) {
	r.listCalls++
	r.listIDs = append([]uint(nil), params.IDs...)
	if r.failListWith != nil {
		return nil, r.failListWith
	}
	out := &user.ListResult{}
	for _, id := range params.IDs {
		if u, ok := r.users[id]; ok {
			out.Users = append(out.Users, u)
		}
	}
	out.Total = int64(len(out.Users))
	return out, nil
}
func (r *rosterUserRepo) Upsert(_ context.Context, u *user.User) (*user.User, error) { return u, nil }
func (r *rosterUserRepo) ProvisionByID(_ context.Context, u *user.User) (*user.User, error) {
	return u, nil
}
func (r *rosterUserRepo) UpdateLastLogin(context.Context, uint) error { return nil }

type rosterRow struct {
	UserID    uint   `json:"user_id"`
	Email     string `json:"email"`
	Name      string `json:"name"`
	Suspended bool   `json:"suspended"`
}

func decodeRoster(t *testing.T, body []byte) map[uint]rosterRow {
	t.Helper()
	var payload struct {
		Data []rosterRow `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode roster: %v\n%s", err, body)
	}
	byUser := make(map[uint]rosterRow, len(payload.Data))
	for _, row := range payload.Data {
		byUser[row.UserID] = row
	}
	return byUser
}

func newRosterHandler(repo *rosterUserRepo) *AdminOrganizationHandler {
	return newRosterHandlerWith(repo, nil)
}

func newRosterHandlerWith(repo *rosterUserRepo, suspended SuspendedAccounts) *AdminOrganizationHandler {
	store := newOrgStoreFake()
	store.members[mkey(7, 42)] = &organization.Member{ID: 1, PublicID: "om_42", OrganizationID: 7, UserID: 42, Role: organization.RoleAdmin}
	store.members[mkey(7, 43)] = &organization.Member{ID: 2, PublicID: "om_43", OrganizationID: 7, UserID: 43, Role: organization.RoleMember}
	store.members[mkey(7, 44)] = &organization.Member{ID: 3, PublicID: "om_44", OrganizationID: 7, UserID: 44, Role: organization.RoleMember}
	return NewAdminOrganizationHandler(organization.NewService(store), user.NewService(repo), suspended, nil, nil)
}

type fakeSuspended struct {
	disabled map[uint]bool
	err      error
	calls    int
}

func (f *fakeSuspended) AllDisabledUserIDs(context.Context) (map[uint]bool, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	out := make(map[uint]bool, len(f.disabled))
	for id, v := range f.disabled {
		out[id] = v
	}
	return out, nil
}

func TestMemberDirectoryResolvesProfilesInOneBatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &rosterUserRepo{users: map[uint]*user.User{
		42: {ID: 42, Email: strp("ada@org7.com"), Name: strp("Ada Lovelace")},
		43: {ID: 43, Email: strp("bob@org7.com"), Username: strp("bob")},
	}}
	h := newRosterHandler(repo)

	c, response := orgCtx(7, http.MethodGet, "", nil)
	h.ListActiveOrgMembers(c)
	if response.Code != http.StatusOK {
		t.Fatalf("roster returned %d: %s", response.Code, response.Body.String())
	}
	if repo.listCalls != 1 || repo.findByIDs != 0 {
		t.Fatalf("expected exactly one batched profile read and no per-row lookups, got list=%d findByID=%d", repo.listCalls, repo.findByIDs)
	}
	if len(repo.listIDs) != 3 {
		t.Fatalf("expected the three distinct roster user ids in the batch, got %v", repo.listIDs)
	}

	rows := decodeRoster(t, response.Body.Bytes())
	if len(rows) != 3 {
		t.Fatalf("expected 3 roster rows, got %d", len(rows))
	}
	if got := rows[42]; got.Email != "ada@org7.com" || got.Name != "Ada Lovelace" {
		t.Fatalf("user 42 profile not applied: %+v", got)
	}
	if got := rows[43]; got.Email != "bob@org7.com" || got.Name != "bob" {
		t.Fatalf("user 43 should fall back to username: %+v", got)
	}
	if got := rows[44]; got.Email != "" || got.Name != "" {
		t.Fatalf("user 44 has no live profile and must render bare: %+v", got)
	}
}

func TestMemberDirectorySurvivesAProfileReadFailure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &rosterUserRepo{users: map[uint]*user.User{}, failListWith: errors.New("profile store down")}
	h := newRosterHandler(repo)

	c, response := orgCtx(7, http.MethodGet, "", nil)
	h.ListActiveOrgMembers(c)
	if response.Code != http.StatusOK {
		t.Fatalf("roster returned %d: %s", response.Code, response.Body.String())
	}
	rows := decodeRoster(t, response.Body.Bytes())
	if len(rows) != 3 {
		t.Fatalf("expected 3 bare roster rows, got %d", len(rows))
	}
	for id, row := range rows {
		if row.Email != "" || row.Name != "" {
			t.Fatalf("user %d should render bare after a failed profile read: %+v", id, row)
		}
	}
	if repo.findByIDs != 0 {
		t.Fatalf("a failed batch must not fall back to per-row lookups, got %d", repo.findByIDs)
	}
}

func TestMemberDirectoryHidesSuspendedAccounts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &rosterUserRepo{users: map[uint]*user.User{
		42: {ID: 42, Email: strp("ada@org7.com")},
		43: {ID: 43, Email: strp("bob@org7.com")},
		44: {ID: 44, Email: strp("cy@org7.com")},
	}}
	suspended := &fakeSuspended{disabled: map[uint]bool{43: true, 999: true}}
	h := newRosterHandlerWith(repo, suspended)

	c, response := orgCtx(7, http.MethodGet, "", nil)
	h.ListActiveOrgMembers(c)
	if response.Code != http.StatusOK {
		t.Fatalf("roster returned %d: %s", response.Code, response.Body.String())
	}
	rows := decodeRoster(t, response.Body.Bytes())
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows with the suspended member hidden, got %d: %+v", len(rows), rows)
	}
	if _, listed := rows[43]; listed {
		t.Fatalf("suspended user 43 must not be listed: %+v", rows)
	}
	for id, row := range rows {
		if row.Suspended {
			t.Fatalf("the default listing must not flag anyone, got %d flagged", id)
		}
	}
	if suspended.calls != 1 {
		t.Fatalf("expected one suspension lookup, got %d", suspended.calls)
	}
	if len(repo.listIDs) != 2 {
		t.Fatalf("the profile batch should cover only the listed members, got %v", repo.listIDs)
	}
}

func TestSuspendedMembersListing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &rosterUserRepo{users: map[uint]*user.User{43: {ID: 43, Email: strp("bob@org7.com")}}}
	h := newRosterHandlerWith(repo, &fakeSuspended{disabled: map[uint]bool{43: true, 999: true}})

	c, response := orgCtx(7, http.MethodGet, "", nil)
	h.ListActiveOrgSuspendedMembers(c)
	if response.Code != http.StatusOK {
		t.Fatalf("suspended listing returned %d: %s", response.Code, response.Body.String())
	}
	rows := decodeRoster(t, response.Body.Bytes())
	if len(rows) != 1 || !rows[43].Suspended || rows[43].Email != "bob@org7.com" {
		t.Fatalf("expected only user 43, flagged and named: %+v", rows)
	}
}

func TestSuspendedMembersListingDoesNotDegrade(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, port := range map[string]SuspendedAccounts{
		"auth error": &fakeSuspended{err: errors.New("auth unavailable")},
		"no port":    nil,
	} {
		h := newRosterHandlerWith(&rosterUserRepo{users: map[uint]*user.User{}}, port)
		c, response := orgCtx(7, http.MethodGet, "", nil)
		h.ListActiveOrgSuspendedMembers(c)
		if response.Code != http.StatusBadGateway {
			t.Fatalf("%s: expected 502, got %d: %s", name, response.Code, response.Body.String())
		}
	}
}

func TestSuspendedMembersListingWhenNobodyIsSuspended(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := newRosterHandlerWith(&rosterUserRepo{users: map[uint]*user.User{}}, &fakeSuspended{disabled: map[uint]bool{}})
	c, response := orgCtx(7, http.MethodGet, "", nil)
	h.ListActiveOrgSuspendedMembers(c)
	if rows := decodeRoster(t, response.Body.Bytes()); response.Code != http.StatusOK || len(rows) != 0 {
		t.Fatalf("expected 200 with no rows, got %d / %d rows", response.Code, len(rows))
	}
}

func TestMemberDirectoryListsEveryoneWhenAuthCannotSay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &rosterUserRepo{users: map[uint]*user.User{}}
	h := newRosterHandlerWith(repo, &fakeSuspended{err: errors.New("auth unavailable")})

	c, response := orgCtx(7, http.MethodGet, "", nil)
	h.ListActiveOrgMembers(c)
	if response.Code != http.StatusOK {
		t.Fatalf("roster returned %d: %s", response.Code, response.Body.String())
	}
	rows := decodeRoster(t, response.Body.Bytes())
	if len(rows) != 3 {
		t.Fatalf("expected all 3 rows when auth cannot answer, got %d", len(rows))
	}
	for id, row := range rows {
		if row.Suspended {
			t.Fatalf("nobody may be flagged when auth cannot answer, got %d", id)
		}
	}
}

func TestMemberDirectoryWhenNobodyIsSuspended(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := newRosterHandlerWith(&rosterUserRepo{users: map[uint]*user.User{}}, &fakeSuspended{disabled: map[uint]bool{}})

	c, response := orgCtx(7, http.MethodGet, "", nil)
	h.ListActiveOrgMembers(c)
	if rows := decodeRoster(t, response.Body.Bytes()); response.Code != http.StatusOK || len(rows) != 3 {
		t.Fatalf("expected 200 with all 3 rows, got %d / %d rows", response.Code, len(rows))
	}
}

func TestMemberDirectoryWithoutSuspensionPort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := newRosterHandlerWith(&rosterUserRepo{users: map[uint]*user.User{}}, nil)

	c, response := orgCtx(7, http.MethodGet, "", nil)
	h.ListActiveOrgMembers(c)
	if rows := decodeRoster(t, response.Body.Bytes()); response.Code != http.StatusOK || len(rows) != 3 {
		t.Fatalf("expected 200 with all 3 rows, got %d / %d rows", response.Code, len(rows))
	}
}

func (r *rosterUserRepo) RenameServicePrincipal(context.Context, uint, string) error { return nil }
