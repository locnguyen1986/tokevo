package billingsettle

import (
	"fmt"
	"sort"

	"tokevo/contract/billingcontract"
	"tokevo/core/internal/domain/billing/billingroute"
)

type Outcome string

const (
	OutcomeProviderSuccess Outcome = "provider_success"

	OutcomeProviderRejectedBeforeWork Outcome = "provider_rejected_before_work"

	OutcomeLocalPolicyRejection Outcome = "local_policy_rejection"

	OutcomeProviderErrorAfterWork Outcome = "provider_error_after_work"

	OutcomeClientDisconnect Outcome = "client_disconnect"

	OutcomeSafetyKillAfterWork Outcome = "safety_kill_after_work"

	OutcomeEvidenceWindowExpired Outcome = "evidence_window_expired"
)

func AllOutcomes() []Outcome {
	return []Outcome{
		OutcomeProviderRejectedBeforeWork,
		OutcomeLocalPolicyRejection,
		OutcomeProviderErrorAfterWork,
		OutcomeClientDisconnect,
		OutcomeProviderSuccess,
		OutcomeSafetyKillAfterWork,
		OutcomeEvidenceWindowExpired,
	}
}

func (o Outcome) Valid() bool {
	for _, k := range AllOutcomes() {
		if k == o {
			return true
		}
	}
	return false
}

type Row struct {
	Resolution billingcontract.SettlementResolution

	Chargeable bool

	AuditedDiscretionaryLoss bool

	Why string
}

type PolicyVersion string

type Policy struct {
	Version PolicyVersion

	rows map[Outcome]Row

	perProducer map[billingroute.Producer]map[Outcome]Row
}

func (p Policy) RowFor(producer billingroute.Producer, outcome Outcome) (Row, error) {
	if over, ok := p.perProducer[producer]; ok {
		if r, ok := over[outcome]; ok {
			return r, nil
		}
	}
	r, ok := p.rows[outcome]
	if !ok {
		return Row{}, fmt.Errorf(
			"billingsettle: settlement policy %s has no row for outcome %q; a settlement whose "+
				"outcome the frozen matrix does not describe is refused rather than resolved "+
				"under a default, because both defaults move money the ADR did not authorise "+
				"(AT-39, AT-40)", p.Version, outcome)
	}
	return r, nil
}

func (p Policy) Outcomes() []Outcome {
	out := make([]Outcome, 0, len(p.rows))
	for o := range p.rows {
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

const V1 PolicyVersion = "bm-v1"

var policies = map[PolicyVersion]Policy{
	V1: {
		Version: V1,
		rows: map[Outcome]Row{
			OutcomeProviderRejectedBeforeWork: {
				Resolution: billingcontract.ResolutionRelease,
				Why: "the provider rejected the request before doing work, so nothing was " +
					"consumed and there is nothing to charge for (AT-39 row 2)",
			},
			OutcomeLocalPolicyRejection: {
				Resolution: billingcontract.ResolutionRelease,
				Why: "core refused the request after obtaining the authorization; no provider " +
					"work was consumed (AT-39 row 2)",
			},
			OutcomeProviderErrorAfterWork: {
				Resolution: billingcontract.ResolutionCapture,
				Chargeable: true,
				Why: "the provider failed after provably incurring work, so the evidenced cost " +
					"is charged and the remainder of the hold released (AT-39 row 3)",
			},
			OutcomeClientDisconnect: {
				Resolution: billingcontract.ResolutionCapture,
				Chargeable: true,
				Why: "partial output, a client cancel or a disconnect with the provider's usage " +
					"obtainable: the evidenced cost is charged, because AT-21 makes settlement " +
					"independent of client delivery (AT-39 row 4)",
			},
			OutcomeProviderSuccess: {
				Resolution: billingcontract.ResolutionCapture,
				Chargeable: true,
				Why:        "the provider served the request and reported usage (AT-39 row 5/7)",
			},
			OutcomeSafetyKillAfterWork: {
				Resolution: billingcontract.ResolutionCapture,
				Chargeable: true,
				Why: "a safety or moderation stop after the provider did work; the prompt side " +
					"may bill, at parity with the industry (AT-39 row 8)",
			},
			OutcomeEvidenceWindowExpired: {
				Resolution:               billingcontract.ResolutionRelease,
				AuditedDiscretionaryLoss: true,
				Why: "the AT-34 evidence window closed with nothing to rate: an audited RELEASE " +
					"at EXPOSURE_ONLY unblocks the customer and books the ceiling as exposure " +
					"rather than as a loss nobody evidenced (AT-36)",
			},
		},
		perProducer: map[billingroute.Producer]map[Outcome]Row{},
	},
}

func PolicyFor(v PolicyVersion) (Policy, error) {
	p, ok := policies[v]
	if !ok {
		return Policy{}, fmt.Errorf(
			"billingsettle: no settlement policy %q is compiled into this build; AT-40 freezes "+
				"the version on the attempt at admission, so this attempt must be settled by a "+
				"build that carries it rather than re-rated under the current matrix", v)
	}
	return p, nil
}

func KnownPolicyVersions() []PolicyVersion {
	out := make([]PolicyVersion, 0, len(policies))
	for v := range policies {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
