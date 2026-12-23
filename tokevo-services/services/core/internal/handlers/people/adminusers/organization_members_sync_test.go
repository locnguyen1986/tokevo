package adminusers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"tokevo/core/internal/domain/people/organization"
	"tokevo/core/internal/domain/people/user"
)

type passUOW struct{}

func (passUOW) Within(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type stubMemberSync struct {
	outcome organization.FactOutcome
	states  map[uint]string
	next    uint
	awaited []uint
}

func (s *stubMemberSync) RecordMemberRole(context.Context, uint, uint, string) (uint, error) {
	s.next++
	return s.next, nil
}
func (s *stubMemberSync) RecordMemberState(context.Context, uint, uint, bool) (uint, error) {
	s.next++
	return s.next, nil
}
func (s *stubMemberSync) RecordMemberRemoval(context.Context, uint, uint) (uint, error) {
	s.next++
	return s.next, nil
}
func (s *stubMemberSync) AwaitApplied(_ context.Context, id uint) (organization.FactOutcome, error) {
	s.awaited = append(s.awaited, id)
	return s.outcome, nil
}
func (s *stubMemberSync) MemberSyncStates(context.Context, uint, []uint) (map[uint]string, error) {
	return s.states, nil
}

func (s *stubMemberSync) LatestMemberStateFact(context.Context, uint, uint, bool) (uint, error) {
	return s.next, nil
}

func newSyncHandler(ms *stubMemberSync) (*AdminOrganizationHandler, *orgStoreFake) {
	store := newOrgStoreFake()
	owner := uint(1)
	store.orgs[7] = &organization.Organization{ID: 7, Name: "Acme", OwnerID: &owner}
	seedPeople(store)
	svc := organization.NewService(store)
	svc.SetMemberSync(ms, passUOW{})
	return NewAdminOrganizationHandler(svc, nil, nil, nil, nil), store
}

func TestMemberWritesAnswer202WhenAuthHasNotAcknowledged(t *testing.T) {
	h, store := newSyncHandler(&stubMemberSync{outcome: organization.FactOutcome{State: organization.FactPending}})
	c, rec := callerCtx(1, http.MethodPost, "", gin.Params{{Key: "user_id", Value: "5"}})
	h.DisableActiveOrgMember(c)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("disable: status = %d, want 202; %s", rec.Code, rec.Body.String())
	}
	var body struct {
		State  string                `json:"state"`
		Member organizationMemberDTO `json:"member"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.State != "pending" || body.Member.SyncState != "pending" {
		t.Fatalf("disable 202 body = %s", rec.Body.String())
	}
	if store.members[mkey(7, 5)].DisabledAt == nil {
		t.Fatal("a pending disable is committed in core")
	}
	c, rec = callerCtx(1, http.MethodDelete, "", gin.Params{{Key: "user_id", Value: "6"}})
	h.RemoveActiveOrgMember(c)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("remove: status = %d, want 202", rec.Code)
	}
}

func TestRetriedPendingDisableAnswersFromTheOutstandingFact(t *testing.T) {
	ms := &stubMemberSync{outcome: organization.FactOutcome{State: organization.FactPending}}
	h, _ := newSyncHandler(ms)
	disable := func() *httptest.ResponseRecorder {
		c, rec := callerCtx(1, http.MethodPost, "", gin.Params{{Key: "user_id", Value: "5"}})
		h.DisableActiveOrgMember(c)
		return rec
	}
	if rec := disable(); rec.Code != http.StatusAccepted {
		t.Fatalf("first disable: status = %d, want 202; %s", rec.Code, rec.Body.String())
	}
	if rec := disable(); rec.Code != http.StatusAccepted {
		t.Fatalf("retry while the fact is outstanding: status = %d, want 202; %s", rec.Code, rec.Body.String())
	}
	ms.outcome = organization.FactOutcome{State: organization.FactRejected, Code: "last_team_owner"}
	if rec := disable(); rec.Code != http.StatusConflict {
		t.Fatalf("retry after auth refused: status = %d, want 409; %s", rec.Code, rec.Body.String())
	}
	ms.outcome = organization.FactOutcome{State: organization.FactApplied}
	if rec := disable(); rec.Code != http.StatusOK {
		t.Fatalf("retry after delivery: status = %d, want 200; %s", rec.Code, rec.Body.String())
	}
	if ms.next != 1 || fmt.Sprint(ms.awaited) != "[1 1 1 1]" {
		t.Fatalf("facts recorded = %d, awaited = %v; want one fact awaited by every call", ms.next, ms.awaited)
	}
}

func TestMemberWritesAnswer200OnlyWhenApplied(t *testing.T) {
	h, _ := newSyncHandler(&stubMemberSync{outcome: organization.FactOutcome{State: organization.FactApplied}})
	c, rec := callerCtx(1, http.MethodPost, "", gin.Params{{Key: "user_id", Value: "5"}})
	h.DisableActiveOrgMember(c)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	c, rec = callerCtx(1, http.MethodDelete, "", gin.Params{{Key: "user_id", Value: "6"}})
	h.RemoveActiveOrgMember(c)
	if c.Writer.Status() != http.StatusNoContent {
		t.Fatalf("remove applied: status = %d, want 204; %s", c.Writer.Status(), rec.Body.String())
	}
}

func TestRefusedDisableAnswers409WithAuthsCode(t *testing.T) {
	h, store := newSyncHandler(&stubMemberSync{outcome: organization.FactOutcome{State: organization.FactRejected, Code: "last_team_owner"}})
	c, rec := callerCtx(1, http.MethodPost, "", gin.Params{{Key: "user_id", Value: "5"}})
	h.DisableActiveOrgMember(c)
	if rec.Code != http.StatusConflict || decodeCode(t, rec.Body.Bytes()) != "last_team_owner" {
		t.Fatalf("status = %d body = %s, want 409 last_team_owner", rec.Code, rec.Body.String())
	}
	if store.members[mkey(7, 5)].DisabledAt != nil {
		t.Fatal("the refused disable was not undone")
	}
}

func TestRosterMarksSelfAndSyncStateForAdministrators(t *testing.T) {
	h, _ := newSyncHandler(&stubMemberSync{states: map[uint]string{5: "pending", 6: "rejected"}})
	rows := func(caller int64) map[uint]organizationMemberDTO {
		c, rec := callerCtx(caller, http.MethodGet, "", nil)
		h.ListActiveOrgMembers(c)
		var resp struct {
			Data []organizationMemberDTO `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		out := map[uint]organizationMemberDTO{}
		for _, d := range resp.Data {
			out[d.UserID] = d
		}
		return out
	}
	admin := rows(2)
	if !admin[2].IsSelf || admin[1].IsSelf || admin[5].IsSelf {
		t.Fatalf("is_self must mark only the caller's row: %+v", admin)
	}
	if admin[5].SyncState != "pending" || admin[6].SyncState != "rejected" || admin[4].SyncState != "" {
		t.Fatalf("sync_state for an admin caller: 5=%q 6=%q 4=%q", admin[5].SyncState, admin[6].SyncState, admin[4].SyncState)
	}
	member := rows(5)
	if !member[5].IsSelf || member[5].SyncState != "" || member[6].SyncState != "" {
		t.Fatalf("a member caller sees is_self=%v sync_state=%q/%q", member[5].IsSelf, member[5].SyncState, member[6].SyncState)
	}
}

func TestRosterLastLoginAtOnlyForOwnerAndAdmins(t *testing.T) {
	login := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	repo := &rosterUserRepo{users: map[uint]*user.User{}}
	for id := uint(1); id <= 6; id++ {
		at := login
		repo.users[id] = &user.User{ID: id, LastLoginAt: &at}
	}
	store := newOrgStoreFake()
	owner := uint(1)
	store.orgs[7] = &organization.Organization{ID: 7, Name: "Acme", OwnerID: &owner}
	seedPeople(store)
	h := NewAdminOrganizationHandler(organization.NewService(store), user.NewService(repo), nil, nil, nil)
	for caller, visible := range map[int64]bool{1: true, 2: true, 4: false, 5: false} {
		c, rec := callerCtx(caller, http.MethodGet, "", nil)
		h.ListActiveOrgMembers(c)
		var resp struct {
			Data []organizationMemberDTO `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Data) == 0 {
			t.Fatalf("caller %d: %v %s", caller, err, rec.Body.String())
		}
		for _, d := range resp.Data {
			if (d.LastLoginAt != nil) != visible {
				t.Fatalf("caller %d sees last_login_at of %d = %v, want visible=%v", caller, d.UserID, d.LastLoginAt, visible)
			}
		}
	}
}
