package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	authdatabase "tokevo/auth/internal/infrastructure/database"
)

func TestInferenceKeyCannotMintManagementKey(t *testing.T) {
	dsn := os.Getenv("TOKEVO_AUTH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TOKEVO_AUTH_TEST_DB_DSN not set")
	}
	schema := "keyclass_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := authdatabase.RunMigrations(ctx, authdatabase.Config{DSN: dsn, Schema: schema}); err != nil {
		t.Fatal(err)
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	db, err := sql.Open("pgx", dsn+sep+"search_path="+schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(fmt.Sprintf(`DROP SCHEMA %q CASCADE`, schema)); _ = db.Close() })

	var orgID int64
	if err := db.QueryRow(`INSERT INTO organizations(public_id,name) VALUES('org_0000000000000201','Acme') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	var ownerID int64
	if err := db.QueryRow(`INSERT INTO users(issuer,subject,email,name,active_organization_id) VALUES('tokevo-auth','owner','owner@example.invalid','owner',$1) RETURNING id`, orgID).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO memberships(organization_id,user_id,role_name,status) VALUES($1,$2,'owner','active')`, orgID, ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO rbac_assignments(public_id,principal_kind,principal_id,role_id,scope_kind,scope_id,organization_id)
SELECT 'rba_'||replace(gen_random_uuid()::text,'-',''),'user',$1::text,r.id,'org',$2,$2
FROM rbac_role_definitions r WHERE r.name='owner' AND r.scope_kind='org' AND r.organization_id IS NULL`, fmt.Sprint(ownerID), orgID); err != nil {
		t.Fatal(err)
	}

	cfg := Config{DBDSN: dsn, DBSchema: schema, JWTSecret: "test-only-signing-secret", JWTIssuer: "tokevo-auth", EncryptionSecret: "0123456789abcdef0123456789abcdef"}
	router, err := NewRouter(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	session := func(subject string) string {
		tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"type": "access", "iss": "tokevo-auth", "sub": subject, "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(cfg.JWTSecret))
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	type cred struct{ bearer, apiKey string }
	call := func(c cred, method, path, body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if c.bearer != "" {
			req.Header.Set("Authorization", "Bearer "+c.bearer)
		}
		if c.apiKey != "" {
			req.Header.Set("X-API-Key", c.apiKey)
		}
		router.ServeHTTP(rec, req)
		out := map[string]any{}
		if rec.Body.Len() > 0 {
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
		}
		return rec.Code, out
	}
	ownerSession := cred{bearer: session("owner")}

	mint := func(by cred, name, kind string) (int, map[string]any) {
		body := fmt.Sprintf(`{"name":%q,"kind":%q}`, name, kind)
		return call(by, http.MethodPost, "/auth/api-keys", body)
	}
	secretOf := func(body map[string]any) string {
		s, _ := body["key"].(string)
		return s
	}

	code, body := mint(ownerSession, "owner-inference", "inference")
	if code != http.StatusCreated || body["kind"] != "inference" {
		t.Fatalf("session mint inference = %d %v", code, body)
	}
	inferenceKey := cred{apiKey: secretOf(body)}
	if inferenceKey.apiKey == "" {
		t.Fatalf("no inference secret returned: %v", body)
	}
	code, body = mint(ownerSession, "owner-management", "management")
	if code != http.StatusCreated || body["kind"] != "management" {
		t.Fatalf("session mint management = %d %v", code, body)
	}
	managementKey := cred{apiKey: secretOf(body)}
	if managementKey.apiKey == "" {
		t.Fatalf("no management secret returned: %v", body)
	}

	code, body = mint(inferenceKey, "escalation", "management")
	if code != http.StatusForbidden || body["code"] != "inference_key_cannot_mint_management" {
		t.Fatalf("inference key minting management = %d %v, want 403 inference_key_cannot_mint_management", code, body)
	}

	if code, body := mint(inferenceKey, "inference-sibling", "inference"); code != http.StatusCreated || body["kind"] != "inference" {
		t.Fatalf("inference key minting inference = %d %v, want 201", code, body)
	}
	if code, body := mint(managementKey, "management-rotation", "management"); code != http.StatusCreated || body["kind"] != "management" {
		t.Fatalf("management key minting management (rotation) = %d %v, want 201", code, body)
	}

	if _, err := db.Exec(`INSERT INTO rbac_assignments(public_id,principal_kind,principal_id,role_id,scope_kind)
SELECT 'rba_'||replace(gen_random_uuid()::text,'-',''),'user',$1::text,r.id,'platform'
FROM rbac_role_definitions r WHERE r.name='admin' AND r.scope_kind='platform' AND r.organization_id IS NULL`, fmt.Sprint(ownerID)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/auth/admin/invites"},
		{http.MethodPost, "/auth/admin/invites/ensure-approved"},
		{http.MethodGet, "/auth/rbac/assignments"},
		{http.MethodPost, "/auth/rbac/assignments"},
		{http.MethodDelete, "/auth/rbac/assignments/rba_none"},
		{http.MethodGet, "/auth/rbac/roles"},
		{http.MethodGet, "/auth/service-tokens"},
		{http.MethodPost, "/auth/service-tokens"},
		{http.MethodGet, "/auth/service-accounts"},
		{http.MethodPost, "/auth/service-accounts"},
	} {
		for _, prefix := range []string{"", "/api"} {
			code, body := call(inferenceKey, tc.method, prefix+tc.path, `{}`)
			if code != http.StatusForbidden || body["code"] != "inference_key_on_management_route" {
				t.Errorf("inference key %s %s%s = %d %v, want 403 inference_key_on_management_route", tc.method, prefix, tc.path, code, body)
			}
		}
		for name, by := range map[string]cred{"session": ownerSession, "management key": managementKey} {
			if code, body := call(by, tc.method, tc.path, `{}`); code == http.StatusForbidden || code == http.StatusUnauthorized {
				t.Errorf("%s %s %s = %d %v, want it past the credential check", name, tc.method, tc.path, code, body)
			}
		}
	}
	if code, body := call(inferenceKey, http.MethodGet, "/auth/rbac/snapshot", ""); code != http.StatusOK {
		t.Errorf("inference key reading its own permissions = %d %v, want 200", code, body)
	}
}
