package adminusers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"tokevo/contract/utils/platformerrors"
	"tokevo/core/internal/domain/people/invite"
	"tokevo/core/internal/domain/people/persondirectory"
	"tokevo/core/internal/domain/people/rbac"
	"tokevo/core/internal/domain/people/user"
)

// refusingRBAC answers every change with err.
type refusingRBAC struct {
	RBACAdmin
	err error
}

func (r refusingRBAC) ListRoles(context.Context, rbac.ScopeKind, *uint) ([]rbac.Role, error) {
	return []rbac.Role{{ID: 1, Name: rbac.RoleAdmin, IsSystem: true}}, nil
}

func (r refusingRBAC) ListAssignmentsByPrincipal(context.Context, rbac.PrincipalKind, uint) ([]rbac.Assignment, error) {
	return []rbac.Assignment{{ID: 5, RoleID: 1, RoleName: rbac.RoleAdmin, ScopeKind: rbac.ScopePlatform}}, nil
}

func (r refusingRBAC) Revoke(context.Context, uint, rbac.PrincipalKind, uint) error { return r.err }

func (r refusingRBAC) SetUserDisabled(context.Context, uint, bool) error { return r.err }

func TestAuthRefusalsKeepTheirStatus(t *testing.T) {
	ctx := context.Background()
	ownerFloor := platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeConflict, "owner floor", rbac.ErrOwnerFloorViolation, "t")
	notFound := platformerrors.NewError(ctx, platformerrors.LayerInfrastructure, platformerrors.ErrorTypeNotFound, "user not found", nil, "t")
	params := gin.Params{{Key: "id", Value: "9"}, {Key: "role", Value: "admin"}}

	rec := doRequest(NewAdminUserHandler(nil, nil, refusingRBAC{err: ownerFloor}, nil).RemoveRole, http.MethodDelete, "/", params)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "owner_floor")

	h := NewAdminUserHandler(nil, nil, refusingRBAC{err: notFound}, nil)
	require.Equal(t, http.StatusNotFound, doRequest(h.DeactivateUser, http.MethodPost, "/", params).Code)
	require.Equal(t, http.StatusBadRequest, doRequest(h.DeactivateUser, http.MethodPost, "/", gin.Params{{Key: "id", Value: "0"}}).Code)
}

func TestPeopleListRefusesParametersItCannotRead(t *testing.T) {
	for _, q := range []string{"ids=abc", "window=soon", "start_date=yesterday", "end_date=31/12/2026"} {
		repo := &stubRepo{}
		rec := doRequest(newTestHandler(repo, nil).ListUsers, http.MethodGet, "/v1/admin/users?"+q, nil)
		require.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", q, rec.Body.String())
		require.Zero(t, repo.listCalls, q)
	}
}

func TestAuditLogRefusesDatesItCannotRead(t *testing.T) {
	rec := doRequest(newTestHandler(&stubRepo{}, nil).ListAudit, http.MethodGet, "/v1/admin/audit?from=yesterday", nil)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
}

func TestExplicitDatesAreCappedAndIncludeTheEndDay(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/?start_date=2020-01-01&end_date=2026-03-31", nil)
	w := parseWindow(c)
	require.Equal(t, "2026-03-31T23:59:59Z", w.End.Format("2006-01-02T15:04:05Z"))
	require.Equal(t, w.End.AddDate(0, 0, -maxWindowDays), w.Start)
}

func TestPersonReportsItsOwnUpdateTime(t *testing.T) {
	p := persondirectory.Person{ID: 1}
	p.CreatedAt = p.CreatedAt.AddDate(2025, 0, 0)
	p.UpdatedAt = p.CreatedAt.AddDate(1, 0, 0)
	dto := toPersonDTO(p)
	require.NotEqual(t, dto.CreatedAt, dto.UpdatedAt)
}

type inviteRows struct {
	invite.Repository
	reads int
}

func (r *inviteRows) GetByID(context.Context, string) (*invite.InviteRequest, error) {
	r.reads++
	return nil, errors.New("stop here")
}

func TestInviteDecisionsRefuseABodyTheyCannotRead(t *testing.T) {
	rows := &inviteRows{}
	h := NewInviteHandler(invite.NewService(rows, func() string { return "" }))
	call := func(fn gin.HandlerFunc, body string) int {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		c.Params = gin.Params{{Key: "id", Value: "inv"}}
		setTestPrincipal(c, "1")
		fn(c)
		return rec.Code
	}
	for _, fn := range []gin.HandlerFunc{h.ApproveInvite, h.RejectInvite} {
		require.Equal(t, http.StatusBadRequest, call(fn, "{"))
		require.Zero(t, rows.reads, "a refused body decides nothing")
		call(fn, "")
		require.Equal(t, 1, rows.reads, "an empty body is allowed")
		rows.reads = 0
	}
}

type brokenUsers struct{ userRepoFake }

func (*brokenUsers) FindByID(context.Context, uint) (*user.User, error) {
	return nil, fmt.Errorf("connection refused")
}

// An outage must not tell the operator that the account does not exist.
func TestImpersonationLookupFailureIsNotNotFound(t *testing.T) {
	owner := uint(42)
	h, issuer, orgID := newImpersonateHarness(t, true, &owner)
	h.userService = user.NewService(&brokenUsers{})
	rec := callImpersonateOwner(h, orgID, "1")
	require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "connection refused")
	require.Nil(t, issuer.issuedFor)
}
