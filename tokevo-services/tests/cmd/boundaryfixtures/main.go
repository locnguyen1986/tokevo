package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

const platformOnlyUserID = 900900

func platformOnlyAddress() string {
	preview := previewEmail()
	if at := strings.LastIndex(preview, "@"); at > 0 && at < len(preview)-1 {
		return "boundary-platform-only" + preview[at:]
	}
	return "boundary-platform-only@corp.test"
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "boundaryfixtures: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	gateway := envOr("TEST_LLM_API_URL", "http://localhost:8080")
	dsn := envOr("BOUNDARY_FIXTURES_DSN",
		"postgres://tokevo:jan_password@localhost:5432/tokevo?sslmode=disable")
	secret := os.Getenv("JWT_SIGNING_SECRET")
	if strings.TrimSpace(secret) == "" {
		return fmt.Errorf("JWT_SIGNING_SECRET is required to mint the platform-only token")
	}

	adminToken, err := previewLogin(gateway)
	if err != nil {
		return fmt.Errorf("preview login: %w", err)
	}
	if err := bootstrap(gateway, adminToken); err != nil {
		return fmt.Errorf("bootstrap admin into core: %w", err)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return fmt.Errorf("ping db: %w", err)
	}

	authSchema := envOr("TOKEVO_AUTH_DB_SCHEMA", "tokevo_auth")
	coreSchema := envOr("TOKEVO_CORE_DB_SCHEMA", "llm_api")

	ownedOrg, ownerID, err := ensureOwnedOrg(gateway, adminToken)
	if err != nil {
		return fmt.Errorf("owned org: %w", err)
	}
	orphanOrg, err := ensureOrphanOrg(gateway, adminToken, db, coreSchema)
	if err != nil {
		return fmt.Errorf("orphan org: %w", err)
	}
	if err := ensurePlatformOnlyUser(db, authSchema, coreSchema); err != nil {
		return fmt.Errorf("platform-only user: %w", err)
	}
	if err := waitForOwnerGrant(db, authSchema, ownedOrg, ownerID); err != nil {
		return fmt.Errorf("owner rbac grant: %w", err)
	}
	version, err := rbacVersion(db, authSchema)
	if err != nil {
		return fmt.Errorf("rbac version: %w", err)
	}
	platformOnly, err := mintToken(secret, platformOnlyUserID, platformOnlyAddress(), version)
	if err != nil {
		return fmt.Errorf("mint platform-only token: %w", err)
	}

	fmt.Printf("export TEST_ACCESS_TOKEN=%q\n", adminToken)
	fmt.Printf("export E2E_PLATFORM_ONLY_TOKEN=%q\n", platformOnly)
	fmt.Printf("export E2E_OWNED_ORG_ID=%d\n", ownedOrg)
	fmt.Printf("export E2E_ORPHAN_ORG_ID=%d\n", orphanOrg)
	return nil
}

func bootstrap(gateway, token string) error {
	req, err := http.NewRequest(http.MethodPost,
		strings.TrimRight(gateway, "/")+"/v1/me/bootstrap", strings.NewReader("{}"))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("bootstrap returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func previewLogin(gateway string) (string, error) {
	resp, err := http.Post(strings.TrimRight(gateway, "/")+"/auth/preview-login",
		"application/json", strings.NewReader("{}"))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("preview-login returned %d: %s (is the stack in preview-auth mode?)",
			resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.AccessToken == "" {
		return "", fmt.Errorf("preview-login gave no access_token: %s", strings.TrimSpace(string(body)))
	}
	return out.AccessToken, nil
}

func ensureOwnedOrg(gateway, token string) (int64, int64, error) {
	orgs, err := listOrgs(gateway, token)
	if err != nil {
		return 0, 0, err
	}
	for _, o := range orgs {
		if o.OwnerID != nil && *o.OwnerID > 0 {
			return o.ID, *o.OwnerID, nil
		}
	}
	id, err := createOrg(gateway, token, "E2E Owned", previewEmail())
	if err != nil {
		return 0, 0, err
	}
	orgs, err = listOrgs(gateway, token)
	if err != nil {
		return 0, 0, err
	}
	for _, o := range orgs {
		if o.ID == id && o.OwnerID != nil {
			return id, *o.OwnerID, nil
		}
	}
	return 0, 0, fmt.Errorf("organization %d was created without an owner", id)
}

func waitForOwnerGrant(db *sql.DB, authSchema string, orgID, ownerID int64) error {
	query := fmt.Sprintf(`
SELECT EXISTS (
  SELECT 1 FROM %s.rbac_assignments
  WHERE principal_kind = 'user' AND principal_id = $1::text
    AND scope_kind = 'org' AND scope_id = $2
)`, authSchema)
	deadline := time.Now().Add(30 * time.Second)
	for {
		var present bool
		if err := db.QueryRow(query, ownerID, orgID).Scan(&present); err != nil {
			return fmt.Errorf("check owner grant: %w", err)
		}
		if present {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf(
				"user %d never received an org-scope RBAC grant for organization %d within 30s "+
					"(the core -> auth outbox mirror did not land; is the service token seeded?)",
				ownerID, orgID)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func ensureOrphanOrg(gateway, token string, db *sql.DB, coreSchema string) (int64, error) {
	orgs, err := listOrgs(gateway, token)
	if err != nil {
		return 0, err
	}
	for _, o := range orgs {
		if o.OwnerID == nil || *o.OwnerID == 0 {
			return o.ID, nil
		}
	}
	id, err := createOrg(gateway, token, "E2E Orphan", previewEmail())
	if err != nil {
		return 0, err
	}
	query := fmt.Sprintf("UPDATE %s.organizations SET owner_id = NULL WHERE id = $1", coreSchema)
	if _, err := db.Exec(query, id); err != nil {
		return 0, fmt.Errorf("clear owner: %w", err)
	}
	return id, nil
}

type orgRow struct {
	ID      int64  `json:"id"`
	OwnerID *int64 `json:"owner_id"`
}

func listOrgs(gateway, token string) ([]orgRow, error) {
	req, err := http.NewRequest(http.MethodGet,
		strings.TrimRight(gateway, "/")+"/v1/admin/organizations?include_archived=false", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list organizations returned %d: %s",
			resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Data []orgRow `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func createOrg(gateway, token, name, ownerEmail string) (int64, error) {
	payload, err := json.Marshal(map[string]any{
		"name":        fmt.Sprintf("%s %d", name, time.Now().UnixNano()),
		"owner_email": ownerEmail,
	})
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequest(http.MethodPost,
		strings.TrimRight(gateway, "/")+"/v1/admin/organizations", bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("create organization returned %d: %s",
			resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Data orgRow `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return 0, err
	}
	return out.Data.ID, nil
}

func ensurePlatformOnlyUser(db *sql.DB, authSchema, coreSchema string) error {
	for _, schema := range []string{authSchema, coreSchema} {
		query := fmt.Sprintf(`
INSERT INTO %s.users (id, auth_provider, issuer, subject, username, email, name)
VALUES ($1, 'preview_local', 'preview_local', 'boundary-platform-only', 'boundary-platform-only', $2, 'Boundary Platform Only')
ON CONFLICT (id) DO NOTHING`, schema)
		if _, err := db.Exec(query, platformOnlyUserID, platformOnlyAddress()); err != nil {
			return fmt.Errorf("insert user into %s: %w", schema, err)
		}
	}
	grant := fmt.Sprintf(`
INSERT INTO %s.rbac_assignments (public_id, principal_kind, principal_id, role_id, scope_kind, scope_id)
SELECT 'rba_boundary_platform_only', 'user', $1::text, id, 'platform', NULL
FROM %s.rbac_role_definitions
WHERE scope_kind = 'platform' AND name = 'admin'
ON CONFLICT DO NOTHING`, authSchema, authSchema)
	if _, err := db.Exec(grant, platformOnlyUserID); err != nil {
		return fmt.Errorf("grant platform admin: %w", err)
	}
	invite := fmt.Sprintf(`
INSERT INTO %s.invite_requests (id, email, status, reviewed_at)
VALUES ('inv_boundary_platform_only', $1, 'approved', now())
ON CONFLICT (id) DO UPDATE SET status = 'approved', deleted_at = NULL`, authSchema)
	if _, err := db.Exec(invite, platformOnlyAddress()); err != nil {
		return fmt.Errorf("seed access invite: %w", err)
	}
	clear := fmt.Sprintf("DELETE FROM %s.memberships WHERE user_id = $1", authSchema)
	if _, err := db.Exec(clear, platformOnlyUserID); err != nil {
		return fmt.Errorf("clear memberships: %w", err)
	}
	bump := fmt.Sprintf(
		"UPDATE %s.rbac_meta SET schema_version = schema_version + 1 WHERE id = 1", authSchema)
	if _, err := db.Exec(bump); err != nil {
		return fmt.Errorf("bump rbac version: %w", err)
	}
	return nil
}

func rbacVersion(db *sql.DB, authSchema string) (int64, error) {
	query := fmt.Sprintf(
		"SELECT COALESCE(schema_version, 1) FROM %s.rbac_meta WHERE id = 1", authSchema)
	var v int64
	err := db.QueryRow(query).Scan(&v)
	if err == sql.ErrNoRows {
		return 1, nil
	}
	return v, err
}

func mintToken(secret string, userID int64, email string, rbacVer int64) (string, error) {
	jti := make([]byte, 16)
	if _, err := rand.Read(jti); err != nil {
		return "", err
	}
	now := time.Now().UTC()
	claims := map[string]any{
		"sub":                               fmt.Sprintf("%d", userID),
		"iss":                               envOr("JWT_ISSUER", "tokevo"),
		"iat":                               now.Unix(),
		"exp":                               now.Add(2 * time.Hour).Unix(),
		"jti":                               hex.EncodeToString(jti),
		"email":                             email,
		"roles":                             []string{"admin"},
		"tokevo.principal.type":             "user",
		"tokevo.principal.organization_id":  0,
		"tokevo.rbac_version":               rbacVer,
		"tokevo.token.lightweight":          true,
		"tokevo.token.policy_embedded":      false,
		"tokevo.token.permission_embedded":  false,
		"tokevo.token.organization_claimed": false,
	}
	header, err := json.Marshal(map[string]string{"alg": "HS256", "typ": "JWT"})
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString(header) + "." + enc.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signing))
	return signing + "." + enc.EncodeToString(mac.Sum(nil)), nil
}

func previewEmail() string { return envOr("PREVIEW_AUTH_EMAIL", "dev@tokevo.local") }

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
