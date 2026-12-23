package authsync

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAllEventKindsListsEveryDeclaredKind(t *testing.T) {
	declared := parseDeclaredEventKinds(t)
	if len(declared) == 0 {
		t.Fatal("parsed zero EventKind constants — the AST scan is broken, not the code")
	}

	listed := map[EventKind]bool{}
	for _, kind := range AllEventKinds() {
		if listed[kind] {
			t.Errorf("AllEventKinds() lists %q twice", kind)
		}
		listed[kind] = true
	}

	for name, kind := range declared {
		if !listed[kind] {
			t.Errorf("const %s (%q) is declared but missing from AllEventKinds()", name, kind)
		}
	}
	for kind := range listed {
		found := false
		for _, declaredKind := range declared {
			if declaredKind == kind {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("AllEventKinds() returns %q, which is not a declared EventKind constant", kind)
		}
	}
}

func parseDeclaredEventKinds(t *testing.T) map[string]EventKind {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read authsync package: %v", err)
	}
	var files []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse authsync package: %v", err)
		}
		files = append(files, file)
	}
	out := map[string]EventKind{}
	for _, file := range files {
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				ident, ok := value.Type.(*ast.Ident)
				if !ok || ident.Name != "EventKind" {
					continue
				}
				for i, name := range value.Names {
					if i >= len(value.Values) {
						continue
					}
					lit, ok := value.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						t.Fatalf("const %s has a non-literal EventKind value; the guard cannot read it", name.Name)
					}
					unquoted, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatalf("unquote %s: %v", name.Name, err)
					}
					out[name.Name] = EventKind(unquoted)
				}
			}
		}
	}
	return out
}

func TestIsOrgLifecycleCoversExactlyTheLifecycleKinds(t *testing.T) {
	want := map[EventKind]bool{
		KindOrgUpsert:        false,
		KindOrgMemberUpsert:  false,
		KindOrgMemberRemove:  false,
		KindTeamOwnerUpsert:  false,
		KindTeamMemberUpsert: false,
		KindTeamMemberRemove: false,
		KindScopePurge:       false,
		KindOrgArchived:      true,
		KindOrgUnarchived:    true,
		KindOrgDeleted:       true,
		KindOrgMerged:        true,
	}
	for _, kind := range AllEventKinds() {
		expected, ok := want[kind]
		if !ok {
			t.Fatalf("kind %q has no expectation in this test — a new kind must declare whether it is a lifecycle fact", kind)
		}
		if got := IsOrgLifecycle(kind); got != expected {
			t.Errorf("IsOrgLifecycle(%q) = %v, want %v", kind, got, expected)
		}
	}
}

func TestStampSubjectVersionUsesTheOutboxRowID(t *testing.T) {
	raw, err := json.Marshal(OrgLifecyclePayload{
		OrgID:            42,
		BillingSubjectID: "org_0123456789abcdef",
		OccurredAt:       time.Date(2026, 8, 23, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	event := Event{ID: 7719, Kind: KindOrgArchived, Payload: raw}

	stamped, err := StampSubjectVersion(event)
	if err != nil {
		t.Fatalf("StampSubjectVersion: %v", err)
	}
	var got OrgLifecyclePayload
	if err := json.Unmarshal(stamped, &got); err != nil {
		t.Fatalf("unmarshal stamped payload: %v", err)
	}
	if got.SubjectVersion != 7719 {
		t.Errorf("subject_version = %d, want the outbox row id 7719", got.SubjectVersion)
	}
	if got.BillingSubjectID != "org_0123456789abcdef" || got.OrgID != 42 {
		t.Errorf("stamping mutated the payload: %+v", got)
	}
}

func TestStampSubjectVersionIsStableUnderRedelivery(t *testing.T) {
	event := Event{ID: 5, Kind: KindOrgDeleted, Payload: json.RawMessage(`{"org_id":1,"billing_subject_id":"org_00000000000000ab"}`)}
	first, err := StampSubjectVersion(event)
	if err != nil {
		t.Fatalf("first stamp: %v", err)
	}
	second, err := StampSubjectVersion(event)
	if err != nil {
		t.Fatalf("second stamp: %v", err)
	}
	if string(first) != string(second) {
		t.Errorf("redelivery produced a different body:\n first  = %s\n second = %s", first, second)
	}
}

func TestStampSubjectVersionOverwritesAStalePayloadValue(t *testing.T) {
	event := Event{
		ID:      9,
		Kind:    KindOrgUnarchived,
		Payload: json.RawMessage(`{"org_id":1,"billing_subject_id":"org_00000000000000ab","subject_version":9999}`),
	}
	stamped, err := StampSubjectVersion(event)
	if err != nil {
		t.Fatalf("StampSubjectVersion: %v", err)
	}
	var got OrgLifecyclePayload
	if err := json.Unmarshal(stamped, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.SubjectVersion != 9 {
		t.Errorf("subject_version = %d, want 9 (the row id, not the payload's claim)", got.SubjectVersion)
	}
}

func TestStampSubjectVersionLeavesNonLifecycleKindsAlone(t *testing.T) {
	body := json.RawMessage(`{"org_id":3,"user_id":4,"role":"owner"}`)
	stamped, err := StampSubjectVersion(Event{ID: 11, Kind: KindOrgMemberUpsert, Payload: body})
	if err != nil {
		t.Fatalf("StampSubjectVersion: %v", err)
	}
	if string(stamped) != string(body) {
		t.Errorf("membership payload was rewritten: %s", stamped)
	}
}

func TestStampSubjectVersionRejectsAMalformedPayload(t *testing.T) {
	if _, err := StampSubjectVersion(Event{ID: 1, Kind: KindOrgMerged, Payload: json.RawMessage(`not json`)}); err == nil {
		t.Fatal("expected an error for a payload that cannot be decoded")
	}
}

func TestRecorderEnqueuesEveryLifecycleKind(t *testing.T) {
	outbox := newFakeOutbox()
	recorder := NewRecorder(outbox)
	ctx := t.Context()

	base := OrgLifecyclePayload{OrgID: 8, BillingSubjectID: "org_00000000000000ff", Actor: "usr_1"}
	if err := recorder.OrgArchived(ctx, base); err != nil {
		t.Fatalf("OrgArchived: %v", err)
	}
	if err := recorder.OrgUnarchived(ctx, base); err != nil {
		t.Fatalf("OrgUnarchived: %v", err)
	}
	if err := recorder.OrgDeleted(ctx, base); err != nil {
		t.Fatalf("OrgDeleted: %v", err)
	}
	if err := recorder.OrgMerged(ctx, OrgMergedPayload{
		FromOrgID: 8, FromBillingSubjectID: "org_00000000000000ff",
		IntoOrgID: 9, IntoBillingSubjectID: "org_00000000000000ee",
	}); err != nil {
		t.Fatalf("OrgMerged: %v", err)
	}

	want := []EventKind{KindOrgArchived, KindOrgUnarchived, KindOrgDeleted, KindOrgMerged}
	if len(outbox.events) != len(want) {
		t.Fatalf("enqueued %d events, want %d", len(outbox.events), len(want))
	}
	for i, kind := range want {
		if outbox.events[i].Kind != kind {
			t.Errorf("event %d kind = %q, want %q", i, outbox.events[i].Kind, kind)
		}
	}

	var merged OrgMergedPayload
	if err := DecodePayload(outbox.events[3], &merged); err != nil {
		t.Fatalf("decode merge payload: %v", err)
	}
	if merged.FromBillingSubjectID == "" || merged.IntoBillingSubjectID == "" {
		t.Errorf("merge payload missing a side: %+v", merged)
	}
}
