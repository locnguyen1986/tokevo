package rbacadmin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"tokevo/contract"
	"tokevo/core/internal/domain/people/rbac"
	middlewares "tokevo/core/internal/middleware"
)

func TestAdminFlow_AllEntityTypes_AddEditRemove(t *testing.T) {
	gin.SetMode(gin.TestMode)

	store := &captureRBACAdmin{}
	h := NewHandler(store)

	r := gin.New()
	r.POST("/v1/admin/rbac/scope-role-grants", withAppUser(h.AttachScopeRole))
	r.DELETE("/v1/admin/rbac/scope-role-grants/:grantId", withAppUser(h.DetachScopeRole))
	r.POST("/v1/admin/rbac/assignments", withAppUser(h.Assign))
	r.DELETE("/v1/admin/rbac/assignments/:assignmentId", withAppUser(h.Revoke))
	r.GET("/v1/admin/rbac/scope-role-grants", withAppUser(h.ListScopeRoleGrants))

	platformResp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants", `{
		"scope_kind":"platform",
		"role_id":21,
		"reason":"enable platform auditor"
	}`)
	requireStatus(t, platformResp, http.StatusOK, "platform attach")
	requireAttachedScope(t, store.attachedGrants, "platform", nil, 21)
	platformGrantID := store.attachedGrants[len(store.attachedGrants)-1].ID

	orgScopeID := uint(42)
	orgResp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants", `{
		"scope_kind":"org",
		"scope_id":42,
		"role_id":22,
		"reason":"grant org reviewers"
	}`)
	requireStatus(t, orgResp, http.StatusOK, "org attach")
	requireAttachedScope(t, store.attachedGrants, "org", &orgScopeID, 22)
	orgGrantID := store.attachedGrants[len(store.attachedGrants)-1].ID

	teamResp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants", `{
		"scope_kind":"team",
		"scope_id":7,
		"role_id":23,
		"reason":"enable Environment for tokevo-team"
	}`)
	requireStatus(t, teamResp, http.StatusBadRequest, "team attach must be rejected")

	memberResp := doRequest(r, http.MethodPost, "/v1/admin/rbac/assignments", `{
		"principal_kind":"user",
		"principal_id":1001,
		"role_id":24,
		"scope_kind":"org",
		"scope_id":42,
		"reason":"direct grant for env_viewer pilot"
	}`)
	requireStatus(t, memberResp, http.StatusCreated, "member assign")
	if store.assigned == nil {
		t.Fatalf("expected per-user assignment to be captured")
	}
	if got := store.assigned.PrincipalID; got != 1001 {
		t.Fatalf("expected principal_id 1001, got %d", got)
	}
	if got := store.assigned.RoleID; got != 24 {
		t.Fatalf("expected role_id 24, got %d", got)
	}

	detachResp := doRequest(r, http.MethodDelete,
		"/v1/admin/rbac/scope-role-grants/"+uintToStr(orgGrantID)+"?scope_kind=org&scope_id=42", "")
	requireStatus(t, detachResp, http.StatusNoContent, "org detach (edit step 1)")
	if !containsUint(store.detachedIDs, orgGrantID) {
		t.Fatalf("expected org grant id %d in detachedIDs, got %#v", orgGrantID, store.detachedIDs)
	}

	reattachResp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants", `{
		"scope_kind":"org",
		"scope_id":42,
		"role_id":22,
		"reason":"re-attached after edit"
	}`)
	requireStatus(t, reattachResp, http.StatusOK, "org re-attach (edit step 2)")
	if got := len(store.attachedGrants); got != 3 {
		t.Fatalf("expected 3 total attaches after re-attach, got %d", got)
	}
	reattachedOrgGrantID := store.attachedGrants[len(store.attachedGrants)-1].ID

	for _, tc := range []struct {
		name  string
		id    uint
		scope string
	}{
		{"platform detach", platformGrantID, "?scope_kind=platform"},
		{"org detach (re-attached)", reattachedOrgGrantID, "?scope_kind=org&scope_id=42"},
	} {
		resp := doRequest(r, http.MethodDelete,
			"/v1/admin/rbac/scope-role-grants/"+uintToStr(tc.id)+tc.scope, "")
		requireStatus(t, resp, http.StatusNoContent, tc.name)
		if !containsUint(store.detachedIDs, tc.id) {
			t.Fatalf("%s: expected id %d in detachedIDs, got %#v", tc.name, tc.id, store.detachedIDs)
		}
	}

	memberRevokeResp := doRequest(r, http.MethodDelete,
		"/v1/admin/rbac/assignments/10?principal_kind=user&principal_id=1001", "")
	requireStatus(t, memberRevokeResp, http.StatusNoContent, "member revoke")
	if !containsUint(store.revokedIDs, 10) {
		t.Fatalf("expected revoked id 10, got %#v", store.revokedIDs)
	}

	if got := len(store.attachedGrants); got < 3 {
		t.Fatalf("expected at least 3 scope-grant attaches across platform/org, got %d", got)
	}
	if got := len(store.detachedIDs); got < 3 {
		t.Fatalf("expected at least 3 scope-grant detaches, got %d", got)
	}
	if got := len(store.revokedIDs); got < 1 {
		t.Fatalf("expected at least 1 per-user revoke, got %d", got)
	}
}

func TestScopeRoleGrants_List(t *testing.T) {
	gin.SetMode(gin.TestMode)

	store := &captureRBACAdmin{}
	h := NewHandler(store)

	r := gin.New()
	r.GET("/v1/admin/rbac/scope-role-grants", withAppUser(h.ListScopeRoleGrants))
	r.POST("/v1/admin/rbac/scope-role-grants", withAppUser(h.AttachScopeRole))

	doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",
		`{"scope_kind":"platform","role_id":21}`)
	orgID := uint(9)
	doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",
		`{"scope_kind":"org","scope_id":9,"role_id":22}`)

	lplat := doRequest(r, http.MethodGet, "/v1/admin/rbac/scope-role-grants?scope_kind=platform", "")
	requireStatus(t, lplat, http.StatusOK, "list platform")
	var platData struct {
		Data []rbac.ScopeRoleGrant `json:"data"`
	}
	if err := json.Unmarshal(lplat.Body.Bytes(), &platData); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if len(platData.Data) != 1 {
		t.Fatalf("expected 1 platform grant, got %d", len(platData.Data))
	}

	lteam := doRequest(r, http.MethodGet,
		"/v1/admin/rbac/scope-role-grants?scope_kind=team&scope_id=7", "")
	requireStatus(t, lteam, http.StatusBadRequest, "list team=7 must be rejected")

	lorg := doRequest(r, http.MethodGet,
		"/v1/admin/rbac/scope-role-grants?scope_kind=org&scope_id=9", "")
	requireStatus(t, lorg, http.StatusOK, "list org=9")
	var orgData struct {
		Data []rbac.ScopeRoleGrant `json:"data"`
	}
	if err := json.Unmarshal(lorg.Body.Bytes(), &orgData); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	if len(orgData.Data) != 1 {
		t.Fatalf("expected 1 org=9 grant, got %d", len(orgData.Data))
	}
	if orgData.Data[0].ScopeKind != rbac.ScopeOrg || orgData.Data[0].ScopeID == nil || *orgData.Data[0].ScopeID != orgID {
		t.Fatalf("expected org=9 grant, got %#v", orgData.Data[0])
	}
}

func TestScopeRoleGrants_InvalidScopeKind(t *testing.T) {
	gin.SetMode(gin.TestMode)

	store := &captureRBACAdmin{}
	h := NewHandler(store)

	r := gin.New()
	r.POST("/v1/admin/rbac/scope-role-grants", withAppUser(h.AttachScopeRole))

	resp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",
		`{"scope_kind":"project","role_id":21}`)
	requireStatus(t, resp, http.StatusBadRequest, "invalid scope_kind=project")

	resp2 := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",
		`{"role_id":21}`)
	requireStatus(t, resp2, http.StatusBadRequest, "missing scope_kind")
}

func TestScopeRoleGrants_MissingScopeID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	store := &captureRBACAdmin{}
	h := NewHandler(store)

	r := gin.New()
	r.POST("/v1/admin/rbac/scope-role-grants", withAppUser(h.AttachScopeRole))

	resp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",
		`{"scope_kind":"org","role_id":22}`)
	requireStatus(t, resp, http.StatusBadRequest, "org without scope_id")

	resp2 := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",
		`{"scope_kind":"team","role_id":23}`)
	requireStatus(t, resp2, http.StatusBadRequest, "team without scope_id")
}

func TestScopeRoleGrants_InvalidRole(t *testing.T) {
	gin.SetMode(gin.TestMode)

	store := &captureRBACAdmin{}
	h := NewHandler(store)

	r := gin.New()
	r.POST("/v1/admin/rbac/scope-role-grants", withAppUser(h.AttachScopeRole))

	resp := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",
		`{"scope_kind":"platform","role_id":99}`)
	requireStatus(t, resp, http.StatusNotFound, "non-existent role")
}

func TestScopeRoleGrants_RoleScopeMismatch(t *testing.T) {
	gin.SetMode(gin.TestMode)

	store := &captureRBACAdmin{}
	h := NewHandler(store)

	r := gin.New()
	r.POST("/v1/admin/rbac/scope-role-grants", withAppUser(h.AttachScopeRole))

	platformOnTeam := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",
		`{"scope_kind":"team","scope_id":7,"role_id":21}`)
	requireStatus(t, platformOnTeam, http.StatusBadRequest, "platform role on team scope")

	teamOnPlatform := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants",
		`{"scope_kind":"platform","role_id":23}`)
	requireStatus(t, teamOnPlatform, http.StatusBadRequest, "team role on platform scope")

	if len(store.attachedGrants) != 0 {
		t.Fatalf("mismatched roles must not reach the store, got %d attaches", len(store.attachedGrants))
	}
}

func TestScopeRoleGrants_DuplicateAttach(t *testing.T) {
	gin.SetMode(gin.TestMode)

	store := &captureRBACAdmin{}
	h := NewHandler(store)

	r := gin.New()
	r.POST("/v1/admin/rbac/scope-role-grants", withAppUser(h.AttachScopeRole))

	payload := `{"scope_kind":"org","scope_id":9,"role_id":22}`

	first := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants", payload)
	requireStatus(t, first, http.StatusOK, "first attach")

	second := doRequest(r, http.MethodPost, "/v1/admin/rbac/scope-role-grants", payload)
	requireStatus(t, second, http.StatusOK, "second attach (idempotent)")

	if len(store.attachedGrants) != 2 {
		t.Fatalf("expected 2 attaches, got %d", len(store.attachedGrants))
	}
}

func TestScopeRoleGrants_DetachNonexistent(t *testing.T) {
	gin.SetMode(gin.TestMode)

	store := &captureRBACAdmin{}
	h := NewHandler(store)

	r := gin.New()
	r.DELETE("/v1/admin/rbac/scope-role-grants/:grantId", withAppUser(h.DetachScopeRole))

	resp := doRequest(r, http.MethodDelete,
		"/v1/admin/rbac/scope-role-grants/9999?scope_kind=platform", "")
	requireStatus(t, resp, http.StatusNotFound, "detach nonexistent grant")
	if len(store.detachedIDs) != 0 {
		t.Fatalf("expected no detach to reach the store, got %#v", store.detachedIDs)
	}
}

func withAppUser(handler gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set("app_user", &contract.AppUser{ID: 99})
		org9, org42 := uint(9), uint(42)
		middlewares.SetSnapshotInContext(c, &rbac.Snapshot{
			UserID: 99,
			Permissions: map[string]map[string]bool{
				"platform:": {rbac.PermAdminWorkspaceManage: true, rbac.PermAdminUsersManage: true},
				(rbac.Scope{Kind: rbac.ScopeOrg, ID: &org9}).Key():  {rbac.PermOrgAdmin: true},
				(rbac.Scope{Kind: rbac.ScopeOrg, ID: &org42}).Key(): {rbac.PermOrgAdmin: true},
			},
		})
		handler(c)
	}
}

func doRequest(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	var reqBody *strings.Reader
	if body != "" {
		reqBody = strings.NewReader(body)
	}
	var req *http.Request
	if reqBody != nil {
		req = httptest.NewRequest(method, path, reqBody)
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, http.NoBody)
	}
	r.ServeHTTP(w, req)
	return w
}

func requireStatus(t *testing.T, w *httptest.ResponseRecorder, want int, step string) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("%s: expected status %d, got %d: %s", step, want, w.Code, w.Body.String())
	}
}

func requireAttachedScope(t *testing.T, attached []rbac.ScopeRoleGrant, wantKind string, wantID *uint, wantRoleID uint) {
	t.Helper()
	if len(attached) == 0 {
		t.Fatalf("expected at least one attach for %s, got none", wantKind)
	}
	g := attached[len(attached)-1]
	if string(g.ScopeKind) != wantKind {
		t.Fatalf("expected last attach to be %s, got %s (full: %s)", wantKind, g.ScopeKind, dump(g))
	}
	if (g.ScopeID == nil) != (wantID == nil) {
		t.Fatalf("expected scope_id %v, got %v (full: %s)", wantID, g.ScopeID, dump(g))
	}
	if wantID != nil && *g.ScopeID != *wantID {
		t.Fatalf("expected scope_id %d, got %d (full: %s)", *wantID, *g.ScopeID, dump(g))
	}
	if g.RoleID != wantRoleID {
		t.Fatalf("expected role_id %d, got %d (full: %s)", wantRoleID, g.RoleID, dump(g))
	}
}

func containsUint(haystack []uint, needle uint) bool {
	for _, v := range haystack {
		if v == needle {
			return true
		}
	}
	return false
}

func dump(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func uintToStr(v uint) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
