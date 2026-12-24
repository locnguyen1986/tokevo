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

func TestAllowedIPsOverHTTP(t *testing.T) {
	dsn := os.Getenv("TOKEVO_AUTH_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TOKEVO_AUTH_TEST_DB_DSN not set")
	}
	schema := "allowed_ips_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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
	var orgID, userID int64
	if err := db.QueryRow(`INSERT INTO organizations(public_id,name) VALUES('org_0000000000000101','Acme') RETURNING id`).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO users(issuer,subject,email,name,active_organization_id) VALUES('tokevo-auth','owner','owner@example.invalid','owner',$1) RETURNING id`, orgID).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO memberships(organization_id,user_id,role_name,status) VALUES($1,$2,'owner','active')`, orgID, userID); err != nil {
		t.Fatal(err)
	}
	cfg := Config{DBDSN: dsn, DBSchema: schema, JWTSecret: "test-only-signing-secret", JWTIssuer: "tokevo-auth", EncryptionSecret: "0123456789abcdef0123456789abcdef"}
	router, err := NewRouter(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	session, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"type": "access", "iss": "tokevo-auth", "sub": "owner", "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(cfg.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	call := func(credential, from, method, path, body string) (int, map[string]any) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+credential)
		if from != "" {
			req.Header.Set("X-Forwarded-For", from)
		}
		router.ServeHTTP(rec, req)
		out := map[string]any{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	mint := func(body string) (string, string) {
		t.Helper()
		code, out := call(session, "", http.MethodPost, "/api/auth/api-keys", body)
		if code != 201 {
			t.Fatalf("create %s = %d %v", body, code, out)
		}
		return out["id"].(string), out["key"].(string)
	}
	identity := func(key, from string) (int, any) {
		t.Helper()
		code, out := call(key, from, http.MethodGet, "/api/auth/identity", "")
		return code, out["code"]
	}

	id, key := mint(fmt.Sprintf(`{"name":"server","organization_id":%d,"allowed_ips":["203.0.113.0/24"]}`, orgID))
	path := "/api/auth/api-keys/" + id
	if code, _ := identity(key, "203.0.113.7"); code != 200 {
		t.Fatalf("inside the range = %d", code)
	}
	for _, from := range []string{"198.51.100.4", "2001:db8::1", "nonsense"} {
		if code, reason := identity(key, from); code != 403 || reason != "ip_not_allowed" {
			t.Fatalf("from %s = %d %v", from, code, reason)
		}
	}
	if code, out := call(key, "198.51.100.4", http.MethodPost, "/api/auth/validate-api-key", `{"api_key":"`+key+`"}`); code != 403 || out["code"] != "ip_not_allowed" {
		t.Fatalf("validate from outside = %d %v", code, out)
	}
	if code, out := call(key, "198.51.100.4", http.MethodPost, "/api/auth/authorize", `{}`); code != 403 || out["code"] != "ip_not_allowed" {
		t.Fatalf("authorize from outside = %d %v", code, out)
	}
	if code, out := call(key, "198.51.100.4", http.MethodGet, "/api/auth/api-keys", ""); code != 403 || out["code"] != "ip_not_allowed" {
		t.Fatalf("list from outside = %d %v", code, out)
	}
	if code, out := call(key, "203.0.113.7", http.MethodPatch, path, `{"allowed_ips":[]}`); code != 403 || out["code"] != "inference_key_cannot_change_allowed_ips" {
		t.Fatalf("a key lifting its own limit = %d %v", code, out)
	}
	for _, body := range []string{`{}`, `{"allowed_ips":["office"]}`, `{"allowed_ips":["0.0.0.0/0"]}`} {
		if code, out := call(session, "", http.MethodPatch, path, body); code != 400 || out["code"] != "invalid_allowed_ips" {
			t.Fatalf("patch %s = %d %v", body, code, out)
		}
	}
	code, out := call(session, "", http.MethodPatch, path, `{"allowed_ips":["198.51.100.4"]}`)
	if code != 200 || fmt.Sprint(out["allowed_ips"]) != "[198.51.100.4]" || out["key"] != nil {
		t.Fatalf("patch = %d %v", code, out)
	}
	if code, _ := identity(key, "198.51.100.4"); code != 200 {
		t.Fatalf("the new address = %d", code)
	}
	if code, _ := identity(key, "203.0.113.7"); code != 403 {
		t.Fatalf("the old range = %d", code)
	}
	code, out = call(session, "203.0.113.50", http.MethodGet, "/api/auth/api-keys", "")
	if code != 200 || out["caller_ip"] != "203.0.113.50" || fmt.Sprint(out["items"].([]any)[0].(map[string]any)["allowed_ips"]) != "[198.51.100.4]" {
		t.Fatalf("list = %d %v", code, out)
	}
	_, manager := mint(fmt.Sprintf(`{"name":"terraform","kind":"management","organization_id":%d}`, orgID))
	if code, out := call(manager, "", http.MethodPatch, path, `{"allowed_ips":[]}`); code != 200 || out["allowed_ips"] != nil {
		t.Fatalf("management key clears the list = %d %v", code, out)
	}
	if code, _ := identity(key, "203.0.113.7"); code != 200 {
		t.Fatalf("no list accepts any address = %d", code)
	}
}
