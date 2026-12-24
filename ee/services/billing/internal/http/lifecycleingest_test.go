package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"tokevo/billing/internal/domain/billing"
)

func lifecycleBody(t *testing.T, kind, subject, eventID string, version uint64, payload map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"event_id": eventID, "kind": kind, "billing_subject_id": subject,
		"subject_version": version, "occurred_at": "2026-08-31T10:00:00Z",
		"payload": payload,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

func TestLifecycleIngestAppliesAFactAndCarriesItsFields(t *testing.T) {
	store := &fakeStore{}
	e := newEnv(t, store)

	body := lifecycleBody(t, "org.created", "org_0000000000000001", "evt-1", 1, map[string]any{
		"billing_subject_id": "org_0000000000000001",
		"created_by":         "user:42",
		"is_personal":        true,
	})
	rr := e.call(t, http.MethodPost, "/internal/v1/subjects/lifecycle", testServiceToken, body)
	if rr.Code != http.StatusOK {
		t.Fatalf("applied = %d, want 200 (body=%s)", rr.Code, rr.Body.String())
	}
	if len(store.lifecycleEvents) != 1 {
		t.Fatalf("the store saw %d events, want 1", len(store.lifecycleEvents))
	}
	got := store.lifecycleEvents[0]
	if got.Kind != billing.EventOrgCreated || got.SubjectID != "org_0000000000000001" ||
		got.EventID != "evt-1" || got.SubjectVersion != 1 {
		t.Fatalf("the identity fields did not survive the wire: %+v", got)
	}
	if got.Actor != "user:42" || !got.IsPersonal {
		t.Fatalf("payload fields lost: actor=%q is_personal=%v", got.Actor, got.IsPersonal)
	}
	if got.OccurredAt.IsZero() {
		t.Fatal("occurred_at is the instant BS-16 records; it must not arrive zero")
	}
}

func TestLifecycleIngestRefusalIsNotAcknowledged(t *testing.T) {
	store := &fakeStore{}
	e := newEnv(t, store)
	body := lifecycleBody(t, "org.merged", "org_0000000000000001", "evt-2", 2, map[string]any{
		"into_billing_subject_id": "org_0000000000000001",
	})
	rr := e.call(t, http.MethodPost, "/internal/v1/subjects/lifecycle", testServiceToken, body)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("refused = %d, want 422 (body=%s)", rr.Code, rr.Body.String())
	}
	if !contains(rr.Body.String(), "merged into itself") {
		t.Fatalf("the refusal must say why: %s", rr.Body.String())
	}
	if len(store.lifecycleEvents) != 0 {
		t.Fatal("a self-merge must be refused before the store is asked to apply it")
	}
}

func TestLifecycleIngestStoreFailureIsRetryable(t *testing.T) {
	store := &fakeStore{lifecycleErr: errors.New("the database is unreachable")}
	e := newEnv(t, store)
	body := lifecycleBody(t, "org.archived", "org_0000000000000001", "evt-3", 3, nil)
	rr := e.call(t, http.MethodPost, "/internal/v1/subjects/lifecycle", testServiceToken, body)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("store failure = %d, want 503 (body=%s)", rr.Code, rr.Body.String())
	}
}

func TestLifecycleIngestRefusesAnUnknownKind(t *testing.T) {
	store := &fakeStore{}
	e := newEnv(t, store)
	body := lifecycleBody(t, "org.exploded", "org_0000000000000001", "evt-4", 4, nil)
	rr := e.call(t, http.MethodPost, "/internal/v1/subjects/lifecycle", testServiceToken, body)
	if rr.Code == http.StatusOK {
		t.Fatalf("an unknown kind must not be acknowledged: %s", rr.Body.String())
	}
	if len(store.lifecycleEvents) != 0 {
		t.Fatal("an unknown kind must not reach the store")
	}
}

func TestLifecycleIngestRequiresAnEventID(t *testing.T) {
	store := &fakeStore{}
	e := newEnv(t, store)
	body := lifecycleBody(t, "org.created", "org_0000000000000001", "", 1, nil)
	rr := e.call(t, http.MethodPost, "/internal/v1/subjects/lifecycle", testServiceToken, body)
	if rr.Code == http.StatusOK {
		t.Fatalf("a fact with no event_id must not be acknowledged: %s", rr.Body.String())
	}
	if len(store.lifecycleEvents) != 0 {
		t.Fatal("a fact with no event_id must not reach the store")
	}
}

func TestLifecycleIngestRequiresTheServiceToken(t *testing.T) {
	store := &fakeStore{}
	e := newEnv(t, store)
	body := lifecycleBody(t, "org.created", "org_0000000000000001", "evt-5", 1, nil)
	if rr := e.call(t, http.MethodPost, "/internal/v1/subjects/lifecycle", "", body); rr.Code != http.StatusUnauthorized {
		t.Fatalf("no token = %d, want 401", rr.Code)
	}
	if len(store.lifecycleEvents) != 0 {
		t.Fatal("an unauthenticated request must not reach the store")
	}
}

func TestLifecycleIngestRefusesAnUnrepresentableSubjectVersion(t *testing.T) {
	store := &fakeStore{}
	e := newEnv(t, store)

	body := `{"kind":"org.created","billing_subject_id":"org_0000000000000001",` +
		`"event_id":"evt-overflow","subject_version":9223372036854775808,` +
		`"payload":{"billing_subject_id":"org_0000000000000001"}}`
	rr := e.call(t, http.MethodPost, "/internal/v1/subjects/lifecycle", testServiceToken, body)

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("overflowing subject_version = %d, want 422 (body=%s)", rr.Code, rr.Body.String())
	}
	if len(store.lifecycleEvents) != 0 {
		t.Fatalf("a refused fact must not reach the store; it saw %d", len(store.lifecycleEvents))
	}
}
