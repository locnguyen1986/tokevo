package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	authpostgres "tokevo/auth/internal/repository/postgres"
)

type fakeLifecycleStore struct {
	mirrorFound    bool
	tombstoned     bool
	archived       bool
	liveKeys       int64
	mirrorPublicID string

	archiveCalls []bool
	tombstones   int
	facts        []authpostgres.OrgLifecycleFact
	outcomes     []authpostgres.OrgLifecycleOutcome

	failTerminalize error
	failRecord      error
}

func (f *fakeLifecycleStore) SetOrganizationMirrorArchived(_ *gin.Context, _ int64, billingSubjectID string, archived bool, _ time.Time) (authpostgres.OrgLifecycleOutcome, error) {
	f.archiveCalls = append(f.archiveCalls, archived)
	out := authpostgres.OrgLifecycleOutcome{MirrorFound: f.mirrorFound}
	if !f.mirrorFound {
		return out, nil
	}
	if f.mirrorPublicID != "" && billingSubjectID != "" && f.mirrorPublicID != billingSubjectID {
		out.Refusal = authpostgres.RefusalSubjectMismatch
		return out, nil
	}
	if f.tombstoned {
		out.Refusal = authpostgres.RefusalSubjectTerminal
		return out, nil
	}
	if archived == f.archived {
		return out, nil
	}
	f.archived = archived
	out.Applied = true
	return out, nil
}

func (f *fakeLifecycleStore) TerminalizeOrganizationMirror(_ *gin.Context, _ int64, billingSubjectID string, _ time.Time) (authpostgres.OrgLifecycleOutcome, error) {
	f.tombstones++
	if f.failTerminalize != nil {
		return authpostgres.OrgLifecycleOutcome{}, f.failTerminalize
	}
	out := authpostgres.OrgLifecycleOutcome{MirrorFound: f.mirrorFound}
	if !f.mirrorFound {
		return out, nil
	}
	if f.mirrorPublicID != "" && billingSubjectID != "" && f.mirrorPublicID != billingSubjectID {
		out.Refusal = authpostgres.RefusalSubjectMismatch
		return out, nil
	}
	out.KeysRevoked = f.liveKeys
	f.liveKeys = 0
	if !f.tombstoned {
		f.tombstoned = true
		f.archived = true
	}
	out.Applied = out.KeysRevoked > 0 || out.MirrorFound
	return out, nil
}

func (f *fakeLifecycleStore) RecordOrgLifecycleFact(_ *gin.Context, fact authpostgres.OrgLifecycleFact, outcome authpostgres.OrgLifecycleOutcome) error {
	if f.failRecord != nil {
		return f.failRecord
	}
	f.facts = append(f.facts, fact)
	f.outcomes = append(f.outcomes, outcome)
	return nil
}

func lifecycleRequest(t *testing.T, kind string, body any) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost,
		"/api/auth/internal/organizations/lifecycle/"+kind, strings.NewReader(string(raw)))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, rec
}

func decodeLifecycleResponse(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return out
}

func singleSubjectBody() map[string]any {
	return map[string]any{
		"org_id":             int64(7),
		"billing_subject_id": "org_00000000000000a7",
		"subject_version":    int64(101),
		"occurred_at":        "2026-08-23T09:30:00Z",
		"actor":              "usr_9",
	}
}

func TestOrgLifecycleSwitchIsTotal(t *testing.T) {
	for _, kind := range orgLifecycleKinds() {
		t.Run(kind, func(t *testing.T) {
			store := &fakeLifecycleStore{mirrorFound: true}
			body := singleSubjectBody()
			if kind == kindOrgMerged {
				body = map[string]any{
					"from_org_id":             int64(7),
					"from_billing_subject_id": "org_00000000000000a7",
					"into_org_id":             int64(8),
					"into_billing_subject_id": "org_00000000000000a8",
					"subject_version":         int64(102),
				}
			}
			c, rec := lifecycleRequest(t, kind, body)
			serveOrgLifecycleFact(c, store, kind)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d body = %s, want 200", rec.Code, rec.Body.String())
			}
			if len(store.facts) != 1 {
				t.Fatalf("recorded %d facts, want 1 — every fact must be durable", len(store.facts))
			}
			if store.facts[0].Kind != kind {
				t.Errorf("recorded kind = %q, want %q", store.facts[0].Kind, kind)
			}
		})
	}
}

func TestOrgLifecycleUnknownKindIsRefusedPermanently(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true}
	c, rec := lifecycleRequest(t, "org.teleported", singleSubjectBody())
	serveOrgLifecycleFact(c, store, "org.teleported")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (permanent: retrying reproduces it)", rec.Code)
	}
	if store.tombstones != 0 || len(store.archiveCalls) != 0 {
		t.Error("an unknown kind must not reach any materializing write")
	}
}

func TestOrgArchivedSetsArchivedAt(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true}
	c, rec := lifecycleRequest(t, kindOrgArchived, singleSubjectBody())
	serveOrgLifecycleFact(c, store, kindOrgArchived)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if len(store.archiveCalls) != 1 || !store.archiveCalls[0] {
		t.Fatalf("archive calls = %v, want [true]", store.archiveCalls)
	}
	got := decodeLifecycleResponse(t, rec)
	if got["applied"] != true {
		t.Errorf("applied = %v, want true", got["applied"])
	}
	if got["subject_version"] != float64(101) {
		t.Errorf("subject_version = %v, want 101 echoed back", got["subject_version"])
	}
	if store.facts[0].OccurredAt.UTC() != time.Date(2026, 8, 23, 9, 30, 0, 0, time.UTC) {
		t.Errorf("occurred_at = %s, want the payload's value", store.facts[0].OccurredAt)
	}
}

func TestOrgUnarchivedClearsArchivedAt(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true, archived: true}
	c, rec := lifecycleRequest(t, kindOrgUnarchived, singleSubjectBody())
	serveOrgLifecycleFact(c, store, kindOrgUnarchived)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if len(store.archiveCalls) != 1 || store.archiveCalls[0] {
		t.Fatalf("archive calls = %v, want [false]", store.archiveCalls)
	}
	if store.archived {
		t.Error("mirror should no longer be archived")
	}
}

func TestOrgLifecycleReplayIsANoOp(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true}
	for i := range 2 {
		c, rec := lifecycleRequest(t, kindOrgArchived, singleSubjectBody())
		serveOrgLifecycleFact(c, store, kindOrgArchived)
		if rec.Code != http.StatusOK {
			t.Fatalf("delivery %d: status = %d", i, rec.Code)
		}
	}
	if !store.outcomes[0].Applied {
		t.Error("first delivery should apply")
	}
	if store.outcomes[1].Applied {
		t.Error("second delivery must be a no-op, not a re-stamp")
	}
	if len(store.facts) != 2 {
		t.Errorf("recorded %d facts, want 2 — a duplicate is still an arrival", len(store.facts))
	}
}

func TestReversibleTransitionOnATombstonedOrgIsRefused(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true, tombstoned: true, archived: true}
	c, rec := lifecycleRequest(t, kindOrgUnarchived, singleSubjectBody())
	serveOrgLifecycleFact(c, store, kindOrgUnarchived)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with a named refusal", rec.Code)
	}
	got := decodeLifecycleResponse(t, rec)
	if got["refusal"] != authpostgres.RefusalSubjectTerminal {
		t.Errorf("refusal = %v, want %q", got["refusal"], authpostgres.RefusalSubjectTerminal)
	}
	if got["applied"] != false {
		t.Errorf("applied = %v, want false", got["applied"])
	}
	if len(store.facts) != 1 || store.outcomes[0].Refusal == "" {
		t.Error("the refusal must be recorded durably")
	}
	if !store.tombstoned {
		t.Error("the tombstone must survive a reversible transition")
	}
}

func TestOrgDeletedTombstonesAndRevokesInOneCall(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true, liveKeys: 3}
	c, rec := lifecycleRequest(t, kindOrgDeleted, singleSubjectBody())
	serveOrgLifecycleFact(c, store, kindOrgDeleted)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if store.tombstones != 1 {
		t.Fatalf("terminalize calls = %d, want exactly 1", store.tombstones)
	}
	got := decodeLifecycleResponse(t, rec)
	if got["keys_revoked"] != float64(3) {
		t.Errorf("keys_revoked = %v, want 3", got["keys_revoked"])
	}
	if !store.tombstoned {
		t.Error("the mirror row must be tombstoned in place")
	}
	if store.liveKeys != 0 {
		t.Errorf("live keys = %d, want 0", store.liveKeys)
	}
}

func TestOrgDeletedRetriesWhenTerminalizationFails(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true, liveKeys: 2, failTerminalize: errMissingOrgID}
	c, rec := lifecycleRequest(t, kindOrgDeleted, singleSubjectBody())
	serveOrgLifecycleFact(c, store, kindOrgDeleted)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 so core retries", rec.Code)
	}
	if store.tombstoned {
		t.Error("a failed transaction must leave the mirror untouched")
	}
	if store.liveKeys != 2 {
		t.Errorf("live keys = %d, want 2 (nothing revoked)", store.liveKeys)
	}
	if len(store.facts) != 0 {
		t.Error("an unapplied fact must not be recorded as applied")
	}
}

func TestAppliedFactThatCannotBeRecordedIsRetried(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true, failRecord: errMissingOrgID}
	c, rec := lifecycleRequest(t, kindOrgArchived, singleSubjectBody())
	serveOrgLifecycleFact(c, store, kindOrgArchived)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 so core retries", rec.Code)
	}
}

func TestSubjectMismatchIsRefusedAndRecorded(t *testing.T) {
	for _, kind := range []string{kindOrgArchived, kindOrgUnarchived, kindOrgDeleted} {
		t.Run(kind, func(t *testing.T) {
			store := &fakeLifecycleStore{
				mirrorFound:    true,
				liveKeys:       2,
				mirrorPublicID: "org_ffffffffffffffff",
			}
			c, rec := lifecycleRequest(t, kind, singleSubjectBody())
			serveOrgLifecycleFact(c, store, kind)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 with a named refusal", rec.Code)
			}
			got := decodeLifecycleResponse(t, rec)
			if got["refusal"] != authpostgres.RefusalSubjectMismatch {
				t.Errorf("refusal = %v, want %q", got["refusal"], authpostgres.RefusalSubjectMismatch)
			}
			if got["applied"] != false {
				t.Errorf("applied = %v, want false", got["applied"])
			}
			if store.tombstoned || store.liveKeys != 2 {
				t.Error("a mismatched fact must not tombstone or revoke anything")
			}
			if len(store.facts) != 1 {
				t.Error("the refusal must be recorded durably")
			}
		})
	}
}

func TestMalformedSubjectIsRefused(t *testing.T) {
	for _, subject := range []string{
		"not-a-subject",
		"org_TOOSHORT",
		"org_0123456789ABCDEF",
		"org_0123456789abcdef0",
		"prefix-org_0123456789abcdef",
		"org_0123456789abcdef-suffix",
	} {
		t.Run(subject, func(t *testing.T) {
			store := &fakeLifecycleStore{mirrorFound: true}
			body := singleSubjectBody()
			body["billing_subject_id"] = subject
			c, rec := lifecycleRequest(t, kindOrgArchived, body)
			serveOrgLifecycleFact(c, store, kindOrgArchived)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 for subject %q", rec.Code, subject)
			}
			if len(store.archiveCalls) != 0 {
				t.Error("a malformed subject must not reach a write")
			}
		})
	}
}

func TestMissingSubjectVersionIsRefused(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true}
	body := singleSubjectBody()
	delete(body, "subject_version")
	c, rec := lifecycleRequest(t, kindOrgArchived, body)
	serveOrgLifecycleFact(c, store, kindOrgArchived)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if len(store.archiveCalls) != 0 {
		t.Error("an unorderable fact must not reach a write")
	}
}

func TestMalformedOccurredAtIsRefused(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true}
	body := singleSubjectBody()
	body["occurred_at"] = "yesterday-ish"
	c, rec := lifecycleRequest(t, kindOrgArchived, body)
	serveOrgLifecycleFact(c, store, kindOrgArchived)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if len(store.archiveCalls) != 0 {
		t.Error("must not write with an invented timestamp")
	}
}

func TestOrgMergedTombstonesTheAbsorbedSide(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true, liveKeys: 1}
	body := map[string]any{
		"from_org_id":             int64(7),
		"from_billing_subject_id": "org_00000000000000a7",
		"into_org_id":             int64(8),
		"into_billing_subject_id": "org_00000000000000a8",
		"subject_version":         int64(202),
	}
	c, rec := lifecycleRequest(t, kindOrgMerged, body)
	serveOrgLifecycleFact(c, store, kindOrgMerged)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	fact := store.facts[0]
	if fact.OrgID != 7 || fact.BillingSubjectID != "org_00000000000000a7" {
		t.Errorf("fact subject = (%d, %q), want the ABSORBED side", fact.OrgID, fact.BillingSubjectID)
	}
	if fact.IntoOrgID != 8 || fact.IntoBillingSubjectID != "org_00000000000000a8" {
		t.Errorf("survivor = (%d, %q), want (8, org_…a8)", fact.IntoOrgID, fact.IntoBillingSubjectID)
	}
	if store.tombstones != 1 || !store.tombstoned {
		t.Error("a merged-away org must be tombstoned — it refuses admission")
	}
	if store.liveKeys != 0 {
		t.Errorf("live keys = %d, want 0: a merged-away org's credentials must not keep working", store.liveKeys)
	}
}

func TestOrgMergedRequiresTheSurvivor(t *testing.T) {
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"no survivor id", map[string]any{
			"from_org_id":             int64(7),
			"from_billing_subject_id": "org_00000000000000a7",
			"into_billing_subject_id": "org_00000000000000a8",
		}},
		{"no survivor subject", map[string]any{
			"from_org_id":             int64(7),
			"from_billing_subject_id": "org_00000000000000a7",
			"into_org_id":             int64(8),
		}},
		{"self merge", map[string]any{
			"from_org_id":             int64(7),
			"from_billing_subject_id": "org_00000000000000a7",
			"into_org_id":             int64(7),
			"into_billing_subject_id": "org_00000000000000a7",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeLifecycleStore{mirrorFound: true}
			c, rec := lifecycleRequest(t, kindOrgMerged, tc.body)
			serveOrgLifecycleFact(c, store, kindOrgMerged)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			if store.tombstones != 0 {
				t.Error("a merge with an unidentifiable direction must not tombstone anything")
			}
		})
	}
}

func TestLifecycleFactWithoutABillingSubjectIsRefused(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: true}
	c, rec := lifecycleRequest(t, kindOrgArchived, map[string]any{"org_id": int64(7)})
	serveOrgLifecycleFact(c, store, kindOrgArchived)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if len(store.archiveCalls) != 0 {
		t.Error("must not write for an unattributable fact")
	}
}

func TestLifecycleFactForAnUnmirroredOrgIsRecorded(t *testing.T) {
	store := &fakeLifecycleStore{mirrorFound: false}
	c, rec := lifecycleRequest(t, kindOrgDeleted, singleSubjectBody())
	serveOrgLifecycleFact(c, store, kindOrgDeleted)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 — a fact for an unknown org is not an error", rec.Code)
	}
	got := decodeLifecycleResponse(t, rec)
	if got["mirror_found"] != false {
		t.Errorf("mirror_found = %v, want false", got["mirror_found"])
	}
	if len(store.facts) != 1 {
		t.Error("the fact must be recorded even with nothing to apply")
	}
}

func TestOrgLifecycleDispatch(t *testing.T) {
	for _, tc := range []struct {
		name        string
		method      string
		path        string
		wantKind    string
		wantHandled bool
	}{
		{"api prefix", http.MethodPost, "/api/auth/internal/organizations/lifecycle/org.archived", "org.archived", true},
		{"bare prefix", http.MethodPost, "/auth/internal/organizations/lifecycle/org.deleted", "org.deleted", true},
		{"unknown kind still claimed", http.MethodPost, "/api/auth/internal/organizations/lifecycle/org.teleported", "org.teleported", true},
		{"no kind declines", http.MethodPost, "/api/auth/internal/organizations/lifecycle/", "", false},
		{"deeper path declines", http.MethodPost, "/api/auth/internal/organizations/lifecycle/org.archived/extra", "", false},
		{"org sync path declines", http.MethodPost, "/api/auth/internal/organizations", "", false},
		{"members path declines", http.MethodPost, "/api/auth/internal/organizations/7/members", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind, ok := orgLifecycleKindFromPath(tc.path)
			if ok != tc.wantHandled {
				t.Fatalf("orgLifecycleKindFromPath(%q) handled = %v, want %v", tc.path, ok, tc.wantHandled)
			}
			if kind != tc.wantKind {
				t.Errorf("kind = %q, want %q", kind, tc.wantKind)
			}
		})
	}
}

func TestOrgLifecycleRoutesRequireAServiceToken(t *testing.T) {
	c, rec := lifecycleRequest(t, kindOrgDeleted, singleSubjectBody())
	if handled := handleOrgLifecycleRoutes(c, nil, nil); !handled {
		t.Fatal("the route must claim the request rather than fall through")
	}
	if rec.Code == http.StatusOK {
		t.Fatalf("status = %d, want a refusal without a service token", rec.Code)
	}
}

func TestParseOrgLifecycleTime(t *testing.T) {
	before := time.Now().UTC().Add(-time.Second)
	for _, raw := range []string{"", "   "} {
		got, err := parseOrgLifecycleTime(raw)
		if err != nil {
			t.Fatalf("parseOrgLifecycleTime(%q) errored: %v", raw, err)
		}
		if got.Before(before) {
			t.Errorf("parseOrgLifecycleTime(%q) = %s, want ~now", raw, got)
		}
	}
	for _, raw := range []string{"not-a-time", "2026-13-45", "1755940200"} {
		if _, err := parseOrgLifecycleTime(raw); !errors.Is(err, errMalformedOccurredAt) {
			t.Errorf("parseOrgLifecycleTime(%q) err = %v, want errMalformedOccurredAt", raw, err)
		}
	}
	want := time.Date(2026, 8, 23, 9, 30, 0, 0, time.UTC)
	got, err := parseOrgLifecycleTime("2026-08-23T09:30:00Z")
	if err != nil {
		t.Fatalf("parseOrgLifecycleTime(rfc3339): %v", err)
	}
	if !got.Equal(want) {
		t.Errorf("parseOrgLifecycleTime(rfc3339) = %s, want %s", got, want)
	}
	if _, err := parseOrgLifecycleTime("2026-08-23T09:30:00.123456789Z"); err != nil {
		t.Errorf("fractional seconds rejected: %v", err)
	}
}
