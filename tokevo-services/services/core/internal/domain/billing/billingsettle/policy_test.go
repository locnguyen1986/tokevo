package billingsettle

import (
	"strings"
	"testing"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingroute"
)

func TestPolicyV1MatchesTheADRTable(t *testing.T) {
	want := map[Outcome]struct {
		resolution billingcontract.SettlementResolution
		chargeable bool
		audited    bool
	}{
		OutcomeProviderRejectedBeforeWork: {billingcontract.ResolutionRelease, false, false},
		OutcomeLocalPolicyRejection:       {billingcontract.ResolutionRelease, false, false},
		OutcomeProviderErrorAfterWork:     {billingcontract.ResolutionCapture, true, false},
		OutcomeClientDisconnect:           {billingcontract.ResolutionCapture, true, false},
		OutcomeProviderSuccess:            {billingcontract.ResolutionCapture, true, false},
		OutcomeSafetyKillAfterWork:        {billingcontract.ResolutionCapture, true, false},
		OutcomeEvidenceWindowExpired:      {billingcontract.ResolutionRelease, false, true},
	}

	policy, err := PolicyFor(V1)
	if err != nil {
		t.Fatalf("PolicyFor(%s): %v", V1, err)
	}
	for _, o := range AllOutcomes() {
		exp, ok := want[o]
		if !ok {
			t.Fatalf("outcome %q is in AllOutcomes and has no expectation here; an unclassified "+
				"outcome is unmetered spend (AT-39, AT-41)", o)
		}
		row, err := policy.RowFor("chat.completions", o)
		if err != nil {
			t.Fatalf("RowFor(%q): %v", o, err)
		}
		if row.Resolution != exp.resolution {
			t.Errorf("%s resolves to %s, want %s", o, row.Resolution, exp.resolution)
		}
		if row.Chargeable != exp.chargeable {
			t.Errorf("%s chargeable=%v, want %v", o, row.Chargeable, exp.chargeable)
		}
		if row.AuditedDiscretionaryLoss != exp.audited {
			t.Errorf("%s audited=%v, want %v", o, row.AuditedDiscretionaryLoss, exp.audited)
		}
		if strings.TrimSpace(row.Why) == "" {
			t.Errorf("%s has no stated reason; the row is what an operator reads instead of "+
				"inferring the rule", o)
		}
	}
	if got := len(policy.Outcomes()); got != len(want) {
		t.Errorf("policy %s describes %d outcomes, want %d", V1, got, len(want))
	}
}

func TestAnUnknownOutcomeIsRefusedRatherThanDefaulted(t *testing.T) {
	policy, err := PolicyFor(V1)
	if err != nil {
		t.Fatalf("PolicyFor: %v", err)
	}
	if _, err := policy.RowFor("chat.completions", Outcome("the_provider_did_something_new")); err == nil {
		t.Fatal("an outcome the frozen matrix does not describe must be refused, not resolved " +
			"under a default (AT-39, AT-40)")
	}
	if Outcome("the_provider_did_something_new").Valid() {
		t.Fatal("Valid() must answer false for an outcome outside the closed set")
	}
}

func TestAnUnknownPolicyVersionIsRefused(t *testing.T) {
	if _, err := PolicyFor(PolicyVersion("bm-v99")); err == nil {
		t.Fatal("a settlement policy this build does not carry must be refused (AT-40)")
	}
	versions := KnownPolicyVersions()
	if len(versions) != 1 || versions[0] != V1 {
		t.Fatalf("KnownPolicyVersions() = %v, want exactly [%s] so the boot log states what this "+
			"build can settle", versions, V1)
	}
}

func TestThePerProducerLayerExistsAndIsEmptyInV1(t *testing.T) {
	policy, err := PolicyFor(V1)
	if err != nil {
		t.Fatalf("PolicyFor: %v", err)
	}
	producers := []billingroute.Producer{
		"chat.completions", "messages", "responses", "passthrough", "images.generations",
	}
	base, err := policy.RowFor(producers[0], OutcomeProviderSuccess)
	if err != nil {
		t.Fatalf("RowFor: %v", err)
	}
	for _, p := range producers[1:] {
		row, err := policy.RowFor(p, OutcomeProviderSuccess)
		if err != nil {
			t.Fatalf("RowFor(%s): %v", p, err)
		}
		if row != base {
			t.Errorf("producer %s got a different row for the same outcome; v1 shares one row "+
				"set and a divergence here is an unreviewed policy change", p)
		}
	}
}
