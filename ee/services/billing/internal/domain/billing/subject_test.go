package billing

import (
	"testing"
)

func TestValidateSubjectID(t *testing.T) {
	good := []string{"org_0123456789abcdef", "org_ffffffffffffffff"}
	for _, id := range good {
		if err := ValidateSubjectID(id); err != nil {
			t.Errorf("ValidateSubjectID(%q) = %v", id, err)
		}
	}
	bad := []string{
		"", "org_", "org_0123456789abcde", "org_0123456789abcdef0",
		"ORG_0123456789abcdef",
		"org_0123456789ABCDEF",
		"1", "42", "organization_1",
		" org_0123456789abcdef",
		"org_0123456789abcdef ",
	}
	for _, id := range bad {
		if err := ValidateSubjectID(id); err == nil {
			t.Errorf("ValidateSubjectID(%q) should have failed", id)
		}
	}
}

func TestLifecycleTableIsBS11(t *testing.T) {
	want := map[SubjectState]map[LifecycleEventKind]bool{
		SubjectAbsent: {
			EventOrgCreated:         true,
			EventOrgArchived:        false,
			EventOrgUnarchived:      false,
			EventOrgDeleteRequested: false,
			EventOrgDeleteCancelled: false,
			EventOrgDeleted:         true,
			EventOrgMerged:          true,
			EventOrgRenamed:         false,
		},
		SubjectActive: {
			EventOrgCreated:         true,
			EventOrgArchived:        true,
			EventOrgUnarchived:      true,
			EventOrgDeleteRequested: true,
			EventOrgDeleteCancelled: true,
			EventOrgDeleted:         false,
			EventOrgMerged:          true,
			EventOrgRenamed:         true,
		},
		SubjectArchived: {
			EventOrgCreated:         false,
			EventOrgArchived:        false,
			EventOrgUnarchived:      true,
			EventOrgDeleteRequested: true,
			EventOrgDeleteCancelled: false,
			EventOrgDeleted:         false,
			EventOrgMerged:          true,
			EventOrgRenamed:         true,
		},
		SubjectPendingDelete: {
			EventOrgCreated:         false,
			EventOrgArchived:        false,
			EventOrgUnarchived:      true,
			EventOrgDeleteRequested: false,
			EventOrgDeleteCancelled: true,
			EventOrgDeleted:         true,
			EventOrgMerged:          false,
			EventOrgRenamed:         true,
		},
		SubjectDeleted: {
			EventOrgCreated:         false,
			EventOrgArchived:        false,
			EventOrgUnarchived:      false,
			EventOrgDeleteRequested: false,
			EventOrgDeleteCancelled: false,
			EventOrgDeleted:         false,
			EventOrgMerged:          false,
			EventOrgRenamed:         true,
		},
		SubjectMergedAway: {
			EventOrgCreated:         false,
			EventOrgArchived:        false,
			EventOrgUnarchived:      false,
			EventOrgDeleteRequested: false,
			EventOrgDeleteCancelled: false,
			EventOrgDeleted:         false,
			EventOrgMerged:          false,
			EventOrgRenamed:         true,
		},
	}

	for from, row := range want {
		for kind, shouldApply := range row {
			d := DecideLifecycle(from, 1, kind, 5, false)
			applied := d.Outcome == LifecycleApplied
			if applied != shouldApply {
				t.Errorf("%s + %s: outcome %s (reason %q), want applied=%v",
					orAbsent(from), kind, d.Outcome, d.Reason, shouldApply)
			}
		}
	}
}

func TestLifecycleVersionOrderingStopsResurrection(t *testing.T) {
	d := DecideLifecycle(SubjectDeleted, 9, EventOrgCreated, 3, false)
	if d.Outcome != LifecycleStale {
		t.Fatalf("a stale org.created over DELETED = %s (%q), want stale", d.Outcome, d.Reason)
	}
	d = DecideLifecycle(SubjectActive, 9, EventOrgArchived, 9, false)
	if d.Outcome != LifecycleStale {
		t.Fatalf("an equal-version event = %s, want stale", d.Outcome)
	}
	d = DecideLifecycle(SubjectDeleted, 9, EventOrgCreated, 10, false)
	if d.Outcome != LifecycleRefused {
		t.Fatalf("a fresh org.created over DELETED = %s, want refused", d.Outcome)
	}
}

func TestLifecycleDuplicateIsNotStale(t *testing.T) {
	d := DecideLifecycle(SubjectActive, 1, EventOrgArchived, 5, true)
	if d.Outcome != LifecycleDuplicate {
		t.Fatalf("an already-seen event = %s, want duplicate", d.Outcome)
	}
	if d.NextState != SubjectActive {
		t.Fatalf("a duplicate must not move the state, got %s", d.NextState)
	}
}

func TestBS11bTombstones(t *testing.T) {
	for _, kind := range []LifecycleEventKind{EventOrgDeleted, EventOrgMerged} {
		d := DecideLifecycle(SubjectAbsent, 0, kind, 1, false)
		if d.Outcome != LifecycleApplied {
			t.Fatalf("%s for an unknown subject = %s, want applied", kind, d.Outcome)
		}
		if !d.CreatesTombstone {
			t.Fatalf("%s for an unknown subject must create a tombstone", kind)
		}
		if !d.NextState.IsTerminal() {
			t.Fatalf("%s tombstone state = %s, want terminal", kind, d.NextState)
		}
	}
}

func TestRenameIsStatePreservingAndAdvancesVersion(t *testing.T) {
	for _, state := range AllSubjectStates() {
		d := DecideLifecycle(state, 1, EventOrgRenamed, 2, false)
		if d.Outcome != LifecycleApplied {
			t.Errorf("org.renamed from %s = %s, want applied", state, d.Outcome)
		}
		if d.NextState != state {
			t.Errorf("org.renamed from %s changed the state to %s", state, d.NextState)
		}
	}
	if d := DecideLifecycle(SubjectAbsent, 0, EventOrgRenamed, 1, false); d.Outcome != LifecycleRefused {
		t.Fatalf("org.renamed for an unknown subject = %s, want refused", d.Outcome)
	}
	if d := DecideLifecycle(SubjectActive, 5, EventOrgRenamed, 5, false); d.Outcome != LifecycleStale {
		t.Fatalf("a stale rename = %s, want stale", d.Outcome)
	}
}

func TestUnknownEventKindIsRefused(t *testing.T) {
	d := DecideLifecycle(SubjectActive, 1, LifecycleEventKind("org.exploded"), 2, false)
	if d.Outcome != LifecycleRefused {
		t.Fatalf("an unknown kind = %s, want refused", d.Outcome)
	}
	if d.Reason == "" {
		t.Fatal("a refusal must carry a reason; BS-11 requires it to be recorded")
	}
}

func TestSubjectAdmissionProjection(t *testing.T) {
	cases := []struct {
		state                          SubjectState
		paid, free, deposits, terminal bool
	}{
		{SubjectActive, true, true, true, false},
		{SubjectArchived, false, false, true, false},
		{SubjectPendingDelete, false, false, false, false},
		{SubjectDeleted, false, false, false, true},
		{SubjectMergedAway, false, false, false, true},
	}
	for _, tc := range cases {
		if got := tc.state.AdmitsPaid(); got != tc.paid {
			t.Errorf("%s AdmitsPaid = %v, want %v", tc.state, got, tc.paid)
		}
		if got := tc.state.AdmitsFree(); got != tc.free {
			t.Errorf("%s AdmitsFree = %v, want %v", tc.state, got, tc.free)
		}
		if got := tc.state.AdmitsDeposits(); got != tc.deposits {
			t.Errorf("%s AdmitsDeposits = %v, want %v", tc.state, got, tc.deposits)
		}
		if got := tc.state.IsTerminal(); got != tc.terminal {
			t.Errorf("%s IsTerminal = %v, want %v", tc.state, got, tc.terminal)
		}
	}
}

func TestAllLifecycleKindsHaveATarget(t *testing.T) {
	for _, kind := range AllLifecycleEventKinds() {
		if _, _, known := TargetStateFor(kind); !known {
			t.Errorf("%s has no target state", kind)
		}
	}
}
