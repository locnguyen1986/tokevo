package boundary_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/locnguyen1986/tokevo/tests/e2e/internal/testclient"
)

func TestOrganizationsListRequiresAuth(t *testing.T) {
	testclient.SkipIfNoAPI(t)

	resp, body := testclient.Do(t, http.MethodGet, testclient.BaseURL+"/v1/admin/organizations", nil, "none")
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("anonymous org listing must not be served: got %d: %s", resp.StatusCode, body)
	}
}

func TestSetOrgOwnerEndpointIsMounted(t *testing.T) {
	testclient.SkipIfNoAuth(t)

	resp, body := testclient.Post(t, "/v1/admin/organizations/0/owner", map[string]any{
		"email": "nobody@example.com",
	})
	if resp.StatusCode == http.StatusNotFound && isRouteMissing(body) {
		t.Fatalf("POST /v1/admin/organizations/:id/owner is not registered: %s", body)
	}
}

func TestImpersonateOwnerEndpointIsMounted(t *testing.T) {
	testclient.SkipIfNoAuth(t)

	resp, body := testclient.Post(t, "/v1/admin/organizations/0/impersonate-owner", nil)
	if resp.StatusCode == http.StatusNotFound && isRouteMissing(body) {
		t.Fatalf("POST /v1/admin/organizations/:id/impersonate-owner is not registered: %s", body)
	}
}

func TestActiveOrgMembersIsMounted(t *testing.T) {
	testclient.SkipIfNoAuth(t)

	resp, body := testclient.Get(t, "/v1/admin/active-org/members")
	if resp.StatusCode == http.StatusNotFound && isRouteMissing(body) {
		t.Fatalf("GET /v1/admin/active-org/members is not registered: %s", body)
	}
}

func TestSingletonOrganizationSurfaceIsGone(t *testing.T) {
	testclient.SkipIfNoAuth(t)

	for _, path := range []string{
		"/v1/admin/organization/members",
		"/v1/admin/organization/settings",
	} {
		resp, body := testclient.Get(t, path)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s must be retired, got %d: %s", path, resp.StatusCode, body)
		}
	}
}

func TestEveryOrganizationHasAnOwner(t *testing.T) {
	testclient.SkipIfNoAuth(t)

	resp, body := testclient.Get(t, "/v1/admin/organizations?include_archived=false")
	if resp.StatusCode == http.StatusForbidden {
		t.Skip("token is not a platform admin; cannot list organizations")
	}
	testclient.RequireStatus(t, resp, http.StatusOK, body)

	var payload struct {
		Data []struct {
			ID      int    `json:"id"`
			Name    string `json:"name"`
			OwnerID *int   `json:"owner_id"`
		} `json:"data"`
	}
	testclient.ParseJSONInto(t, body, &payload)
	if len(payload.Data) == 0 {
		t.Skip("no organizations on this stack")
	}
	fixture := strings.TrimSpace(os.Getenv("E2E_ORPHAN_ORG_ID"))
	for _, org := range payload.Data {
		if fixture != "" && strconv.Itoa(org.ID) == fixture {
			continue
		}
		if org.OwnerID == nil || *org.OwnerID == 0 {
			t.Errorf("organization %d (%q) has no owner — it cannot be administered or impersonated", org.ID, org.Name)
		}
	}
}

func TestImpersonateOwnerRefusesOrphanedOrg(t *testing.T) {
	testclient.SkipIfNoAuth(t)
	orgID := os.Getenv("E2E_ORPHAN_ORG_ID")
	if orgID == "" {
		t.Skip("E2E_ORPHAN_ORG_ID not set; skipping the orphaned-org refusal")
	}

	resp, body := testclient.Post(t, "/v1/admin/organizations/"+orgID+"/impersonate-owner", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for an ownerless org, got %d: %s", resp.StatusCode, body)
	}
	parsed := testclient.ParseJSON(t, body)
	if parsed["error"] != "no_owner" {
		t.Fatalf("expected the no_owner error code, got %s", body)
	}
}

func TestHardWallRefusesPlatformOnlyTokenAtOrgScope(t *testing.T) {
	testclient.SkipIfNoAPI(t)
	token := os.Getenv("E2E_PLATFORM_ONLY_TOKEN")
	if token == "" {
		t.Skip("E2E_PLATFORM_ONLY_TOKEN not set; skipping the hard-wall denial (a platform admin with NO org membership is required)")
	}

	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/v1/admin/active-org/members", nil},
		{http.MethodGet, "/v1/admin/active-org/settings", nil},
		{http.MethodPut, "/v1/admin/active-org/members/1", map[string]any{"role": "admin"}},
		{http.MethodDelete, "/v1/admin/active-org/members/1", nil},
		{http.MethodPut, "/v1/admin/active-org/settings", map[string]any{"allowed_email_domains": []string{"evil.example"}}},
		{http.MethodPost, "/v1/admin/active-org/backfill", nil},
	} {
		resp, body := testclient.Do(t, tc.method, testclient.BaseURL+tc.path, tc.body, token)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: platform standing must not satisfy an org-scoped check, got %d: %s",
				tc.method, tc.path, resp.StatusCode, body)
		}
	}
}

func TestHardWallRefusesPlatformOnlyTokenWritingOrgScopedRBAC(t *testing.T) {
	testclient.SkipIfNoAPI(t)
	token := os.Getenv("E2E_PLATFORM_ONLY_TOKEN")
	orgID := os.Getenv("E2E_OWNED_ORG_ID")
	if token == "" || orgID == "" {
		t.Skip("E2E_PLATFORM_ONLY_TOKEN and E2E_OWNED_ORG_ID not both set; skipping the RBAC-surface write denial")
	}
	id, err := strconv.Atoi(orgID)
	if err != nil {
		t.Fatalf("E2E_OWNED_ORG_ID is not numeric: %v", err)
	}

	resp, body := testclient.Do(t, http.MethodGet,
		testclient.BaseURL+"/v1/admin/rbac/permissions", nil, token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("a platform admin must reach the RBAC admin surface, got %d: %s", resp.StatusCode, body)
	}

	resp, body = testclient.Do(t, http.MethodPost,
		testclient.BaseURL+"/v1/admin/rbac/assignments", map[string]any{
			"principal_kind": "user",
			"principal_id":   1,
			"role_id":        1,
			"scope_kind":     "org",
			"scope_id":       id,
		}, token)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a platform admin must not grant an org-scope role, got %d: %s", resp.StatusCode, body)
	}
}

func TestPlatformSurfacesStayOpenToPlatformToken(t *testing.T) {
	testclient.SkipIfNoAPI(t)
	token := os.Getenv("E2E_PLATFORM_ONLY_TOKEN")
	if token == "" {
		t.Skip("E2E_PLATFORM_ONLY_TOKEN not set; skipping the platform-still-works check")
	}

	resp, body := testclient.Do(t, http.MethodGet, testclient.BaseURL+"/v1/admin/organizations", nil, token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the platform org list must stay open to a platform admin, got %d: %s", resp.StatusCode, body)
	}
}

func TestImpersonatedOwnerPassesOrgScopedCheck(t *testing.T) {
	testclient.SkipIfNoAPI(t)
	token := os.Getenv("E2E_PLATFORM_ONLY_TOKEN")
	orgID := os.Getenv("E2E_OWNED_ORG_ID")
	if token == "" || orgID == "" {
		t.Skip("E2E_PLATFORM_ONLY_TOKEN and E2E_OWNED_ORG_ID not both set; skipping the door round-trip")
	}

	resp, body := testclient.Do(t, http.MethodPost,
		fmt.Sprintf("%s/v1/admin/organizations/%s/impersonate-owner", testclient.BaseURL, orgID), nil, token)
	testclient.RequireStatus(t, resp, http.StatusOK, body)

	var session struct {
		AccessToken string `json:"access_token"`
	}
	testclient.ParseJSONInto(t, body, &session)
	if session.AccessToken == "" {
		t.Fatalf("impersonation returned no access token: %s", body)
	}

	resp, body = testclient.Do(t, http.MethodGet,
		testclient.BaseURL+"/v1/admin/active-org/members", nil, session.AccessToken)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the impersonated owner must pass the org-scoped check the platform token failed, got %d: %s",
			resp.StatusCode, body)
	}
}

func isRouteMissing(body []byte) bool {
	parsed := map[string]any{}
	if len(body) == 0 {
		return true
	}
	_ = json.Unmarshal(body, &parsed)
	msg, _ := parsed["message"].(string)
	return msg == "" || msg == "404 page not found"
}

func TestOrgInviteSurfaceIsMounted(t *testing.T) {
	testclient.SkipIfNoAuth(t)

	resp, body := testclient.Get(t, "/v1/admin/active-org/invites")
	if resp.StatusCode == http.StatusNotFound && isRouteMissing(body) {
		t.Fatalf("GET /v1/admin/active-org/invites is not registered: %s", body)
	}
}

func TestInviteRedemptionSurfaceIsMounted(t *testing.T) {
	testclient.SkipIfNoAuth(t)

	resp, body := testclient.Get(t, "/v1/invites/tok_definitely_not_a_real_invitation")
	if resp.StatusCode == http.StatusNotFound && isRouteMissing(body) {
		t.Fatalf("GET /v1/invites/:token is not registered: %s", body)
	}
}

func TestHardWallRefusesPlatformOnlyTokenInvitingIntoAnOrg(t *testing.T) {
	testclient.SkipIfNoAPI(t)
	token := os.Getenv("E2E_PLATFORM_ONLY_TOKEN")
	if token == "" {
		t.Skip("E2E_PLATFORM_ONLY_TOKEN not set; skipping the invite-surface denial")
	}

	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/v1/admin/active-org/invites", nil},
		{http.MethodPost, "/v1/admin/active-org/invites", map[string]any{
			"email": "e2e-wall-probe@example.com", "role": "admin",
		}},
		{http.MethodDelete, "/v1/admin/active-org/invites/inv_probe", nil},
	} {
		resp, body := testclient.Do(t, tc.method, testclient.BaseURL+tc.path, tc.body, token)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: platform standing must not reach an org's invitations, got %d: %s",
				tc.method, tc.path, resp.StatusCode, body)
		}
	}
}
