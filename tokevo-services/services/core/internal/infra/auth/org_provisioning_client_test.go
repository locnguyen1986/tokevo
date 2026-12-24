package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/config"
	"tokevo/core/internal/domain/people/orgprovisioning"
)

type fakeAuthServer struct {
	mu           sync.Mutex
	intents      map[string]*storedIntent
	requests     []string
	serviceToken string
	refuse       map[string]refusal
	listStatus   int
}

type storedIntent struct {
	ID               string
	OwnerUserID      int64
	State            string
	Reason           string
	OrganizationID   int64
	BillingSubjectID string
	DeadlineAt       time.Time
	StateVersion     int64
}

type refusal struct {
	status int
	code   string
}

func newFakeAuthServer(token string) *fakeAuthServer {
	return &fakeAuthServer{
		intents:      map[string]*storedIntent{},
		serviceToken: token,
		refuse:       map[string]refusal{},
	}
}

var legalTransitions = map[string][]string{
	"REQUESTED":        {"PROVISIONED_CORE", "FAILED"},
	"PROVISIONED_CORE": {"PROVISIONED_BOTH", "FAILED"},
	"PROVISIONED_BOTH": {"ACTIVE", "BLOCKED", "FAILED"},
	"ACTIVE":           {"BLOCKED"},
	"BLOCKED":          {},
	"FAILED":           {"REQUESTED", "ABANDONED"},
	"ABANDONED":        {},
}

func (f *fakeAuthServer) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return srv
}

func (f *fakeAuthServer) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	f.mu.Unlock()

	if r.Header.Get("Authorization") != "Bearer "+f.serviceToken {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "service token is required"})
		return
	}
	const base = "/api/auth/internal/org-provisioning-intents"
	switch {
	case r.Method == http.MethodPost && r.URL.Path == base:
		var input ensureIntentRequestDTO
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			writeJSON(w, http.StatusBadRequest, nil)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, intent := range f.intents {
			if intent.OwnerUserID == input.OwnerUserID {
				writeJSON(w, http.StatusOK, intentDTO{ID: intent.ID, OwnerUserID: intent.OwnerUserID, State: intent.State})
				return
			}
		}
		writeJSON(w, http.StatusNotFound, nil)
	case r.Method == http.MethodGet && r.URL.Path == base:
		f.handleList(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/transition"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, base+"/"), "/transition")
		f.handleTransition(w, r, id)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}

func (f *fakeAuthServer) handleList(w http.ResponseWriter, r *http.Request) {
	if f.listStatus != 0 {
		writeJSON(w, f.listStatus, map[string]any{"error": "scripted list failure"})
		return
	}
	state := r.URL.Query().Get("state")
	f.mu.Lock()
	defer f.mu.Unlock()
	items := []map[string]any{}
	for _, intent := range f.intents {
		if intent.State != state {
			continue
		}
		items = append(items, map[string]any{
			"id":                 intent.ID,
			"owner_user_id":      intent.OwnerUserID,
			"state":              intent.State,
			"failure_reason":     intent.Reason,
			"organization_id":    intent.OrganizationID,
			"billing_subject_id": intent.BillingSubjectID,
			"deadline_at":        intent.DeadlineAt.UTC().Format(time.RFC3339),
			"state_version":      intent.StateVersion,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (f *fakeAuthServer) handleTransition(w http.ResponseWriter, r *http.Request, id string) {
	var req struct {
		State            string `json:"state"`
		Reason           string `json:"reason"`
		ExpectedVersion  int64  `json:"expected_version"`
		OrganizationID   int64  `json:"organization_id"`
		BillingSubjectID string `json:"billing_subject_id"`
	}
	body, _ := io.ReadAll(r.Body)
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid payload"})
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()

	if scripted, ok := f.refuse[req.State]; ok {
		writeJSON(w, scripted.status, map[string]any{"error": "scripted refusal", "code": scripted.code})
		return
	}
	intent, ok := f.intents[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "no such intent", "code": "intent_not_found"})
		return
	}
	if req.ExpectedVersion > 0 && req.ExpectedVersion != intent.StateVersion {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "raced", "code": "intent_version_conflict"})
		return
	}
	if req.BillingSubjectID != "" && intent.BillingSubjectID != "" && req.BillingSubjectID != intent.BillingSubjectID {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "two answers", "code": "subject_divergence"})
		return
	}
	if intent.State == req.State {
		writeJSON(w, http.StatusOK, f.dtoLocked(intent))
		return
	}
	legal := false
	for _, candidate := range legalTransitions[intent.State] {
		if candidate == req.State {
			legal = true
			break
		}
	}
	if !legal {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error": "the state machine forbids this", "code": "transition_not_permitted"})
		return
	}
	intent.State = req.State
	intent.Reason = req.Reason
	intent.StateVersion++
	if req.OrganizationID != 0 {
		intent.OrganizationID = req.OrganizationID
	}
	if req.BillingSubjectID != "" {
		intent.BillingSubjectID = req.BillingSubjectID
	}
	writeJSON(w, http.StatusOK, f.dtoLocked(intent))
}

func (f *fakeAuthServer) dtoLocked(intent *storedIntent) map[string]any {
	return map[string]any{
		"id":                 intent.ID,
		"owner_user_id":      intent.OwnerUserID,
		"state":              intent.State,
		"failure_reason":     intent.Reason,
		"organization_id":    intent.OrganizationID,
		"billing_subject_id": intent.BillingSubjectID,
		"deadline_at":        intent.DeadlineAt.UTC().Format(time.RFC3339),
		"state_version":      intent.StateVersion,
	}
}

func (f *fakeAuthServer) seed(intent storedIntent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := intent
	f.intents[copied.ID] = &copied
}

func (f *fakeAuthServer) snapshot(id string) storedIntent {
	f.mu.Lock()
	defer f.mu.Unlock()
	if intent := f.intents[id]; intent != nil {
		return *intent
	}
	return storedIntent{}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

type memoryProvisioner struct {
	byIntent map[string]orgprovisioning.OrgView
	byID     map[uint]orgprovisioning.OrgView
	nextID   uint
	creates  int
}

func newMemoryProvisioner() *memoryProvisioner {
	return &memoryProvisioner{
		byIntent: map[string]orgprovisioning.OrgView{},
		byID:     map[uint]orgprovisioning.OrgView{},
		nextID:   4711,
	}
}

func (m *memoryProvisioner) EnsurePersonalOrg(_ context.Context, intentID string, _ uint, knownOrgID uint) (orgprovisioning.OrgView, error) {
	if knownOrgID != 0 {
		if view, ok := m.byID[knownOrgID]; ok {
			return view, nil
		}
	}
	if existing, ok := m.byIntent[intentID]; ok {
		return existing, nil
	}
	m.creates++
	view := orgprovisioning.OrgView{ID: m.nextID, BillingSubjectID: fmt.Sprintf("org_%016x", m.nextID)}
	m.nextID++
	m.byIntent[intentID] = view
	m.byID[view.ID] = view
	return view, nil
}

func (m *memoryProvisioner) OrgByID(_ context.Context, orgID uint) (orgprovisioning.OrgView, bool, error) {
	view, ok := m.byID[orgID]
	return view, ok, nil
}

func newDriverAgainst(t *testing.T, srv *httptest.Server, token string, orgs orgprovisioning.OrgProvisioner) *orgprovisioning.Driver {
	t.Helper()
	client := NewOrgProvisioningClient(&config.Config{AuthServiceURL: srv.URL, AuthServiceToken: token})
	if !client.Configured() {
		t.Fatal("client should be configured")
	}
	return orgprovisioning.NewDriver(client, orgs, nil, nil, 10, zerolog.New(io.Discard))
}

func requestedStored(id string, deadline time.Time) storedIntent {
	return storedIntent{ID: id, OwnerUserID: 42, State: "REQUESTED", DeadlineAt: deadline, StateVersion: 1}
}

func TestDriverHappyPathAgainstFakeAuth(t *testing.T) {
	auth := newFakeAuthServer("svc_test")
	auth.seed(requestedStored("intent-1", time.Now().Add(time.Hour)))
	srv := auth.start(t)
	orgs := newMemoryProvisioner()

	driver := newDriverAgainst(t, srv, "svc_test", orgs)
	stats, err := driver.RunOnce(t.Context())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	final := auth.snapshot("intent-1")
	if final.State != "ACTIVE" {
		t.Fatalf("state = %q, want ACTIVE", final.State)
	}
	if final.OrganizationID == 0 || final.BillingSubjectID == "" {
		t.Errorf("intent did not record the org/subject: %+v", final)
	}
	if orgs.creates != 1 {
		t.Errorf("created %d orgs, want 1", orgs.creates)
	}
	if stats.Advanced != 3 {
		t.Errorf("stats.Advanced = %d, want 3", stats.Advanced)
	}
}

func TestDriverMidCrashResumeIsIdempotent(t *testing.T) {
	auth := newFakeAuthServer("svc_test")
	auth.seed(requestedStored("intent-1", time.Now().Add(time.Hour)))
	srv := auth.start(t)
	orgs := newMemoryProvisioner()

	auth.refuse["PROVISIONED_CORE"] = refusal{status: http.StatusServiceUnavailable}
	first := newDriverAgainst(t, srv, "svc_test", orgs)
	if _, err := first.RunOnce(t.Context()); err == nil {
		t.Fatal("expected the first cycle to fail transiently")
	}
	if orgs.creates != 1 {
		t.Fatalf("creates after the failed cycle = %d, want 1 (the org was made before the crash)", orgs.creates)
	}
	if got := auth.snapshot("intent-1").State; got != "REQUESTED" {
		t.Fatalf("state = %q, want REQUESTED (the transition never landed)", got)
	}

	delete(auth.refuse, "PROVISIONED_CORE")
	second := newDriverAgainst(t, srv, "svc_test", orgs)
	if _, err := second.RunOnce(t.Context()); err != nil {
		t.Fatalf("resume cycle: %v", err)
	}
	if orgs.creates != 1 {
		t.Errorf("creates after resume = %d, want 1 — a second public_id can never be retired (BS-4/BS-5)", orgs.creates)
	}
	final := auth.snapshot("intent-1")
	if final.State != "ACTIVE" {
		t.Errorf("state = %q, want ACTIVE after the resume", final.State)
	}

	third := newDriverAgainst(t, srv, "svc_test", orgs)
	stats, err := third.RunOnce(t.Context())
	if err != nil {
		t.Fatalf("idle cycle: %v", err)
	}
	if stats.Examined != 0 {
		t.Errorf("stats.Examined = %d on an idle cycle, want 0", stats.Examined)
	}
}

func TestDriverStopsWhenAuthRejectsTheTransition(t *testing.T) {
	auth := newFakeAuthServer("svc_test")
	auth.seed(requestedStored("intent-1", time.Now().Add(time.Hour)))
	auth.refuse["PROVISIONED_CORE"] = refusal{status: http.StatusUnprocessableEntity, code: "transition_not_permitted"}
	srv := auth.start(t)
	orgs := newMemoryProvisioner()

	driver := newDriverAgainst(t, srv, "svc_test", orgs)
	stats, err := driver.RunOnce(t.Context())
	if err != nil {
		t.Fatalf("a permanent refusal must not fail the cycle: %v", err)
	}
	if stats.PermanentDrops != 1 {
		t.Errorf("stats.PermanentDrops = %d, want 1", stats.PermanentDrops)
	}
	final := auth.snapshot("intent-1")
	if final.State != "FAILED" {
		t.Fatalf("state = %q, want FAILED", final.State)
	}
	if final.Reason != string(billingcontract.ReasonAuthPermanent) {
		t.Errorf("reason = %q, want auth_permanent", final.Reason)
	}
	stats, err = newDriverAgainst(t, srv, "svc_test", orgs).RunOnce(t.Context())
	if err != nil {
		t.Fatalf("second cycle: %v", err)
	}
	if stats.Examined != 0 {
		t.Errorf("stats.Examined = %d next cycle, want 0", stats.Examined)
	}
}

func TestDriverStopsOnSubjectDivergence(t *testing.T) {
	auth := newFakeAuthServer("svc_test")
	auth.seed(storedIntent{
		ID: "intent-1", OwnerUserID: 42, State: "REQUESTED",
		BillingSubjectID: "org_deadbeefdeadbeef",
		DeadlineAt:       time.Now().Add(time.Hour), StateVersion: 1,
	})
	srv := auth.start(t)

	driver := newDriverAgainst(t, srv, "svc_test", newMemoryProvisioner())
	stats, err := driver.RunOnce(t.Context())
	if err != nil {
		t.Fatalf("a divergence must not fail the cycle: %v", err)
	}
	if stats.PermanentDrops != 1 {
		t.Errorf("stats.PermanentDrops = %d, want 1", stats.PermanentDrops)
	}
	final := auth.snapshot("intent-1")
	if final.State != "FAILED" {
		t.Fatalf("state = %q, want FAILED", final.State)
	}
	if final.Reason != string(billingcontract.ReasonPublicIDDivergence) {
		t.Errorf("reason = %q, want public_id_divergence", final.Reason)
	}
}

func TestDriverClosesAnExpiredIntentAsTimeout(t *testing.T) {
	auth := newFakeAuthServer("svc_test")
	auth.seed(requestedStored("intent-1", time.Now().Add(-time.Minute)))
	srv := auth.start(t)
	orgs := newMemoryProvisioner()

	driver := newDriverAgainst(t, srv, "svc_test", orgs)
	stats, err := driver.RunOnce(t.Context())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	final := auth.snapshot("intent-1")
	if final.State != "FAILED" {
		t.Fatalf("state = %q, want FAILED", final.State)
	}
	if final.Reason != string(billingcontract.ReasonTimeout) {
		t.Errorf("reason = %q, want timeout", final.Reason)
	}
	if orgs.creates != 0 {
		t.Error("a dead intent must not cause an org insert")
	}
	if stats.Failed != 1 {
		t.Errorf("stats.Failed = %d, want 1", stats.Failed)
	}
	if !billingcontract.ProvisioningRevokesKey(billingcontract.ProvisioningFailed, billingcontract.ReasonTimeout) {
		t.Error("FAILED(timeout) must revoke the key")
	}
}

func TestDriverTreatsAnUnauthorizedResponseAsTransient(t *testing.T) {
	auth := newFakeAuthServer("svc_expected")
	auth.seed(requestedStored("intent-1", time.Now().Add(time.Hour)))
	srv := auth.start(t)

	driver := newDriverAgainst(t, srv, "svc_wrong", newMemoryProvisioner())
	if _, err := driver.RunOnce(t.Context()); err == nil {
		t.Fatal("expected the cycle to fail on a rejected service token")
	}
	if got := auth.snapshot("intent-1").State; got != "REQUESTED" {
		t.Errorf("state = %q, want unchanged", got)
	}
}

func TestListSkipsIntentsItCannotInterpret(t *testing.T) {
	auth := newFakeAuthServer("svc_test")
	auth.seed(storedIntent{ID: "", State: "REQUESTED", DeadlineAt: time.Now().Add(time.Hour), StateVersion: 1})
	srv := auth.start(t)

	client := NewOrgProvisioningClient(&config.Config{AuthServiceURL: srv.URL, AuthServiceToken: "svc_test"})
	intents, err := client.List(t.Context(), billingcontract.ProvisioningRequested, 10)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(intents) != 0 {
		t.Errorf("returned %d intents, want 0 (the id was empty)", len(intents))
	}
}

func TestClassifyProvisioningErrorMapsEveryCode(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		code   string
		want   error
	}{
		{"not found", http.StatusNotFound, "intent_not_found", orgprovisioning.ErrIntentNotFound},
		{"version conflict", http.StatusConflict, "intent_version_conflict", orgprovisioning.ErrVersionConflict},
		{"reason conflict", http.StatusConflict, "intent_reason_conflict", orgprovisioning.ErrVersionConflict},
		{"illegal transition", http.StatusUnprocessableEntity, "transition_not_permitted", orgprovisioning.ErrTransitionNotPermitted},
		{"subject divergence", http.StatusUnprocessableEntity, "subject_divergence", orgprovisioning.ErrSubjectDivergence},
		{"subject malformed", http.StatusUnprocessableEntity, "subject_malformed", orgprovisioning.ErrTransitionNotPermitted},
		{"uncoded 409", http.StatusConflict, "", orgprovisioning.ErrVersionConflict},
		{"uncoded 422", http.StatusUnprocessableEntity, "", orgprovisioning.ErrTransitionNotPermitted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := json.Marshal(map[string]any{"error": "boom", "code": tc.code})
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			got := classifyProvisioningError(tc.status, payload)
			if !errors.Is(got, tc.want) {
				t.Errorf("classify(%d, %q) = %v, want %v", tc.status, tc.code, got, tc.want)
			}
		})
	}

	permanentSentinels := []error{
		orgprovisioning.ErrIntentNotFound,
		orgprovisioning.ErrVersionConflict,
		orgprovisioning.ErrTransitionNotPermitted,
		orgprovisioning.ErrSubjectDivergence,
	}
	assertTransient := func(t *testing.T, status int, body string) {
		t.Helper()
		err := classifyProvisioningError(status, []byte(body))
		for _, sentinel := range permanentSentinels {
			if errors.Is(err, sentinel) {
				t.Errorf("status %d body %s classified as permanent (%v); it must be transient", status, body, sentinel)
			}
		}
	}
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable} {
		assertTransient(t, status, `{"error":"boom"}`)
	}

	for _, code := range []string{"subject_divergence", "transition_not_permitted", "intent_not_found", "intent_version_conflict"} {
		assertTransient(t, http.StatusServiceUnavailable, `{"error":"boom","code":"`+code+`"}`)
		assertTransient(t, http.StatusInternalServerError, `{"error":"boom","code":"`+code+`"}`)
	}

	assertTransient(t, http.StatusNotFound, `{"error":"404 page not found"}`)
}

func TestUnconfiguredProvisioningClientRefusesToCall(t *testing.T) {
	client := NewOrgProvisioningClient(&config.Config{})
	if client.Configured() {
		t.Fatal("a client with no URL or token must not report configured")
	}
	if _, err := client.List(t.Context(), billingcontract.ProvisioningRequested, 10); err == nil {
		t.Error("List should refuse when unconfigured")
	}
	if _, err := client.Transition(t.Context(), "intent-1", orgprovisioning.TransitionRequest{State: billingcontract.ProvisioningActive}); err == nil {
		t.Error("Transition should refuse when unconfigured")
	}
}
