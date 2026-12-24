package billingcontract

import (
	"errors"
	"testing"
)

func TestProvisioningTransitionTableIsTotal(t *testing.T) {
	states := AllProvisioningStates()
	if len(states) != len(provisioningTransitions) {
		t.Fatalf("AllProvisioningStates has %d entries, transition table has %d",
			len(states), len(provisioningTransitions))
	}
	for _, state := range states {
		if !ValidProvisioningState(state) {
			t.Errorf("state %q listed but absent from the transition table", state)
		}
		for _, next := range ProvisioningTransitionsFrom(state) {
			if !ValidProvisioningState(next) {
				t.Errorf("state %q points at unknown state %q", state, next)
			}
		}
	}
	if ValidProvisioningState(ProvisioningUnset) {
		t.Error("the zero value must not be a valid state")
	}
}

func TestProvisioningTerminality(t *testing.T) {
	terminal := map[ProvisioningState]bool{
		ProvisioningBlocked:   true,
		ProvisioningAbandoned: true,
	}
	for _, state := range AllProvisioningStates() {
		if got := ProvisioningTerminal(state); got != terminal[state] {
			t.Errorf("ProvisioningTerminal(%q) = %v, want %v", state, got, terminal[state])
		}
	}
}

func TestCheckProvisioningTransition(t *testing.T) {
	allowed := map[ProvisioningState]map[ProvisioningState]bool{}
	for _, from := range AllProvisioningStates() {
		allowed[from] = map[ProvisioningState]bool{}
		for _, to := range ProvisioningTransitionsFrom(from) {
			allowed[from][to] = true
		}
	}
	for _, from := range AllProvisioningStates() {
		for _, to := range AllProvisioningStates() {
			reason := ReasonNone
			switch to {
			case ProvisioningFailed, ProvisioningBlocked, ProvisioningAbandoned:
				reason = ReasonTimeout
			case ProvisioningUnset, ProvisioningRequested, ProvisioningCore, ProvisioningBoth, ProvisioningActive:
			}
			err := CheckProvisioningTransition(from, to, reason)
			if allowed[from][to] {
				if err != nil {
					t.Errorf("%s -> %s: unexpected error %v", from, to, err)
				}
				continue
			}
			if !errors.Is(err, ErrProvisioningNotPermitted) {
				t.Errorf("%s -> %s: err = %v, want ErrProvisioningNotPermitted", from, to, err)
			}
		}
	}
}

func TestCheckProvisioningTransitionRejectsUnknownStates(t *testing.T) {
	if err := CheckProvisioningTransition("NOPE", ProvisioningCore, ReasonNone); !errors.Is(err, ErrProvisioningUnknownState) {
		t.Errorf("unknown from-state: err = %v", err)
	}
	if err := CheckProvisioningTransition(ProvisioningRequested, "NOPE", ReasonNone); !errors.Is(err, ErrProvisioningUnknownState) {
		t.Errorf("unknown to-state: err = %v", err)
	}
	if err := CheckProvisioningTransition(ProvisioningUnset, ProvisioningRequested, ReasonNone); !errors.Is(err, ErrProvisioningUnknownState) {
		t.Errorf("unset from-state: err = %v", err)
	}
}

func TestProvisioningFailureReasonDiscipline(t *testing.T) {
	if err := CheckProvisioningTransition(ProvisioningRequested, ProvisioningFailed, ReasonNone); !errors.Is(err, ErrProvisioningReasonRequired) {
		t.Errorf("FAILED without reason: err = %v, want ErrProvisioningReasonRequired", err)
	}
	if err := CheckProvisioningTransition(ProvisioningRequested, ProvisioningFailed, "made_up"); !errors.Is(err, ErrProvisioningReasonInvalid) {
		t.Errorf("FAILED with off-set reason: err = %v, want ErrProvisioningReasonInvalid", err)
	}
	if err := CheckProvisioningTransition(ProvisioningRequested, ProvisioningCore, ReasonTimeout); !errors.Is(err, ErrProvisioningReasonInvalid) {
		t.Errorf("forward step carrying a reason: err = %v, want ErrProvisioningReasonInvalid", err)
	}
	for _, reason := range AllProvisioningFailureReasons() {
		if err := CheckProvisioningTransition(ProvisioningBoth, ProvisioningFailed, reason); err != nil {
			t.Errorf("reason %q rejected: %v", reason, err)
		}
	}
}

func TestDeadlineReachesTerminalFromEveryNonTerminalState(t *testing.T) {
	for _, state := range AllProvisioningStates() {
		switch {
		case ProvisioningTerminal(state):
			continue
		case state == ProvisioningActive, state == ProvisioningFailed:
			continue
		}
		if err := CheckProvisioningTransition(state, ProvisioningFailed, ReasonTimeout); err != nil {
			t.Errorf("deadline reaper cannot fail an intent stuck in %q: %v", state, err)
		}
	}
	if err := CheckProvisioningTransition(ProvisioningFailed, ProvisioningAbandoned, ReasonTimeout); err != nil {
		t.Errorf("FAILED -> ABANDONED must close the intent: %v", err)
	}
	if err := CheckProvisioningTransition(ProvisioningActive, ProvisioningFailed, ReasonTimeout); !errors.Is(err, ErrProvisioningNotPermitted) {
		t.Errorf("ACTIVE -> FAILED must be refused: err = %v", err)
	}
}

func TestProvisioningUsability(t *testing.T) {
	for _, state := range AllProvisioningStates() {
		usable := ProvisioningUsableForInference(state)
		refusal := ProvisioningRefusalFor(state)
		if state == ProvisioningActive {
			if !usable || refusal.Status != 0 {
				t.Errorf("ACTIVE: usable=%v refusal=%+v, want usable with no refusal", usable, refusal)
			}
			continue
		}
		if usable {
			t.Errorf("state %q must not serve inference", state)
		}
		switch state {
		case ProvisioningBlocked, ProvisioningFailed, ProvisioningAbandoned:
			if refusal.Status != 403 || refusal.Code != CodeOrgProvisioningFailed || refusal.Retryable {
				t.Errorf("state %q refusal = %+v, want 403 %s non-retryable", state, refusal, CodeOrgProvisioningFailed)
			}
		default:
			if refusal.Status != 503 || refusal.Code != CodeOrgProvisioningPending || !refusal.Retryable {
				t.Errorf("state %q refusal = %+v, want 503 %s retryable", state, refusal, CodeOrgProvisioningPending)
			}
		}
	}
	for _, unknown := range []ProvisioningState{ProvisioningUnset, "WAT"} {
		if ProvisioningUsableForInference(unknown) {
			t.Errorf("unknown state %q must not serve inference", unknown)
		}
		if got := ProvisioningRefusalFor(unknown); got.Status != 503 {
			t.Errorf("unknown state %q refusal = %+v, want 503", unknown, got)
		}
	}
}

func TestProvisioningRevokesKey(t *testing.T) {
	for _, tc := range []struct {
		state  ProvisioningState
		reason ProvisioningFailureReason
		want   bool
	}{
		{ProvisioningBlocked, ReasonSubjectNotAdmissible, true},
		{ProvisioningAbandoned, ReasonTimeout, true},
		{ProvisioningFailed, ReasonTimeout, true},
		{ProvisioningFailed, ReasonCoreInsert, false},
		{ProvisioningFailed, ReasonAuthPermanent, false},
		{ProvisioningFailed, ReasonPublicIDDivergence, false},
		{ProvisioningRequested, ReasonNone, false},
		{ProvisioningCore, ReasonNone, false},
		{ProvisioningBoth, ReasonNone, false},
		{ProvisioningActive, ReasonNone, false},
	} {
		if got := ProvisioningRevokesKey(tc.state, tc.reason); got != tc.want {
			t.Errorf("ProvisioningRevokesKey(%q, %q) = %v, want %v", tc.state, tc.reason, got, tc.want)
		}
	}

	if !ProvisioningRevokesKey(ProvisioningFailed, ReasonTimeout) {
		t.Fatal("the deadline reaper's target state must revoke, or timed-out keys are stranded live")
	}
}

func TestDeriveBindingState(t *testing.T) {
	cases := []struct {
		name             string
		hasSubject       bool
		hasPendingIntent bool
		want             BindingState
		paid, free       bool
	}{
		{"bound", true, false, BindingBound, true, true},
		{"subject present but intent still pending", true, true, BindingPendingOrg, false, false},
		{"pending org", false, true, BindingPendingOrg, false, false},
		{"legacy unbound", false, false, BindingLegacyUnbound, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DeriveBindingState(tc.hasSubject, tc.hasPendingIntent)
			if got != tc.want {
				t.Fatalf("DeriveBindingState(%v, %v) = %q, want %q",
					tc.hasSubject, tc.hasPendingIntent, got, tc.want)
			}
			if BindingAdmitsPaidInference(got) != tc.paid {
				t.Errorf("paid admission for %q = %v, want %v", got, !tc.paid, tc.paid)
			}
			if BindingAdmitsFreeInference(got) != tc.free {
				t.Errorf("free admission for %q = %v, want %v", got, !tc.free, tc.free)
			}
			if BindingEnrollable(got) != tc.paid {
				t.Errorf("enrollable for %q = %v, want %v", got, !tc.paid, tc.paid)
			}
		})
	}
}

func TestValidBillingSubjectID(t *testing.T) {
	for _, valid := range []string{
		"org_0123456789abcdef",
		"org_ffffffffffffffff",
		"org_0000000000000000",
	} {
		if !ValidBillingSubjectID(valid) {
			t.Errorf("ValidBillingSubjectID(%q) = false, want true", valid)
		}
	}
	for _, invalid := range []string{
		"",
		" ",
		"   ",
		"org_",
		"org_0123456789abcde",
		"org_0123456789abcdef0",
		"org_0123456789ABCDEF",
		"org_0123456789abcdeg",
		" org_0123456789abcdef",
		"org_0123456789abcdef ",
		"\norg_0123456789abcdef",
		"org_0123456789abcdef\n",
		"xorg_0123456789abcdef",
		"org_0123456789abcdef_more",
		"42",
		"organization_0123456789abcdef",
	} {
		if ValidBillingSubjectID(invalid) {
			t.Errorf("ValidBillingSubjectID(%q) = true, want false", invalid)
		}
	}
}

func TestClaimNamesArePinned(t *testing.T) {
	for name, want := range map[string]string{
		"billing subject":  "tokevo.billing.subject_id",
		"credential class": "tokevo.principal.credential_class",
		"credential id":    "tokevo.principal.api_key_id",
	} {
		got := map[string]string{
			"billing subject":  ClaimBillingSubjectID,
			"credential class": ClaimCredentialClass,
			"credential id":    ClaimCredentialID,
		}[name]
		if got != want {
			t.Errorf("%s claim = %q, want %q", name, got, want)
		}
	}
}
