package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"tokevo/auth/internal/domain/identity"
	authdatabase "tokevo/auth/internal/infrastructure/database"
	"tokevo/auth/internal/repository/postgres"
)

const testStoreSecret = "test-only-signing-secret-at-least-32-bytes"

func openHTTPTestStore(t *testing.T) *postgres.Store {
	t.Helper()
	dsn := os.Getenv("TOKEVO_AUTH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TOKEVO_AUTH_TEST_DB_DSN not set")
	}
	schema := "auth_http_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := authdatabase.RunMigrations(context.Background(), authdatabase.Config{DSN: dsn, Schema: schema}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if db, err := sql.Open("pgx", dsn); err == nil {
			_, _ = db.Exec(`DROP SCHEMA "` + schema + `" CASCADE`)
			_ = db.Close()
		}
	})
	store, err := postgres.OpenStore(context.Background(), postgres.StoreConfig{DSN: dsn, Schema: schema, JWTSecret: testStoreSecret, JWTIssuer: "tokevo-auth", EncryptionSecret: "0123456789abcdef0123456789abcdef"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func testSession(t *testing.T, userID int64) string {
	t.Helper()
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"type": "access", "iss": "tokevo-auth",
		"sub": strconv.FormatInt(userID, 10), "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(testStoreSecret))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func identityRouter(authz *authorizer, store *postgres.Store) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Any("/*path", newAuthProxy(authProxyDeps{authz: authz, store: store}))
	return r
}

// 401 means the credential is bad: the gateway counts it against the caller's
// address and the web apps sign the person out. A database outage is neither.
func TestIdentityOutageIsNotARefusal(t *testing.T) {
	store := openHTTPTestStore(t)
	user, err := store.UpsertUser(context.Background(), identity.ExternalIdentity{Provider: "test", Issuer: "test", Subject: "outage", Email: "outage@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	router := identityRouter(newAuthorizer("", false, nil, store), store)
	call := func(path, header, value string) *httptest.ResponseRecorder {
		method := http.MethodGet
		if strings.HasSuffix(path, "validate-api-key") {
			method = http.MethodPost
		}
		body := "{}"
		if header == "" {
			body = `{"api_key":"` + value + `"}`
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if header != "" {
			req.Header.Set(header, value)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	session := "Bearer " + testSession(t, user.ID)
	requests := []struct{ path, header, good, bad string }{
		{"/api/auth/identity", "Authorization", session, "Bearer junk"},
		{"/api/auth/rbac/permissions", "Authorization", session, "Bearer junk"},
		{"/api/auth/rbac/snapshot", "Authorization", session, "Bearer junk"},
		{"/api/auth/validate-api-key", "", "", "sk_test_junk"},
	}
	for _, r := range requests {
		if w := call(r.path, r.header, r.bad); w.Code != http.StatusUnauthorized {
			t.Errorf("%s with a bad credential = %d %s, want 401", r.path, w.Code, w.Body)
		}
		if r.good == "" {
			continue
		}
		if w := call(r.path, r.header, r.good); w.Code != http.StatusOK {
			t.Errorf("%s = %d %s, want 200", r.path, w.Code, w.Body)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, r := range requests {
		credential := r.good
		if credential == "" {
			credential = r.bad
		}
		w := call(r.path, r.header, credential)
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "identity_unavailable") {
			t.Errorf("%s during an outage = %d %s", r.path, w.Code, w.Body)
		}
	}
}

// A platform role gives no access inside an organization: the public route
// must not let its holder write org or team roles, their own included.
func TestPublicRoleAssignmentsStayAtPlatformScope(t *testing.T) {
	store := openHTTPTestStore(t)
	c := context.Background()
	newUser := func(subject string) int64 {
		u, err := store.UpsertUser(c, identity.ExternalIdentity{Provider: "test", Issuer: "test", Subject: subject, Email: subject + "@example.com", EmailVerified: true})
		if err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	operator, member := newUser("operator"), newUser("member")
	if _, err := store.EnsurePlatformOwnerByEmail(c, "operator@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := store.SyncOrganizationMirror(c, postgres.OrgMirror{ID: 61, PublicID: "org_0000000000000061", Slug: "wall", Name: "Wall"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SyncMembershipMirror(c, 61, member, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := store.SyncTeamMember(c, 62, member, 61, "admin"); err != nil {
		t.Fatal(err)
	}
	roles := map[string]int64{}
	for _, scope := range []string{"platform", "org", "team"} {
		list, err := store.ListRoles(c, scope, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range list {
			if r.Name == "admin" {
				roles[scope] = r.ID
			}
		}
	}
	router := identityRouter(newAuthorizer("", false, nil, store), store)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		return do(router, method, path, body, testSession(t, operator))
	}
	assign := func(scope, scopeID string) *httptest.ResponseRecorder {
		return call(http.MethodPost, "/api/auth/rbac/assignments", `{"principal_kind":"user","principal_id":"`+strconv.FormatInt(operator, 10)+
			`","role_id":`+strconv.FormatInt(roles[scope], 10)+`,"scope_kind":"`+scope+`"`+scopeID+`}`)
	}
	for scope, id := range map[string]string{"org": `,"scope_id":61`, "team": `,"scope_id":62`} {
		if w := assign(scope, id); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "platform_scope_only") {
			t.Errorf("assign %s = %d %s, want 403 platform_scope_only", scope, w.Code, w.Body)
		}
	}
	if w := assign("platform", ""); w.Code/100 != 2 {
		t.Errorf("assign platform = %d %s", w.Code, w.Body)
	}

	held, err := store.ListAssignments(c, "user", strconv.FormatInt(member, 10), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	for _, a := range held {
		if a.ScopeKind == "platform" {
			continue
		}
		refused++
		if w := call(http.MethodDelete, "/api/auth/rbac/assignments/"+a.PublicID, ""); w.Code != http.StatusForbidden {
			t.Errorf("revoke %s role = %d %s, want 403", a.ScopeKind, w.Code, w.Body)
		}
	}
	if left, _ := store.ListAssignments(c, "user", strconv.FormatInt(member, 10), "", 0); refused != 2 || len(left) != len(held) {
		t.Errorf("%d org and team roles, %d of %d left after refused revokes", refused, len(left), len(held))
	}
	own, err := store.ListAssignments(c, "user", strconv.FormatInt(operator, 10), "platform", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range own {
		if a.RoleID == roles["platform"] {
			if w := call(http.MethodDelete, "/api/auth/rbac/assignments/"+a.PublicID, ""); w.Code/100 != 2 {
				t.Errorf("revoke platform role = %d %s", w.Code, w.Body)
			}
		}
	}

	// A filter that does not parse would otherwise widen the list.
	for _, path := range []string{"/api/auth/rbac/assignments?scope_id=x", "/api/auth/rbac/roles?organization_id=x"} {
		if w := call(http.MethodGet, path, ""); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", path, w.Code)
		}
	}
}

func TestAuditLogRefusesFiltersItCannotRead(t *testing.T) {
	store := openHTTPTestStore(t)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/audit-log", func(c *gin.Context) { handleInternalAuditLog(c, store) })
	for query, want := range map[string]int{
		"": 200, "?actor_id=7&from=2026-01-02T00:00:00Z": 200,
		"?actor_id=x": 400, "?target_id=x": 400, "?from=yesterday": 400, "?to=yesterday": 400,
	} {
		if w := do(r, http.MethodGet, "/audit-log"+query, "", ""); w.Code != want {
			t.Errorf("%q = %d %s, want %d", query, w.Code, w.Body, want)
		}
	}
}
