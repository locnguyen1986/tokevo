package billingcontract

import (
	"errors"
	"regexp"
	"sort"
)

type ProvisioningState string

const (
	ProvisioningUnset ProvisioningState = ""

	ProvisioningRequested ProvisioningState = "REQUESTED"

	ProvisioningCore ProvisioningState = "PROVISIONED_CORE"

	ProvisioningBoth ProvisioningState = "PROVISIONED_BOTH"

	ProvisioningActive ProvisioningState = "ACTIVE"

	ProvisioningBlocked ProvisioningState = "BLOCKED"

	ProvisioningFailed ProvisioningState = "FAILED"

	ProvisioningAbandoned ProvisioningState = "ABANDONED"
)

func AllProvisioningStates() []ProvisioningState {
	return []ProvisioningState{
		ProvisioningRequested,
		ProvisioningCore,
		ProvisioningBoth,
		ProvisioningActive,
		ProvisioningBlocked,
		ProvisioningFailed,
		ProvisioningAbandoned,
	}
}

type ProvisioningFailureReason string

const (
	ReasonNone ProvisioningFailureReason = ""

	ReasonCoreInsert ProvisioningFailureReason = "core_insert"

	ReasonAuthPermanent ProvisioningFailureReason = "auth_permanent"

	ReasonPublicIDDivergence ProvisioningFailureReason = "public_id_divergence"

	ReasonTimeout ProvisioningFailureReason = "timeout"

	ReasonSubjectNotAdmissible ProvisioningFailureReason = "subject_not_admissible"
)

func AllProvisioningFailureReasons() []ProvisioningFailureReason {
	return []ProvisioningFailureReason{
		ReasonCoreInsert,
		ReasonAuthPermanent,
		ReasonPublicIDDivergence,
		ReasonTimeout,
		ReasonSubjectNotAdmissible,
	}
}

func ValidProvisioningFailureReason(reason ProvisioningFailureReason) bool {
	for _, candidate := range AllProvisioningFailureReasons() {
		if candidate == reason {
			return true
		}
	}
	return false
}

var provisioningTransitions = map[ProvisioningState][]ProvisioningState{
	ProvisioningRequested: {ProvisioningCore, ProvisioningFailed},
	ProvisioningCore:      {ProvisioningBoth, ProvisioningFailed},
	ProvisioningBoth:      {ProvisioningActive, ProvisioningBlocked, ProvisioningFailed},
	ProvisioningActive:    {ProvisioningBlocked},
	ProvisioningBlocked:   {},
	ProvisioningFailed:    {ProvisioningRequested, ProvisioningAbandoned},
	ProvisioningAbandoned: {},
}

var (
	ErrProvisioningUnknownState   = errors.New("billingcontract: unknown provisioning state")
	ErrProvisioningNotPermitted   = errors.New("billingcontract: provisioning transition not permitted")
	ErrProvisioningReasonRequired = errors.New("billingcontract: terminal-failure transition requires a reason")
	ErrProvisioningReasonInvalid  = errors.New("billingcontract: provisioning failure reason not in the closed set")
)

func ValidProvisioningState(state ProvisioningState) bool {
	_, ok := provisioningTransitions[state]
	return ok
}

func ProvisioningTransitionsFrom(state ProvisioningState) []ProvisioningState {
	next, ok := provisioningTransitions[state]
	if !ok {
		return nil
	}
	out := make([]ProvisioningState, len(next))
	copy(out, next)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func ProvisioningTerminal(state ProvisioningState) bool {
	next, ok := provisioningTransitions[state]
	return ok && len(next) == 0
}

func CheckProvisioningTransition(from, to ProvisioningState, reason ProvisioningFailureReason) error {
	next, ok := provisioningTransitions[from]
	if !ok {
		return ErrProvisioningUnknownState
	}
	if !ValidProvisioningState(to) {
		return ErrProvisioningUnknownState
	}
	permitted := false
	for _, candidate := range next {
		if candidate == to {
			permitted = true
			break
		}
	}
	if !permitted {
		return ErrProvisioningNotPermitted
	}
	switch to {
	case ProvisioningFailed, ProvisioningBlocked, ProvisioningAbandoned:
		if reason == ReasonNone {
			return ErrProvisioningReasonRequired
		}
		if !ValidProvisioningFailureReason(reason) {
			return ErrProvisioningReasonInvalid
		}
	default:
		if reason != ReasonNone {
			return ErrProvisioningReasonInvalid
		}
	}
	return nil
}

func ProvisioningUsableForInference(state ProvisioningState) bool {
	return state == ProvisioningActive
}

func ProvisioningRevokesKey(state ProvisioningState, reason ProvisioningFailureReason) bool {
	switch state {
	case ProvisioningBlocked, ProvisioningAbandoned:
		return true
	case ProvisioningFailed:
		return reason == ReasonTimeout
	default:
		return false
	}
}

type ProvisioningRefusal struct {
	Status    int
	Code      string
	Retryable bool
}

const (
	CodeOrgProvisioningPending = "org_provisioning_pending"

	CodeOrgProvisioningFailed = "org_provisioning_failed"
)

func ProvisioningRefusalFor(state ProvisioningState) ProvisioningRefusal {
	switch state {
	case ProvisioningActive:
		return ProvisioningRefusal{}
	case ProvisioningBlocked, ProvisioningFailed, ProvisioningAbandoned:
		return ProvisioningRefusal{Status: 403, Code: CodeOrgProvisioningFailed}
	default:
		return ProvisioningRefusal{Status: 503, Code: CodeOrgProvisioningPending, Retryable: true}
	}
}

const DefaultProvisioningDeadlineSeconds = 15 * 60

var subjectShape = regexp.MustCompile(`^org_[0-9a-f]{16}$`)

func ValidBillingSubjectID(s string) bool {
	return subjectShape.MatchString(s)
}

type BindingState string

const (
	BindingBound BindingState = "bound"

	BindingPendingOrg BindingState = "pending_org"

	BindingLegacyUnbound BindingState = "legacy_unbound"
)

func DeriveBindingState(hasSubject, hasPendingIntent bool) BindingState {
	switch {
	case hasPendingIntent:
		return BindingPendingOrg
	case hasSubject:
		return BindingBound
	default:
		return BindingLegacyUnbound
	}
}

func BindingAdmitsPaidInference(state BindingState) bool {
	return state == BindingBound
}

func BindingAdmitsFreeInference(state BindingState) bool {
	return state == BindingBound || state == BindingLegacyUnbound
}

func BindingEnrollable(state BindingState) bool {
	return state == BindingBound
}

const (
	ClaimBillingSubjectID = "tokevo.billing.subject_id"

	ClaimCredentialClass = "tokevo.principal.credential_class"

	ClaimCredentialID = "tokevo.principal.api_key_id"
)
