package httpapi

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"tokevo/auth/internal/application"
	authpostgres "tokevo/auth/internal/repository/postgres"
)

func newTestAPIKeyServiceForDispatch() *application.APIKeyService {
	return application.NewAPIKeyService(nil, application.APIKeyConfig{})
}

func TestSplitAPIKeyActionAcceptsAgent(t *testing.T) {
	for _, tc := range []struct {
		remainder  string
		wantID     string
		wantAction string
		wantShaped bool
	}{
		{"abc/agent", "abc", "agent", true},
		{"abc/agent/", "abc", "agent", true},
		{"abc/AGENT", "", "", false},
		{"abc/agent/extra", "", "", false},
		{"abc/agents", "", "", false},
	} {
		gotID, gotAction, gotShaped := splitAPIKeyAction(tc.remainder)
		if gotID != tc.wantID || gotAction != tc.wantAction || gotShaped != tc.wantShaped {
			t.Errorf("splitAPIKeyAction(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.remainder, gotID, gotAction, gotShaped, tc.wantID, tc.wantAction, tc.wantShaped)
		}
	}
}

func TestAgentRoutesAreClaimedBeforeTheIDShapes(t *testing.T) {
	authz := newAuthorizer("", false, nil)
	svc := newTestAPIKeyServiceForDispatch()
	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/auth/api-keys/agents", http.StatusUnauthorized},
		{http.MethodGet, "/api/auth/api-keys/agents", http.StatusUnauthorized},
		{http.MethodPut, "/auth/api-keys/abc/agent", http.StatusUnauthorized},
		{http.MethodPost, "/auth/api-keys/abc/agent", 0},
		{http.MethodDelete, "/auth/api-keys/agents", 0},
	} {
		c, rec := dispatchCtx(tc.method, tc.path)
		handled := handleAPIKeyRoutes(c, authz, svc, nil)
		if tc.want == 0 {
			if handled {
				t.Errorf("%s %s: expected the dispatcher to decline", tc.method, tc.path)
			}
			continue
		}
		if !handled || rec.Code != tc.want {
			t.Errorf("%s %s: handled=%v code=%d, want handled with %d", tc.method, tc.path, handled, rec.Code, tc.want)
		}
	}
}

func TestProjectAgentAssignmentsGroupsCountsAndRedacts(t *testing.T) {
	now := time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC)
	revokedAt := now.Add(-time.Hour)
	disabledAt := now.Add(-2 * time.Hour)
	keys := []authpostgres.AgentKeyView{
		{ID: "k1", Name: "Dev key", Kind: "inference", OwnerUserID: 7, OwnerEmail: "me@example.com", AgentType: "claude_code", AgentKey: "claude_code", AgentRevision: 1, ExpiresAt: now.Add(time.Hour)},
		{ID: "k2", Name: "Avery's key", Kind: "inference", OwnerUserID: 8, OwnerEmail: "avery@example.com", AgentType: "claude_code", AgentKey: "claude_code", AgentRevision: 3, ExpiresAt: now.Add(time.Hour)},
		{ID: "k3", Name: "Old key", Kind: "inference", OwnerUserID: 8, AgentType: "claude_code", AgentKey: "claude_code", AgentRevision: 1, RevokedAt: &revokedAt, ExpiresAt: now.Add(time.Hour)},
		{ID: "k4", Name: "Support", Kind: "inference", OwnerUserID: 9, AgentType: "custom", AgentLabel: "Support assistant", AgentKey: "custom:0123456789abcdef", AgentRevision: 1, ExpiresAt: now.Add(time.Hour)},
		{ID: "k5", Name: "Test key", Kind: "inference", OwnerUserID: 7, ExpiresAt: now.Add(time.Hour)},
		{ID: "k6", Name: "Jordan's key", Kind: "inference", OwnerUserID: 10, ExpiresAt: now.Add(time.Hour)},
		{ID: "k7", Name: "Laptop key", Kind: "inference", OwnerUserID: 8, AgentType: "claude_code", AgentKey: "claude_code", AgentRevision: 2, ExpiresAt: now.Add(-24 * time.Hour)},
		{ID: "k8", Name: "Paused key", Kind: "inference", OwnerUserID: 7, DisabledAt: &disabledAt, ExpiresAt: now.Add(time.Hour)},
	}
	historical := []authpostgres.AgentIdentityView{
		{AgentKey: "claude_code", AgentType: "claude_code", LastAssignedAt: now},
		{AgentKey: "custom:fedcba9876543210", AgentType: "custom", AgentLabel: "Research bot", LastAssignedAt: now.Add(-48 * time.Hour)},
	}

	redacted := projectAgentAssignments("org", 42, 7, false, false, keys, historical, now)
	if redacted.CanViewIdentities {
		t.Fatal("must report redaction")
	}
	if len(redacted.Agents) != 2 {
		t.Fatalf("expected two agents, got %d", len(redacted.Agents))
	}
	claude := redacted.Agents[0]
	if claude.AgentID != "claude_code" || claude.Label != "Claude Code" || claude.LinkedKeys != 2 || claude.ExpiredKeys != 1 || claude.RevokedKeys != 1 || claude.DisabledKeys != 0 || claude.LinkedOwners != 2 {
		t.Fatalf("claude_code group = %+v", claude)
	}
	if len(claude.Keys) != 1 || claude.Keys[0].ID != "k1" || !claude.Keys[0].Own {
		t.Fatalf("a redacted caller sees only their own keys, got %+v", claude.Keys)
	}
	custom := redacted.Agents[1]
	if custom.Label != "Support assistant" || custom.LinkedKeys != 1 || len(custom.Keys) != 0 {
		t.Fatalf("custom group = %+v", custom)
	}
	if redacted.Unassigned.LinkedKeys != 2 || redacted.Unassigned.DisabledKeys != 1 || redacted.Unassigned.LinkedOwners != 2 || len(redacted.Unassigned.Keys) != 1 || redacted.Unassigned.Keys[0].ID != "k5" || redacted.Unassigned.InactiveKeysOmitted != 1 {
		t.Fatalf("unassigned = %+v", redacted.Unassigned)
	}
	if len(redacted.Historical) != 1 || redacted.Historical[0].AgentID != "custom:fedcba9876543210" || redacted.Historical[0].Label != "Research bot" {
		t.Fatalf("historical must list only retired identities, got %+v", redacted.Historical)
	}

	full := projectAgentAssignments("org", 42, 7, true, false, keys, historical, now)
	if !full.CanViewIdentities || len(full.Agents[0].Keys) != 2 || full.Agents[0].Keys[0].ID != "k2" || full.Agents[0].Keys[0].OwnerEmail != "avery@example.com" || full.Agents[0].Keys[1].ID != "k1" {
		t.Fatalf("org.admin projection = %+v", full.Agents[0].Keys)
	}
	if full.Agents[0].KeysOmitted != 0 || full.Agents[0].InactiveKeysOmitted != 2 {
		t.Fatalf("omitted counts = %d active, %d inactive", full.Agents[0].KeysOmitted, full.Agents[0].InactiveKeysOmitted)
	}
	if len(full.Catalog) != 4 || full.Catalog[3] != "custom" {
		t.Fatalf("catalog = %v", full.Catalog)
	}

	withInactive := projectAgentAssignments("org", 42, 7, true, true, keys, historical, now)
	got := withInactive.Agents[0].Keys
	if len(got) != 4 || got[0].ID != "k2" || got[1].ID != "k1" || got[2].ID != "k3" || got[2].Status != "revoked" || got[3].ID != "k7" || got[3].Status != "expired" {
		t.Fatalf("include_inactive projection = %+v", got)
	}
	longAgo := now.Add(-30 * 24 * time.Hour)
	stale := append([]authpostgres.AgentKeyView{}, keys...)
	stale = append(stale, authpostgres.AgentKeyView{ID: "k9", Name: "Rotated key", Kind: "inference", OwnerUserID: 8, AgentType: "claude_code", AgentKey: "claude_code", AgentRevision: 1, RevokedAt: &longAgo, ExpiresAt: now.Add(365 * 24 * time.Hour)})
	ordered := projectAgentAssignments("org", 42, 7, true, true, stale, historical, now).Agents[0].Keys
	if len(ordered) != 5 || ordered[2].ID != "k3" || ordered[3].ID != "k7" || ordered[4].ID != "k9" {
		t.Fatalf("inactive ordering must follow the status-change time, got %v", []string{ordered[2].ID, ordered[3].ID, ordered[4].ID})
	}
	yesterday := now.Add(-24 * time.Hour)
	stale = append(stale, authpostgres.AgentKeyView{ID: "k10", Name: "Lapsed then revoked", Kind: "inference", OwnerUserID: 8, AgentType: "claude_code", AgentKey: "claude_code", AgentRevision: 1, RevokedAt: &yesterday, ExpiresAt: now.Add(-14 * 24 * time.Hour)})
	ordered = projectAgentAssignments("org", 42, 7, true, true, stale, historical, now).Agents[0].Keys
	if len(ordered) != 6 || ordered[2].ID != "k3" || ordered[3].ID != "k7" || ordered[4].ID != "k10" || ordered[4].Status != "revoked" || ordered[5].ID != "k9" {
		t.Fatalf("a revoked key that had already expired orders by its expiry, got %v", []string{ordered[2].ID, ordered[3].ID, ordered[4].ID, ordered[5].ID})
	}
	if withInactive.Agents[0].InactiveKeysOmitted != 0 || withInactive.Agents[0].LinkedKeys != 2 {
		t.Fatalf("include_inactive must not change the counts: %+v", withInactive.Agents[0])
	}
	if len(withInactive.Unassigned.Keys) != 3 || withInactive.Unassigned.Keys[2].ID != "k8" || withInactive.Unassigned.Keys[2].Status != "disabled" {
		t.Fatalf("unassigned with inactive = %+v", withInactive.Unassigned.Keys)
	}
}

func TestProjectAgentAssignmentsCapsEachKeyClass(t *testing.T) {
	now := time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC)
	var keys []authpostgres.AgentKeyView
	for i := 0; i < 150; i++ {
		keys = append(keys, authpostgres.AgentKeyView{ID: fmt.Sprintf("a%03d", i), Name: fmt.Sprintf("active-%03d", 149-i), Kind: "inference", OwnerUserID: int64(1 + i%3), ExpiresAt: now.Add(time.Hour)})
	}
	for i := 0; i < 120; i++ {
		keys = append(keys, authpostgres.AgentKeyView{ID: fmt.Sprintf("e%03d", i), Name: fmt.Sprintf("expired-%03d", i), Kind: "inference", OwnerUserID: 1, ExpiresAt: now.Add(-time.Duration(i+1) * 24 * time.Hour)})
	}

	def := projectAgentAssignments("org", 42, 1, true, false, keys, nil, now)
	u := def.Unassigned
	if u.LinkedKeys != 150 || u.ExpiredKeys != 120 || u.LinkedOwners != 3 {
		t.Fatalf("counts = %+v", u)
	}
	if len(u.Keys) != maxProjectedKeysPerClass || u.KeysOmitted != 50 || u.InactiveKeysOmitted != 120 {
		t.Fatalf("default listing = %d keys, %d active omitted, %d inactive omitted", len(u.Keys), u.KeysOmitted, u.InactiveKeysOmitted)
	}
	if u.Keys[0].Name != "active-000" || u.Keys[99].Name != "active-099" {
		t.Fatalf("active keys must be ordered by name: first %q, last %q", u.Keys[0].Name, u.Keys[99].Name)
	}

	all := projectAgentAssignments("org", 42, 1, true, true, keys, nil, now).Unassigned
	if len(all.Keys) != 2*maxProjectedKeysPerClass || all.KeysOmitted != 50 || all.InactiveKeysOmitted != 20 {
		t.Fatalf("include_inactive listing = %d keys, %d active omitted, %d inactive omitted", len(all.Keys), all.KeysOmitted, all.InactiveKeysOmitted)
	}
	if all.Keys[100].ID != "e000" || all.Keys[100].Status != "expired" || all.Keys[199].ID != "e099" {
		t.Fatalf("inactive keys must follow the active ones, most recently expired first: got %q … %q", all.Keys[100].ID, all.Keys[199].ID)
	}
	if all.LinkedKeys != 150 || all.ExpiredKeys != 120 {
		t.Fatalf("listing must not change the counts: %+v", all)
	}
}
